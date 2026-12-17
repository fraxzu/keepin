// Codex review of Phase 2 Revision 1: a silent video saved end to end
// through the UI, jobs, engine, transfer and mux after consent, and again
// after Batal then Coba lagi (P2-R1-01), with the media served locally.
package ui

import (
	"bytes"
	"context"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestReviewSilentEndToEnd(t *testing.T) { reviewConsent(t, false) }
func TestReviewSilentRetryUI(t *testing.T)  { reviewConsent(t, true) }
func reviewConsent(t *testing.T, retry bool) {
	data, err := os.ReadFile(filepath.Join("..", "media", "mp4mux", "testdata", "one-b2.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.ServeContent(w, r, "video.mp4", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	opts := planner.Options(&platform.Media{Streams: []platform.Stream{{ID: "137", Container: "mp4", Width: 160, Height: 90, VideoCodec: "avc1.640028", FPS: 25, Duration: time.Second, URL: srv.URL + "/silent.mp4", Size: int64(len(data))}}})
	if len(opts) != 1 || !opts[0].NoAudio {
		t.Fatal("fixture must have one silent track")
	}
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	ff := &fakeLooker{videos: map[string]fakeVideo{"hening11111": {"Hening", opts}}}
	e := engine.New(hostfs.Local{})
	mgr := jobs.New(e, 1)
	dir := t.TempDir()
	d := Deps{Looker: ff, Jobs: mgr, Initial: settings.Defaults(), DefaultDir: dir, Settings: &settings.Store{}}
	tt := ui.NewTesterWith(View(d, nil, nil), 960, 680, ui.TesterOptions{})
	defer tt.Close()
	defer mgr.Shutdown(context.Background())
	h := &harness{t: t, tt: tt, looker: ff}
	h.search("https://youtu.be/hening11111")
	h.until("found", func() bool { return tt.HasText("Hening") })
	if err := tt.Click("Unduh MP4 · 90p, 160 × 90, H.264"); err != nil {
		t.Fatal(err)
	}
	h.until("consent", func() bool {
		return len(mgr.Snapshot()) == 1 && mgr.Snapshot()[0].State == jobs.NeedsAction && tt.HasText("Simpan tanpa audio")
	})
	if calls.Load() != 0 {
		t.Fatal("media requested before consent")
	}
	if retry {
		if err := tt.Click("Batal"); err != nil {
			t.Fatal(err)
		}
		h.until("canceled", func() bool { return mgr.Snapshot()[0].State == jobs.Canceled })
		tt.Key(ui.Cmd, ui.KeyJ)
		h.until("queue retry", func() bool { return tt.HasText("Coba lagi") })
		if err := tt.Click("Coba lagi Hening.mp4"); err != nil {
			t.Fatal(err)
		}
		h.until("decision after retry", func() bool {
			j := mgr.Snapshot()[0]
			return j.Attempt == 2 && (j.State.Finished() || j.State == jobs.NeedsAction)
		})
		j := mgr.Snapshot()[0]
		for range 5 {
			tt.Frame()
		}
		h.shot("retry-ui")
		if j.State != jobs.NeedsAction || !j.Silent || calls.Load() != 0 {
			t.Fatalf("Retry result %s, %s, requests=%d", j.State, j.ErrDetail, calls.Load())
		}
		h.until("renewed consent", func() bool { return tt.HasText("Simpan tanpa audio") })
	}
	if err := tt.Click("Simpan tanpa audio"); err != nil {
		t.Fatal(err)
	}
	h.until("finish", func() bool { return mgr.Snapshot()[0].State.Finished() })
	j := mgr.Snapshot()[0]
	if j.State != jobs.Done {
		t.Fatalf("result: %s %v", j.State, j.ErrDetail)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("expected one file")
	}
	out, err := os.ReadFile(j.Path)
	if err != nil {
		t.Fatal(err)
	}
	if dest := os.Getenv("REVIEW_SAMPLE"); dest != "" {
		if err := os.WriteFile(dest, out, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("0 requests before approval, %d after approval, %d bytes published in %s", calls.Load(), len(out), filepath.Base(j.Path))
}
