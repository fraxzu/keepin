package jobs

import (
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

// A folder Keepin cannot write to for a while (a drive taken out) fails the
// job and keeps what it saved: Retry goes on from there (0.5.2, bug 12).
func TestFolderAwayKeepsTheResumePoint(t *testing.T) {
	c := newCP()
	c.failN["folderaway1"], c.failErr["folderaway1"] = 1, apperr.New(apperr.FolderDenied, "creating the destination")
	st := new(memStore)
	m := New(c, 1)
	m.Store = st
	j, _ := m.AddChosen(media("folderaway1"), optWithURL(), t.TempDir())
	js := waitFor(t, m, "failed", func(js []Job) bool { return js[0].State == Failed })
	if js[0].Err != apperr.FolderDenied || js[0].Done != 500 {
		t.Fatalf("failed job: %+v", js[0])
	}
	waitSaved(t, st, func(q Saved) bool {
		return len(q.Jobs) == 1 && q.Jobs[0].State == Failed && q.Jobs[0].Resume != nil
	})
	m.Retry(j.ID)
	c.inRun(t, 1)
	if cp := c.lastResume(); cp == nil || cp.Tracks[0].Stored != 500 {
		t.Fatalf("tried again without its saved point: %+v", cp)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}
