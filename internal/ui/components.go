package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared styles. Sizes follow PRD 5.7; colors are roles of the theme or
// Keepin's adaptive pairs, never fixed per page.
var (
	fill      = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	titleText = s.Of(s.FontSize(sizeTitle), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	subText   = s.Of(s.FontSize(sizeSubtitle), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	bodyText  = s.Of(s.FontSize(sizeBody), s.TextColor(s.Palette.Text))
	metaText  = s.Of(s.FontSize(sizeMeta), s.TextColor(s.Palette.TextMuted))
	mutedText = s.Of(s.FontSize(sizeBody), s.TextColor(s.Palette.TextMuted))
	// Progress numbers keep their width as they change (PRD 5.7).
	numText = s.Of(s.FontSize(sizeMeta), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))

	// pointer turns the pointer into a hand over what a click acts on, and
	// leaves the arrow over what is disabled.
	pointer = s.Of(s.Cursor(s.CursorPointer), s.Disabled(s.Cursor(s.CursorDefault)))

	pillBase = s.Of(pointer, s.Height(controlH), s.MinHeight(controlH), s.PaddingX(18), s.Radius(pillRadius),
		s.FontSize(sizeBody), s.FontWeight(s.Medium), s.Gap(8), s.NoShrink(true))
	primaryPill = s.Of(pillBase, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	secondaryPill = s.Of(pillBase, s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text),
		s.BorderWidth(1), s.BorderColor(controlEdge),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	ghostPill = s.Of(pillBase, s.Background(s.Transparent), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	smallPill = s.Of(s.Height(32), s.MinHeight(32), s.PaddingX(14), s.FontSize(sizeMeta))
)

// card is the style of a card of a page.
func card() s.Attr {
	return s.Of(s.Width(s.Fill), Pane(), s.Radius(resultRadius), s.BorderWidth(1), s.BorderColor(hairline), s.Padding(20), s.Gap(16))
}

// button makes a pill button of a kind: "primary", "secondary" or
// "ghost", with an optional leading icon. The text binding names it for
// screen readers.
func button[V ui.StringValue](kind string, ic *ui.SVG, label V, onClick func()) ui.Element {
	st := secondaryPill
	switch kind {
	case "primary":
		st = primaryPill
	case "ghost":
		st = ghostPill
	}
	b := ui.ButtonBase().Style(st).OnClick(onClick)
	b.Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(s.Width(18), s.Height(18))
		}
		ui.Text(label).Style(s.NoWrap(true))
	})
	return b
}

// status kinds of badges and banners, with their pastel fills.
const (
	kindNeutral = "neutral"
	kindInfo    = "info"
	kindSuccess = "success"
	kindWarning = "warning"
	kindError   = "error"
)

// statusText is the text color of a status.
func statusText(kind string) s.Color {
	switch kind {
	case kindSuccess:
		return successFg
	case kindWarning:
		return warningFg
	case kindError:
		return errorFg
	case kindInfo:
		return infoFg
	}
	return s.Palette.TextMuted
}

// statusColors are the text and fill of a status. The fill is a function,
// as the neutral one follows the tint.
func statusColors(kind string) (fg s.Color, bg func() s.Color) {
	is := func(c s.Color) func() s.Color { return func() s.Color { return c } }
	fg = statusText(kind)
	switch kind {
	case kindSuccess:
		return fg, is(successBg)
	case kindWarning:
		return fg, is(warningBg)
	case kindError:
		return fg, is(errorBg)
	case kindInfo:
		return fg, is(infoBg)
	}
	return fg, neutralBg()
}

// badge is a status or category tag in a pastel pill (Astryx Badge: for
// status and categories, not metadata).
func badge[V ui.StringValue](kind string, text V) ui.Element {
	fg, bg := statusColors(kind)
	return ui.Text(text).Style(s.FontSize(sizeMeta), s.FontWeight(s.Medium), s.TextColor(fg),
		s.Background(bg), s.Radius(pillRadius), s.PaddingX(10), s.PaddingY(3), s.NoWrap(true))
}

// statusDot is a status repeated per row: a dot in the status color
// beside its text (Astryx: StatusDot + Text), so color never speaks alone.
func statusDot(kind func() string) ui.Element {
	return ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true),
		s.Background(func() s.Color { return statusText(kind()) }))
}

// banner is a persistent message near what it is about, with its action
// (Astryx Banner). The alert is named by its title, which UI Automation
// shows as the group's name.
func banner(kind string, title func() string, desc func() string, actions func()) ui.Element {
	return bannerAs(kind, iconAlert, ui.RoleAlert, title, desc, actions)
}

// notice is a banner of news that asks for nothing now: an information
// mark, and a named region in place of an alert, which screen readers
// would read out again with every number that changes in it. An empty desc
// takes no room.
func notice(title func() string, desc func() string, actions func()) ui.Element {
	return bannerAs(kindInfo, iconInfo, ui.RoleRegion, title, desc, actions)
}

func bannerAs(kind string, mark *ui.SVG, role ui.AccessRole, title func() string, desc func() string, actions func()) ui.Element {
	fg, bg := statusColors(kind)
	b := ui.Row().Style(s.Width(s.Fill), s.Background(bg), s.Radius(16), s.Padding(16), s.Gap(12),
		s.Align(s.Center), s.Wrap(true)).Role(role).Label(title)
	b.Children(func() {
		ui.Icon(mark).Style(s.Width(20), s.Height(20), s.TextColor(fg), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Gap(2), s.MinWidth(200)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeBody), s.FontWeight(s.Semibold), s.TextColor(fg))
			if desc != nil {
				ui.Text(desc).Style(s.FontSize(sizeMeta), s.TextColor(fg)).Hidden(func() bool { return desc() == "" })
			}
		})
		if actions != nil {
			ui.Row().Style(s.Gap(8)).Children(actions)
		}
	})
	return b
}

// sectionTitle is a heading inside a screen.
func sectionTitle(text func() string) ui.Element {
	return ui.Text(text).Style(subText).Role(ui.RoleHeading).Level(2)
}

// selectNamed is ui.SelectNamed with the hand over it.
func selectNamed[V ui.ListValue[string]](selected *ui.Signal[string], options V, name func(string) string) ui.Element {
	return ui.SelectNamed(selected, options, name).Style(pointer)
}

// segmented gives a Segmented of n choices Keepin's pill look, after
// Astryx's SegmentedControl: a tinted track, and the chosen segment a
// raised surface with a control edge (3:1 against the track) whose label
// turns from muted to full text in semibold, so the choice never rests on
// a fill alone.
func segmented(ch *ui.ChoiceElement, n int) *ui.ChoiceElement {
	ch.Style(s.Background(neutralBg()), s.Radius(pillRadius), s.BorderColor(hairline))
	for i := 0; i < n; i++ {
		ch.Choice(i).Style(pointer, s.Radius(pillRadius), s.PaddingX(14), s.TextColor(s.Palette.TextMuted),
			s.Hover(s.TextColor(s.Palette.Text)),
			s.Checked(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold),
				s.BorderWidth(1), s.BorderColor(controlEdge)))
	}
	return ch
}
