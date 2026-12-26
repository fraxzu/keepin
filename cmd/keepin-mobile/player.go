package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	kui "keepin.my.id/desktop/internal/ui"
)

// player shows what plays inside Keepin, one at a time, a saved file or a found
// video before it is saved: in the sheet, or over the whole screen. Its fields are the window thread's.
type player struct {
	// open makes Android's player of a source. Without it, as in tests that do
	// not play, files open in the user's own player and nothing streams.
	open func(src phone.Source, told func(phone.PlayerState)) (nativePlayer, error)
	// fullScreen hides the phone's bars, and holds the screen on its side for
	// a wide video.
	fullScreen func(on, wide bool)

	now   *ui.Signal[*playback]
	whole *ui.Signal[bool]
}

func newPlayer() player {
	return player{now: ui.NewSignal[*playback](nil), whole: ui.NewSignal(false)}
}

// nativePlayer is Android's player of one file; tests replace it.
type nativePlayer interface {
	// Picture adds the element the video shows in.
	Picture()
	Play()
	Pause()
	Seek(time.Duration)
	SetMuted(bool)
	Close()
}

type phonePlayer struct{ *phone.Player }

func (p phonePlayer) Picture() { ui.WebView(p.View).Style(s.Width(s.Fill), s.Height(s.Fill)) }

// playIn has files play in w.
func (a *app) playIn(w *mygo.Window) {
	a.player.open = func(src phone.Source, told func(phone.PlayerState)) (nativePlayer, error) {
		p, err := phone.NewPlayer(w, src, told)
		if err != nil {
			return nil, err
		}
		return phonePlayer{p}, nil
	}
	a.player.fullScreen = func(on, wide bool) {
		mygo.SystemBars.SetHidden(on)
		way := mygo.OrientationAny
		if on && wide {
			way = mygo.OrientationLandscape
		}
		mygo.SetOrientations(way)
	}
}

// playback is one file playing, a kui.Playback: what the phone told of it, in
// a signal each, so that the clock alone wakes nothing but the clock.
type playback struct {
	nativePlayer
	a   *app
	row row
	// found tells that the video is not saved: it streams, and still is its
	// picture, nil without one.
	found bool
	still *ui.Bitmap

	ready, playing, ended, drawn, muted *ui.Signal[bool]
	failed                              *ui.Signal[string]
	at, length                          *ui.Signal[time.Duration]
	// shape is the video's width by its height, 0 until known.
	shape *ui.Signal[float32]
}

func (a *app) newPlayback(r row) *playback {
	return &playback{a: a, row: r,
		ready: ui.NewSignal(false), playing: ui.NewSignal(false), ended: ui.NewSignal(false), drawn: ui.NewSignal(false), muted: ui.NewSignal(false),
		failed: ui.NewSignal(""), at: ui.NewSignal(time.Duration(0)), length: ui.NewSignal(time.Duration(0)), shape: ui.NewSignal[float32](0)}
}

func (p *playback) told(st phone.PlayerState) {
	p.ready.Set(st.Ready)
	p.playing.Set(st.Playing)
	p.ended.Set(st.Ended)
	p.drawn.Set(st.Picture && st.Drawn)
	p.muted.Set(st.Muted)
	p.at.Set(st.Position)
	p.length.Set(st.Duration)
	if st.Picture && st.Width > 0 && st.Height > 0 {
		p.shape.Set(float32(st.Width) / float32(st.Height))
	}
	p.failed.Set(st.Failed)
	if st.Failed != "" {
		p.a.player.whole.Set(false) // the sheet tells why
	}
	if st.Back {
		if p.a.player.whole.Peek() {
			p.a.player.whole.Set(false)
		} else {
			p.a.sheet.close()
		}
	}
	if st.Busy {
		p.a.toast(tr("Suara sedang dipakai panggilan atau aplikasi lain. Coba lagi setelah selesai.",
			"A call or another app is using the sound. Try again when it is done."), "", nil)
	}
}

func (p *playback) Ready() bool             { return p.ready.Get() }
func (p *playback) IsPlaying() bool         { return p.playing.Get() }
func (p *playback) Ended() bool             { return p.ended.Get() }
func (p *playback) Position() time.Duration { return p.at.Get() }
func (p *playback) Duration() time.Duration { return p.length.Get() }
func (p *playback) Muted() bool             { return p.muted.Get() }

// playError is a code of phone.PlayerState.Failed.
type playError string

func (e playError) Error() string { return "keepin: player: " + string(e) }

func (p *playback) Err() error {
	if code := p.failed.Get(); code != "" {
		return playError(code)
	}
	return nil
}

// Seek shows where the finger is at once, before the phone gets there.
func (p *playback) Seek(to time.Duration) {
	p.at.Set(to)
	p.nativePlayer.Seek(to)
}

