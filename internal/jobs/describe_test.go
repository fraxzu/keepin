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

// A transfer that stops getting bytes does not go on telling the speed and
// time left of the bytes before, and measures anew once they come again.
func TestSpeedOfAStoppedTransfer(t *testing.T) {
	m := New(nil, 1)
	m.Still = 20 * time.Millisecond
	now := time.Unix(1000, 0)
	m.Now = func() time.Time { return now }
	told := make(chan struct{}, 1)
	e := &entry{job: Job{ETA: -1}}
	bytes := func(done int64) {
		m.progress(e, 0, engine.Progress{Stage: engine.StageDownloading, Done: done, Total: 10_000})
	}
	bytes(0)
	now = now.Add(time.Second)
	m.OnChange(func([]Job) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if e.job.Speed == 0 && e.job.ETA == -1 {
			select {
			case told <- struct{}{}:
			default:
			}
		}
	})
	bytes(1000)
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Fatal("the speed stayed after the bytes stopped")
	}
	m.Still = time.Hour
	now = now.Add(time.Minute)
	bytes(1000) // the minute without bytes is not part of the new speed
	now = now.Add(time.Second)
	bytes(3000)
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.job.State != Downloading || e.job.Done != 3000 || e.job.Speed != 2000 || e.job.ETA != 3500*time.Millisecond {
		t.Errorf("once they came again: %+v", e.job)
	}
	e.still.Stop()
}
