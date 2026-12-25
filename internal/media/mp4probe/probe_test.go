package mp4probe

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"keepin.my.id/desktop/internal/media/mp4test"
)

// fromFile serves a file through ReadRange, counting requests and bytes.
func fromFile(t *testing.T, path string) (ReadRange, *[2]int64) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stats [2]int64
	return func(ctx context.Context, off, n int64) ([]byte, int64, error) {
		stats[0]++
		if off >= int64(len(data)) {
			return nil, int64(len(data)), nil
		}
		end := min(off+n, int64(len(data)))
		stats[1] += end - off
		return data[off:end], int64(len(data)), nil
	}, &stats
}

var (
	video = mp4test.Track{Video: true, Timescale: 12800, Samples: 50, Dur: 512, GOP: 25, SampleSize: 400, PerFragment: 25}
	audio = mp4test.Track{Timescale: 44100, Samples: 86, Dur: 1024, SampleSize: 200, PerFragment: 43, Mark: 1}
)

func TestProgressiveBothLayouts(t *testing.T) {
	for _, moovLast := range []bool{false, true} {
		p := filepath.Join(t.TempDir(), "a.mp4")
		if err := mp4test.WriteProgressive(p, moovLast, video, audio); err != nil {
			t.Fatal(err)
		}
		read, stats := fromFile(t, p)
		info, err := Probe(context.Background(), read)
		if err != nil {
			t.Fatalf("moovLast=%v: %v", moovLast, err)
		}
		if info.Video == nil || !strings.HasPrefix(info.Video.Codec, "avc1.64") || info.Audio == nil || info.Audio.Codec != "mp4a.40.2" {
			t.Fatalf("moovLast=%v: %+v %+v", moovLast, info.Video, info.Audio)
		}
		if info.Fragmented || info.Duration < 1900*time.Millisecond || info.Duration > 2100*time.Millisecond {
			t.Errorf("moovLast=%v: fragmented=%v duration=%v", moovLast, info.Fragmented, info.Duration)
		}
		st, _ := os.Stat(p)
		if stats[1] > st.Size()/2 {
			t.Errorf("moovLast=%v read %d of %d bytes", moovLast, stats[1], st.Size())
		}
	}
}

// A track's length is when its last frame has been presented: B-frames move
// it past the media's own length, and the edit list moves it back.
func TestLengthOfReorderedFrames(t *testing.T) {
	v := video
	v.CtoPattern = []int32{1024, 2560, 1024, 0, 512}
	for name, edits := range map[string][]mp4.ElstEntry{
		"no edits":  nil,
		"whole":     {{SegmentDuration: 2000, MediaTime: 1024, MediaRateInteger: 1}},
		"open":      {{MediaTime: 1024, MediaRateInteger: 1}},
		"trimmed":   {{SegmentDuration: 1500, MediaTime: 1024, MediaRateInteger: 1}},
		"starts at": {{SegmentDuration: 300, MediaTime: -1, MediaRateInteger: 1}, {SegmentDuration: 2000, MediaTime: 1024, MediaRateInteger: 1}},
	} {
		v.Edits = edits
		p := filepath.Join(t.TempDir(), "v.mp4")
		if err := mp4test.WriteProgressive(p, false, v); err != nil {
			t.Fatal(err)
		}
		read, _ := fromFile(t, p)
		info, err := Probe(context.Background(), read)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Duration(mp4test.PresentationEnd(v, 1000) * float64(time.Second))
		if d := info.Video.Duration; (d - want).Abs() > time.Millisecond {
			t.Errorf("%s: %v, want %v", name, d, want)
		}
	}
}

// Tables that claim samples no file could hold cost no memory or time.
func TestLengthOfAbsurdTables(t *testing.T) {
	stbl := &mp4.StblBox{
		Stts: &mp4.SttsBox{SampleCount: []uint32{math.MaxUint32, math.MaxUint32}, SampleTimeDelta: []uint32{1, 1}},
		Ctts: &mp4.CttsBox{EndSampleNr: []uint32{0, 10, 5, math.MaxUint32}, SampleOffset: []int32{7, 7, 7}},
	}
	if end := lastFrame(stbl); end != 2*math.MaxUint32+7 && end != 2*math.MaxUint32 {
		t.Errorf("ends at %d", end)
	}
}

func TestSilentAndFragmented(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v.mp4")
	if err := mp4test.WriteProgressive(p, false, video); err != nil {
		t.Fatal(err)
	}
	read, _ := fromFile(t, p)
	info, err := Probe(context.Background(), read)
	if err != nil || info.Audio != nil || info.Video == nil {
		t.Fatalf("silent: %+v %v", info, err)
	}
	f := filepath.Join(t.TempDir(), "f.mp4")
	if err := mp4test.WriteFragmented(f, video, audio); err != nil {
		t.Fatal(err)
	}
	read, _ = fromFile(t, f)
	if info, err := Probe(context.Background(), read); err != nil || !info.Fragmented {
		t.Fatalf("fragmented: %+v %v", info, err)
	}
}

func TestRealFixture(t *testing.T) {
	read, _ := fromFile(t, filepath.Join("..", "mp4mux", "testdata", "one-b2.mp4"))
	info, err := Probe(context.Background(), read)
	if err != nil || info.Video == nil || info.Video.Width != 160 || info.Video.Height != 90 {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestNotMP4(t *testing.T) {
	for name, body := range map[string]string{
		"html":      "<!DOCTYPE html><html>",
		"empty":     "",
		"huge box":  "\x7f\xff\xff\xffftyp....",
		"truncated": "\x00\x00\x00\x10ftypisom\x00\x00\x00\x00\x00\x00\x00\x20moov",
	} {
		read := func(ctx context.Context, off, n int64) ([]byte, int64, error) {
			if off >= int64(len(body)) {
				return nil, int64(len(body)), nil
			}
			return []byte(body[off:min(off+n, int64(len(body)))]), int64(len(body)), nil
		}
		if _, err := Probe(context.Background(), read); !errors.Is(err, ErrNotMP4) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
