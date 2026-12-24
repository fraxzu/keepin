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
	"keepin.my.id/desktop/internal/settings"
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

// colors are the colors of one tint by role (PRD 5.7). Each pair is
// light, dark.
type colors struct {
	background, nav, surface, text, muted, primary, onPrimary [2]string
	// Hairlines divide; control edges must stay at 3:1 against what is
	// around them (WCAG 2.2 1.4.11), so they are darker than the lines.
	hairline, controlEdge, hover, pressed, track [2]string
	// The chosen format row: a quiet tint, edged by controlEdge.
	chosenRow [2]string
	// The quiet fill of tags and tracks.
	neutralBg [2]string
}

// tints are the looks to choose from (Settings > Appearance > Color):
// Keepin's own warm monochrome, and four that keep its lightness step by
// step in another hue. The colors of statuses are the same in each, so
// that they mean the same. TestContrast checks every one.
var tints = map[string]colors{
	settings.TintKeepin: {
		background:  [2]string{"#FFFFFF", "#121211"},
		nav:         [2]string{"#F4F3F1", "#1A1918"},
		surface:     [2]string{"#FFFFFF", "#222120"},
		text:        [2]string{"#15110C", "#EDE8DF"},
		muted:       [2]string{"#5F5A53", "#A8A29A"},
		hairline:    [2]string{"#E7E4DF", "#2F2D2B"},
		controlEdge: [2]string{"#8C857B", "#7A746B"},
		hover:       [2]string{"#F1EFEC", "#2A2826"},
		pressed:     [2]string{"#E7E4DF", "#33302D"},
		track:       [2]string{"#E7E4DF", "#3A3734"},
		chosenRow:   [2]string{"#F6F4F1", "#1E1D1B"},
		neutralBg:   [2]string{"#EFEDEA", "#2A2826"},
		primary:     [2]string{"#15110C", "#E6E3DD"},
		onPrimary:   [2]string{"#FFFFFF", "#15110C"},
	},
	settings.TintSea: {
		background:  [2]string{"#F9FBFE", "#0E1317"},
		nav:         [2]string{"#EBF4FC", "#131A20"},
		surface:     [2]string{"#FFFFFF", "#1B222A"},
		text:        [2]string{"#0B131A", "#E3EAF0"},
		muted:       [2]string{"#505C69", "#99A5B0"},
		hairline:    [2]string{"#DDE6EE", "#262E36"},
		controlEdge: [2]string{"#76889B", "#667787"},
		hover:       [2]string{"#E8F0F9", "#202A33"},
		pressed:     [2]string{"#DAE6F3", "#26323D"},
		track:       [2]string{"#DAE6F3", "#2C3946"},
		chosenRow:   [2]string{"#F0F7FE", "#171E24"},
		neutralBg:   [2]string{"#E5EFF8", "#202A33"},
		primary:     [2]string{"#165689", "#92C3F2"},
		onPrimary:   [2]string{"#FFFFFF", "#0D151C"},
	},
	settings.TintForest: {
		background:  [2]string{"#F8FCF9", "#0E1410"},
		nav:         [2]string{"#ECF5EE", "#131C16"},
		surface:     [2]string{"#FFFFFF", "#1B241D"},
		text:        [2]string{"#0A140E", "#E3EBE5"},
		muted:       [2]string{"#505F55", "#99A79D"},
		hairline:    [2]string{"#DEE7E0", "#26302A"},
		controlEdge: [2]string{"#768D7D", "#677B6D"},
		hover:       [2]string{"#E8F2EB", "#202C24"},
		pressed:     [2]string{"#DAE9DE", "#26352B"},
		track:       [2]string{"#DAE9DE", "#2C3C31"},
		chosenRow:   [2]string{"#F0F8F2", "#171F1A"},
		neutralBg:   [2]string{"#E6F1E9", "#202C24"},
		primary:     [2]string{"#1E5A38", "#91CEA6"},
		onPrimary:   [2]string{"#FFFFFF", "#0C1610"},
	},
	settings.TintDusk: {
		background:  [2]string{"#FFFAF8", "#17100D"},
		nav:         [2]string{"#FBF0EA", "#201713"},
		surface:     [2]string{"#FFFFFF", "#291F1A"},
		text:        [2]string{"#190F0A", "#F0E6E2"},
		muted:       [2]string{"#67574F", "#AF9F97"},
		hairline:    [2]string{"#EDE2DD", "#352B26"},
		controlEdge: [2]string{"#998074", "#857065"},
		hover:       [2]string{"#F8EDE7", "#32251F"},
		pressed:     [2]string{"#F2E1D8", "#3C2D25"},
		track:       [2]string{"#F2E1D8", "#44332B"},
		chosenRow:   [2]string{"#FDF4EF", "#241B17"},
		neutralBg:   [2]string{"#F7EBE4", "#32251F"},
		primary:     [2]string{"#974610", "#F0A782"},
		onPrimary:   [2]string{"#FFFFFF", "#1B110C"},
	},
	settings.TintOrchid: {
		background:  [2]string{"#FCFAFE", "#141016"},
		nav:         [2]string{"#F6F0F9", "#1C171F"},
		surface:     [2]string{"#FFFFFF", "#241F28"},
		text:        [2]string{"#150F18", "#EBE6EF"},
		muted:       [2]string{"#605765", "#A89FAD"},
		hairline:    [2]string{"#E8E2EB", "#302B34"},
		controlEdge: [2]string{"#8D8096", "#7B7083"},
		hover:       [2]string{"#F3EDF6", "#2C2530"},
		pressed:     [2]string{"#E9E1EF", "#352D3A"},
		track:       [2]string{"#E9E1EF", "#3D3442"},
		chosenRow:   [2]string{"#F8F4FC", "#201B23"},
		neutralBg:   [2]string{"#F1EBF5", "#2C2530"},
		primary:     [2]string{"#6C3D87", "#D3B2E9"},
		onPrimary:   [2]string{"#FFFFFF", "#17111A"},
	},
}

