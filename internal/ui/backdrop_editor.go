package ui

import (
	"image"
	"image/draw"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/settings"
)

// The user's own picture as a background is placed on a small window of the app,
// which shows what it will look like: dragged to its place, made larger, more or
// less opaque and blurred. The picture kept stays whole; the settings have which
// part of it shows (settings.Backdrop).

// cropOf is the part of a picture of w by h that b shows in a window ratio times
// as wide as it is high: as much as covers it, less by the zoom. It is all of it
// for a window not known.
func cropOf(w, h int, ratio float64, b settings.Backdrop) image.Rectangle {
	all := image.Rect(0, 0, w, h)
	if ratio <= 0 || w <= 0 || h <= 0 {
		return all
	}
	fw, fh := float64(w), float64(h)
	cw, ch := fw, fw/ratio
	if ch > fh {
		cw, ch = fh*ratio, fh
	}
	zoom := 1 + float64(b.Zoom)/100
	cw, ch = cw/zoom, ch/zoom
	x, y := (fw-cw)*(0.5+float64(b.X)/1000), (fh-ch)*(0.5+float64(b.Y)/1000)
	r := image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+cw)), int(math.Round(y+ch))).Intersect(all)
	if r.Empty() {
		return all
	}
	return r
}

// cropped is the part r of img, counted from its corner.
func cropped(img image.Image, r image.Rectangle) image.Image {
	if r.Size() == img.Bounds().Size() {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min.Add(r.Min), draw.Src)
	return out
}

// dragged is where along one side a picture stands, from -500 to 500, after it
// went by moved of what shows of it: the more of it is out of sight, the less of
// the way that is.
func dragged(at, moved, whole, shown float64) float64 {
	rest := whole - shown
	if rest < 0.5 {
		return at
	}
	return min(max(at-moved*shown/rest*1000, -500), 500)
}

// placing are the settings of a background as the sliders and the editor of a
// picture move them.
type placing struct {
	x, y, zoom, clear, blur, speed, force, often, hue, sat, light, contrast *ui.Signal[float64]
}

func newPlacing() placing {
	n := func() *ui.Signal[float64] { return ui.NewSignal(0.0) }
	return placing{n(), n(), n(), n(), n(), n(), n(), n(), n(), n(), n(), n()}
}

func (p placing) set(b settings.Backdrop) {
	p.x.Set(float64(b.X))
	p.y.Set(float64(b.Y))
	p.zoom.Set(float64(b.Zoom))
	p.clear.Set(float64(b.Clear))
	p.blur.Set(float64(b.Blur))
	p.speed.Set(float64(b.Speed))
	p.force.Set(float64(b.Force))
	p.often.Set(float64(b.Often))
	p.hue.Set(float64(b.Hue))
	p.sat.Set(float64(b.Sat))
	p.light.Set(float64(b.Light))
	p.contrast.Set(float64(b.Contrast))
}

// into puts them into b, read with get.
func (p placing) into(b *settings.Backdrop, get func(*ui.Signal[float64]) float64) {
	at := func(v *ui.Signal[float64]) int { return int(math.Round(get(v))) }
	b.X, b.Y, b.Zoom, b.Clear, b.Blur = at(p.x), at(p.y), at(p.zoom), at(p.clear), at(p.blur)
	b.Speed, b.Force, b.Often = at(p.speed), at(p.force), at(p.often)
	b.Hue, b.Sat, b.Light, b.Contrast = at(p.hue), at(p.sat), at(p.light), at(p.contrast)
}

// editorLong is the longer side of the editor's small window.
const editorLong = 340

