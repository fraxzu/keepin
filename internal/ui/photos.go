package ui

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/media/piccheck"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// A post of pictures has no formats to choose between: its files are the
// pictures themselves, all of them unless some are left out.

// iconPhoto stands in for a picture that is not there.
var iconPhoto = icon(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><circle cx="8.5" cy="9.5" r="1.7"/><path d="m4 17 5-4.5 3.5 3 3-2.5 4.5 4"/>`)

// IconPhoto is that icon for the Android app.
var IconPhoto = iconPhoto

const (
	// previewsAtOnce is how many pictures of a post load side by side,
	// previewWait how long each may take, and previewSide its longer side.
	previewsAtOnce = 3
	previewWait    = 30 * time.Second
	previewSide    = 320
	// stillSide is the longer side of a saved picture shown large.
	stillSide = 1600
)

// PhotoLooker reads a picture of a found post, to choose it by: the engine.
// Without one the pictures are chosen by their numbers.
type PhotoLooker interface {
	Photo(ctx context.Context, m *platform.Media, number int, accept func([]byte) error) ([]byte, error)
}

var _ PhotoLooker = (*engine.Engine)(nil)

// decoding has one picture of a post at its full size in memory at a time.
var decoding sync.Mutex

// Latest works off the window's thread, one piece of work at a time, and
// leaves out what waited when a later one was asked for: who flips through a
// post of large pictures passes most of them by.
type Latest struct {
	turn sync.Mutex
	last atomic.Int64
}

// Do has work done, unless another Do or a Drop comes before its turn. work
// can ask whether it is still wanted.
func (l *Latest) Do(work func(wanted func() bool)) {
	n := l.last.Add(1)
	wanted := func() bool { return l.last.Load() == n }
	go func() {
		l.turn.Lock()
		defer l.turn.Unlock()
		if wanted() {
			work(wanted)
		}
	}()
}

// Drop leaves out what was asked for.
func (l *Latest) Drop() { l.last.Add(1) }

// Photos are the pictures of a found post, each to save or to leave out.
// Its methods run on the window's thread.
type Photos struct {
	all  planner.Option
	lang func() i18n.Lang
	// Open is whether they show, to choose from. Only then do they load:
	// most posts are saved whole.
	Open    *ui.Signal[bool]
	on      map[int]*ui.Signal[bool]
	pics    map[int]*ui.Signal[*ui.Bitmap]
	load    func(ctx context.Context, number int) (*ui.Bitmap, error)
	post    func(func())
	changed func(id string)
	stop    context.CancelFunc
}

// PostPhotos returns the choice for a found post, nil for a video. changed is
// called after each change with the ID of the option chosen, "" for none, and
// post runs a function on the window's thread.
func PostPhotos(lk *engine.Lookup, looker any, lang func() i18n.Lang, post func(func()), changed func(id string)) *Photos {
	i := slices.IndexFunc(lk.Options, func(o planner.Option) bool { return o.Kind == planner.Photo })
	if i < 0 {
		return nil
	}
	p := &Photos{all: lk.Options[i], lang: lang, Open: ui.NewSignal(false), on: map[int]*ui.Signal[bool]{},
		pics: map[int]*ui.Signal[*ui.Bitmap]{}, post: post, changed: changed}
	for _, n := range p.all.Photos() {
		p.on[n], p.pics[n] = ui.NewSignal(true), ui.NewSignal[*ui.Bitmap](nil)
	}
	if l, ok := looker.(PhotoLooker); ok {
		p.load = func(ctx context.Context, n int) (bm *ui.Bitmap, err error) {
			_, err = l.Photo(ctx, lk.Media, n, func(b []byte) (err error) {
				decoding.Lock()
				defer decoding.Unlock()
				if err := pictures.Bearable(b); err != nil {
					return err
				}
				bm, err = ui.DecodeBitmapScaled(b, previewSide)
				return err
			})
			return bm, err
		}
	}
	return p
}

// choose tells the option of the pictures that are chosen now.
func (p *Photos) choose() {
	var numbers []int
	for n, on := range p.on {
		if on.Peek() {
			numbers = append(numbers, n)
		}
	}
	o, _ := p.all.Pick(numbers)
	p.changed(o.ID)
}

// Many reports a post with something to choose.
func (p *Photos) Many() bool { return len(p.on) > 1 }

// ID is the option of every picture, which is chosen at first.
func (p *Photos) ID() string { return p.all.ID }

// Chosen says how many of the pictures are chosen.
func (p *Photos) Chosen() string {
	n := 0
	for _, on := range p.on {
		if on.Get() {
			n++
		}
	}
	return i18n.F(p.lang(), "photos.chosen", n, len(p.on))
}

// ChooseAll chooses every picture, or none.
func (p *Photos) ChooseAll(on bool) {
	for _, sig := range p.on {
		sig.Set(on)
	}
	p.choose()
}

// Close stops loading the pictures: the post left the screen.
func (p *Photos) Close() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

// start loads the pictures once, in their order, those there already left
// out.
func (p *Photos) start() {
	if p.load == nil || p.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	p.stop = stop
	turn := make(chan struct{}, previewsAtOnce)
	want := slices.DeleteFunc(p.all.Photos(), func(n int) bool { return p.pics[n].Peek() != nil })
	go func() {
		for _, n := range want {
			select {
			case turn <- struct{}{}:
			case <-ctx.Done():
				return
			}
			go func() {
				defer func() { <-turn }()
				one, cancel := context.WithTimeout(ctx, previewWait)
				defer cancel()
				// One that does not load keeps its number, and can be saved.
				if bm, err := p.load(one, n); err == nil && ctx.Err() == nil {
					p.post(func() { p.pics[n].Set(bm) })
				}
			}()
		}
	}()
}

// Grid shows the pictures, cell wide each, as boxes to check.
func (p *Photos) Grid(cell float64) ui.Element {
	p.start()
	clips := map[int]bool{}
	for _, st := range p.all.Streams {
		clips[st.Photo] = clips[st.Photo] || st.Container != platform.Picture
	}
	// As many in a row as fit at that size, which then fill it.
	const gap = 8
	grid := ui.Box()
	side := ui.NewMemo(func() float64 {
		room := float64(grid.Size().Get().Width)
		if room <= 0 {
			return cell // not laid out yet
		}
		n := math.Max(math.Floor((room+gap)/(cell+gap)), 1)
		return math.Floor((room - (n-1)*gap) / n)
	})
	columns := func() s.TrackList {
		return s.Repeat(max(int((float64(grid.Size().Get().Width)+gap)/(cell+gap)), 1), s.Fr(1))
	}
	return grid.Style(s.Width(s.Fill), s.Gap(gap), s.Columns(columns)).Group().
		Label(func() string { return i18n.T(p.lang(), "photos.choose") }).Children(func() {
		for _, n := range p.all.Photos() {
			p.cell(n, clips[n], side.Get)
		}
	})
}

func (p *Photos) cell(n int, live bool, side func() float64) {
	on := p.on[n]
	key := "photos.one"
	if live {
		key = "photos.live"
	}
	ui.CheckboxBase(on).OnChange(p.choose).Label(func() string { return i18n.F(p.lang(), key, n) }).
		Style(pointer, s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Height(side()) }), s.Padding(0), s.Radius(12), s.Background(neutralBg()),
			s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Text)), s.Hover(s.Opacity(0.9))).Children(func() {
		ui.ZStack().Style(fill).Children(func() {
			ui.Show(func() bool { return p.pics[n].Get() != nil }, func() {
				ui.Image(func() ui.ImageSource { return p.pics[n].Get() }).Fit(ui.Cover).
					Style(fill, s.Radius(12), s.When(func() bool { return !on.Get() }, s.Of(s.Opacity(0.45))))
			}, func() {
				ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(iconPhoto).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted))
				})
			})
			mark := s.Of(s.Position(s.Absolute), s.FontSize(12), s.FontWeight(s.Semibold), s.Padding(2, 7), s.Radius(8),
				s.Background(playerDark), s.TextColor(playerInk))
			ui.Text(func() string {
				if live {
					return i18n.F(p.lang(), "photos.live.mark", n)
				}
				return i18n.F(p.lang(), "photos.mark", n)
			}).Style(mark, s.Left(6), s.Bottom(6)).AccessHidden(true)
			ui.Column().Style(s.Position(s.Absolute), s.Right(6), s.Top(6), s.Width(24), s.Height(24), s.Radius(12),
				s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(2), s.BorderColor(playerInk), s.Background(playerDark), s.TextColor(playerInk),
				s.When(on.Get, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.BorderColor(s.Palette.AccentText)))).Children(func() {
				ui.Show(on.Get, func() { ui.Icon(iconCheck).Style(s.Width(14), s.Height(14)) })
			})
		})
	})
}

// PhotosName names an option of pictures: "Foto × 12 · Klip × 3".
func PhotosName(l i18n.Lang, o planner.Option) string {
	name := i18n.F(l, "photos.count", len(o.Photos()))
	if n := o.Clips(); n > 0 {
		name += " · " + i18n.F(l, "photos.clips", n)
	}
	return name
}

// photoChoice is the result of a post of pictures: what is saved, and the
// pictures themselves once the user wants to choose.
func photoChoice(m *Model, p *Photos) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text(m.t("photos.note")).Style(metaText)
		if !p.Many() {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			button("secondary", iconPhoto, m.t("photos.choose"), func() { p.Open.Set(!p.Open.Peek()) }).Style(smallPill).
				Expanded(p.Open.Get)
			ui.Show(p.Open.Get, func() {
				ui.Text(p.Chosen).Style(numText, s.Grow(1), s.MinWidth(120))
				button("ghost", nil, m.t("photos.all"), func() { p.ChooseAll(true) }).Style(smallPill)
				button("ghost", nil, m.t("photos.none"), func() { p.ChooseAll(false) }).Style(smallPill)
			})
		})
		ui.Show(p.Open.Get, func() { p.Grid(116) })
	})
}

// setPhotos puts the pictures of lk on the screen, none for a video or nil.
func (m *Model) setPhotos(lk *engine.Lookup) {
	if old := m.photos.Peek(); old != nil {
		old.Close()
	}
	m.photos.Set(nil)
	if lk == nil {
		return
	}
	p := PostPhotos(lk, m.d.Looker, m.lang.Get, m.ctx.Post, m.pick.Set) // "" turns Download off
	if p != nil {
		m.photos.Set(p)
		m.pick.Set(p.ID())
	}
}

// photosJob and photosEntry report a post of pictures.
func photosJob(j jobs.Job) bool        { return j.HasOption && j.Option.Kind == planner.Photo }
func photosEntry(e history.Entry) bool { return len(e.Files) > 0 || piccheck.Named(e.Path) }

// photosOf reports whether key names a post of pictures.
func (m *Model) photosOf(key string) bool {
	for _, j := range m.jobs.Get() {
		if j.Key == key {
			return photosJob(j)
		}
	}
	return photosEntry(entryOf(m, key))
}

// gone reports an entry with none of its files left.
func (m *Model) gone(e history.Entry) bool {
	return !slices.ContainsFunc(e.Paths(), m.exists)
}

// firstThere is the first of paths that is still there, to show in its
// folder.
func (m *Model) firstThere(paths []string) string {
	for _, p := range paths {
		if m.exists(p) {
			return p
		}
	}
	return ""
}

// still is a saved picture shown large, nil when it cannot be.
type still struct {
	path string
	bm   *ui.Bitmap
}

// showStill reads the saved picture at path for the preview, off the
// window's thread; "" shows none.
func (m *Model) showStill(path string) {
	m.still.Set(still{path: path})
	m.stillErr.Set(false)
	if path == "" || m.d.ReadPicture == nil {
		m.stills.Drop()
		return
	}
	c := m.ctx
	m.stills.Do(func(wanted func() bool) {
		b, err := m.d.ReadPicture(path)
		var bm *ui.Bitmap
		if err == nil {
			bm, err = ui.DecodeBitmapScaled(b, stillSide)
		}
		c.Post(func() {
			if !wanted() {
				return // another file shows by now
			}
			m.still.Set(still{path, bm})
			if errors.Is(err, fs.ErrNotExist) {
				// Deleted since it was looked for, or never listed.
				gone := maps.Clone(m.missing.Peek())
				if gone == nil {
					gone = map[string]bool{}
				}
				gone[path] = true
				m.missing.Set(gone)
				return
			}
			m.stillErr.Set(err != nil)
		})
	})
}

// filePager steps through the files of one post in the preview.
func filePager(m *Model, count func() int) {
	step := func(by int) func() {
		return func() { m.page.Set(min(max(m.page.Peek()+by, 0), ui.Untrack(count)-1)) }
	}
	ui.Show(func() bool { return count() > 1 }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			button("ghost", nil, m.t("preview.prev"), step(-1)).Style(smallPill).
				Disabled(func() bool { return m.page.Get() == 0 })
			ui.Text(func() string { return i18n.F(m.lang.Get(), "preview.file", m.page.Get()+1, count()) }).
				Style(numText).Role(ui.RoleStatus)
			button("ghost", nil, m.t("preview.next"), step(1)).Style(smallPill).
				Disabled(func() bool { return m.page.Get() >= count()-1 })
		})
	})
}
