package ui

import (
	"image"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
)

// Look is what the choosers of the colors and the background, the same on every
// device, read and change.
type Look struct {
	Lang func() i18n.Lang
	// Settings are the ones in use; what reads them follows Tint, TintDark and
	// Backdrop. Change saves what it changes of them.
	Settings func() settings.Settings
	Change   func(func(*settings.Settings))
	// ChoosePicture asks for a picture and shows it once it is kept; nil
	// offers none. HasPicture reports whether one is kept.
	ChoosePicture func()
	HasPicture    func() bool
	// Picture is that picture as its file has it, asked for off the window's
	// thread, Version changes with it, and Tint is the tint shown.
	Picture func() []byte
	Version func() int
	Tint    func(dark bool) string
	// Columns is how many cards stand beside each other.
	Columns func() int
	// Scale makes the texts larger, as the phone is set to; 0 is a computer,
	// whose parts are for a mouse. Switch draws a switch; nil is MyGo's.
	Scale  float32
	Switch func(on *ui.Signal[bool], name string)
	// Preview shows the background among its choices, where they lie over it.
	Preview bool
}

// size is a size of text, for the device.
func (l Look) size(n float32) s.Attr { return s.FontSize(n * max(l.Scale, 1)) }

func (l Look) t(key string) func() string { return func() string { return i18n.T(l.Lang(), key) } }

// settleFor is how long a slider rests before what it chose is saved.
const settleFor = 180 * time.Millisecond

// settled has fn run once calls to the function it returns end for a moment. It
// is the window thread's.
func settled(fn func()) func() {
	c, turn := ui.Current(), 0
	ui.OnCleanup(func() { turn++ })
	return func() {
		turn++
		now := turn
		time.AfterFunc(settleFor, func() {
			c.Post(func() {
				if now == turn {
					fn()
				}
			})
		})
	}
}

// ownCard stands for the colors the user mixes among the tints.
const ownCard = "own"

var iconPicture = Glyph(`<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m4 18 5-5 3.5 3.5L16 13l5 5"/>`)

// firstOwn is what they are at first.
var firstOwn = settings.OwnTint(210, 60)

// TintChooser chooses the colors: a card for each tint, in its own colors, and
// one to mix others; and whether the dark has its own.
func TintChooser(l Look) {
	// Which of the two the cards choose, once the dark has its own.
	dark := ui.NewSignal(false)
	apart := func() bool { return l.Settings().TintDark != "" }
	editing := func() bool { return apart() && dark.Get() }
	chosen := func() string {
		if st := l.Settings(); editing() {
			return st.DarkTint()
		} else {
			return st.Tint
		}
	}
	choose := func(tint string) {
		if tint == ui.Untrack(chosen) {
			return
		}
		inDark := ui.Untrack(editing)
		l.Change(func(st *settings.Settings) {
			if inDark {
				st.SetDarkTint(tint)
			} else {
				st.Tint = tint
			}
		})
	}
	mode := func() lookMode {
		switch {
		case !apart():
			return asShown
		case dark.Get():
			return inDark
		}
		return inLight
	}

	hue, strength := ui.NewSignal(0.0), ui.NewSignal(0.0)
	mixed := func() string { return settings.OwnTint(int(hue.Get()), int(strength.Get())) }
	// The sliders show the mix in use, and keep the last one.
	take := func(tint string) {
		if h, k, ok := settings.ReadOwnTint(tint); ok && tint != ui.Untrack(mixed) {
			hue.Set(float64(h))
			strength.Set(float64(k))
		}
	}
	take(firstOwn)
	ui.Effect(func() { take(chosen()) })

	ui.Show(apart, func() {
		at := ui.NewSignal(0)
		ui.Effect(func() { dark.Set(at.Get() == 1) })
		ui.DynamicOn(l.Lang, func(lang i18n.Lang) {
			segmented(ui.Segmented(at, i18n.T(lang, "settings.theme.light"), i18n.T(lang, "settings.theme.dark")), 2).Label(l.t("settings.theme")).Style(l.size(sizeBody))
		})
	})
	order := append([]string{ownCard}, settings.Tints()...)
	place := func() int {
		if _, _, ok := settings.ReadOwnTint(chosen()); ok {
			return 0
		}
		return indexOf(order, chosen())
	}
	// Beside their card, the first.
	ui.Show(func() bool { _, _, own := settings.ReadOwnTint(chosen()); return own }, func() {
		save := settled(func() { choose(ui.Untrack(mixed)) })
		lookSlider(l, "settings.tint.hue", hue, 0, 355, 5, func(f float32) s.Color { return s.Hex(oklch(0.68, 0.14, float64(f)*355)) }, save)
		c := ui.Current()
		side := func() int {
			if dark.Get() && apart() || !apart() && c.Theme().Dark {
				return 1
			}
			return 0
		}
		lookSlider(l, "settings.tint.strength", strength, 0, 100, 10, func(f float32) s.Color {
			return s.Hex(ownColors(int(hue.Get()), int(f*100)).primary[side()])
		}, save)
	})
	cards(l, "settings.tint", len(order), place, func(i int) {
		if order[i] == ownCard {
			choose(ui.Untrack(mixed))
			return
		}
		choose(order[i])
	}, func(i int) func() string {
		if order[i] == ownCard {
			return l.t("settings.tint.own")
		}
		return func() string { return TintName(l.Lang(), order[i]) }
	}, func(i int) {
		of := func() string { return order[i] }
		if order[i] == ownCard {
			of = mixed
		}
		tintDrawing(of, mode, 52)
	})
	lookSwitch(l, "settings.tint.dark", apart, func(on bool) {
		l.Change(func(st *settings.Settings) {
			if st.TintDark = ""; on {
				st.SetDarkTint(st.Tint)
			}
		})
	})
}

