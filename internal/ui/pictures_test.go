package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/settings"
)

// The pictures of the queue and the history, the preview and the layouts.

type fakePictures struct {
	mu      sync.Mutex
	data    map[string][]byte
	kept    map[string]bool
	removed []string
	fn      func(string)
	reads   map[string]int
}

func (f *fakePictures) Get(key string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reads == nil {
		f.reads = map[string]int{}
	}
	f.reads[key]++
	return f.data[key]
}
func (f *fakePictures) readsOf(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[key]
}
func (f *fakePictures) Keep(k map[string]bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept = k
}
func (f *fakePictures) Remove(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, key)
}
func (f *fakePictures) OnChange(fn func(string)) { f.mu.Lock(); f.fn = fn; f.mu.Unlock() }
func (f *fakePictures) add(key string, b []byte) {
	f.mu.Lock()
	f.data[key] = b
	fn := f.fn
	f.mu.Unlock()
	fn(key)
}
func (f *fakePictures) gone() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removed)
}

// paint draws a picture like a landscape, w by h.
func paint(w, h, hue int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(90 + hue*30 + y*90/h), uint8(120 + y*60/h), uint8(200 - hue*35), 255}
			if d := y - h*2/3 + (x*(3+hue)/6)%(h/4+1)/2; d > 0 {
				c = color.RGBA{uint8(50 + hue*20), uint8(90 - hue*8), 70, 255}
			}
			img.Set(x, y, c)
		}
	}
	return pictures.Encode(img)
}

func picJobs() []jobs.Job {
	a := p4Job(1, "Drake - Polar Opposites", jobs.Paused)
	a.Key, a.Author, a.Done, a.Total = "a1", "DrakeVEVO", 971_000, 77_200_000
	b := p4Job(2, "Jalan sore di tepi danau", jobs.Downloading)
	b.Key, b.Done, b.Total, b.Speed, b.ETA, b.Pausable = "b2", 55_000_000, 100_000_000, 3_200_000, 18*time.Second, true
	c := p4Job(3, "Kelas keramik", jobs.Done)
	c.Key, c.Path, c.Size = "c3", `C:\x\Kelas keramik.mp4`, 10_271_496
	d := p4Job(4, "Video tegak", jobs.Waiting)
	d.Key = "d4"
	e := p4Job(5, "Tanpa gambar", jobs.Failed)
	e.Key = "e5"
	return []jobs.Job{a, b, c, d, e}
}

func somePictures() *fakePictures {
	return &fakePictures{data: map[string][]byte{"a1": paint(640, 360, 0), "b2": paint(640, 360, 1), "c3": paint(640, 480, 2),
		"d4": paint(360, 640, 3), "a": paint(640, 360, 1), "b": paint(360, 640, 2)}}
}

func (h *harness) goQueue() {
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.has("Pratinjau Kelas keramik.mp4") })
}
func (h *harness) goHistory() {
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.has("Pratinjau Teh hangat") })
}
func (h *harness) has(name string) bool {
	h.tt.Frame()
	_, ok := h.tt.AccessNamed(name)
	return ok
}

// reach clicks what name labels, scrolling down to it as a user does.
func (h *harness) reach(name string) error {
	var err error
	for range 30 {
		if err = h.tt.Click(name); err == nil {
			return nil
		}
		h.tt.Scroll(ui.Point{X: 600, Y: 300}, 0, 80)
		h.tt.Frame()
	}
	return err
}

// settle gives the pictures, decoded off the window's thread, time to show.
func (h *harness) settle() {
	for range 40 {
		h.tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPreviewOfAFinishedJobPlays(t *testing.T) {
	var played []string
	var fail error
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), play: func(p string) error { played = append(played, p); return fail }})
	h.goQueue()
	if err := h.tt.Click("Pratinjau Kelas keramik.mp4"); err != nil {
		t.Fatal(err)
	}
	h.until("preview", func() bool { return h.has("Putar") })
	h.settle()
	h.shot("71-pratinjau-terang")
	if err := h.tt.Click("Putar"); err != nil {
		t.Fatal(err)
	}
	if len(played) != 1 || played[0] != `C:\x\Kelas keramik.mp4` {
		t.Fatalf("played %v", played)
	}
	fail = errors.New("no player")
	h.tt.Click("Putar")
	h.until("why it did not play", func() bool { return h.tt.HasText("File ini tidak bisa dibuka. Coba lewat Buka folder.") })
	h.tt.Key(0, ui.KeyEscape)
	h.until("closed", func() bool { return !h.has("Putar") })
	// A job without a file offers no Putar, and the last failure is over.
	h.tt.Click("Pratinjau Drake - Polar Opposites.mp4")
	h.until("second preview", func() bool { return h.has("Tutup") })
	if h.has("Putar") || h.tt.HasText("File ini tidak bisa dibuka. Coba lewat Buka folder.") {
		t.Error("a paused job offers Putar or shows an old failure")
	}
	h.tt.Click("Tutup")
	h.until("closed again", func() bool { return !h.has("Tutup") })
}

