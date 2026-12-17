package mp4check_test

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mp4test"
)

var (
	video = mp4test.Track{Video: true, Timescale: 30000, Samples: 90, Dur: 1001, GOP: 30, SampleSize: 200, PerFragment: 30}
	audio = mp4test.Track{Timescale: 48000, Samples: 141, Dur: 1024, SampleSize: 100, PerFragment: 47, Mark: 1}
)

func muxed(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mp4")
	if err := mp4test.WriteFragmented(in, video, audio); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{in}, out, mp4mux.Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestValid(t *testing.T) {
	rep, err := mp4check.File(muxed(t), mp4check.Expect{Video: true, Audio: true,
		VideoDuration: 3003 * time.Millisecond, AudioDuration: 3008 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.FastStart || rep.Video().Samples != 90 || rep.Audio().Samples != 141 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestRejects(t *testing.T) {
	dir := t.TempDir()
	frag := filepath.Join(dir, "frag.mp4")
	if err := mp4test.WriteFragmented(frag, video, audio); err != nil {
		t.Fatal(err)
	}
	moovLast := filepath.Join(dir, "last.mp4")
	if err := mp4test.WriteProgressive(moovLast, true, video, audio); err != nil {
		t.Fatal(err)
	}
	good := muxed(t)
	raw, _ := os.ReadFile(good)
	cut := filepath.Join(dir, "cut.mp4")
	os.WriteFile(cut, raw[:len(raw)-50], 0o644)

	cases := map[string]struct {
		path string
		want mp4check.Expect
	}{
		"fragmented":      {frag, mp4check.Expect{}},
		"moov after mdat": {moovLast, mp4check.Expect{}},
		"truncated":       {cut, mp4check.Expect{}},
		"duration off":    {good, mp4check.Expect{Video: true, VideoDuration: 4 * time.Second}},
		"short clip frame": {good, mp4check.Expect{Video: true, VideoDuration: 3003*time.Millisecond + 40*time.Millisecond,
			Tolerance: 33 * time.Millisecond}},
	}
	for name, c := range cases {
		if _, err := mp4check.File(c.path, c.want); !errors.Is(err, mp4check.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	// An audio-only file fails when video is expected.
	ain := filepath.Join(dir, "a.m4a")
	mp4test.WriteFragmented(ain, audio)
	aout := filepath.Join(dir, "a_out.m4a")
	if _, err := mp4mux.Mux(context.Background(), []string{ain}, aout, mp4mux.Options{Audio: true, AudioOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := mp4check.File(aout, mp4check.Expect{Video: true, Audio: true}); !errors.Is(err, mp4check.ErrInvalid) {
		t.Errorf("missing video: %v", err)
	}
}

// TestTrackWithoutReference: a track whose source states no length is held
// to the other track's reference (review of Phase 1, FIX 1).
func TestTrackWithoutReference(t *testing.T) {
	dir := t.TempDir()
	short := audio
	short.Samples = 43 // under 1 s against 3 s of video
	in := filepath.Join(dir, "in.mp4")
	if err := mp4test.WriteFragmented(in, video, short); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{in}, out, mp4mux.Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	_, err := mp4check.File(out, mp4check.Expect{Video: true, Audio: true, VideoDuration: 3003 * time.Millisecond})
	if !errors.Is(err, mp4check.ErrInvalid) || !strings.Contains(err.Error(), "audio track") {
		t.Fatalf("short audio without its own reference: %v", err)
	}
}

// TestZeroDuration patches the mvhd duration of a valid file to 0, the
// symptom behind the "0:00" gallery bug, and expects a rejection.
func TestZeroDuration(t *testing.T) {
	raw, _ := os.ReadFile(muxed(t))
	i := indexOf(raw, "mvhd")
	if i < 0 {
		t.Fatal("no mvhd")
	}
	// version/flags (4), creation (4), modification (4), timescale (4), duration (4)
	binary.BigEndian.PutUint32(raw[i+4+16:], 0)
	p := filepath.Join(t.TempDir(), "zero.mp4")
	os.WriteFile(p, raw, 0o644)
	if _, err := mp4check.File(p, mp4check.Expect{}); !errors.Is(err, mp4check.ErrInvalid) {
		t.Fatalf("zero duration: %v", err)
	}
}

func indexOf(b []byte, s string) int {
	for i := 0; i+len(s) <= len(b); i++ {
		if string(b[i:i+len(s)]) == s {
			return i
		}
	}
	return -1
}
