package jobs

import (
	"testing"
	"time"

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