// BackdropChooser chooses what shows behind the pages, and how clearly.
func BackdropChooser(l Look) {
	c := ui.Current()
	var order []string
	for _, kind := range settings.Backdrops() {
		if kind != settings.BackdropPicture || l.ChoosePicture != nil {
			order = append(order, kind)
		}
	}
	now := func() settings.Backdrop { return l.Settings().Backdrop }
	at := newPlacing()
	ui.Effect(func() {
		if b := now(); b.Kind != settings.BackdropNone {
			at.set(b)
		}
	})
	cards(l, "settings.backdrop", len(order), func() int { return indexOf(order, now().Kind) }, func(i int) {
		was := ui.Untrack(now)
		if order[i] == was.Kind {
			return
		}
		if order[i] == settings.BackdropPicture && !l.HasPicture() {
			l.ChoosePicture()
			return
		}
		l.Change(func(st *settings.Settings) {
			st.Backdrop = withKind(st.Backdrop, order[i])
		})
	}, func(i int) func() string {
		return func() string { return BackdropName(l.Lang(), order[i]) }
	}, func(i int) {
		frame := s.Of(s.Width(s.Fill), s.Height(52), s.Radius(10), s.BorderWidth(1), s.BorderColor(hairline), s.Background(s.Palette.Background))
		switch kind := order[i]; kind {
		case settings.BackdropNone:
			ui.Box().Style(frame).AccessHidden(true)
		case settings.BackdropPicture:
			ui.Column().Style(frame, s.Align(s.Center), s.Justify(s.Center), s.Background(neutralBg())).AccessHidden(true).Children(func() {
				ui.Icon(iconPicture).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.TextMuted))
			})
		default:
			small := ui.NewMemo(func() *ui.Bitmap {
				t := c.Theme()
				var mix *rgb
				if tint := now().Mix; tint != "" {
					side := 0
					if t.Dark {
						side = 1
					}
					m := rgbOf(colorsOf(tint).primary[side])
					mix = &m
				}
				return ui.NewBitmap(smallBackdrop(kind, t, mix, shapeOf(now())))
			})
			ui.Image(func() ui.ImageSource { return small.Get() }).Fit(ui.Cover).Style(frame).AccessHidden(true)
		}
	})
	ui.Show(func() bool { return now().Kind != settings.BackdropNone }, func() {
		save := settled(func() {
			l.Change(func(st *settings.Settings) {
				if st.Backdrop.Kind != settings.BackdropNone {
					at.into(&st.Backdrop, (*ui.Signal[float64]).Peek)
				}
			})
		})
		picture := func() bool { return now().Kind == settings.BackdropPicture }
		ui.Show(func() bool { return picture() && l.Picture != nil }, func() {
			if !l.Preview {
				backdropEditor(l, at, save)
				return
			}
			// It stays at the top while the sliders below it are used.
			ui.Column().Style(s.Width(s.Fill), s.Position(s.Sticky), s.Top(0), s.ZIndex(1), s.PaddingY(8), s.Background(s.Palette.Background)).
				Children(func() { backdropEditor(l, at, save) })
		})
		ui.Show(picture, func() {
			lookSlider(l, "settings.backdrop.zoom", at.zoom, 0, settings.MaxZoom, 5, nil, save)
			if l.ChoosePicture != nil {
				button("secondary", nil, l.t("settings.backdrop.change"), l.ChoosePicture).Style(l.size(sizeBody), s.AlignSelf(s.Start), s.MinHeight(44))
			}
		})
		kind := func() string { return now().Kind }
		ui.Show(func() bool { return !picture() && l.Preview }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(136), s.NoShrink(true), s.Radius(18), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(controlEdge), s.Background(s.Palette.Background)).
				AccessHidden(true).Children(func() {
				BackdropLayer(BackdropOptions{Kind: now, Tint: l.Tint, Picture: func() []byte { return nil }, Version: func() int { return 0 }})
			})
		})
		lookSwitch(l, "settings.backdrop.move", func() bool { return now().Moves }, func(on bool) {
			l.Change(func(st *settings.Settings) { st.Backdrop.Moves = on && st.Backdrop.Kind != settings.BackdropNone })
		})
		moves := func() bool { return now().Moves }
		waves := func() bool { return kind() == settings.BackdropWaves }
		ui.Show(moves, func() {
			lookSwitch(l, "settings.backdrop.always", func() bool { return now().Always }, func(on bool) {
				l.Change(func(st *settings.Settings) { st.Backdrop.Always = on })
			})
			lookSlider(l, "settings.backdrop.speed", at.speed, -100, 100, 10, nil, save)
		})
		ui.Show(waves, func() {
			lookSlider(l, "settings.backdrop.often", at.often, -100, 100, 10, nil, save)
			lookSlider(l, "settings.backdrop.height", at.force, -100, 100, 10, nil, save)
		})
		ui.Show(func() bool { return moves() && !waves() }, func() { lookSlider(l, "settings.backdrop.force", at.force, -100, 100, 10, nil, save) })
		lookSlider(l, "settings.backdrop.clear", at.clear, 0, 100, 5, nil, save)
		ui.Show(func() bool { return !picture() }, func() { mixChooser(l) })
		ui.Show(picture, func() {
			lookSlider(l, "settings.backdrop.blur", at.blur, 0, 100, 5, nil, save)
			lookSlider(l, "settings.tint.hue", at.hue, -180, 180, 10, func(f float32) s.Color { return s.Hex(oklch(0.68, 0.14, float64(f)*360+210)) }, save)
			lookSlider(l, "settings.backdrop.sat", at.sat, -100, 100, 10, nil, save)
			lookSlider(l, "settings.backdrop.light", at.light, -100, 100, 10, nil, save)
			lookSlider(l, "settings.backdrop.contrast", at.contrast, -100, 100, 10, nil, save)
		})
		ui.Show(func() bool {
			b := now()
			return b.Speed != 0 || b.Force != 0 || b.Often != 0 || picture() && (b.Hue != 0 || b.Sat != 0 || b.Light != 0 || b.Contrast != 0)
		}, func() {
			button("secondary", nil, l.t("settings.backdrop.reset"), func() {
				l.Change(func(st *settings.Settings) {
					b := &st.Backdrop
					b.Speed, b.Force, b.Often, b.Hue, b.Sat, b.Light, b.Contrast = 0, 0, 0, 0, 0, 0, 0
				})
			}).Style(l.size(sizeBody), s.AlignSelf(s.Start), s.MinHeight(44))
		})
	})
}

