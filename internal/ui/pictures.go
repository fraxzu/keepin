package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/piccheck"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/settings"
)

// Pictures keeps a small picture of each video of the queue and the
// history, by the job's key: pictures.Store. Its methods read and write
// files and run off the window's thread.
type Pictures interface {
	Get(key string) []byte
	Keep(keys map[string]bool)
	Remove(key string)
	OnChange(fn func(key string))
}

// shownPictures is how many decoded pictures stay in memory, more only
// while more are on the screen's list, and pictureSide their longer side:
// what a card of the gallery shows.
const (
	shownPictures = 60
	pictureSide   = 640
)

// Layouts of the queue and the history (settings.Layout).
var layoutOrder = []string{settings.LayoutCalm, settings.LayoutCompact, settings.LayoutGallery}

// watchPictures hears of new pictures and drops those of nothing kept.
func (m *Model) watchPictures() {
	if m.d.Pictures == nil {
		return
	}
	c := m.ctx
	m.d.Pictures.OnChange(func(key string) {
		c.Post(func() {
			if sig := m.pics[key]; sig != nil {
				m.loadPicture(key, sig)
			}
			m.jobTints.Renew(key)
		})
	})
	m.picKeys = m.pictureKeys()
	// A queue or history that could not be read would look empty.
	if m.d.HistoryErr == nil && m.d.QueueErr == nil {
		keys := m.picKeys
		go m.d.Pictures.Keep(keys)
	}
}

// followPictures decides the colors that show: the chosen tint, or with
// the setting on those of the picture of the video found or downloading.
func (m *Model) followPictures() {
	m.jobTints = NewPictureTints(func(key string, got func([]byte)) {
		if m.d.Pictures != nil {
			go func() { got(m.d.Pictures.Get(key)) }()
		}
	}, m.ctx.Post)
	shown := func(chosen func() string) *ui.Memo[string] {
		return ui.NewMemo(func() string {
			if !m.follow.Get() {
				return chosen()
			}
			found := ""
			if m.state.Get() == lkResult { // several links pasted put the video away
				found = m.foundTint.Get()
			}
			return m.jobTints.Tint(chosen(), found, m.jobs.Get())
		})
	}
	m.shownTint = shown(m.tint.Get)
	m.shownDark = shown(func() string { return m.look().DarkTint() })
}

// pictureKeys are the keys of the queue's jobs and the history's entries.
func (m *Model) pictureKeys() map[string]bool {
	keys := map[string]bool{}
	for _, j := range m.jobs.Peek() {
		keys[j.Key] = true
	}
	for _, e := range m.hist.Peek() {
		keys[e.Key] = true
	}
	return keys
}

// tidyPictures removes the pictures of what left both the queue and the
// history.
func (m *Model) tidyPictures() {
	if m.d.Pictures == nil || m.picKeys == nil {
		return
	}
	now := m.pictureKeys()
	var gone []string
	for k := range m.picKeys {
		if !now[k] {
			gone = append(gone, k)
			delete(m.pics, k)
		}
	}
	m.picKeys = now
	if len(gone) > 0 {
		m.picOrder = slices.DeleteFunc(m.picOrder, func(k string) bool { return m.pics[k] == nil })
		go func() {
			for _, k := range gone {
				m.d.Pictures.Remove(k)
			}
		}()
	}
}

// picture returns the picture of key, nil while there is none; a binding
// that calls it follows it. The file is read off the window's thread.
func (m *Model) picture(key string) *ui.Bitmap {
	if m.d.Pictures == nil || key == "" {
		return nil
	}
	sig := m.pics[key]
	if sig == nil {
		sig = ui.NewSignal[*ui.Bitmap](nil)
		m.pics[key] = sig
		m.picOrder = append(m.picOrder, key)
		m.trimPictures()
		m.loadPicture(key, sig)
	}
	return sig.Get()
}

// holdPicture keeps the picture key names in memory while what calls it
// shows: put away, a row of the queue would read it again at once, and put
// away another's, with every number that moves.
func (m *Model) holdPicture(key func() string) {
	ui.Effect(func() {
		k := key()
		m.picUses[k]++
		ui.OnCleanup(func() {
			if m.picUses[k]--; m.picUses[k] <= 0 {
				delete(m.picUses, k)
			}
			m.trimPictures()
		})
	})
}