var black = s.Hex("#000000")

// Picture shows the video, and the file's saved picture until its first frame
// is there. Sound keeps that picture.
func (p *playback) Picture() {
	// No background here or around it: the hole for Android's view, itself
	// black, would only take the paint away again, with each frame.
	ui.ZStack().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		p.nativePlayer.Picture()
		// MyGo rounds the hole for Android's view up to whole pixels and the
		// view down: without these the window shows through at the edge.
		ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(1), s.Background(black))
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(black))
		ui.Show(func() bool { return !p.drawn.Get() }, p.cover)
	})
}

// picture is the still that stands for the video until it shows.
func (p *playback) picture() *ui.Bitmap {
	if p.found {
		return p.still
	}
	return p.a.pictures.get(p.row.Key, p.a.media(p.row))
}

// cover is that picture, or what kind of file it is.
func (p *playback) cover() {
	whole := s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill))
	ui.ZStack().Style(whole, s.Background(black)).AccessHidden(true).Children(func() {
		ui.Show(func() bool { return p.picture() != nil }, func() {
			ui.Image(func() ui.ImageSource { return p.picture() }).Fit(ui.Contain).Style(whole)
		}, func() {
			ui.Column().Style(whole, s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Hex("#A8A29A"))).Children(func() { glyph(rowIcon(p.row), 40) })
		})
	})
}

// aspect is the shape of the stage: the video's, or until it is known that of
// its picture, so that the sheet does not jump.
func (p *playback) aspect() float32 {
	if shape := p.shape.Get(); shape > 0 {
		return shape
	}
	if bm := p.picture(); bm != nil {
		if w, h := bm.Size(); w > 0 && h > 0 {
			return float32(w) / float32(h)
		}
	}
	return 16.0 / 9
}

// saved is the row of a finished job's file.
func (a *app) saved(j jobs.Job) row {
	name := filepath.Base(j.Path)
	for _, r := range a.files.Peek() {
		if r.Name == name {
			return r
		}
	}
	return row{Entry: history.Entry{Key: j.Key, Title: j.Title, Ext: strings.ToLower(filepath.Ext(name))}, Name: name}
}

// playHere plays a saved file inside Keepin. Only what lies in Keepin's own
// folder does.
func (a *app) playHere(r row) {
	if a.player.open == nil {
		a.play(r)
		return
	}
	if f, err := os.Stat(a.path(r)); err != nil || !f.Mode().IsRegular() {
		a.toast(tr("File ini sudah tidak ada di Keepin.", "This file is no longer in Keepin."), "", nil)
		return
	}
	if !a.startPlaying(a.newPlayback(r), phone.Source{Path: a.path(r)}) {
		a.play(r)
	}
}

// startPlaying shows p, which plays src, and reports whether it could.
func (a *app) startPlaying(p *playback, src phone.Source) bool {
	a.stopPlaying(a.player.now.Peek())
	native, err := a.player.open(src, p.told)
	if err != nil {
		log.Printf("keepin: player: %v", err)
		return false
	}
	p.nativePlayer = native
	a.player.now.Set(p)
	a.sheet.show(p.row.Title, func() { a.playerSheet(p) })
	p.Play()
	return true
}

// watchable is where the found video can be watched before it is saved, with
// no Address for one that must be saved first.
func (a *app) watchable(r *engine.Lookup) phone.Source {
	address, header := planner.Watch(r.Media, r.Options)
	// What opens a file stays with Keepin: a player hands its header on to
	// wherever the server sends it.
	if a.player.open == nil || !strings.HasPrefix(address, "https://") || header.Get("Cookie") != "" || header.Get("Authorization") != "" {
		return phone.Source{}
	}
	src := phone.Source{Address: address, Header: map[string]string{}}
	for name := range header {
		src.Header[name] = header.Get(name)
	}
	return src
}

// watch streams the found video.
func (a *app) watch(r *engine.Lookup) {
	src := a.watchable(r)
	if src.Address == "" {
		return
	}
	m := r.Media
	p := a.newPlayback(row{Entry: history.Entry{Title: m.Title, Author: m.Author, Platform: m.Platform}})
	p.found, p.still = true, a.thumb.Peek()
	if !a.startPlaying(p, src) {
		a.toast(i18n.T(lang(), "preview.watch.failed"), "", nil)
	}
}

// stopPlaying ends p, if it is what plays.
func (a *app) stopPlaying(p *playback) {
	if p == nil || a.player.now.Peek() != p {
		return
	}
	a.player.whole.Set(false)
	a.player.now.Set(nil)
	p.Close()
}

