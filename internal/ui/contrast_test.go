package ui

import (
	"math"
	"strconv"
	"testing"
)

// luminance is the WCAG relative luminance of a #rrggbb color.
func luminance(hex string) float64 {
	ch := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5)
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestContrast checks Keepin's colors against WCAG 2.2 (PRD 5.8): 4.5:1
// for text, 3:1 for the edges of controls and focus indicators, in both
// themes, on every surface the text sits on.
func TestContrast(t *testing.T) {
	type check struct {
		name   string
		fg, bg [2]string
		min    float64
	}
	checks := []check{
		{"text on background", colText, colBackground, 4.5},
		{"text on nav", colText, colNav, 4.5},
		{"text on surface", colText, colSurface, 4.5},
		{"muted text on background", colMuted, colBackground, 4.5},
		{"muted text on nav", colMuted, colNav, 4.5},
		{"muted text on surface", colMuted, colSurface, 4.5},
		{"muted text on hover", colMuted, colHover, 4.5},
		{"primary button text", colOnPrimary, colPrimary, 4.5},
		{"success on its pastel", colSuccess, colSuccessBg, 4.5},
		{"warning on its pastel", colWarning, colWarningBg, 4.5},
		{"error on its pastel", colError, colErrorBg, 4.5},
		{"info on its pastel", colInfo, colInfoBg, 4.5},
		{"muted on neutral pastel", colMuted, colNeutralBg, 4.5},
		{"error on surface", colError, colSurface, 4.5},
		{"control edge on background", colControlEdge, colBackground, 3},
		{"control edge on surface", colControlEdge, colSurface, 3},
		{"control edge on nav", colControlEdge, colNav, 3},
		{"focus ring on background", colPrimary, colBackground, 3},
		{"focus ring on surface", colPrimary, colSurface, 3},
		{"progress fill on track", colPrimary, colTrack, 3},
		// Segmented: labels on the tinted track, the chosen pill's edge
		// against it, and the focus ring on it.
		{"segment label on its track", colText, colNeutralBg, 4.5},
		{"chosen segment edge on its track", colControlEdge, colNeutralBg, 3},
		{"focus ring on segment track", colPrimary, colNeutralBg, 3},
		// The chosen format row: its text, and its edge against the card
		// and against its own tint.
		{"text on the chosen row", colText, colChosenRow, 4.5},
		{"muted text on the chosen row", colMuted, colChosenRow, 4.5},
		{"chosen row edge on surface", colControlEdge, colSurface, 3},
		{"chosen row edge on its tint", colControlEdge, colChosenRow, 3},
		{"focus ring on the chosen row", colPrimary, colChosenRow, 3},
	}
	for _, c := range checks {
		for i, theme := range []string{"light", "dark"} {
			got := contrast(c.fg[i], c.bg[i])
			t.Logf("%-28s %-5s %5.2f:1", c.name, theme, got)
			if got < c.min {
				t.Errorf("%s (%s): %.2f:1, needs %.1f:1", c.name, theme, got, c.min)
			}
		}
	}
}
