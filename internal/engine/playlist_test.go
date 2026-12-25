package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/media/mpegts/tstest"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// playlistJob is a job whose video YouTube serves as a playlist only.
func playlistJob(t *testing.T, dir, key string, answer func(w http.ResponseWriter, part int) bool) (*Engine, Job, *atomic.Int32) {
	t.Helper()
	v := tstest.Video{Segments: 12, PerSegment: 60, Start: 126000}
	served := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			fmt.Fprint(w, "#EXTM3U\n")
			for i := range v.Segments {
				fmt.Fprintf(w, "#EXTINF:2.0,\n%d.ts\n", i)
			}
			fmt.Fprint(w, "#EXT-X-ENDLIST\n")
			return
		}
		var i int
		fmt.Sscanf(r.URL.Path, "/%d.ts", &i)
		if answer != nil && answer(w, i) {
			return
		}
		served.Add(1)
		w.Write(v.Segment(i))
	}))
	t.Cleanup(srv.Close)
	f := newFake(t)
	e := newEngine(f)
	e.Downloader.HTTP = srv.Client()
	e.Now = func() time.Time { return time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC) }
	m := &platform.Media{Platform: "youtube", ID: "x", Title: "HLS", Duration: 24 * time.Second, Route: ytdlp.Route,
		PageURL: "https://www.youtube.com/watch?v=" + videoID,
		Streams: []platform.Stream{{ID: "300", URL: srv.URL + "/i.m3u8", Container: "mp4", VideoCodec: "avc1.64001e", AudioCodec: "mp4a.40.2",
			Width: 640, Height: 360, FPS: 30, Identity: "hls-1", Playlist: &platform.Playlist{Size: 700000, Video: 24 * time.Second, Audio: 24 * time.Second}}}}
	opts := planner.Options(m)
	if len(opts) == 0 || opts[0].Kind != planner.Video {
		t.Fatalf("options %+v", opts)
	}
	return e, Job{Media: m, Option: opts[0], Dir: dir, Key: key}, served
}

func TestPlaylistIsSaved(t *testing.T) {
	e, job, _ := playlistJob(t, t.TempDir(), "ab01", nil)
	var last, most int64
	res, err := e.Run(context.Background(), job, func(p Progress) {
		if p.Stage != StageDownloading {
			return
		}
		if p.Done < last || p.Total != 700000 {
			t.Errorf("progress %d of %d after %d", p.Done, p.Total, last)
		}
		last, most = p.Done, max(most, p.Done)
	})
	if err != nil {
		t.Fatal(err)
	}
	if most != 700000 {
		t.Errorf("progress ended at %d", most)
	}
	if v := res.MP4.Video(); v.Samples != 720 || v.SyncCount != 12 {
		t.Errorf("video %+v", v)
	}
	if _, err := os.Stat(WorkDir(job.Dir, job.Key)); err == nil {
		t.Error("the job folder is left")
	}
	// Its sound alone, from the same playlist.
	a, ok := planner.Find(planner.Options(job.Media), "a-m4a")
	if !ok {
		t.Fatal("no sound offered")
	}
	job.Option, job.Key = a, "ab02"
	if res, err = e.Run(context.Background(), job, nil); err != nil || res.MP4.Video() != nil {
		t.Errorf("sound: %+v %v", res, err)
	}
}

// Stopped after any segment, a run goes on with the next one and ends with
// the very same file.
func TestStoppedPlaylistGoesOn(t *testing.T) {
	e, job, _ := playlistJob(t, t.TempDir(), "ab03", nil)
	whole, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, after := range []int{1, 5, 11} {
		e, job, served := playlistJob(t, t.TempDir(), "ab04", nil)
		ctx, cancel := context.WithCancelCause(context.Background())
		var sv saves
		job.Saved = func(cp Checkpoint) {
			if ctx.Err() == nil {
				sv.add(cp)
			}
			if p := cp.Tracks[0].Parts; p != nil && p.Parts == after {
				cancel(ErrStopped)
			}
		}
		if _, err := e.Run(ctx, job, nil); err == nil {
			t.Fatal("not stopped")
		}
		cp := sv.get()
		if cp.Tracks[0].Parts == nil || cp.Tracks[0].Parts.Parts != after || cp.Tracks[0].Stored == 0 {
			t.Fatalf("after %d: %+v", after, cp.Tracks[0])
		}
		before := served.Load()
		job.Resume, job.Saved = &cp, nil
		res, err := e.Run(context.Background(), job, nil)
		if err != nil {
			t.Fatalf("after %d: %v", after, err)
		}
		if got := int(served.Load() - before); got != 12-after+1 { // and the check of the last
			t.Errorf("after %d: %d segments served again", after, got)
		}
		if fileHash(t, res.Path) != fileHash(t, whole.Path) {
			t.Errorf("after %d: the file differs", after)
		}
	}
}

// A refusal keeps what was saved, and another version does not go on.
func TestRefusedPlaylistKeepsItsSegments(t *testing.T) {
	var refuse atomic.Bool
	refuse.Store(true)
	e, job, _ := playlistJob(t, t.TempDir(), "ab05", func(w http.ResponseWriter, i int) bool {
		if refuse.Load() && i == 8 {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	e.YtDlp = nil // nothing renews the address
	var sv saves
	job.Saved = sv.add
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.SourceRefused) {
		t.Fatalf("%v", err)
	}
	cp := sv.get()
	if cp.Tracks[0].Parts == nil || cp.Tracks[0].Parts.Parts != 8 {
		t.Fatalf("%+v", cp.Tracks[0])
	}
	refuse.Store(false)
	job.Resume = &cp
	other := job
	other.Option.Streams = append([]platform.Stream(nil), job.Option.Streams...)
	other.Option.Streams[0].Identity = "hls-2"
	if _, err := e.Run(context.Background(), other, nil); !apperr.Is(err, apperr.RestartNeeded) {
		t.Errorf("another version: %v", err)
	}
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Errorf("going on: %v", err)
	}
}

func TestDamagedSegmentFails(t *testing.T) {
	e, job, _ := playlistJob(t, t.TempDir(), "ab06", func(w http.ResponseWriter, i int) bool {
		if i == 4 {
			fmt.Fprint(w, "not a segment")
			return true
		}
		return false
	})
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.MediaInvalid) {
		t.Fatalf("%v", err)
	}
}
