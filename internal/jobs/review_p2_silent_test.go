// Codex review of Phase 2 (P2-02): a video without sound waits for the
// user's consent instead of failing with no_format, single or bulk.
package jobs

import (
	"context"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"testing"
)

type auditSilent struct{ *fakeEngine }

func (f auditSilent) Run(ctx context.Context, j engine.Job, cb func(engine.Progress)) (*engine.Result, error) {
	return (&engine.Engine{}).Run(ctx, j, cb)
}
func TestAuditSilent(t *testing.T) {
	f := newFake()
	f.options = planner.Options(&platform.Media{Streams: []platform.Stream{{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}})
	if len(f.options) != 1 || !f.options[0].NoAudio {
		t.Fatal("fixture should be silent")
	}
	for _, bulk := range []bool{false, true} {
		m := New(auditSilent{f}, 1)
		defer m.Shutdown(context.Background())
		if bulk {
			m.AddLines(link.Lines("https://youtu.be/hd720bbbbbb\nhttps://youtu.be/short1080cc"), planner.Auto, t.TempDir())
		} else {
			_, err := m.AddChosen(media("hd720bbbbbb"), f.options[0], t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
		}
		js := waitFor(t, m, "confirmation", func(js []Job) bool { return js[0].State == NeedsAction || js[0].State.Finished() })
		if js[0].State != NeedsAction {
			t.Errorf("bulk=%v want confirmation, got %s %v %s", bulk, js[0].State, js[0].Err, js[0].ErrDetail)
		}
	}
}
