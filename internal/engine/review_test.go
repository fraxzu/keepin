package engine

// Regression test from GPT Codex's independent review of Phase 1
// (17 December 2026, review FIX 1), kept with stricter assertions.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// TestRunRejectsShortAudioInMuxedSource: one source file holds 4 s of
// video and under 1 s of audio. Its audio has no reference of its own, yet
// it must be checked, and the job must fail without a result.
func TestRunRejectsShortAudioInMuxedSource(t *testing.T) {
	f := newFake(t)
	src := filepath.Join(t.TempDir(), "input.mp4")
	v := mp4test.Track{Video: true, Timescale: 90000, Samples: 120, Dur: 3000, GOP: 30, SampleSize: 900}
	a := mp4test.Track{Timescale: 44100, Samples: 43, Dur: 1024, SampleSize: 300, Mark: 1}
	if err := mp4test.WriteProgressive(src, false, v, a); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	f.files["137"] = b
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	s := lk.Media.Streams[0]
	s.AudioCodec = "mp4a.40.2"
	s.Duration = 4 * time.Second
	lk.Media.Streams = []platform.Stream{s}
	opt, err := planner.Choose(planner.Options(lk.Media), planner.Highest)
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Muxed {
		t.Fatalf("option is not the single-file source: %+v", opt)
	}
	dir := t.TempDir()
	res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
	if err == nil {
		t.Fatalf("published %q: video %v, audio %v", filepath.Base(res.Path), res.MP4.Video().Duration, res.MP4.Audio().Duration)
	}
	if apperr.CodeOf(err) != apperr.MediaInvalid || !strings.Contains(err.Error(), "audio track lasts") {
		t.Fatalf("err = %v, want media_invalid naming the audio track", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed job left %v", entries)
	}
}

// TestExpectForGivesEveryTrackAReference covers the references the engine
// passes to the check.
func TestExpectForGivesEveryTrackAReference(t *testing.T) {
	muxed := planner.Option{Kind: planner.Video, Streams: []platform.Stream{{VideoCodec: "avc1", AudioCodec: "mp4a.40.2", Duration: 4 * time.Second}}}
	if w := expectFor(muxed, 0); w.VideoDuration != 4*time.Second || w.AudioDuration != 4*time.Second {
		t.Errorf("muxed: %+v", w)
	}
	unknown := planner.Option{Kind: planner.Video, Streams: []platform.Stream{{VideoCodec: "avc1"}, {AudioCodec: "mp4a.40.2"}}}
	if w := expectFor(unknown, 9*time.Second); w.VideoDuration != 9*time.Second || w.AudioDuration != 9*time.Second {
		t.Errorf("unknown lengths: %+v", w)
	}
}
