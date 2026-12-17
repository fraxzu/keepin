// Codex review of Phase 2 (P2-01): on the Audio tab the main Download
// must not queue the MP4. The click target follows the final design (one
// Download, named by the format).
package ui

import (
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/settings"
	"strings"
	"testing"
)

func TestAuditAudioTab(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.search(bunnyURL)
	h.until("video", func() bool { return h.tt.HasText("Big Buck Bunny") && h.tt.HasText("1920 × 1080") })
	if err := h.tt.Focus("Video"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyRight)
	h.until("audio", func() bool { return h.tt.HasText("M4A") || h.tt.HasText(".m4a") })
	sel := h.pickValue("Kualitas untuk video ini")
	t.Log("Audio tab, current selection", sel)
	if strings.Contains(sel, "MP4") {
		if err := h.tt.Click("Unduh MP4 · 1080p, 1920 × 1080, H.264"); err != nil {
			t.Fatal(err)
		}
		h.tt.Frame()
		t.Errorf("Audio tab primary action still queues %v", h.jobs.added)
	}
}