func (a *app) playerSheet(p *playback) {
	c := ui.Current()
	// Taken away by any way out, the file stops: at once as the sheet begins
	// to go, and when something else takes its place in it.
	ui.Watch(a.sheet.open.Get, func(on, _ bool) {
		if !on {
			a.stopPlaying(p)
		}
	})
	ui.OnCleanup(func() { a.stopPlaying(p) })
	here := func() bool { return a.player.now.Get() == p }
	fails := func() bool { return p.failed.Get() != "" }
	ui.ZStack().Style(s.Width(s.Fill), s.Radius(16), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		window := c.Size().Get()
		wide := min(window.Width, maxWidth) - 2*gutter
		// Room for the words and buttons below.
		tall := window.Height * 0.52
		if window.Width > window.Height {
			tall = window.Height * 0.4
		}
		return s.Height(max(min(wide/p.aspect(), tall), 130))
	})).Children(func() {
		ui.Show(func() bool { return here() && !a.player.whole.Get() && !fails() }, func() {
			kui.PlayerStage(p, playerWords(), true, false, func() { a.player.whole.Set(true) })
		}, p.cover)
	})
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 6, 2, 6), s.Gap(4)).Children(func() {
		ui.Text(p.row.Title).Style(font(16), s.FontWeight(s.Semibold), s.LineHeight(1.3), s.MaxLines(2), s.Ellipsis("…")).Role(ui.RoleHeading).Level(2)
		var facts []string
		weight := ""
		if p.row.Size > 0 { // not told of a video that streams
			weight = size(p.row.Size)
		}
		for _, f := range []string{p.row.origin(), p.row.Format, weight} {
			if f != "" {
				facts = append(facts, f)
			}
		}
		ui.Text(strings.Join(facts, " · ")).Style(mutedText())
	})
	ui.Show(fails, func() {
		banner("warning", kui.IconAlert, func() string { return p.why() })
	})
	ui.DynamicOn(fails, func(failed bool) {
		kind := "secondary"
		if failed {
			kind = "primary"
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.PaddingTop(6)).Children(func() {
			button("ghost", nil, i18n.T(lang(), "preview.close"), a.sheet.close).Style(s.Grow(1))
			if p.found {
				return
			}
			button(kind, iconPlay, i18n.T(lang(), "preview.play.other"), func() {
				if here() {
					p.Pause()
				}
				a.play(p.row)
			}).Style(s.Grow(1))
		})
	})
}

// why tells why the file does not play here.
func (p *playback) why() string {
	code := p.failed.Get()
	if p.found {
		return i18n.T(lang(), "preview.watch.failed")
	}
	switch {
	case code == phone.PlayMissing:
		return tr("File ini sudah tidak ada di Keepin.", "This file is no longer in Keepin.")
	case code == phone.PlayPicture:
		return tr("HP ini hanya bisa memutar suara file ini, gambarnya tidak. Biasanya karena HP tidak punya dekoder H.265 atau AV1. File tetap tersimpan. Coba aplikasi lain, misalnya VLC.",
			"This phone can play only the sound of this file, not its picture. It usually lacks the H.265 or AV1 decoder. The file is still saved. Try another app, such as VLC.")
	case code == phone.PlayDecode && !p.row.audio():
		return tr("HP ini tidak bisa memutar file ini. Biasanya karena HP tidak punya dekoder H.265 atau AV1. File tetap tersimpan. Coba aplikasi lain, misalnya VLC.",
			"This phone cannot play this file. It usually lacks the H.265 or AV1 decoder. The file is still saved. Try another app, such as VLC.")
	}
	return tr("File ini tidak bisa diputar di Keepin. File tetap tersimpan. Coba aplikasi lain.", "This file cannot be played in Keepin. It is still saved. Try another app.")
}

// wholePlayer shows what plays over the whole screen. Android's back puts it
// back into the sheet, where it goes on.
func (a *app) wholePlayer() {
	ui.DialogBase(a.player.whole, func(back, panel ui.Element) {
		back.Style(s.Background(black))
		panel.Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(black)).Label(i18n.T(lang(), "preview.whole"))
		p := a.player.now.Peek()
		if p == nil {
			return
		}
		if full := a.player.fullScreen; full != nil {
			full(true, p.shape.Peek() > 1)
			ui.OnCleanup(func() { full(false, false) })
		}
		kui.PlayerStage(p, playerWords(), true, true, func() { a.player.whole.Set(false) })
	})
}

func playerWords() kui.PlayerWords {
	word := func(key string) func() string { return func() string { return i18n.T(lang(), key) } }
	return kui.PlayerWords{Play: word("preview.play"), Pause: word("player.pause"), Position: word("player.position"),
		Mute: word("player.mute"), Unmute: word("player.unmute"), Full: word("player.full"), Small: word("player.small"),
		Controls: func() string { return tr("Tampilkan kontrol", "Show the controls") }}
}
