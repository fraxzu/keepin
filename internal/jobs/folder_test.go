package jobs

import (
	"os"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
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

func finishedRecord(dir string) Record {
	opt := stripped(optWithURL())
	return Record{ID: 1, Key: "ae1234", Title: "Judul", Platform: "youtube", MediaID: "heldresult1",
		PageURL: "https://www.youtube.com/watch?v=heldresult1", Option: &opt, Dir: dir, State: Failed, Err: apperr.FolderDenied,
		Resume: &engine.Checkpoint{OptionID: opt.ID, Out: "out.mp4", Size: 990,
			Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 1000}}}}
}

// A finished file that could not be moved into place is only moved when the
// user tries again, also after a restart: its link is not read again
// (0.5.2, bug 11).
func TestRetryOfAFinishedFileReadsNothing(t *testing.T) {
	c := newCP()
	m := New(c, 1)
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{finishedRecord(t.TempDir())}})
	m.Retry(1)
	c.inRun(t, 1)
	if r := c.lastResume(); r == nil || r.Out != "out.mp4" {
		t.Errorf("run without the finished file: %+v", r)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	if l := c.lookedUp(); len(l) != 0 {
		t.Errorf("read the link again: %v", l)
	}
}

// Moved to another folder the job starts anew, and reads its link for that.
func TestFinishedFileGivenUpReadsTheLink(t *testing.T) {
	c := newCP()
	m := New(c, 1)
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{finishedRecord(t.TempDir())}})
	m.ChangeDir(1, t.TempDir())
	c.inRun(t, 1)
	if r := c.lastResume(); r != nil || len(c.lookedUp()) != 1 {
		t.Errorf("resume %+v, lookups %v", r, c.lookedUp())
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

// The empty name a finished file had claimed goes when the job is given up.
// A file with content, or in another folder, is the user's.
func TestGivenUpJobReleasesItsClaimedName(t *testing.T) {
	giveUp := map[string]func(*Manager){
		"change folder": func(m *Manager) { m.ChangeDir(1, t.TempDir()) },
		"remove":        func(m *Manager) { m.Remove(1) },
		"start over":    func(m *Manager) { m.StartOver(1) },
	}
	for name, act := range giveUp {
		for _, tc := range []struct {
			content string
			outside bool
			stays   bool
		}{{"", false, false}, {"the user's", false, true}, {"", true, true}} {
			c := newCP()
			c.settle = func(string, string, engine.Checkpoint) (*engine.Result, error) {
				return nil, apperr.New(apperr.FolderDenied, "moving the result into place")
			}
			rec := finishedRecord(t.TempDir())
			final := filepath.Join(rec.Dir, "Judul.mp4")
			if tc.outside {
				final = filepath.Join(t.TempDir(), "Judul.mp4")
			}
			if err := os.WriteFile(final, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			rec.Resume.Final = final
			m := New(c, 1)
			m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{rec}})
			act(m)
			if _, err := os.Stat(final); (err == nil) != tc.stays {
				t.Errorf("%s, %+v: %v", name, tc, err)
			}
			if name != "remove" {
				c.inRun(t, 1)
				c.release <- struct{}{}
				waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
			}
		}
	}
}

// Cut off while finalizing, and the file held, or its drive away, at the
// next start: the job keeps it and its claimed name, which may still be
// there, and Retry goes on with both.
func TestSettleOfAHeldFileKeepsIt(t *testing.T) {
	c := newCP()
	c.settle = func(string, string, engine.Checkpoint) (*engine.Result, error) {
		return nil, apperr.New(apperr.FolderDenied, "moving the result into place")
	}
	dir := t.TempDir()
	rec := finishedRecord(dir)
	rec.State, rec.Err, rec.Resume.Final = Finalizing, "", filepath.Join(dir, "Judul.mp4")
	m := New(c, 1)
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{rec}})
	if j := m.Snapshot()[0]; j.State != Failed || j.Err != apperr.FolderDenied {
		t.Fatalf("restored: %+v", j)
	}
	m.Retry(1)
	c.inRun(t, 1)
	if r := c.lastResume(); r == nil || r.Out != "out.mp4" || r.Final != rec.Resume.Final {
		t.Errorf("resume = %+v", r)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

// A name claimed instead of an earlier one is saved before the move, as the
// first is (PRD 10.2).
func TestAnotherClaimedNameIsSavedAtOnce(t *testing.T) {
	st := new(memStore)
	m := New(newCP(), 1)
	m.Store = st
	e := &entry{job: Job{ID: 1, Key: "ae1234", State: Finalizing}}
	m.entries = append(m.entries, e)
	for _, name := range []string{"Judul.mp4", "Judul (2).mp4"} {
		m.checkpoint(e, e.gen, engine.Checkpoint{Out: "out.mp4", Final: name})
		if q := st.saved(t); len(q.Jobs) != 1 || q.Jobs[0].Resume.Final != name {
			t.Fatalf("queue without %q: %+v", name, q)
		}
	}
}