// trimPictures puts away the oldest pictures nothing shows, down to
// shownPictures.
func (m *Model) trimPictures() {
	for i := 0; i < len(m.picOrder) && len(m.picOrder) > shownPictures; {
		k := m.picOrder[i]
		if m.picUses[k] > 0 {
			i++
			continue
		}
		delete(m.pics, k)
		m.picOrder = slices.Delete(m.picOrder, i, i+1)
	}
}

func (m *Model) loadPicture(key string, sig *ui.Signal[*ui.Bitmap]) {
	c := m.ctx
	go func() {
		data := m.d.Pictures.Get(key)
		if data == nil {
			return
		}
		if bm, err := ui.DecodeBitmapScaled(data, pictureSide); err == nil {
			c.Post(func() { sig.Set(bm) })
		}
	}()
}

// cardWidth is the least width of a card of the gallery.
const cardWidth = 210

// cardThumb is a picture across the top of a card.
var cardThumb = []s.Attr{s.Width(s.Fill), s.AspectRatio(16.0 / 9), s.Radius(0)}

// rowThumb is a picture in front of a row, smaller in the compact layout.
func rowThumb(m *Model) []s.Attr {
	return []s.Attr{s.Width(rowPad(m, 96, 56)), s.Height(rowPad(m, 54, 32)), s.Radius(rowPad(m, 10, 6))}
}

// rowPad gives a measure of the calm rows, or of the compact ones.
func rowPad(m *Model, calm, compact float64) func() float64 {
	return func() float64 {
		if m.layout.Get() == settings.LayoutCompact {
			return compact
		}
		return calm
	}
}

// removeButton takes a row or a card off its list: a cross, which its
// tooltip explains and its label names, as the words would push the other
// buttons onto a line of their own.
func removeButton(remove func()) ui.Element {
	b := ui.ButtonBase().OnClick(remove).Style(ghostPill, smallPill, s.PaddingX(10))
	b.Children(func() { ui.Icon(iconClose).Style(s.Width(18), s.Height(18)) })
	return b
}

// tile is a card of the gallery.
func tile() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Radius(16), s.BorderWidth(1), s.BorderColor(hairline),
		Pane(), s.Overflow(s.Clip))
}

// thumb is a video's picture as a button that opens its preview. Without a
// picture it shows what kind of file it is.
func thumb(m *Model, key, title func() string, audio func() bool, size ...s.Attr) ui.Element {
	b := ui.ButtonBase().OnClick(func() { m.openPreview(key()) }).
		Label(m.tf("preview.of", func() []any { return []any{title()} })).Tooltip(m.t("preview.open"))
	b.Style(append([]s.Attr{pointer, s.Background(neutralBg()), s.Overflow(s.Clip), s.NoShrink(true), s.Padding(0),
		s.Hover(s.Opacity(0.86))}, size...)...)
	b.Children(func() { cover(m, key, audio, ui.Cover) })
	return b
}

