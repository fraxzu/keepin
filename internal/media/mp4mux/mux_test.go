package mp4mux

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
)

// Like YouTube's DASH streams: H.264 at 90 kHz with B-frame reordering
// and the edit list that hides the reorder delay, AAC at 44.1 kHz.
func videoTrack() mp4test.Track {
	return mp4test.Track{
		Video: true, Timescale: 90000, Samples: 120, Dur: 3000, GOP: 30,
		CtoPattern: []int32{6000, 15000, 6000, 0, 3000, 9000},
		Edits:      []mp4.ElstEntry{{SegmentDuration: 0, MediaTime: 6000, MediaRateInteger: 1}},
		SampleSize: 700, PerFragment: 30,
	}
}

func audioTrack() mp4test.Track {
	return mp4test.Track{
		Timescale: 44100, Samples: 173, Dur: 1024, SampleSize: 300, PerFragment: 43,
		Edits: []mp4.ElstEntry{{SegmentDuration: 0, MediaTime: 1024, MediaRateInteger: 1}},
	}
}

func write(t *testing.T, name string, fn func(string) error) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := fn(p); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
	return p
}

// verify checks the output against the inputs: every sample's bytes are
// copied unchanged and presented at the same time (within the rounding of
// the 1 ms movie timescale), which keeps audio and video in sync.
func verify(t *testing.T, out string, inputs []mp4test.Track, want mp4check.Expect) *mp4check.Report {
	t.Helper()
	rep, err := mp4check.File(out, want)
	if err != nil {
		t.Fatalf("contract check: %v", err)
	}
	if len(rep.Boxes) != 3 || rep.Boxes[0] != "ftyp" || rep.Boxes[1] != "moov" || rep.Boxes[2] != "mdat" {
		t.Fatalf("boxes = %v", rep.Boxes)
	}
	got, err := mp4test.ReadTracks(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(inputs) {
		t.Fatalf("%d tracks, want %d", len(got), len(inputs))
	}
	for ti, in := range inputs {
		wantSamples := in.SamplesOf()
		wantTimes := mp4test.PresentationTimes(in, 1000)
		g := got[ti]
		if len(g.Samples) != len(wantSamples) {
			t.Fatalf("track %d: %d samples, want %d", ti, len(g.Samples), len(wantSamples))
		}
		for i := range wantSamples {
			if !bytes.Equal(g.Samples[i].Data, wantSamples[i].Data) {
				t.Fatalf("track %d sample %d: data differs", ti, i)
			}
			if g.Samples[i].Sync != wantSamples[i].Sync {
				t.Fatalf("track %d sample %d: sync %v, want %v", ti, i, g.Samples[i].Sync, wantSamples[i].Sync)
			}
			if d := math.Abs(g.Times[i] - wantTimes[i]); d > 0.0006 {
				t.Fatalf("track %d sample %d: presented at %.4f s, input at %.4f s", ti, i, g.Times[i], wantTimes[i])
			}
		}
	}
	return rep
}

func TestMuxSeparateFragmentedTracks(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	var last, total int64
	res, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true,
		Progress: func(d, tot int64) { last, total = d, tot }})
	if err != nil {
		t.Fatal(err)
	}
	if last != total || total != 120*700+173*300 {
		t.Errorf("progress %d/%d", last, total)
	}
	rep := verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true,
		VideoDuration: 4 * time.Second, AudioDuration: 172 * 1024 * time.Second / 44100})
	if res.Duration != rep.Duration {
		t.Errorf("result duration %v, report %v", res.Duration, rep.Duration)
	}
	vt := rep.Video()
	if vt.SyncCount != 4 || vt.Codec != "avc1" || vt.Timescale != 90000 {
		t.Errorf("video track = %+v", vt)
	}
	if rep.Audio().Timescale != 44100 {
		t.Errorf("audio timescale changed: %+v", rep.Audio())
	}
}

// TestMuxYouTubeSampleFlags: YouTube marks keyframes only by a clear
// non-sync bit, with sample_depends_on 0 (found in the live Phase 1 test).
func TestMuxYouTubeSampleFlags(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	v.UnknownDependsOn = true
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	rep := verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
	if rep.Video().SyncCount != 4 {
		t.Fatalf("sync samples = %d, want 4", rep.Video().SyncCount)
	}
}

