// Codex review of Phase 2 Revision 1 (P2-R1-01): Retry of a job canceled
// while a decision was still the user's must ask it again, not fail.
package jobs

import (
	"context"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"testing"
)

// With the shipping manager, retry a canceled job whose decision never happened.
// The engine used here stops before any I/O on a silent or missing option.
func TestReviewCancelThenRetry(t *testing.T) {
	for _, name := range []string{"single-silent", "bulk-silent", "bulk-above-cap"} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			streams := []platform.Stream{{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}
			pref := planner.Auto
			if name == "bulk-above-cap" {
				pref = planner.Up480
				streams = append(streams, platform.Stream{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 400, AudioOriginal: true})
			}
			f.options = planner.Options(&platform.Media{Streams: streams})
			m := New(auditSilent{f}, 1)
			defer m.Shutdown(context.Background())
			if name == "single-silent" {
				if _, err := m.AddChosen(media("silentddddd"), f.options[0], t.TempDir()); err != nil {
					t.Fatal(err)
				}
			} else {
				m.AddLines(link.Lines("https://youtu.be/silentddddd"), pref, t.TempDir())
			}
			first := waitFor(t, m, "initial prompt", func(js []Job) bool { return len(js) == 1 && js[0].State == NeedsAction })[0]
			m.Cancel(first.ID)
			if m.Snapshot()[0].State != Canceled {
				t.Fatal("cancel failed")
			}
			m.Retry(first.ID)
			next := waitFor(t, m, "retry", func(js []Job) bool { return js[0].State == NeedsAction || js[0].State.Finished() })[0]
			if next.State != NeedsAction || next.Silent != first.Silent || len(next.Options) != len(first.Options) {
				t.Errorf("before: state=%s silent=%v choices=%d; after Retry: state=%s code=%s detail=%s", first.State, first.Silent, len(first.Options), next.State, next.Err, next.ErrDetail)
			}
		})
	}
}
