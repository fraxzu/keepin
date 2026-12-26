package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	kui "keepin.my.id/desktop/internal/ui"
)

// textScale is Android's font size setting, which explicit sizes do not
// follow by themselves. The window's thread sets it as it builds the view.
var textScale float32 = 1

// font is a text size that follows the phone's setting. Labels in places of
// a fixed width follow it part of the way (tight).
func font(n float32) s.Attr  { return s.FontSize(n * textScale) }
func tight(n float32) s.Attr { return s.FontSize(n * min(textScale, 1.25)) }

// The type scale, spacing and colors are the desktop's (PRD 5.7); buttons are
// 48 high, for fingers.
const (
	sizeTitle = 24
	sizeHead  = 17
	sizeBody  = 15
	sizeMeta  = 13
	touch     = 48
	round     = 999
	gutter    = 16
	// maxWidth keeps lines readable on tablets and in landscape.
	maxWidth = 640
	// keyboard: an inset at the bottom above this is no system bar.
	keyboard = 120
)

func mutedText() s.Attr {
	return s.Of(font(sizeMeta), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4))
}

func cardStyle() s.Attr {
	return s.Of(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(20), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(14), s.Gap(12))
}

var (
	iconMore    = kui.Glyph(`<path d="M12 5h.01M12 12h.01M12 19h.01"/>`)
	iconNext    = kui.Glyph(`<path d="m9 5 7 7-7 7"/>`)
	iconPlay    = kui.Glyph(`<path d="M8 5v14l11-7z"/>`)
	iconPause   = kui.Glyph(`<path d="M9 5v14"/><path d="M15 5v14"/>`)
	iconShare   = kui.Glyph(`<circle cx="6" cy="12" r="2.5"/><circle cx="17" cy="6" r="2.5"/><circle cx="17" cy="18" r="2.5"/><path d="m8.3 10.8 6.4-3.6"/><path d="m8.3 13.2 6.4 3.6"/>`)
	iconGallery = kui.Glyph(`<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m4 18 5-5 3.5 3.5L16 13l5 5"/>`)
	iconCopy    = kui.Glyph(`<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>`)
	iconTrash   = kui.Glyph(`<path d="M4 7h16"/><path d="M9 7V4h6v3"/><path d="m6 7 1 13h10l1-13"/><path d="M10 11v5"/><path d="M14 11v5"/>`)
	iconRemove  = kui.Glyph(`<path d="M4 6h16"/><path d="M4 12h9"/><path d="M4 18h9"/><path d="m16 13 5 5"/><path d="m21 13-5 5"/>`)
	iconMusic   = kui.Glyph(`<path d="M9 18V6l10-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="16" r="2.5"/>`)
	iconVideo   = kui.Glyph(`<rect x="3" y="5" width="18" height="14" rx="3"/><path d="m10 9 5 3-5 3z"/>`)
)

func glyph(ic *ui.SVG, side float32) ui.Element {
	return ui.Icon(ic).Style(s.Width(side), s.Height(side), s.NoShrink(true))
}

func (a *app) view() {
	c := ui.Current()
	a.ctx = c
	a.setPost(c.Post)
	// What the queue did before there was a window to tell.
	c.Post(func() {
		a.changed(a.queue.Snapshot())
		if !a.goBack(nil, nil) { // of a process Android ended
			a.welcome()
		}
	})
	ui.Effect(a.inputChanged)
	tint := ui.NewMemo(a.tint)
	ui.Watch(tint.Get, func(_, _ string) { a.dress() })
	type look struct {
		lang  i18n.Lang
		scale float32
	}
	// Another language or text size makes the interface anew; the pages keep
	// what is the app's: the page shown, the link, the choices.
	ui.DynamicOn(func() look {
		scale := c.Preferences().TextScale
		if scale <= 0 || math.IsNaN(float64(scale)) {
			scale = 1
		}
		return look{i18n.Parse(a.prefs.Get().Language), min(max(scale, 0.8), 2)}
	}, func(l look) {
		textScale = l.scale
		face := ui.NewMemo(func() string { return a.prefs.Get().Font })
		// Other colors or another font alone leave the pages as they are.
		ui.Effect(func() {
			light, dark := kui.Theme(tint.Get(), false), kui.Theme(tint.Get(), true)
			light.FontSize, dark.FontSize = sizeBody*l.scale, sizeBody*l.scale
			light.Font = kui.FontFamily(face.Get())
			dark.Font = light.Font
			c.SetThemes(light, dark)
		})
		a.shell()
	})
}