// cover is the picture itself, or its stand-in.
func cover(m *Model, key func() string, audio func() bool, fit ui.Fit) {
	k := ui.NewMemo(key).Get // the same as the job's numbers move
	m.holdPicture(k)
	ui.Show(func() bool { return m.picture(k()) != nil }, func() {
		ui.Image(func() ui.ImageSource { return m.picture(k()) }).Fit(fit).Style(fill)
	}, func() {
		ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(audio, func() {
				ui.Icon(iconMusic).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
			}, func() {
				ui.Icon(func() *ui.SVG {
					if m.photosOf(k()) {
						return iconPhoto
					}
					return iconPlay
				}).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// audioFile reports a saved or chosen format without a picture of its own.
func audioFile(j jobs.Job) bool { return j.HasOption && j.Option.Kind == planner.Audio }

// audioEntry reports an entry whose file is sound alone.
func audioEntry(e history.Entry) bool {
	ext := strings.ToLower(filepath.Ext(e.Path))
	return ext == ".m4a" || ext == ".mp3" || ext == ".webm" // Opus
}

// shown is what the preview says of a job or a history entry.
type shown struct {
	title, line string
	paths       []string // none until it is saved
	audio       bool
	job         int // 0 for a history entry
}

func (m *Model) shownOf(key string) (shown, bool) {
	l := m.lang.Get()
	for _, j := range m.jobs.Get() {
		if j.Key == key {
			parts := []string{link.Platform(j.Platform).Name(), j.Author, m.jobLine(j)}
			if j.State == jobs.Done && j.Size > 0 {
				parts = append(parts, i18n.Size(l, j.Size))
			}
			return shown{title: jobName(j), line: joined(parts), paths: j.Files(), audio: audioFile(j), job: j.ID}, true
		}
	}
	for _, e := range m.hist.Get() {
		if e.Key == key {
			parts := []string{link.Platform(e.Platform).Name(), e.Author, e.Format, i18n.Size(l, e.Size)}
			return shown{title: e.Title, line: joined(parts), paths: e.Paths(), audio: audioEntry(e)}, true
		}
	}
	return shown{}, false
}

// file is the one of its files the preview shows, "" until it is saved.
func (v shown) file(page int) string {
	if len(v.paths) == 0 {
		return ""
	}
	return v.paths[min(page, len(v.paths)-1)]
}

func joined(parts []string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// previewDialog shows a video's picture large, what is known of it and, once
// it is saved, the way to play it (PRD 5.4). Escape and a press outside
// close it.
func previewDialog(m *Model) {
	ui.DialogFor(m.preview, func(key string, panel ui.Element) {
		get := func() shown { v, _ := m.shownOf(key); return v }
		file := ui.NewMemo(func() string { return get().file(m.page.Get()) }).Get
		saved := func() bool { p := file(); return p != "" && m.exists(p) }
		// The clip of a live photo plays, its picture shows.
		photo := func() bool { return piccheck.Named(file()) }
		ui.Effect(func() {
			p := file()
			ui.Untrack(func() bool {
				m.stopPlayback()
				m.playErr.Set(false)
				if !piccheck.Named(p) {
					p = ""
				}
				m.showStill(p)
				return true
			})
		})
		panel.Style(s.Width(s.Fill), s.MaxWidth(620), s.Gap(14), s.Padding(20)).
			Label(m.tf("preview.of", func() []any { return []any{get().title} }))
		// Taken away, by any way out, the player stops.
		ui.OnCleanup(m.stopPlayback)
		ui.OnCleanup(func() { m.showStill("") }) // a large picture takes memory
		playable := func() bool { return saved() && m.d.Playback != nil && !photo() }
		ui.ZStack().Style(s.Width(s.Fill), s.Height(320), s.Radius(imageRadius), s.Background(neutralBg()), s.Overflow(s.Clip)).
			Children(func() {
				ui.Show(func() bool { return m.still.Get().bm != nil }, func() {
					ui.Image(func() ui.ImageSource { return m.still.Get().bm }).Fit(ui.Contain).Style(fill).
						Label(func() string { return get().title })
				})
				ui.Show(func() bool { return m.still.Get().bm == nil && (m.playing.Get() == nil || get().audio) }, func() {
					cover(m, func() string { return key }, func() bool { return get().audio }, ui.Contain)
				})
				ui.Show(func() bool { return playable() && m.playing.Get() == nil }, func() {
					// The row below holds the same button by name.
					PlayButton(nil, func() { m.startPlayback(file()) }).AccessHidden(true)
				})
				ui.Dynamic(func() {
					if p := m.playing.Get(); p != nil && !m.whole.Get() {
						ui.ZStack().Style(fill, s.Position(s.Absolute), s.Left(0), s.Top(0)).Children(func() {
							PlayerStage(p, m.playerWords(), false, false, func() { m.setWhole(true) })
						})
					}
				})
			})
		filePager(m, func() int { return len(get().paths) })
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(func() string { return get().title }).Style(subText, s.MaxLines(2), s.Ellipsis("…")).
				Role(ui.RoleHeading).Level(2)
			ui.Text(func() string { return get().line }).Style(numText, s.MaxLines(2))
			ui.Show(func() bool { return file() != "" && !saved() }, func() {
				ui.Text(m.t("history.missing")).Style(metaText)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			button("ghost", nil, m.t("preview.close"), func() { m.preview.Set("") }).Style(smallPill)
			ui.Show(saved, func() {
				button("secondary", iconFolder, m.t("job.open"), func() { m.reveal(file()) }).Style(smallPill)
			})
			ui.Show(func() bool { return saved() && m.d.Play != nil }, func() {
				if m.d.Playback == nil && !photo() {
					button("primary", iconPlay, m.t("preview.play"), func() { m.play(file()) }).Style(smallPill)
					return
				}
				button("secondary", nil, m.t("preview.play.other"), func() {
					if p := m.playing.Peek(); p != nil {
						p.Pause()
					}
					m.play(file())
				}).Style(smallPill)
			})
			ui.Show(func() bool { return playable() && m.playing.Get() == nil }, func() {
				button("primary", iconPlay, m.t("preview.play"), func() { m.startPlayback(file()) }).Style(smallPill)
			})
		})
		ui.Show(func() bool { return m.playErr.Get() }, func() {
			ui.Text(m.t("preview.play.failed")).Style(metaText)
		})
		ui.Show(m.stillErr.Get, func() {
			ui.Text(m.t("preview.picture.failed")).Style(metaText)
		})
		// What the system has no decoder for, such as H.265, plays elsewhere.
		ui.Show(func() bool { p := m.playing.Get(); return p != nil && p.Err() != nil }, func() {
			why := "preview.play.nodecoder"
			if m.d.Linux {
				why = "preview.play.gstreamer"
			}
			ui.Text(m.t(why)).Style(metaText).Role(ui.RoleAlert)
		})
	})
	wholePlayer(m)
}

// PlayButton covers a picture and shows the play mark on it. Without a label
// it is for the pointer alone, beside a button that has one.
func PlayButton(label func() string, press func()) ui.Element {
	b := ui.Box()
	if label != nil {
		b = ui.ButtonBase().Label(label)
	}
	b.Style(pointer, fill, s.Position(s.Absolute), s.Left(0), s.Top(0), s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
		s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(imageRadius))).OnClick(press)
	return b.Children(func() {
		ui.Column().Style(s.Width(56), s.Height(56), s.Radius(28), s.Align(s.Center), s.Justify(s.Center), s.Background(playerDark), s.TextColor(playerInk)).Children(func() {
			ui.Icon(iconPlay).Style(s.Width(24), s.Height(24))
		})
	})
}

// watchable is the address at which the found video can be watched before
// it is saved, "" for none.
func (m *Model) watchable() string {
	lk := m.result.Get()
	if lk == nil || m.d.Stream == nil {
		return ""
	}
	// The system's player sends its own header.
	address, header := planner.Watch(lk.Media, lk.Options)
	if !planner.Plain(header) {
		return ""
	}
	return address
}

// watch streams the found video in a dialog of its own.
func (m *Model) watch() {
	address, lk := ui.Untrack(m.watchable), m.result.Peek()
	if address == "" {
		return
	}
	m.stopPlayback()
	m.playErr.Set(false)
	m.watching.Set(cmp.Or(lk.Media.Title, lk.Link.Platform.Name()))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.unwatch = cancel
	c := m.ctx
	go func() {
		open, err := m.d.Stream(ctx, address)
		c.Post(func() {
			gone := ctx.Err() == context.Canceled // the dialog closed meanwhile
			if err != nil {
				m.playErr.Set(!gone)
				return
			}
			p, err := open()
			switch {
			case err != nil:
				m.playErr.Set(!gone)
			case gone:
				p.Close()
			default:
				m.playing.Set(p)
				p.Play()
			}
		})
	}()
}

// watchDialog is that dialog.
func watchDialog(m *Model) {
	ui.DialogFor(m.watching, func(title string, panel ui.Element) {
		panel.Style(s.Width(s.Fill), s.MaxWidth(620), s.Gap(14), s.Padding(20)).Label(m.t("preview.whole"))
		ui.OnCleanup(m.stopPlayback)
		ui.ZStack().Style(s.Width(s.Fill), s.Height(320), s.Radius(imageRadius), s.Background(s.Hex("#000000")), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				switch p := m.playing.Get(); {
				case p != nil && !m.whole.Get():
					PlayerStage(p, m.playerWords(), false, false, func() { m.setWhole(true) })
				case p == nil && !m.playErr.Get():
					ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center), s.TextColor(playerInk)).Children(func() {
						ui.Spinner().Style(s.Width(26), s.Height(26)).Label(m.t("preview.watch.loading"))
					})
				}
			})
		})
		ui.Text(title).Style(subText, s.MaxLines(2), s.Ellipsis("…")).Role(ui.RoleHeading).Level(2)
		ui.Show(func() bool { p := m.playing.Get(); return m.playErr.Get() || p != nil && p.Err() != nil }, func() {
			ui.Text(m.t("preview.watch.failed")).Style(metaText).Role(ui.RoleAlert)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			button("ghost", nil, m.t("preview.close"), func() { m.watching.Set("") }).Style(smallPill)
		})
	})
}

