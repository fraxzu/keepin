package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
)

// Playback is a saved video or sound that plays inside Keepin. What it
// reports is reactive: a binding that reads it follows it. Its methods are
// called on the window's thread.
type Playback interface {
	// Picture adds the element that shows the video.
	Picture()
	Ready() bool
	IsPlaying() bool
	Ended() bool
	Err() error
	Position() time.Duration
	Duration() time.Duration
	Play()
	Pause()
	Seek(time.Duration)
	Muted() bool
	SetMuted(bool)
	Close()
}

// PlayerWords are the player's labels in the language shown.
type PlayerWords struct {
	Play, Pause, Position, Mute, Unmute, Full, Small func() string
	// Controls brings the bar back where fingers use it (touch).
	Controls func() string
}

var (
	iconPause  = icon(`<path d="M8 5v14"/><path d="M16 5v14"/>`)
	iconSound  = icon(`<path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z"/><path d="M15.5 9a4 4 0 0 1 0 6"/><path d="M18 6.5a7.8 7.8 0 0 1 0 11"/>`)
	iconSilent = icon(`<path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z"/><path d="m16 9.5 5 5"/><path d="m21 9.5-5 5"/>`)
	iconFull   = icon(`<path d="M4 9V4h5"/><path d="M15 4h5v5"/><path d="M20 15v5h-5"/><path d="M9 20H4v-5"/>`)
	iconSmall  = icon(`<path d="M9 4v5H4"/><path d="M20 9h-5V4"/><path d="M15 20v-5h5"/><path d="M4 15h5v5"/>`)
)

// The player's parts lie on a picture of any color: light on dark in both
// themes.
var (
	playerInk   = s.Hex("#FFFFFF")
	playerDark  = s.RGBA(20, 18, 14, 0.82)
	playerTrack = s.RGBA(255, 255, 255, 0.32)
)

// skip is how far the arrow keys move a video.
const skip = 5 * time.Second

// PlayerStage shows p with its bar over it. full opens the player over the
// whole window, or puts it back when it is; nil offers neither.
func PlayerStage(p Playback, w PlayerWords, touch bool, whole bool, full func()) {
	toggle := func() {
		if p.IsPlaying() {
			p.Pause()
		} else {
			p.Play()
		}
	}
	ctx := ui.Current()
	// Over the whole window the bar goes while the video plays, and comes
	// back with the pointer.
	shown := ui.NewSignal(true)
	cancel := func() {}
	rest := func() {
		cancel()
		cancel = func() {}
		if whole {
			cancel = ctx.After(3*time.Second, func() { shown.Set(false) })
		}
	}
	stir := func() {
		shown.Set(true)
		rest()
	}
	ui.OnCleanup(func() { cancel() })
	rest()
	visible := func() bool { return !whole || shown.Get() || !p.IsPlaying() }
	// A pointer that moves brings the bar back before it can press it, and a
	// screen reader goes on finding it. A finger gives no such warning.
	kept := func() bool { return !touch || visible() }
	keys := func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeySpace:
			if k.Repeat {
				return true
			}
			toggle()
		case ui.KeyLeft:
			p.Seek(max(p.Position()-skip, 0))
		case ui.KeyRight:
			p.Seek(min(p.Position()+skip, p.Duration()))
		default:
			return false
		}
		stir()
		return true
	}
	// Heard here, a pointer over the bar keeps it too.
	ui.ZStack().Style(fill).OnKey(keys).OnPointerMove(func(x, y float32) {
		if !touch {
			stir()
		}
	}).Children(func() {
		p.Picture()
		// A press on the picture itself. The bar is the way with a keyboard
		// and a screen reader.
		press := ui.Box().Style(fill, s.Position(s.Absolute), s.Left(0), s.Top(0)).AccessHidden(kept)
		if touch {
			press.Role(ui.RoleButton).Label(w.Controls)
		}
		press.OnClick(func() {
			if touch && whole && !visible() {
				stir()
				return
			}
			toggle()
			stir()
		})
		ui.Show(func() bool { return !p.Ready() && p.Err() == nil }, func() {
			ui.Column().Style(fill, s.Position(s.Absolute), s.Left(0), s.Top(0), s.Align(s.Center), s.Justify(s.Center), s.TextColor(playerInk)).Children(func() {
				ui.Spinner().Style(s.Width(26), s.Height(26))
			})
		})
		ui.Show(kept, func() {
			edge := float32(10)
			if whole {
				edge = 20
			}
			at := s.Of(s.Left(edge), s.Right(edge), s.Bottom(edge))
			if touch && whole {
				// Clear of a phone's cutout and of the bars it draws itself.
				at = s.Dynamic(func() s.Attr {
					in := ctx.SafeArea().Get()
					return s.Of(s.Left(edge/2+in.Left), s.Right(edge/2+in.Right), s.Bottom(edge+in.Bottom))
				})
			}
			ui.Row().Style(s.Position(s.Absolute), at, s.Justify(s.Center),
				s.When(func() bool { return !visible() }, s.Opacity(0))).Children(func() {
				playerBar(p, w, touch, whole, toggle, stir, full)
			})
		})
	})
}

