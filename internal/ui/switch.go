package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// toggle is MyGo's switch but for its knob, which there is always white: on a
// color of one's own as light as white it could not be seen.
func toggle(on *ui.Signal[bool]) ui.Element {
	const w, h, in, d = 36, 20, 2, 16
	at := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 140 * time.Millisecond})
	el := ui.SwitchBase(on).Style(pointer, s.Width(w), s.Height(h), s.Radius(h/2), s.NoShrink(true))
	el.Children(func() {
		var track ui.Element
		track = ui.Box().Style(s.Width(w), s.Height(h)).PassThrough(true).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
			t, pos := p.Theme(), at.Peek()
			p.Fill(r, t.Border.Mix(t.Text, 0.15).Mix(t.Accent, pos), h/2)
			face := s.RGB(255, 255, 255)
			if int(t.Accent.R)+int(t.Accent.G)+int(t.Accent.B) > 690 {
				face = face.Mix(t.AccentText, pos)
			}
			knob := ui.Rect{X: r.X + in + pos*(r.W-r.H), Y: r.Y + in, W: d, H: d}
			p.Shadow(knob, d/2, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.25))
			p.Fill(knob, face, d/2)
		})
		ui.Effect(func() { at.Get(); track.Repaint() })
	})
	return el
}