// wholePlayer shows what plays over the whole window. Escape puts it back
// into the preview.
func wholePlayer(m *Model) {
	ui.DialogBase(m.whole, func(back, panel ui.Element) {
		back.Style(s.Background(s.Hex("#000000")))
		panel.Style(fill, s.Background(s.Hex("#000000"))).Label(m.t("preview.whole"))
		ui.OnCleanup(func() {
			if m.d.FullScreen != nil {
				m.d.FullScreen(false)
			}
		})
		if p := m.playing.Peek(); p != nil {
			PlayerStage(p, m.playerWords(), false, true, func() { m.setWhole(false) })
		}
	})
}

func (m *Model) playerWords() PlayerWords {
	return PlayerWords{Play: m.t("preview.play"), Pause: m.t("player.pause"), Position: m.t("player.position"),
		Mute: m.t("player.mute"), Unmute: m.t("player.unmute"), Full: m.t("player.full"), Small: m.t("player.small")}
}

func (m *Model) setWhole(on bool) {
	m.whole.Set(on)
	if on && m.d.FullScreen != nil {
		m.d.FullScreen(true)
	}
}

// startPlayback plays a saved file in the preview.
func (m *Model) startPlayback(path string) {
	m.stopPlayback()
	m.playErr.Set(false)
	p, err := m.d.Playback(path)
	if err != nil {
		m.playErr.Set(true)
		return
	}
	m.playing.Set(p)
	p.Play()
}