// Statuses, and their pastel fills behind the texts.
var (
	colSuccess   = [2]string{"#1E6B32", "#9FDDAE"}
	colWarning   = [2]string{"#7A5A06", "#F0D481"}
	colError     = [2]string{"#B3261E", "#FF9A90"}
	colInfo      = [2]string{"#24426B", "#A9C4EA"}
	colSuccessBg = [2]string{"#E4F2E7", "#1E3324"}
	colWarningBg = [2]string{"#FBF0D0", "#3A3016"}
	colErrorBg   = [2]string{"#FBE4E2", "#3E1F1C"}
	colInfoBg    = [2]string{"#E9EEF6", "#1F2632"}
)

func pair(c [2]string) s.Color { return s.LightDark(s.Hex(c[0]), s.Hex(c[1])) }

// Adaptive colors the palette has no role for.
var (
	hairline    = s.Palette.Border
	controlEdge = s.Palette.BorderStrong
	successFg   = pair(colSuccess)
	successBg   = pair(colSuccessBg)
	warningFg   = pair(colWarning)
	warningBg   = pair(colWarningBg)
	errorFg     = pair(colError)
	errorBg     = pair(colErrorBg)
	infoFg      = pair(colInfo)
	infoBg      = pair(colInfoBg)
)

// more are the colors of a tint in light or dark that ui.Theme has no
// place for.
type more struct{ nav, track, chosenRow, neutralBg s.Color }

// lookKey tells the theme of one tint from any other's. The background alone
// does not: that of two hues side by side may be the same.
type lookKey struct{ background, pressed s.Color }

func keyOf(t *ui.Theme) lookKey { return lookKey{t.Background, t.SurfacePressed} }

// moreOf holds them by the theme, for every tint and every hue.
var moreOf = func() map[lookKey]more {
	all := map[lookKey]more{}
	for _, group := range []map[string]colors{tints, hues} {
		for _, c := range group {
			for i := range 2 {
				all[lookKey{s.Hex(c.background[i]), s.Hex(c.pressed[i])}] =
					more{s.Hex(c.nav[i]), s.Hex(c.track[i]), s.Hex(c.chosenRow[i]), s.Hex(c.neutralBg[i])}
			}
		}
	}
	return all
}()

// themed gives one of them as the window's theme has it now. Call it as the
// view is made; the function it returns, given to a style, runs again when
// the theme changes.
func themed(role func(more) s.Color) func() s.Color {
	c := ui.Current()
	return func() s.Color {
		t := c.Theme()
		m, ok := moreOf[keyOf(t)]
		if !ok { // before the first theme is set
			m = moreOf[keyOf(Theme(settings.TintKeepin, t.Dark))]
		}
		return role(m)
	}
}
func navBg() func() s.Color      { return themed(func(m more) s.Color { return m.nav }) }
func trackColor() func() s.Color { return themed(func(m more) s.Color { return m.track }) }
func neutralBg() func() s.Color  { return themed(func(m more) s.Color { return m.neutralBg }) }
func chosenRow() func() s.Color  { return themed(func(m more) s.Color { return m.chosenRow }) }

// Theme returns the light or dark theme of a tint of settings or of a
// picture's hue (PictureTints), Keepin's own for one it does not know.
func Theme(tint string, dark bool) *ui.Theme {
	col := colorsOf(tint)
	var t ui.Theme
	i := 0
	if dark {
		t = *ui.DarkTheme()
		i = 1
	} else {
		t = *ui.LightTheme()
	}
	h := func(c [2]string) s.Color { return s.Hex(c[i]) }
	t.Background = h(col.background)
	t.Surface = h(col.surface)
	t.SurfaceHover = h(col.hover)
	t.SurfacePressed = h(col.pressed)
	t.Border = h(col.hairline)
	t.BorderStrong = h(col.controlEdge)
	t.Text = h(col.text)
	t.TextMuted = h(col.muted)
	t.Accent = h(col.primary)
	t.AccentHover = h(col.primary).Mix(h(col.background), 0.15)
	t.AccentPressed = h(col.primary).Mix(h(col.background), 0.28)
	t.AccentText = h(col.onPrimary)
	t.InactiveAccent = h(col.primary).Mix(h(col.background), 0.35)
	t.Danger = h(colError)
	t.Warning = h(colWarning)
	t.Success = h(colSuccess)
	t.Focus = h(col.primary)
	t.FocusRingWidth = 2 // PRD 5.8: a 2 dp focus indicator
	t.FocusRingOffset = 2
	t.Selection = h(col.primary).Alpha(0.18)
	t.Font = "Figtree"
	t.FontSize = 15 // PRD 5.7: body 15 sp
	t.Radius = 10
	return &t
}

// FieldColors are the colors of a text field Android draws itself on a
// Surface: its text, its hint and its fill, as #rrggbb.
func FieldColors(tint string, dark bool) (text, hint, fill string) {
	c, i := colorsOf(tint), 0
	if dark {
		i = 1
	}
	return c.text[i], c.muted[i], c.surface[i]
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
