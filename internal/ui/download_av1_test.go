package ui

import (
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/planner"
)

// AV1 and H.265 carry a compatibility note, shown and spoken; H.264 none.
func TestAV1HasACompatibilityNote(t *testing.T) {
	h264 := planner.Option{Kind: planner.Video, Container: planner.MP4, Class: 1080, Width: 1920, Height: 1080, VideoCodec: "avc1.640028"}
	note := i18n.T(i18n.ID, "format.av1.note")
	for codec, name := range map[string]string{"av01.0.08M.08": "AV1", "hvc1": "H.265", "hev1": "H.265"} {
		o := h264
		o.VideoCodec = codec
		for _, text := range []string{join(optionDetails(i18n.ID, o)), optionSpoken(i18n.ID, o)} {
			if !strings.Contains(text, note) || !strings.Contains(text, name) {
				t.Errorf("%s: %q", codec, text)
			}
		}
	}
	if strings.Contains(join(optionDetails(i18n.ID, h264)), note) || strings.Contains(optionSpoken(i18n.ID, h264), note) {
		t.Error("H.264 carries the note")
	}
}