// toasts shows what was just done above the navigation, which it would
// otherwise cover.
func (a *app) toasts(barHeight func() float32) {
	safe := ui.Current().SafeArea()
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(s.Position(s.Absolute), s.Left(gutter), s.Right(gutter), s.Align(s.Center), s.Gap(8), s.Dynamic(func() s.Attr {
			// The layer of messages reaches under Android's bar or keyboard.
			up := safe.Get().Bottom + 12
			if safe.Get().Bottom <= keyboard {
				up += barHeight()
			}
			return s.Of(s.Bottom(up))
		}))
	}, func(t ui.ToastParts) {
		t.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MaxWidth(480), s.MinHeight(touch), s.PaddingLeft(16), s.PaddingRight(4), s.Radius(16),
			s.Background(s.Palette.Inverse), s.TextColor(s.Palette.InverseText), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.2)}))
		ui.Text(t.Title).Style(font(14), s.LineHeight(1.35), s.Shrink(1), s.MaxLines(3), s.Ellipsis("…"), s.Padding(10, 12, 10, 0))
		if t.Action != "" {
			t.ActionButton().Style(s.MinHeight(touch), s.PaddingX(14), s.Radius(14), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Pressed(s.Opacity(0.7))).Children(func() { ui.Text(t.Action).Style(font(14), s.FontWeight(s.Semibold), s.Underline(true)) })
		}
	})
}

func (a *app) shell() {
	// No background here: the window fills itself with that color already, and
	// a phone's GPU would shade every pixel of the screen twice.
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Every page stays made, hidden, so that it is found as it was left.
		for i, page := range []func(){a.downloadPage, a.queuePage, a.historyPage, a.settingsPage} {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinHeight(0), s.Align(s.Center)).
				Hidden(func() bool { return a.page.Get() != i }).Children(page)
		}
		bar := a.navigation()
		a.toasts(func() float32 { return bar.Size().Get().Height })
	})
	// Back leads to the first page, and from there out of the app, which goes
	// on downloading.
	ui.Show(func() bool { return a.page.Get() != pageDownload }, func() {
		ui.Shortcut(0, ui.KeyBack, func() { a.page.Set(pageDownload) })
	})
	a.sheet.view()
	ui.Watch(a.sheet.open.Get, func(on, _ bool) {
		if field := a.field.Peek(); on && field != nil {
			// The keyboard would cover the sheet: busy puts it away.
			field.Update(a.input.Peek(), true, false)
		}
		if seen := a.seen; !on && seen != nil {
			a.seen = nil
			seen()
		}
	})
	a.wholePlayer()
}

// scroll is a page that scrolls as a whole, its last item clear of the
// navigation below it.
func scroll(content func()) ui.Element {
	return ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.Padding(12, gutter, 24, gutter), s.Gap(16)).Children(content)
		})
	})
}

func title(text string) ui.Element {
	return ui.Text(text).Style(font(sizeTitle), s.FontWeight(s.Semibold), s.LineHeight(1.2)).Role(ui.RoleHeading).Level(1)
}

func section(text string) ui.Element {
	return ui.Text(text).Style(font(sizeHead), s.FontWeight(s.Semibold), s.Shrink(1)).Role(ui.RoleHeading).Level(2)
}

// active counts the downloads that are not over.
func active(js []jobs.Job) int {
	n := 0
	for _, j := range js {
		if !j.State.Finished() {
			n++
		}
	}
	return n
}

func (a *app) navigation() ui.Element {
	c := ui.Current()
	safe := c.SafeArea()
	items := []struct {
		label string
		icon  *ui.SVG
	}{
		{tr("Unduh", "Download"), kui.IconDownload}, {tr("Antrean", "Queue"), kui.IconQueue},
		{tr("Riwayat", "History"), kui.IconHistory}, {tr("Pengaturan", "Settings"), kui.IconSettings},
	}
	fill := s.Palette.Background
	bar := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(fill), s.Align(s.Center)).Role(ui.RoleTabList).
		Label(tr("Navigasi utama", "Main navigation"))
	// The keyboard takes its place, as with the system's own bars.
	bar.Hidden(func() bool { return safe.Get().Bottom > keyboard })
	bar.Children(func() {
		// The fill goes on under Android's own bar, which the content stays
		// above.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(s.Percent(100)), s.Height(safe.Get().Bottom), s.Background(fill))
		}))
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.PaddingX(4)).Children(func() {
			for i, it := range items {
				on := func() bool { return a.page.Get() == i }
				el := ui.ButtonBase().Style(s.Direction(s.Vertical), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.MinHeight(62), s.Padding(7, 0), s.Gap(3),
					s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted), s.When(on, s.Of(s.TextColor(s.Palette.Text)))).
					Role(ui.RoleTab).Checked(on).OnClick(func() { a.page.Set(i) })
				el.Label(func() string {
					if n := active(a.jobs.Get()); i == pageQueue && n > 0 {
						return it.label + i18n.T(lang(), "list.comma") + countText(n)
					}
					return it.label
				})
				el.Children(func() {
					ui.Row().Style(s.Width(52), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center),
						s.When(on, s.Of(s.Background(s.Palette.SurfacePressed))), ui.Animate(&ui.Transition{Colors: true})).Children(func() {
						glyph(it.icon, 22)
						if i == pageQueue {
							ui.Show(func() bool { return active(a.jobs.Get()) > 0 }, func() {
								ui.Text(func() string { return shortCount(active(a.jobs.Get())) }).Style(s.Position(s.Absolute), s.Top(-2), s.Right(4),
									s.MinWidth(16), s.Height(16), s.PaddingX(4), s.Radius(8), s.FontSize(11), s.LineHeight(16.0/11), s.FontWeight(s.Semibold), s.TextAlign(s.Center),
									s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)).AccessHidden(true)
							})
						}
					})
					ui.Text(it.label).Style(tight(12), s.MaxWidth(s.Fill), s.MaxLines(1), s.Ellipsis("…"), s.FontWeight(s.Medium), s.When(on, s.Of(s.FontWeight(s.Semibold))))
				})
			}
		})
	})
	return bar
}

