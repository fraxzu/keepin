package ui

import (
	"math"
	"strconv"
	"testing"

	"keepin.my.id/desktop/internal/settings"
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
// themes of every tint and hue, on every surface the text sits on.
func TestContrast(t *testing.T) {
	for _, name := range settings.Tints() {
		c, ok := tints[name]
		if !ok {
			t.Fatalf("no colors for %q", name)
		}
		t.Run("tint "+name, func(t *testing.T) { checkContrast(t, c) })
	}
	for name, c := range hues { // what a video's picture may ask for
		t.Run(name, func(t *testing.T) { checkContrast(t, c) })
	}
}

func checkContrast(t *testing.T, c colors) {
	type check struct {
		name   string
		fg, bg [2]string
		min    float64
	}
	checks := []check{
		{"text on background", c.text, c.background, 4.5},
		{"text on nav", c.text, c.nav, 4.5},
		{"text on surface", c.text, c.surface, 4.5},
		{"muted text on background", c.muted, c.background, 4.5},
		{"muted text on nav", c.muted, c.nav, 4.5},
		{"muted text on surface", c.muted, c.surface, 4.5},
		{"muted text on hover", c.muted, c.hover, 4.5},
		{"primary button text", c.onPrimary, c.primary, 4.5},
		{"success on its pastel", colSuccess, colSuccessBg, 4.5},
		{"warning on its pastel", colWarning, colWarningBg, 4.5},
		{"error on its pastel", colError, colErrorBg, 4.5},
		{"info on its pastel", colInfo, colInfoBg, 4.5},
		{"muted on neutral pastel", c.muted, c.neutralBg, 4.5},
		{"error on background", colError, c.background, 4.5},
		{"error on surface", colError, c.surface, 4.5},
		{"control edge on background", c.controlEdge, c.background, 3},
		{"control edge on surface", c.controlEdge, c.surface, 3},
		{"control edge on nav", c.controlEdge, c.nav, 3},
		{"focus ring on background", c.primary, c.background, 3},
		{"focus ring on surface", c.primary, c.surface, 3},
		{"progress fill on track", c.primary, c.track, 3},
		// Segmented: labels on the tinted track, the chosen pill's edge
		// against it, and the focus ring on it.
		{"segment label on its track", c.text, c.neutralBg, 4.5},
		{"chosen segment edge on its track", c.controlEdge, c.neutralBg, 3},
		{"focus ring on segment track", c.primary, c.neutralBg, 3},
		// The chosen format row: its text, and its edge against the card
		// and against its own tint.
		{"text on the chosen row", c.text, c.chosenRow, 4.5},
		{"muted text on the chosen row", c.muted, c.chosenRow, 4.5},
		{"chosen row edge on surface", c.controlEdge, c.surface, 3},
		{"chosen row edge on its tint", c.controlEdge, c.chosenRow, 3},
		{"focus ring on the chosen row", c.primary, c.chosenRow, 3},
	}
	for _, k := range checks {
		for i, theme := range []string{"light", "dark"} {
			got := contrast(k.fg[i], k.bg[i])
			t.Logf("%-28s %-5s %5.2f:1", k.name, theme, got)
			if got < k.min {
				t.Errorf("%s (%s): %.2f:1, needs %.1f:1", k.name, theme, got, k.min)
			}
		}
	}
}
