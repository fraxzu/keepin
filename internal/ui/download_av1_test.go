package ui

import (
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/planner"
)

// AV1 carries a compatibility note, shown and spoken; H.264 none.
func TestAV1HasACompatibilityNote(t *testing.T) {
	av1 := planner.Option{Kind: planner.Video, Container: planner.MP4, Class: 1080, Width: 1920, Height: 1080, VideoCodec: "av01.0.08M.08"}
	h264 := av1
	h264.VideoCodec = "avc1.640028"
	note := i18n.T(i18n.ID, "format.av1.note")
	if !strings.Contains(join(optionDetails(i18n.ID, av1)), note) || !strings.Contains(optionSpoken(i18n.ID, av1), note) {
		t.Error("AV1 lacks its compatibility note")
	}
	if strings.Contains(join(optionDetails(i18n.ID, h264)), note) || strings.Contains(optionSpoken(i18n.ID, h264), note) {
		t.Error("H.264 carries the AV1 note")
	}
}
