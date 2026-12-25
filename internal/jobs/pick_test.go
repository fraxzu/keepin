package jobs

import (
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/planner"
)

// A format chosen before and no longer offered leaves the pick to the user,
// also after Keepin was closed, however often: never the preference, or the
// highest video, by itself (0.5.2, bug 6).
func TestLostFormatIsAskedAfterRestarts(t *testing.T) {
	for name, pref := range map[string]planner.Preference{"single": "", "pasted": planner.Auto} {
		t.Run(name, func(t *testing.T) {
			c := newCP()
			opt := planner.Option{ID: "a-opus", Kind: planner.Audio, Container: planner.WebM}
			q := Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{{
				ID: 1, Key: "ac1234", Dir: t.TempDir(), Platform: "youtube", MediaID: "lostformat1",
				PageURL: "https://www.youtube.com/watch?v=lostformat1", Pref: string(pref), Option: &opt, State: Paused,
			}}}
			for n := range 3 {
				m := New(c, 1)
				m.Restore(q)
				// Closed again before the user goes on: the question stays.
				q = queueOf(m)
				m = New(c, 1)
				m.Restore(q)
				m.Resume(1)
				j := waitFor(t, m, "asks for a format", func(js []Job) bool { return js[0].State != Looking && js[0].State != Waiting })[0]
				if j.State != NeedsAction || j.Err != apperr.NoFormat || len(j.Options) == 0 || j.HasOption {
					t.Fatalf("restart %d: %+v", n+1, j)
				}
				q = queueOf(m)
			}
			if r := c.runs(); len(r) != 0 {
				t.Fatalf("downloaded without asking: %v", r)
			}
			// The pick is kept as any other from then on.
			m := New(c, 1)
			m.Restore(q)
			m.Resume(1)
			waitFor(t, m, "asks", func(js []Job) bool { return js[0].State == NeedsAction })
			if err := m.Choose(1, "v720-h264"); err != nil {
				t.Fatal(err)
			}
			c.inRun(t, 1)
			c.release <- struct{}{}
			if j := waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })[0]; j.OptionID != "v720-h264" {
				t.Errorf("saved %s", j.OptionID)
			}
		})
	}
}

// A queue saved by an older Keepin tells it only by a single link's job
// without a format.
func TestLostFormatOfAnOlderQueueIsAsked(t *testing.T) {
	c := newCP()
	m := New(c, 1)
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{{
		ID: 1, Key: "ac1235", Dir: t.TempDir(), Platform: "youtube", MediaID: "lostformat2",
		PageURL: "https://www.youtube.com/watch?v=lostformat2", State: NeedsAction, Err: apperr.NoFormat,
	}}})
	m.Resume(1)
	j := waitFor(t, m, "asks for a format", func(js []Job) bool { return js[0].State != Looking && js[0].State != Waiting })[0]
	if j.State != NeedsAction || j.Err != apperr.NoFormat || len(j.Options) == 0 {
		t.Fatalf("%+v", j)
	}
}

func queueOf(m *Manager) Saved {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.savedLocked()
}