func shortCount(n int) string {
	if n > 99 {
		return "99+"
	}
	return number(n)
}

// button is a pill of a kind: "primary", "secondary", "ghost" or "danger".
func button[V ui.StringValue](kind string, ic *ui.SVG, label V, do func()) ui.Element {
	st := s.Of(s.MinHeight(touch), s.Padding(8, 18), s.Radius(round), font(sizeBody), s.FontWeight(s.Semibold), s.Gap(8), s.Justify(s.Center), s.Align(s.Center))
	quiet := s.Of(s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	switch kind {
	case "primary":
		st = s.Of(st, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	case "secondary":
		st = s.Of(st, s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong), quiet)
	case "danger":
		fg, bg := kui.StatusColors("error")
		st = s.Of(st, s.Background(bg), s.TextColor(fg), s.Pressed(s.Opacity(0.8)))
	default:
		st = s.Of(st, s.TextColor(s.Palette.Text), s.PaddingX(12), quiet)
	}
	return ui.ButtonBase().Style(st, ui.Animate(&ui.Transition{Colors: true, Opacity: true})).OnClick(do).Children(func() {
		if ic != nil {
			glyph(ic, 18)
		}
		ui.Text(label).Style(s.Shrink(1), s.TextAlign(s.Center))
	})
}

func iconButton(ic *ui.SVG, label string, do func()) ui.Element {
	return ui.ButtonBase().Style(s.Width(touch), s.Height(touch), s.Radius(round), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).Label(label).OnClick(do).
		Children(func() { glyph(ic, 20) })
}

func badge[V ui.StringValue](kind string, text V) ui.Element {
	fg, bg := kui.StatusColors(kind)
	return ui.Text(text).Style(tight(12), s.FontWeight(s.Medium), s.TextColor(fg), s.Background(bg), s.Radius(round), s.Padding(2, 8), s.NoWrap(true), s.NoShrink(true))
}

func empty(ic *ui.SVG, head, body string) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Padding(48, 24), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(56), s.Height(56), s.Radius(18), s.Background(s.Palette.SurfaceHover), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(s.Palette.TextMuted), s.MarginBottom(4)).Children(func() { glyph(ic, 26) })
		ui.Text(head).Style(font(sizeBody), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
		ui.Text(body).Style(mutedText(), s.TextAlign(s.Center), s.MaxWidth(320))
	})
}

// thumbnail is the picture of a row, cut to a square; ic stands for one that
// is not there, or not yet.
func (a *app) thumbnail(id, media string, ic *ui.SVG, side float32) ui.Element {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	box := ui.ZStack().Style(s.Width(side), s.Height(side), s.Radius(12), s.Background(s.Palette.SurfaceHover), s.Overflow(s.Clip), s.NoShrink(true)).AccessHidden(true)
	return box.Children(func() {
		picture := func() *ui.Bitmap { return a.pictures.get(id, media) }
		ui.Show(func() bool { return picture() != nil }, func() {
			ui.Image(func() ui.ImageSource { return picture() }).Fit(ui.Cover).Style(fill)
		}, func() {
			ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted)).Children(func() { glyph(ic, 24) })
		})
	})
}