// GlassSwitch turns glass on and off.
func GlassSwitch(l Look) {
	lookSwitch(l, "settings.glass", func() bool { return l.Settings().Glass }, func(on bool) {
		l.Change(func(st *settings.Settings) { SetGlass(st, on) })
	})
}

// RowsChooser chooses how solid the cards behind the downloads are in glass.
// sample draws downloads on the background in use, their cards as solid as it is
// told, which follow the slider at once.
func RowsChooser(l Look, sample func(percent func() int)) {
	now := func() int { return l.Settings().RowsShare() }
	at := ui.NewSignal(float64(ui.Untrack(now)))
	ui.Effect(func() { at.Set(float64(now())) })
	ui.ZStack().Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(18), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(controlEdge), s.Background(s.Palette.Background)).
		AccessHidden(true).Children(func() {
		BackdropLayer(BackdropOptions{Kind: func() settings.Backdrop { return l.Settings().Backdrop }, Tint: l.Tint, Picture: l.Picture, Version: l.Version})
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
			sample(func() int { return int(at.Get()) })
		})
	})
	lookSlider(l, "settings.rows.share", at, 0, 100, 5, nil, settled(func() {
		l.Change(func(st *settings.Settings) { st.SetRowsShare(int(at.Peek())) })
	}))
}