// The preview closes with its job: it must not stay over an empty queue.
func TestPreviewClosesWithItsVideo(t *testing.T) {
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures()})
	h.goQueue()
	h.tt.Click("Pratinjau Kelas keramik.mp4")
	h.until("preview", func() bool { return h.has("Tutup") })
	h.jobs.set(picJobs()[:2])
	h.until("closed", func() bool { return !h.has("Tutup") })
}

func TestPicturesFollowQueueAndHistory(t *testing.T) {
	p := somePictures()
	hist := p4History()
	h := newP4Harness(t, p4Opts{jobs: picJobs(), hist: hist, pics: p})
	h.until("kept at start", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.kept) == 8 })
	h.goQueue()
	h.settle()
	before := h.tt.Image()
	p.add("e5", paint(640, 360, 4)) // found later
	h.until("the late picture", func() bool { return !samePixels(before, h.tt.Image()) })
	h.jobs.set(picJobs()[1:])
	h.until("picture of the removed job gone", func() bool { return slices.Contains(p.gone(), "a1") })
	if g := p.gone(); len(g) != 1 {
		t.Fatalf("removed %v", g)
	}
}

func samePixels(a, b *image.RGBA) bool { return slices.Equal(a.Pix, b.Pix) }

// An unreadable queue or history looks empty: no picture goes for it.
func TestUnreadHistoryKeepsPictures(t *testing.T) {
	p := somePictures()
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: p, histErr: errors.New("damaged")})
	h.settle()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kept != nil {
		t.Fatal("pictures dropped after an unreadable history")
	}
}

func TestLayoutsShowTheSameActions(t *testing.T) {
	for _, l := range layoutOrder {
		t.Run("layout "+l, func(t *testing.T) {
			st := settings.Defaults()
			st.Layout = l
			for _, dark := range []bool{false, true} {
				name := map[bool]string{false: "terang", true: "gelap"}[dark] + "-" + l
				h := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st, dark: dark,
					missing: map[string]bool{`C:\x\Teh hangat.mp4`: true}})
				h.goQueue()
				for _, want := range []string{"Lanjutkan Drake - Polar Opposites.mp4", "Jeda Jalan sore di tepi danau.mp4", "Detail Drake - Polar Opposites.mp4", "Batalkan Drake - Polar Opposites.mp4", "Hapus Kelas keramik.mp4 dari antrean",
					"Pratinjau Tanpa gambar.mp4"} {
					if !h.has(want) {
						t.Errorf("the queue lacks %q", want)
					}
				}
				if h.has("Hapus Drake - Polar Opposites.mp4 dari antrean") {
					t.Error("a paused job offers two ways to give it up")
				}
				h.settle()
				h.shot("72-antrean-" + name)
				h.goHistory()
				for _, want := range []string{"Buka folder Jalan sore", "Hapus catatan Jalan sore", "Pratinjau Kelas keramik"} {
					if !h.has(want) {
						t.Errorf("the history lacks %q", want)
					}
				}
				h.until("missing file", func() bool { return h.tt.HasText("Berkas tidak ditemukan") })
				h.settle()
				h.shot("73-riwayat-" + name)
			}
			n := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st, w: 560, h: 420})
			n.goQueue()
			n.settle()
			n.shot("74-antrean-sempit-" + l)
			n.goHistory()
			n.settle()
			n.shot("75-riwayat-sempit-" + l)
		})
	}
}

func TestLayoutPickerSaves(t *testing.T) {
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), w: 960, h: 900})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.has("Galeri. Kartu dengan gambar besar.") })
	if err := h.tt.Focus("Tenang. Baris lega dengan gambar."); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.shot("70-tata-letak-terang")
	if err := h.reach("Galeri. Kartu dengan gambar besar."); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if st, err := h.store.Load(); err != nil || st.Layout != settings.LayoutGallery {
		t.Fatalf("saved %q, %v", st.Layout, err)
	}
	h.shot("70-tata-letak-dipilih")
}