// dim reports a color that would not show on the bar: the accents of the
// light theme.
func dim(c s.Color) bool {
	return 0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B) < 140
}

func playerBar(p Playback, w PlayerWords, touch, whole bool, toggle, stir, full func()) {
	size := float32(38)
	if touch {
		size = 44
	}
	press := func(ic func() *ui.SVG, label func() string, do func()) {
		ui.ButtonBase().Style(pointer, s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(pillRadius), s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(playerInk), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.14))), s.Pressed(s.Background(s.RGBA(255, 255, 255, 0.22)))).
			Label(label).OnClick(func() { do(); stir() }).OnKey(func(k ui.KeyEvent) bool {
			// Before the stage takes Space for its own.
			if k.Key != ui.KeySpace || k.Mods != 0 {
				return false
			}
			if !k.Repeat {
				do()
				stir()
			}
			return true
		}).Children(func() {
			ui.Icon(ic).Style(s.Width(20), s.Height(20))
		})
	}
	length := func() float64 { return max(p.Duration().Seconds(), 0.001) }
	at := ui.NewSignal(0.0)
	ui.Effect(func() { at.Set(min(p.Position().Seconds(), length())) })
	bar := ui.Row()
	// On a narrow phone the clock gives its half to the slider.
	narrow := ui.NewMemo(func() bool {
		clock := 2*len(i18n.Clock(p.Duration())) + 3
		room := bar.Size().Get().Width
		return touch && room > 0 && room < float32(216+7*clock)
	})
	bar.Style(s.Width(s.Fill), s.MaxWidth(900), s.Padding(3, 6), s.Gap(6), s.Align(s.Center), s.Radius(pillRadius), s.Background(playerDark), s.TextColor(playerInk)).Children(func() {
		press(func() *ui.SVG {
			if p.IsPlaying() {
				return iconPause
			}
			return iconPlay
		}, func() string {
			if p.IsPlaying() {
				return w.Pause()
			}
			return w.Play()
		}, toggle)
		line := ui.SliderBase(at, 0, length, ui.SliderOptions{Step: 0.1, LargeStep: 10}).
			Style(pointer, s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(40), s.Height(size), s.Radius(8)).Label(w.Position).
			OnKey(func(k ui.KeyEvent) bool {
				// A step of the slider would be a blink of the video.
				switch {
				case k.Mods != 0:
				case k.Key == ui.KeyLeft:
					p.Seek(max(p.Position()-skip, 0))
					return true
				case k.Key == ui.KeyRight:
					p.Seek(min(p.Position()+skip, p.Duration()))
					return true
				}
				return false
			}).
			OnChange(func() {
				p.Seek(time.Duration(at.Peek() * float64(time.Second)))
				stir()
			})
		if touch && !whole {
			line.DragAxis(s.Horizontal) // the phone's sheet around it follows a finger as well
		}
		line.Draw(func(pt *ui.Painter, r ui.Rect) {
			const knob, thick = 14, 4
			f := float32(min(max(at.Peek()/ui.Untrack(length), 0), 1))
			y, x := r.Y+r.H/2, r.X+(r.W-knob)*f
			accent := pt.Theme().Resolve(s.Palette.Accent)
			if dim(accent) {
				accent = playerInk
			}
			pt.Fill(ui.Rect{X: r.X, Y: y - thick/2, W: r.W, H: thick}, playerTrack, thick/2)
			pt.Fill(ui.Rect{X: r.X, Y: y - thick/2, W: x - r.X + knob/2, H: thick}, accent, thick/2)
			disc(pt, x+knob/2, y, knob, accent)
		})
		ui.Effect(func() { at.Get(); length(); line.Repaint() })
		ui.Text(func() string {
			now := i18n.Clock(time.Duration(at.Get() * float64(time.Second)))
			if narrow.Get() {
				return now
			}
			return now + " / " + i18n.Clock(p.Duration())
		}).Style(numText, s.TextColor(playerInk), s.NoShrink(true), s.PaddingX(4))
		press(func() *ui.SVG {
			if p.Muted() {
				return iconSilent
			}
			return iconSound
		}, func() string {
			if p.Muted() {
				return w.Unmute()
			}
			return w.Mute()
		}, func() { p.SetMuted(!p.Muted()) })
		if full != nil {
			if whole {
				press(func() *ui.SVG { return iconSmall }, w.Small, full)
			} else {
				press(func() *ui.SVG { return iconFull }, w.Full, full)
			}
		}
	})
}