// backdropEditor shows the user's picture as the background of a small window,
// in which it is placed. changed is called after each change.
func backdropEditor(l Look, at placing, changed func()) {
	c := ui.Current()
	window := c.Size()
	ratio := func() float64 {
		w := window.Get()
		if w.Width <= 0 || w.Height <= 0 {
			return 0.5
		}
		return min(max(float64(w.Width/w.Height), 0.42), 1.8)
	}
	size := func() (w, h float32) {
		r := ratio()
		if r < 1 {
			return float32(editorLong * r), editorLong
		}
		return editorLong, float32(editorLong / r)
	}
	shown, whole := ui.NewSignal[*ui.Bitmap](nil), ui.NewSignal(image.Point{})
	var work Latest
	var own image.Image // the worker's, read once for each picture chosen
	read := -1
	ui.Effect(func() {
		version, dark := l.Version(), c.Theme().Dark
		w := drawnFor{Backdrop: settings.Backdrop{Kind: settings.BackdropPicture}, tint: l.Tint(dark), dark: dark, ratio: ratio()}
		at.into(&w.Backdrop, (*ui.Signal[float64]).Get)
		work.Do(func(wanted func() bool) {
			if read != version {
				img, err := pictures.Decode(l.Picture())
				if err != nil {
					return
				}
				own, read = pictures.Fit(img, 1000), version
			}
			bm, of := ui.NewBitmap(drawBackdrop(w, own)), own.Bounds().Size()
			c.Post(func() {
				if wanted() {
					shown.Set(bm)
					whole.Set(of)
				}
			})
		})
	})
	ui.OnCleanup(func() {
		work.Drop()
		pictures.GiveBackSoon()
	})

	move := func(dx, dy float64) { // in shares of what shows
		of := whole.Peek()
		if of.X == 0 {
			return
		}
		part := cropOf(of.X, of.Y, ui.Untrack(ratio), settings.Backdrop{Zoom: int(at.zoom.Peek())})
		at.x.Set(dragged(at.x.Peek(), dx, float64(of.X), float64(part.Dx())))
		at.y.Set(dragged(at.y.Peek(), dy, float64(of.Y), float64(part.Dy())))
		changed()
	}
	var from ui.Point
	pull := func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			from = ev.Window
		case ui.PointerMove:
			w, h := size()
			move(float64((ev.Window.X-from.X)/w), float64((ev.Window.Y-from.Y)/h))
			from = ev.Window
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		// Two around each other, for a finger may set off across or down; the one
		// that follows it is told of both ways.
		down := ui.Column().DragAxis(s.Horizontal)
		ui.Effect(func() {
			// With all of its height in sight, or before it was read, there is
			// nothing to drag up or down: the finger scrolls the page.
			of, axis := whole.Get(), s.Horizontal
			if zoom := int(at.zoom.Get()); of.X > 0 && cropOf(of.X, of.Y, ratio(), settings.Backdrop{Zoom: zoom}).Dy() < of.Y {
				axis = s.Vertical
			}
			down.DragAxis(axis)
		})
		down.OnPointer(pull).PassThrough(true).Role(ui.RoleNone).Children(func() {
			ui.ZStack().DragAxis(s.Horizontal).OnPointer(pull).OnPinch(func(p ui.Pinch) {
				at.zoom.Set(min(max((100+at.zoom.Peek())*float64(p.Scale)-100, 0), settings.MaxZoom))
				changed()
			}).Focusable().Role(ui.RoleImage).Label(l.t("settings.backdrop.place")).OnKey(func(k ui.KeyEvent) bool {
				d, ok := map[ui.Key][2]float64{ui.KeyLeft: {-0.05, 0}, ui.KeyRight: {0.05, 0}, ui.KeyUp: {0, -0.05}, ui.KeyDown: {0, 0.05}}[k.Key]
				if ok {
					move(d[0], d[1])
				}
				return ok
			}).Style(s.Radius(18), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(controlEdge), s.Background(s.Palette.Background),
				s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Text)), s.Dynamic(func() s.Attr { w, h := size(); return s.Of(s.Width(w), s.Height(h)) })).Children(func() {
				ui.Show(func() bool { return shown.Get() != nil }, func() {
					ui.Image(func() ui.ImageSource { return shown.Get() }).Fit(ui.Cover).Style(fill).PassThrough(true).AccessHidden(true)
				})
				smallWindow()
			})
		})
		ui.Text(l.t("settings.backdrop.place")).Style(metaText, l.size(sizeMeta), s.TextAlign(s.Center)).AccessHidden(true)
	})
}

// smallWindow is what stands on the background of the editor: a page of the app
// in outline, in its colors.
func smallWindow() {
	line := func(share float32, color s.Color) {
		ui.Box().Style(s.Width(s.Percent(share)), s.Height(5), s.Radius(3), s.Background(color))
	}
	ui.Column().Style(fill, s.Padding(12, 10, 10, 10), s.Gap(8)).PassThrough(true).AccessHidden(true).Children(func() {
		ui.Text("Keepin").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Box().Style(s.Width(s.Fill), s.Height(18), s.Radius(9), s.Background(s.Palette.Accent))
		ui.Column().Style(s.Width(s.Fill), Pane(), s.Radius(10), s.BorderWidth(1), s.BorderColor(hairline), s.Padding(9), s.Gap(7)).Children(func() {
			line(70, s.Palette.Text)
			line(90, s.Palette.TextMuted)
			line(50, s.Palette.TextMuted)
		})
		ui.Spacer()
		ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Radius(12), Pane(), s.BorderWidth(1), s.BorderColor(hairline), s.Align(s.Center), s.Justify(s.SpaceAround)).Children(func() {
			for i := range 4 {
				color := s.Palette.TextMuted
				if i == 0 {
					color = s.Palette.Text
				}
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color))
			}
		})
	})
}

// mixChooser chooses the color a drawn background has beside the theme's: a dot
// of each tint, in the color it gives.
func mixChooser(l Look) {
	c := ui.Current()
	order := settings.Tints() // the first, Keepin's own, is no color to mix in and stands for none
	now := func() string { return l.Settings().Backdrop.Mix }
	name := func(mix string) string {
		if mix == "" {
			return l.t("settings.backdrop.mix.none")()
		}
		return TintName(l.Lang(), mix)
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(l.t("settings.backdrop.mix")).Style(bodyText, l.size(sizeBody))
			ui.Text(func() string { return name(now()) }).Style(metaText, l.size(sizeMeta)).AccessHidden(true)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Role(ui.RoleRadioGroup).Label(l.t("settings.backdrop.mix")).Children(func() {
			for _, mix := range order {
				on := func() bool { return now() == mix }
				ui.ButtonBase().Style(pointer, s.Width(44), s.Height(44), s.Radius(22), s.Padding(0), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(2), s.BorderColor(s.Transparent),
					s.When(on, s.BorderColor(s.Palette.Text)), s.FocusVisible(s.BorderColor(s.Palette.TextMuted))).
					Role(ui.RoleRadio).Checked(on).Label(func() string { return name(mix) }).
					OnClick(func() { l.Change(func(st *settings.Settings) { st.Backdrop.Mix = mix }) }).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32), s.Radius(16), s.BorderWidth(1), s.BorderColor(controlEdge), s.Dynamic(func() s.Attr {
						dark := c.Theme().Dark
						p := drawnFor{Backdrop: settings.Backdrop{Mix: mix}, tint: l.Tint(dark), dark: dark}.paints()
						return ui.GradientFill(ui.LinearGradient{Angle: 135, From: p.own.color(), To: p.other.color()})
					}))
				})
			}
		})
	})
}

func (a rgb) color() s.Color { return s.RGB(level(a[0]), level(a[1]), level(a[2])) }