func TestQueueWithoutPictures(t *testing.T) {
	// Without a store the queue still works, with stand-ins.
	h := newP4Harness(t, p4Opts{jobs: picJobs()})
	h.goQueue()
}

func TestTintPickerSaves(t *testing.T) {
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), w: 960, h: 900})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.has("Anggrek") })
	look := func() (*ui.Theme, more) {
		c := h.app.m.ctx
		m := moreOf[keyOf(c.Theme())]
		return c.Theme(), m
	}
	was, wasMore := look()
	if was.Background != Theme("", was.Dark).Background {
		t.Fatal("a new profile is not in Keepin's own colors")
	}
	for _, name := range settings.Tints()[1:] {
		if err := h.reach(TintName("id", name)); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if st, err := h.store.Load(); err != nil || st.Tint != name {
			t.Fatalf("saved %q, %v; want %q", st.Tint, err, name)
		}
		now, nowMore := look()
		if now.Accent != Theme(name, now.Dark).Accent || now.Accent == was.Accent || nowMore == wasMore {
			t.Errorf("%s does not show", name)
		}
		h.shot("71-nuansa-" + name)
	}
	if err := h.tt.Click("Keepin"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if now, _ := look(); now.Accent != was.Accent {
		t.Error("Keepin's own colors did not come back")
	}
}

func TestThemesAreToldApart(t *testing.T) {
	// The colors ui.Theme has no place for are found by lookKey.
	if want := 2 * (len(settings.Tints()) + len(hues)); len(moreOf) != want || len(tints) != len(settings.Tints()) {
		t.Fatalf("%d looks and %d tints, want %d and %d", len(moreOf), len(tints), want, len(settings.Tints()))
	}
	if Theme("a later one", true).Background != Theme("", true).Background {
		t.Error("an unknown tint is not Keepin's own")
	}
}

// Pictures of every tint; KEEPIN_SHOTS names the folder.
func TestTintShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	for _, name := range settings.Tints() {
		for _, dark := range []bool{false, true} {
			st := settings.Defaults()
			st.Tint, st.Theme = name, settings.ThemeLight
			if dark {
				st.Theme = settings.ThemeDark
			}
			h := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st, w: 960, h: 760})
			id := "nuansa-" + TintName("id", name) + "-" + st.Theme
			h.goQueue()
			h.settle()
			h.shot(id + "-antrean")
			h.tt.Key(ui.Cmd, ui.KeyComma)
			h.settle()
			h.shot(id + "-pengaturan")
		}
	}
}

// Every row of a long queue keeps its picture: none is read again as the
// numbers move, and the pictures no row shows go again down to the most kept.
func TestLongQueueKeepsItsPictures(t *testing.T) {
	const n = shownPictures + 10
	p := &fakePictures{data: map[string][]byte{}}
	pic := paint(64, 36, 1)
	var js []jobs.Job
	for i := range n {
		j := p4Job(i+1, fmt.Sprintf("Video %d", i+1), jobs.Done)
		j.Key = fmt.Sprintf("k%d", i+1)
		p.data[j.Key] = pic
		js = append(js, j)
	}
	js[0].State, js[0].Total = jobs.Downloading, 100e6
	reads := func() (all int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, c := range p.reads {
			all += c
		}
		return
	}
	h := newP4Harness(t, p4Opts{jobs: js, pics: p})
	m := h.app.m
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("every picture read", func() bool { return reads() >= n })
	h.settle()
	before := reads()
	for i := range 12 {
		next := slices.Clone(js)
		next[0].Done = int64(i+1) * 1e6
		h.jobs.set(next)
		h.settle()
	}
	if got := reads() - before; got != 0 {
		t.Errorf("%d pictures read again as the numbers moved", got)
	}
	for _, j := range js {
		if sig := m.pics[j.Key]; sig == nil || sig.Peek() == nil {
			t.Errorf("%s has no picture", j.Title)
		}
	}
	h.tt.Key(ui.Cmd, ui.KeyL)
	h.until("no more kept than the most", func() bool { return len(m.pics) == shownPictures })

	// What leaves the queue takes no room among those kept.
	h.jobs.set(js[:3])
	h.until("the pictures of the removed jobs gone", func() bool { return len(p.gone()) == n-3 })
	if len(m.pics) > 3 || len(m.picOrder) != len(m.pics) {
		t.Errorf("%d pictures and %d places kept for 3 jobs", len(m.pics), len(m.picOrder))
	}
}