// segments choose one of a few values, each as wide as the others: in one
// line where they fit, else four in two lines of two, else one below the
// other, so that none stands alone in a line.
func segments[T comparable](label string, values []T, name func(T) string, now func() T, pick func(T)) ui.Element {
	_, track := kui.StatusColors("")
	const edge, gap, side = 3, 2, 10 // around the choices, between them, and beside their words
	var texts []ui.Element
	row := ui.Box()
	columns := ui.NewMemo(func() int {
		n, room := len(values), row.Size().Get().Width-2*edge
		if room <= 0 {
			return n // not laid out yet
		}
		var widest float32
		for _, t := range texts {
			widest = max(widest, t.Size().Get().Width)
		}
		for c := n; c > 1; c-- {
			if n%c == 0 && float32(c)*(widest+2*side+2)+float32(c-1)*gap <= room {
				return c
			}
		}
		return 1
	})
	return row.Style(s.Width(s.Fill), s.Background(track), s.Radius(22), s.Padding(edge), s.Gap(gap),
		s.Columns(func() s.TrackList { return s.Repeat(columns.Get(), s.Fr(1)) })).Role(ui.RoleRadioGroup).Label(label).Children(func() {
		for _, v := range values {
			on := func() bool { return now() == v }
			ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(42), s.Padding(6, side), s.Radius(20), s.Align(s.Center), s.Justify(s.Center),
				s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted),
				s.When(on, s.Of(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.BorderColor(s.Palette.BorderStrong))),
				ui.Animate(&ui.Transition{Colors: true})).
				Role(ui.RoleRadio).Checked(on).OnClick(func() { pick(v) }).Children(func() {
				texts = append(texts, ui.Text(name(v)).Style(font(14), s.NoWrap(true), s.NoShrink(true), s.FontWeight(s.Medium), s.When(on, s.Of(s.FontWeight(s.Semibold)))))
			})
		}
	})
}

// sheet is the panel that comes up over any page: the actions of an entry,
// or a question.
type sheet struct {
	open *ui.Signal[bool]
	body *ui.Signal[*sheetBody]
	pace *pace
}

// pace keeps frames coming while the sheet follows a finger. MyGo asks for the
// next frame ahead only for what scrolls or animates: a sheet dragged would
// ask as each move arrives, and miss about every third refresh of the display.
type pace struct {
	loop  *ui.FrameLoop
	moved time.Time
}

func (p *pace) start() {
	p.loop = ui.OnFrame(func(f ui.Frame) bool { return f.Now.Sub(p.moved) < 100*time.Millisecond })
}

// move tells that the sheet moved, at now.
func (p *pace) move(now time.Time) {
	p.moved = now
	p.loop.Start()
}

type sheetBody struct {
	label   string
	content func()
}

func newSheet() sheet {
	return sheet{ui.NewSignal(false), ui.NewSignal[*sheetBody](nil), &pace{}}
}

func (h sheet) show(label string, content func()) {
	h.body.Set(&sheetBody{label, content})
	h.open.Set(true)
}

func (h sheet) close() { h.open.Set(false) }

func (h sheet) view() {
	c := ui.Current()
	tall := ui.NewSignal[float32](320)
	// A message at the bottom would cover the last actions.
	ui.Watch(h.open.Get, func(on, _ bool) {
		if on {
			c.CloseToast(toastID)
		}
	})
	h.pace.start()
	mobile.Sheet(h.open, mobile.SheetOptions{DetentsFunc: func() []float32 {
		// MyGo asks for the heights again with each move of the finger.
		h.pace.move(c.Now())
		// As high as what it holds, which scrolls past most of the window.
		window := max(c.Size().Get().Height, 1)
		return []float32{min((tall.Get()+28+c.SafeArea().Get().Bottom)/window, 0.9)}
	}}, func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
			box := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.AlignSelf(s.Center), s.Padding(4, gutter, 16, gutter), s.Gap(4))
			box.Children(func() {
				ui.Dynamic(func() {
					if b := h.body.Get(); b != nil {
						b.content()
					}
				})
			})
			ui.Effect(func() {
				if height := box.Size().Get().Height; height > 0 {
					tall.Set(height)
				}
			})
		})
	})
}

// action is a line of a sheet.
func (h sheet) action(ic *ui.SVG, label, note string, danger bool, do func()) {
	color := s.Palette.Text
	if danger {
		color = s.Palette.Danger
	}
	ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(8, 10), s.Gap(14), s.Radius(14), s.Align(s.Center), s.Justify(s.Start), s.TextColor(color),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).Label(label).OnClick(func() {
		h.close()
		do()
	}).Children(func() {
		glyph(ic, 20)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(1)).Children(func() {
			ui.Text(label).Style(font(sizeBody), s.FontWeight(s.Medium))
			if note != "" {
				ui.Text(note).Style(mutedText())
			}
		})
	})
}

// ask puts a question before what cannot be undone.
func (h sheet) ask(head, body, yes string, do func()) {
	h.show(head, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 4, 0, 4), s.Gap(8)).Children(func() {
			section(head)
			ui.Text(body).Style(mutedText())
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.PaddingTop(10)).Children(func() {
				button("secondary", nil, tr("Batal", "Cancel"), h.close).Style(s.Grow(1))
				button("danger", nil, yes, func() {
					h.close()
					do()
				}).Style(s.Grow(1))
			})
		})
	})
}