func (m *Model) stopPlayback() {
	if m.unwatch != nil {
		m.unwatch()
		m.unwatch = nil
	}
	m.whole.Set(false)
	if p := m.playing.Peek(); p != nil {
		m.playing.Set(nil)
		p.Close()
	}
}

// followPlayback keeps the screen on while something plays.
func (m *Model) followPlayback() {
	if m.d.Awake == nil {
		return
	}
	ui.Watch(func() bool { p := m.playing.Get(); return p != nil && p.IsPlaying() }, func(on, _ bool) { m.d.Awake(on) })
}

// openPreview shows a video large, and closePreview puts it away once what
// it shows left the queue and the history.
func (m *Model) openPreview(key string) {
	m.playErr.Set(false)
	m.page.Set(0)
	m.preview.Set(key)
}

func (m *Model) closePreview() {
	if k := m.preview.Peek(); k != "" && !m.pictureKeys()[k] {
		m.preview.Set("")
	}
}

// play opens a saved file in the user's player.
func (m *Model) play(path string) {
	m.playErr.Set(m.d.Play(path) != nil)
}

// layoutPicker chooses how the queue and the history are laid out: a card
// for each layout, with a small drawing of it.
func layoutPicker(m *Model) {
	idx := ui.NewSignal(indexOf(layoutOrder, m.layout.Peek()))
	ui.Effect(func() {
		if l := layoutOrder[idx.Get()]; l != m.layout.Peek() {
			m.layout.Set(l)
			m.save()
		}
	})
	ui.Effect(func() { idx.Set(indexOf(layoutOrder, m.layout.Get())) })
	sg := ui.SegmentedBase(idx)
	sg.Group.Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Label(m.t("settings.layout"))
	sg.Group.Children(func() {
		for _, name := range layoutOrder {
			key := "settings.layout." + map[string]string{"": "calm", "compact": "compact", "gallery": "gallery"}[name]
			c := sg.Segment()
			c.Style(pointer, s.Grow(1), s.Basis(0), s.MinWidth(150), s.Padding(12), s.Gap(10), s.Radius(16), s.BorderWidth(1),
				s.BorderColor(hairline), s.Background(s.Palette.Surface), s.Align(s.Start), s.Direction(s.Vertical),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Checked(s.BorderColor(s.Palette.Text), s.BorderWidth(2), s.Padding(11)))
			c.Label(func() string { return i18n.T(m.lang.Get(), key) + ". " + i18n.T(m.lang.Get(), key+".note") })
			c.Children(func() {
				layoutDrawing(name)
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.Text(m.t(key)).Style(bodyText, s.FontWeight(s.Semibold))
					ui.Text(m.t(key + ".note")).Style(metaText)
				})
			})
		}
	})
}