// systemVideo is a Playback by the system's own player, as MyGo gives it on
// computers.
type systemVideo struct {
	*ui.VideoPlayer
	muted *ui.Signal[bool]
}

// SystemPlayback plays v.
func SystemPlayback(v *ui.VideoPlayer) Playback {
	return systemVideo{v, ui.NewSignal(v.Muted())}
}

func (v systemVideo) Picture()    { ui.Video(v.VideoPlayer).Fit(ui.Contain).Style(fill) }
func (v systemVideo) Muted() bool { return v.muted.Get() }

// SetMuted turns the volume down: MyGo takes a video muted by its own flag for
// a background, which stands still where Windows' animations are off.
func (v systemVideo) SetMuted(on bool) {
	volume := 1.0
	if on {
		volume = 0
	}
	v.VideoPlayer.SetVolume(volume)
	v.muted.Set(on)
}

// systemSound is a file without a picture. MyGo tells of a video's clock as
// its pictures come, so here the clock is read a few times a second.
type systemSound struct {
	systemVideo
	post    func(func())
	playing *ui.Signal[bool]
	at      *ui.Signal[time.Duration]
	length  *ui.Signal[time.Duration]
	turn    int
	// done tells that the sound came to its end by itself: moved back from
	// there it goes on.
	done bool
}

// SystemSound plays the sound in v. post runs a function on the window's
// thread.
func SystemSound(v *ui.VideoPlayer, post func(func())) Playback {
	return &systemSound{systemVideo: systemVideo{v, ui.NewSignal(v.Muted())}, post: post, playing: ui.NewSignal(false),
		at: ui.NewSignal(time.Duration(0)), length: ui.NewSignal(time.Duration(0))}
}

func (v *systemSound) follow() {
	v.turn++
	turn := v.turn
	var tick func()
	tick = func() {
		if v.turn != turn {
			return
		}
		length := ui.Untrack(v.VideoPlayer.Duration)
		at := ui.Untrack(v.VideoPlayer.Position)
		v.length.Set(length)
		v.at.Set(at)
		if ui.Untrack(v.VideoPlayer.Err) != nil {
			v.playing.Set(false)
			return
		}
		if length > 0 && at >= length || ui.Untrack(v.VideoPlayer.Ended) {
			v.done = true
			v.playing.Set(false)
			return
		}
		time.AfterFunc(200*time.Millisecond, func() { v.post(tick) })
	}
	tick()
}

func (v *systemSound) Ready() bool             { return true }
func (v *systemSound) IsPlaying() bool         { return v.playing.Get() }
func (v *systemSound) Position() time.Duration { return v.at.Get() }
func (v *systemSound) Duration() time.Duration { return v.length.Get() }

func (v *systemSound) Play() {
	if v.done {
		v.done = false
		v.VideoPlayer.Seek(0)
	}
	v.VideoPlayer.Play()
	v.playing.Set(true)
	v.follow()
}

func (v *systemSound) Pause() {
	v.turn++
	v.done = false
	v.VideoPlayer.Pause()
	v.playing.Set(false)
}

func (v *systemSound) Seek(to time.Duration) {
	v.VideoPlayer.Seek(to)
	v.at.Set(to)
	if v.done && to < v.length.Peek() {
		v.done = false
		v.VideoPlayer.Play()
		v.playing.Set(true)
		v.follow()
	}
}

func (v *systemSound) Close() {
	v.turn++
	v.VideoPlayer.Close()
}
