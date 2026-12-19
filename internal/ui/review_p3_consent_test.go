package ui

import (
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
	"testing"
)

func TestReviewRememberedComponent(t *testing.T) {
	for _, n := range []components.Name{components.YtDlp, components.FFmpeg} {
		t.Run(string(n), func(t *testing.T) {
			h, c := newToolHarness(t, 960, 680, false, settings.Defaults())
			c.set(n, func(s *components.Status) { s.Decision = components.Granted })
			h.tt.Frame()
			h.jobs.set([]jobs.Job{{ID: 1, Title: "Review One", Tool: string(n), State: jobs.WaitingTool, ETA: -1}, {ID: 2, Title: "Review Two", Tool: string(n), State: jobs.WaitingTool, ETA: -1}})
			h.tt.Key(ui.Cmd, ui.KeyJ)
			h.until("queue", func() bool { return h.tt.HasText("Review One") })
			for i := 0; i < 8; i++ {
				h.tt.Frame()
			}
			if got := c.count(&c.installs); got != 1 {
				h.shot("review-" + string(n))
				t.Errorf("waiting for %s with consent, got %d installs, want one for both jobs", n, got)
			}
		})
	}
}