// withKind is b with another kind, as clear as it was, or as at first.
func withKind(b settings.Backdrop, kind string) settings.Backdrop {
	if kind == settings.BackdropNone {
		return settings.Backdrop{}
	}
	if b.Kind == settings.BackdropNone {
		b.Clear = settings.ClearDefault
	}
	b.Kind = kind
	return b
}

// ShowPicture has the settings show the picture that was just kept as it is,
// from its middle.
func ShowPicture(st *settings.Settings) {
	st.Backdrop = withKind(st.Backdrop, settings.BackdropPicture)
	st.Backdrop.X, st.Backdrop.Y, st.Backdrop.Zoom, st.Backdrop.Blur, st.Backdrop.Clear = 0, 0, 0, 0, 100
	st.Backdrop.Hue, st.Backdrop.Sat, st.Backdrop.Light, st.Backdrop.Contrast = 0, 0, 0, 0
}

// smallBackdrop draws a kind of backdrop for its card, in the colors of t and
// that of mix.
func smallBackdrop(kind string, t *ui.Theme, mix *rgb, v shape) *image.RGBA {
	of := func(c s.Color) rgb { return rgb{float64(c.R), float64(c.G), float64(c.B)} }
	out := image.NewRGBA(image.Rect(0, 0, 150, 78))
	pattern(out, kind, paintsOf(of(t.Background), of(t.Accent), mix, t.Dark), v, 0)
	return out
}

// cards is a grid of n cards of which one is chosen: draw draws the i-th, and
// label names it.
func cards(l Look, group string, n int, at func() int, choose func(int), label func(int) func() string, draw func(int)) {
	idx := ui.NewSignal(ui.Untrack(at))
	ui.Effect(func() {
		if i := idx.Get(); i != ui.Untrack(at) {
			choose(i)
			if now := ui.Untrack(at); now != i { // not taken, as a picture nobody chose
				idx.Set(now)
			}
		}
	})
	ui.Effect(func() { idx.Set(at()) })
	sg := ui.SegmentedBase(idx)
	sg.Group.Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch), s.Columns(func() s.TrackList { return s.Repeat(l.Columns(), s.Fr(1)) })).Label(l.t(group))
	sg.Group.Children(func() {
		for i := range n {
			c := sg.Segment()
			c.Style(pointer, s.MinWidth(0), s.Padding(7), s.Gap(6), s.Radius(16), s.BorderWidth(1),
				s.BorderColor(hairline), s.Background(s.Palette.Surface), s.Align(s.Stretch), s.Justify(s.Start), s.Direction(s.Vertical),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Checked(s.BorderColor(s.Palette.Text), s.BorderWidth(2), s.Padding(6)))
			c.Label(label(i))
			c.Children(func() {
				draw(i)
				ui.Text(label(i)).Style(l.size(sizeMeta), s.FontWeight(s.Semibold), s.LineHeight(1.25), s.PaddingX(3), s.PaddingBottom(1), s.MaxLines(2), s.Ellipsis("…"))
			})
		}
	})
}

