package jobs

import (
	"testing"
	"time"

	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// The creator and length survive a restart, for the history's entry.
func TestDescriptionIsSaved(t *testing.T) {
	m := New(nil, 1)
	m.Missing = func(string) bool { return true }
	m.Required = "yt-dlp" // nothing runs
	dir := t.TempDir()
	media := &platform.Media{ID: "a", Platform: "tiktok", Title: "Judul", Author: "Kreator", Duration: 75 * time.Second}
	if _, err := m.AddChosen(media, planner.Option{ID: "720"}, dir); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	saved := m.savedLocked()
	m.mu.Unlock()
	again := New(nil, 1)
	again.Restore(saved)
	if j := again.Snapshot(); len(j) != 1 || j[0].Author != "Kreator" || j[0].Duration != 75*time.Second {
		t.Fatalf("restored %+v", j)
	}
}

// A conversion tells its own share and leaves the bytes of the download.
func TestConversionShare(t *testing.T) {
	m := New(nil, 1)
	e := &entry{}
	m.progress(e, 0, engine.Progress{Stage: engine.StageDownloading, Done: 40, Total: 80})
	m.progress(e, 0, engine.Progress{Stage: engine.StageConverting, Done: 45_000_000, Total: 180_000_000})
	if e.job.State != Converting || e.job.Converted != 0.25 || e.job.Done != 40 || e.job.Total != 80 {
		t.Errorf("converting: %+v", e.job)
	}
	m.progress(e, 0, engine.Progress{Stage: engine.StageVerifying})
	if e.job.Converted != 0 {
		t.Errorf("after it: %v", e.job.Converted)
	}
}