// TintName names a tint in lang; Keepin's own has its name.
func TintName(lang i18n.Lang, tint string) string {
	if tint == settings.TintKeepin {
		return "Keepin"
	}
	if _, _, own := settings.ReadOwnTint(tint); own {
		tint = ownCard
	}
	return i18n.T(lang, "settings.tint."+tint)
}

// BackdropName names a kind of background in lang.
func BackdropName(lang i18n.Lang, kind string) string {
	if kind == settings.BackdropNone {
		kind = "none"
	}
	return i18n.T(lang, "settings.backdrop."+kind)
}

// lookMode is the light or dark a tint is drawn in: that of the window, or one
// of them.
type lookMode int

const (
	asShown lookMode = iota
	inLight
	inDark
)

// tintDrawing draws a small window in the colors of a tint: its
// navigation, two lines of text and its main button. The navigation rounds its
// own corners, inside the border: a rounded clip around the drawing would have
// Android's GPU draw every part of it in a call of its own, on each frame.
func tintDrawing(tint func() string, mode func() lookMode, height float32) ui.Element {
	ctx := ui.Current()
	all := ui.NewMemo(func() colors { return colorsOf(tint()) })
	of := func(role func(colors) [2]string) func() s.Color {
		return func() s.Color {
			c, m := role(all.Get()), mode()
			if m == inDark || m == asShown && ctx.Theme().Dark {
				return s.Hex(c[1])
			}
			return s.Hex(c[0])
		}
	}
	line := func(w float32, role func(colors) [2]string) {
		ui.Box().Style(s.Width(s.Percent(w)), s.Height(4), s.Radius(2), s.Background(of(role)))
	}
	return ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Radius(10), s.BorderWidth(1),
		s.BorderColor(of(func(c colors) [2]string { return c.hairline })),
		s.Background(of(func(c colors) [2]string { return c.background }))).AccessHidden(true).Children(func() {
		ui.Column().Style(s.Width(s.Percent(26)), s.Height(s.Fill), s.Radius(9, 0, 0, 9), s.Background(of(func(c colors) [2]string { return c.nav })))
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.PaddingX(8), s.Gap(5), s.Justify(s.Center)).Children(func() {
			line(80, func(c colors) [2]string { return c.muted })
			line(55, func(c colors) [2]string { return c.track })
			ui.Box().Style(s.Width(s.Percent(70)), s.Height(12), s.Radius(6), s.Background(of(func(c colors) [2]string { return c.primary })))
		})
	})
}

// layoutDrawing draws a layout with a few boxes: its pictures dark, its
// text light.
func layoutDrawing(name string) {
	box := func(w, h, r float32, strong bool) {
		c := trackColor()
		if strong {
			c = func() s.Color { return controlEdge }
		}
		ui.Box().Style(s.Width(w), s.Height(h), s.Radius(r), s.Background(c), s.NoShrink(true))
	}
	row := func(w, h, gap float32) {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.PaddingY(gap)).Children(func() {
			box(w, h, 3, true)
			ui.Column().Style(s.Gap(3)).Children(func() {
				box(54, 4, 2, false)
				if h > 10 {
					box(34, 4, 2, false)
				}
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(64), s.Padding(8), s.Radius(10), s.Background(neutralBg()), s.Justify(s.Center)).Children(func() {
		switch name {
		case "compact":
			for range 4 {
				row(14, 8, 1.5)
			}
		case "gallery":
			ui.Row().Style(s.Gap(8)).Children(func() {
				for range 3 {
					ui.Column().Style(s.Gap(4)).Children(func() {
						box(36, 28, 4, true)
						box(26, 4, 2, false)
					})
				}
			})
		default:
			for range 2 {
				row(28, 16, 3)
			}
		}
	})
}