func lookSwitch(l Look, key string, on func() bool, set func(bool)) {
	now := ui.NewSignal(ui.Untrack(on))
	ui.Effect(func() { now.Set(on()) }) // back to what is saved
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingY(6)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2), s.Basis(0)).Children(func() {
			ui.Text(l.t(key)).Style(bodyText, l.size(sizeBody))
			ui.Text(l.t(key+".note")).Style(metaText, l.size(sizeMeta))
		})
		ui.Watch(now.Get, func(v, _ bool) {
			if v != ui.Untrack(on) {
				set(v)
				now.Set(ui.Untrack(on)) // also back, when it could not be saved
			}
		})
		if l.Switch != nil {
			l.Switch(now, ui.Untrack(l.t(key)))
			return
		}
		toggle(now).Label(l.t(key))
	})
}

// lookSlider is a named slider from lo to hi in steps. track colors its line
// from 0 to 1, nil for that of any slider.
func lookSlider(l Look, key string, value *ui.Signal[float64], lo, hi, step float64, track func(float32) s.Color, changed func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(l.t(key)).Style(metaText, l.size(sizeMeta), s.Width(s.Percent(28)), s.NoShrink(true))
		line := ui.SliderBase(value, lo, hi, ui.SliderOptions{Step: step, LargeStep: step * 4}).
			Style(pointer, s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(80), s.Height(44), s.Radius(10)).
			Label(l.t(key)).OnChange(changed).DragAxis(s.Horizontal)
		line.Draw(func(p *ui.Painter, r ui.Rect) {
			const knob = 20
			f := float32((value.Peek() - lo) / (hi - lo))
			y, x := r.Y+r.H/2, r.X+(r.W-knob)*f
			th := p.Theme()
			if track == nil {
				p.Fill(ui.Rect{X: r.X, Y: y - 2, W: r.W, H: 4}, th.BorderStrong.Alpha(0.5), 2)
				from, to := r.X, x+knob/2
				if lo < 0 { // more or less than what is in the middle
					mid := r.X + r.W/2
					from, to = min(mid, to), max(mid, to)
					p.Fill(ui.Rect{X: mid - 1, Y: y - 6, W: 2, H: 12}, th.BorderStrong, 1)
				}
				p.Fill(ui.Rect{X: from, Y: y - 2, W: to - from, H: 4}, th.Accent, 2)
			} else {
				const parts = 48
				w := r.W / parts
				for i := range parts {
					p.Fill(ui.Rect{X: r.X + float32(i)*w, Y: y - 5, W: w + 0.5, H: 10}, track(float32(i)/(parts-1)), 0)
				}
			}
			disc(p, x+knob/2, y, knob, th.Text)
			disc(p, x+knob/2, y, knob-6, th.Surface)
		})
		ui.Effect(func() {
			value.Get()
			if track != nil {
				track(0) // it may follow others
			}
			line.Repaint()
		})
	})
}

// disc paints a round of d around x and y, as the knob of a slider. Fill would
// put each of its edges on a whole pixel by itself, and one that moves then
// swells and shrinks where the display's scale leaves it a part of a pixel, as at
// 125 %.
func disc(p *ui.Painter, x, y, d float32, c s.Color) {
	p.FillPath(new(ui.Path).Circle(x, y, d/2), c)
}

// lookColumns is how many cards of the settings page stand beside each other.
func lookColumns(m *Model) int {
	w := m.ctx.Size().Get().Width
	if w >= narrowWidth {
		w -= navWidth
	}
	return int(min(max((min(w, 760)-2*contentPad)/118, 2), 6))
}