func TestMuxKeepsLaterStart(t *testing.T) {
	v := videoTrack()
	a := audioTrack()
	a.Origin = 22050 // the audio's first tfdt is 0.5 s
	a.Edits = nil
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	rep := verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
	if s := rep.Audio().Start; s != 500*time.Millisecond {
		t.Errorf("audio starts at %v, want 500ms", s)
	}
}

func TestMuxSingleFragmentedFile(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	in := write(t, "muxed.mp4", func(p string) error { return mp4test.WriteFragmented(p, v, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{in}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
}

func TestMuxProgressiveMoovLast(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	v.Edits, a.Edits = nil, nil
	in := write(t, "moovlast.mp4", func(p string) error { return mp4test.WriteProgressive(p, true, v, a) })
	if _, err := mp4check.File(in, mp4check.Expect{}); err == nil {
		t.Fatal("moov-last input should fail the contract")
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{in}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true, VideoDuration: 4 * time.Second})
}

func TestMuxAudioOnly(t *testing.T) {
	a := audioTrack()
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.m4a")
	if _, err := Mux(context.Background(), []string{ap}, out, Options{Audio: true, AudioOnly: true}); err != nil {
		t.Fatal(err)
	}
	rep := verify(t, out, []mp4test.Track{a}, mp4check.Expect{Audio: true})
	if rep.Video() != nil {
		t.Fatal("audio-only output has video")
	}
	raw, _ := os.ReadFile(out)
	if string(raw[8:12]) != "M4A " {
		t.Errorf("major brand %q", raw[8:12])
	}
}

func TestMuxCo64(t *testing.T) {
	old := offsetLimit
	offsetLimit = 1000
	defer func() { offsetLimit = old }()
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	f, err := mp4.ReadMP4File(out)
	if err != nil {
		t.Fatal(err)
	}
	if f.Moov.Traks[0].Mdia.Minf.Stbl.Co64 == nil {
		t.Fatal("expected co64")
	}
	verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
}

func TestMuxMissingTrack(t *testing.T) {
	v := videoTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	_, err := Mux(context.Background(), []string{vp}, out, Options{Video: true, Audio: true})
	if !errors.Is(err, ErrTracks) {
		t.Fatalf("err = %v, want ErrTracks", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("failed mux left an output")
	}
}

func TestMuxTruncatedInput(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	raw, _ := os.ReadFile(vp)
	os.WriteFile(vp, raw[:len(raw)-500], 0o644)
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true}); err == nil {
		t.Fatal("truncated input was accepted")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("failed mux left an output")
	}
}

func TestMuxCancel(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	ctx, cancel := context.WithCancel(context.Background())
	_, err := Mux(ctx, []string{vp, ap}, out, Options{Video: true, Audio: true,
		Progress: func(done, total int64) { cancel() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("canceled mux left an output")
	}
}

// TestMuxBoundedMemory muxes ~300 MB of media and checks that the heap
// stays far below the media size: data is streamed, never loaded whole.
func TestMuxBoundedMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("writes about 600 MB")
	}
	v := videoTrack()
	v.Samples, v.SampleSize, v.PerFragment = 3000, 100_000, 60 // 300 MB, 100 s
	a := audioTrack()
	a.Samples = 4307
	dir := t.TempDir()
	vp := filepath.Join(dir, "v.mp4")
	ap := filepath.Join(dir, "a.m4a")
	if err := mp4test.WriteFragmented(vp, v); err != nil {
		t.Fatal(err)
	}
	if err := mp4test.WriteFragmented(ap, a); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var peak uint64
	sample := func() {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		peak = max(peak, ms.HeapInuse)
	}
	out := filepath.Join(dir, "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true,
		Progress: func(int64, int64) { sample() }}); err != nil {
		t.Fatal(err)
	}
	if _, err := mp4check.File(out, mp4check.Expect{Video: true, Audio: true, VideoDuration: 100 * time.Second}); err != nil {
		t.Fatal(err)
	}
	t.Logf("peak heap in use while muxing 300 MB: %.1f MB", float64(peak)/1e6)
	if peak > 64<<20 {
		t.Fatalf("heap peaked at %d bytes", peak)
	}
}
