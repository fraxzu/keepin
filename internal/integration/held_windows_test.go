package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/transfer"
)

// The tests of this file need Windows alone, no network or component.

// hold opens path as a virus scanner does: others may read it, not write,
// move or remove it. release closes it, once.
func hold(t *testing.T, path string) (release func()) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var closed atomic.Bool
	release = func() {
		if !closed.Swap(true) {
			windows.CloseHandle(h)
		}
	}
	t.Cleanup(release)
	return release
}

// mp3Job returns an engine with a converter of its own and a job for an MP3
// of a local source, whose requests asked counts.
func mp3Job(t *testing.T) (e *engine.Engine, job engine.Job, asked *atomic.Int32) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "a.m4a")
	if err := mp4test.WriteProgressive(src, true, mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	asked = new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.ServeFile(w, r, src)
	}))
	t.Cleanup(srv.Close)
	e = engine.New(hostfs.Local{})
	e.Downloader = transfer.New(srv.Client())
	s := platform.Stream{ID: "140", URL: srv.URL + "/a.m4a", Container: "mp4", AudioCodec: "mp4a.40.2", Size: st.Size(), Identity: "1"}
	return e, engine.Job{
		Media:  &platform.Media{Platform: "youtube", ID: "heldresult1", Title: "Klip", Streams: []platform.Stream{s}},
		Option: planner.Option{ID: "a-mp3", Kind: planner.Audio, Container: planner.MP3, AudioCodec: "mp3", Streams: []platform.Stream{s}, Tool: "ffmpeg"},
	}, asked
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range entries {
		names = append(names, x.Name())
	}
	return names
}

// An MP3 held for a moment when it was just written is saved; held for
// longer, the audio downloaded for it stays for the next run (0.5.2, bug 11).
func TestHeldMP3KeepsItsSource(t *testing.T) {
	e, job, asked := mp3Job(t)
	var held time.Duration
	release := func() {}
	e.MP3 = func(_ context.Context, in, out string, _ func(int64)) error {
		rep, err := mp4check.File(in, mp4check.Expect{Audio: true})
		if err != nil {
			return err
		}
		var frames []byte // MPEG-1 Layer III, 44.1 kHz
		for range int(rep.Audio().Duration.Seconds()*44100/1152 + 0.5) {
			frames = append(append(frames, 0xff, 0xfb, 0x90, 0x00), make([]byte, 413)...)
		}
		if err := os.WriteFile(out, frames, 0o600); err != nil {
			return err
		}
		if held > 0 {
			release = hold(t, out)
			if held < time.Second {
				time.AfterFunc(held, release)
			}
		}
		return nil
	}
	held, job.Dir, job.Key = 300*time.Millisecond, t.TempDir(), "ae01"
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatalf("held for a moment: %v", err)
	}

	held, job.Dir, job.Key = time.Hour, t.TempDir(), "ae02"
	var cp engine.Checkpoint
	job.Saved = func(c engine.Checkpoint) { cp = c }
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("held: %v, want folder_denied", err)
	}
	// Still held, the next try cannot write it anew, and loses nothing.
	job.Resume = &cp
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := e.Run(ctx, job, nil); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("still held: %v, want folder_denied", err)
	}
	release()
	held = 0
	before := asked.Load()
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatal(err)
	}
	if got := asked.Load() - before; got != 0 {
		t.Errorf("%d requests for a source already there", got)
	}
	if got := files(t, job.Dir); len(got) != 1 || got[0] != "Klip.mp3" {
		t.Errorf("files = %v", got)
	}
}

// The empty claimed name, held at the start for longer than settling waits,
// is taken by the next run: no "(2)", and no empty file left.
func TestHeldClaimIsTakenByTheNextRun(t *testing.T) {
	e, job, _ := mp3Job(t)
	job.Dir, job.Key = t.TempDir(), "ae03"
	work := engine.WorkDir(job.Dir, job.Key)
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "out.mp3"), []byte("done"), 0o644)
	cp := engine.Checkpoint{OptionID: job.Option.ID, Out: "out.mp3", Final: filepath.Join(job.Dir, "Klip.mp3"), Size: 4}
	os.WriteFile(cp.Final, nil, 0o644)
	release := hold(t, cp.Final)
	if _, err := e.Settle(job.Dir, job.Key, cp); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("err = %v, want folder_denied", err)
	}
	release()
	job.Resume = &cp
	res, err := e.Run(context.Background(), job, nil)
	if err != nil || res.Path != cp.Final {
		t.Fatalf("%+v %v", res, err)
	}
	if got := files(t, job.Dir); len(got) != 1 {
		t.Errorf("files = %v", got)
	}
}
