// Package ui is Keepin Desktop's interface, drawn natively by MyGo on
// the GPU (PRD K03, v1.2): no WebView, Electron, React or Node.js at run
// time. Its layout and component behavior follow the Astryx patterns PRD
// 5.9 maps (shell with side navigation, input group, tab list, rows,
// progress bar, banner), and its look is Keepin's (PRD 5.7): Figtree,
// warm monochrome, pill controls, hairline borders and pastel statuses,
// light and dark.
//
// The package is the UI layer only: it reads the shared core (engine,
// jobs, settings, i18n) and the host gives it the OS services.
package ui

import (
	_ "embed"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
)

//go:embed fonts/Figtree-Regular.ttf
var figtreeRegular []byte

//go:embed fonts/Figtree-Medium.ttf
var figtreeMedium []byte

//go:embed fonts/Figtree-SemiBold.ttf
var figtreeSemiBold []byte

var fontsOnce sync.Once

// FontRegular is the file of Figtree Regular, for text the system draws.
func FontRegular() []byte { return figtreeRegular }

// RegisterFonts registers Figtree (SIL OFL 1.1), Keepin Web's typeface.
// Characters Figtree lacks fall back to the system's: Segoe UI for
// Cyrillic, Nirmala UI for Devanagari (see fontFor for Chinese).
func RegisterFonts() error {
	var err error
	fontsOnce.Do(func() {
		for _, f := range [][]byte{figtreeRegular, figtreeMedium, figtreeSemiBold} {
			if e := ui.RegisterFont(f, "Figtree"); e != nil && err == nil {
				err = e
			}
		}
	})
	return err
}

// fontFor is the font of an interface in lang. Chinese names its own:
// Windows falls back by its regional format, and outside China draws one
// sentence in a Japanese font with the characters that one lacks in
// another of another weight.
func fontFor(lang i18n.Lang) string {
	if lang == i18n.ZH {
		return "Figtree, Microsoft YaHei UI"
	}
	return "Figtree"
}

// Keepin's colors by role (PRD 5.7). Each pair is light, dark.
var (
	colBackground = [2]string{"#FFFFFF", "#121211"}
	colNav        = [2]string{"#F4F3F1", "#1A1918"}
	colSurface    = [2]string{"#FFFFFF", "#222120"}
	colText       = [2]string{"#15110C", "#EDE8DF"}
	colMuted      = [2]string{"#5F5A53", "#A8A29A"}
	colPrimary    = [2]string{"#15110C", "#E6E3DD"}
	colOnPrimary  = [2]string{"#FFFFFF", "#15110C"}
	colSuccess    = [2]string{"#1E6B32", "#9FDDAE"}
	colWarning    = [2]string{"#7A5A06", "#F0D481"}
	colError      = [2]string{"#B3261E", "#FF9A90"}

	// Hairlines divide; control edges must stay at 3:1 against what is
	// around them (WCAG 2.2 1.4.11), so they are darker than the lines.
	colHairline    = [2]string{"#E7E4DF", "#2F2D2B"}
	colControlEdge = [2]string{"#8C857B", "#7A746B"}
	colHover       = [2]string{"#F1EFEC", "#2A2826"}
	colPressed     = [2]string{"#E7E4DF", "#33302D"}
	colTrack       = [2]string{"#E7E4DF", "#3A3734"}
	// The chosen format row: a quiet tint, edged by colControlEdge.
	colChosenRow = [2]string{"#F6F4F1", "#1E1D1B"}

	// Pastel status fills behind the status texts above.
	colSuccessBg = [2]string{"#E4F2E7", "#1E3324"}
	colWarningBg = [2]string{"#FBF0D0", "#3A3016"}
	colErrorBg   = [2]string{"#FBE4E2", "#3E1F1C"}
	colNeutralBg = [2]string{"#EFEDEA", "#2A2826"}
	colInfoBg    = [2]string{"#E9EEF6", "#1F2632"}
	colInfo      = [2]string{"#24426B", "#A9C4EA"}
)

func pair(c [2]string) s.Color { return s.LightDark(s.Hex(c[0]), s.Hex(c[1])) }

// Adaptive colors the palette has no role for.
var (
	navBg       = pair(colNav)
	hairline    = pair(colHairline)
	controlEdge = pair(colControlEdge)
	trackColor  = pair(colTrack)
	chosenRow   = pair(colChosenRow)
	successFg   = pair(colSuccess)
	successBg   = pair(colSuccessBg)
	warningFg   = pair(colWarning)
	warningBg   = pair(colWarningBg)
	errorFg     = pair(colError)
	errorBg     = pair(colErrorBg)
	neutralBg   = pair(colNeutralBg)
	infoFg      = pair(colInfo)
	infoBg      = pair(colInfoBg)
)

// Theme returns Keepin's light or dark theme.
func Theme(dark bool) *ui.Theme {
	var t ui.Theme
	i := 0
	if dark {
		t = *ui.DarkTheme()
		i = 1
	} else {
		t = *ui.LightTheme()
	}
	h := func(c [2]string) s.Color { return s.Hex(c[i]) }
	t.Background = h(colBackground)
	t.Surface = h(colSurface)
	t.SurfaceHover = h(colHover)
	t.SurfacePressed = h(colPressed)
	t.Border = h(colHairline)
	t.BorderStrong = h(colControlEdge)
	t.Text = h(colText)
	t.TextMuted = h(colMuted)
	t.Accent = h(colPrimary)
	t.AccentHover = h(colPrimary).Mix(h(colBackground), 0.15)
	t.AccentPressed = h(colPrimary).Mix(h(colBackground), 0.28)
	t.AccentText = h(colOnPrimary)
	t.InactiveAccent = h(colPrimary).Mix(h(colBackground), 0.35)
	t.Danger = h(colError)
	t.Warning = h(colWarning)
	t.Success = h(colSuccess)
	t.Focus = h(colPrimary)
	t.FocusRingWidth = 2 // PRD 5.8: a 2 dp focus indicator
	t.FocusRingOffset = 2
	t.Selection = h(colPrimary).Alpha(0.18)
	t.Font = "Figtree"
	t.FontSize = 15 // PRD 5.7: body 15 sp
	t.Radius = 10
	return &t
}

// Type scale and metrics of PRD 5.7.
const (
	sizeTitle    = 26
	sizeSubtitle = 18
	sizeBody     = 15
	sizeMeta     = 13
	navWidth     = 184
	contentPad   = 24
	controlH     = 40
	resultRadius = 20
	imageRadius  = 14
	pillRadius   = 999
	// Below narrowWidth the navigation becomes a row of tabs; below
	// compactWidth the input's actions go to a second row (PRD 5.7).
	narrowWidth  = 820
	compactWidth = 640
	// The heights of the download screen from which the update banner
	// leaves room for the link field, and for a result under it.
	bannerRoomIdle = 300
	bannerRoom     = 420
)
