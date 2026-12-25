package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// screenAt is a display as MyGo gives it: its corner in the smallest scale of
// all, its size in its own, a taskbar of 48 DIPs at the bottom.
func screenAt(x, y, w, h int, scale float64, primary bool) mygo.Display {
	return mygo.Display{Bounds: mygo.Rectangle{X: x, Y: y, Width: w, Height: h},
		WorkArea: mygo.Rectangle{X: x, Y: y, Width: w, Height: h - 48}, ScaleFactor: scale, Primary: primary}
}

// stateAt is a window at x, y in pixels, w×h DIPs in size, in scale.
func stateAt(x, y, w, h int, scale float64) mygo.WindowState {
	return placedAt(mygo.WindowState{Width: w, Height: h},
		pixelRect{float64(x), float64(y), float64(w) * scale, float64(h) * scale}, scale)
}

func TestPlaceWindow(t *testing.T) {
	full := []mygo.Display{screenAt(0, 0, 1920, 1080, 1, true)}
	laptop := []mygo.Display{screenAt(0, 0, 1280, 720, 1.5, true)} // 1920×1080 at 150%
	// A laptop at 150% with a screen at 100% right of it, whose corner is at
	// pixel 1920, and the reverse with one at 175% left of a 4K at 200%.
	right := []mygo.Display{screenAt(0, 0, 1280, 720, 1.5, true), screenAt(1920, 0, 1920, 1080, 1, false)}
	left := []mygo.Display{screenAt(0, 0, 1920, 1080, 2, true), screenAt(-1463, 370, 1463, 914, 1.75, false)}

	small := []mygo.Display{screenAt(0, 0, 1920, 1080, 1, true), screenAt(1920, 0, 1280, 720, 1, false)}
	first := stateAt(480, 176, 960, 680, 1) // the default, in the middle of full
	first150 := stateAt(240, -6, 960, 672, 1.5)
	first150.Y, first150.PixelY = 0, 0 // no taller than the work area

	for _, tt := range []struct {
		name     string
		st, want mygo.WindowState
		on       []mygo.Display
	}{
		{"in the middle", stateAt(300, 200, 1000, 700, 1), stateAt(300, 200, 1000, 700, 1), full},
		{"snapped, its borders past the edge", stateAt(-7, 0, 974, 1039, 1), stateAt(-7, 0, 974, 1039, 1), full},
		{"the first start's own place at 150%", stateAt(240, -6, 960, 680, 1.5), stateAt(240, -6, 960, 680, 1.5), laptop},
		{"150%", stateAt(150, 90, 900, 600, 1.5), stateAt(150, 90, 900, 600, 1.5), laptop},
		{"smallest", stateAt(0, 0, windowMinWidth, windowMinHeight, 1), stateAt(0, 0, windowMinWidth, windowMinHeight, 1), full},
		{"on the second screen", stateAt(2200, 100, 1500, 900, 1), stateAt(2200, 100, 1500, 900, 1), right},
		{"on the second screen at 175%", stateAt(-2401, 700, 1001, 700, 1.75), stateAt(-2401, 700, 1001, 700, 1.75), left},

		// Its size stays where only its place does not suit.
		{"partly past the right edge", stateAt(1600, 200, 960, 680, 1), stateAt(968, 200, 960, 680, 1), full},
		{"only its buttons in reach", stateAt(-900, 200, 1000, 700, 1), stateAt(-8, 200, 1000, 700, 1), full},
		{"title bar above the screen", stateAt(300, -400, 1000, 700, 1), stateAt(300, 0, 1000, 700, 1), full},
		{"seen while dragged to the top edge", stateAt(200, -13, 734, 440, 1.5), stateAt(200, 0, 734, 440, 1.5), laptop},
		{"title bar under the taskbar", stateAt(300, 1000, 1000, 700, 1), stateAt(300, 340, 1000, 700, 1), full},
		{"scaling raised to 150%", stateAt(900, 330, 960, 680, 1), stateAt(492, 0, 960, 680, 1.5), laptop},
		{"resolution lowered", stateAt(1500, 650, 1000, 700, 1), stateAt(928, 340, 1000, 700, 1), full},

		{"second screen unplugged", stateAt(2200, 100, 1200, 700, 1), first150, laptop},
		{"larger than the screen, its scale raised", stateAt(100, 50, 1800, 1000, 1), first150, laptop},
		{"too tall for the taskbar", stateAt(0, 0, 1000, 1070, 1), first, full},
		{"too large for the second screen", stateAt(1920, 0, 1500, 1000, 1), stateAt(2080, 0, 960, 672, 1), small},
		{"fits the big screen, is on the small one", stateAt(100, 0, 1800, 900, 1.5), first150, right},
		{"no pixels", mygo.WindowState{X: 100, Y: 100, Width: 900, Height: 600}, first, full},
		{"empty", mygo.WindowState{}, first, full},
		{"negative size", stateAt(100, 100, -900, -600, 1), first, full},
		{"tiny", stateAt(100, 100, 5, 5, 1), first, full},
		{"beyond any desktop", mygo.WindowState{X: 1, Y: 1, Width: 900, Height: 600,
			PixelX: 1 << 62, PixelY: 1 << 62, PixelWidth: 1 << 62, PixelHeight: 1 << 62}, first, full},
	} {
		for _, maximized := range []bool{false, true} {
			st, want := tt.st, tt.want
			st.Maximized, want.Maximized = maximized, maximized
			st.FullScreen = true // never opened so
			if got := placeWindow(st, tt.on); got != want {
				t.Errorf("%s (maximized %v):\n got %+v\nwant %+v", tt.name, maximized, got, want)
			}
		}
	}
	if got := placeWindow(stateAt(1, 1, 900, 600, 1), nil); got != (mygo.WindowState{}) {
		t.Errorf("without a display: %+v", got)
	}
}

func testWindowStore(path string, replace func(src, dst string) error) *windowStore {
	s := newWindowStore(path, replace)
	s.displays = func() []mygo.Display { return []mygo.Display{screenAt(0, 0, 1920, 1080, 1, true)} }
	return s
}

func save(t *testing.T, s *windowStore, st mygo.WindowState) {
	t.Helper()
	if err := s.SaveWindowStates(map[string]mygo.WindowState{windowKey: st}); err != nil {
		t.Fatal(err)
	}
}

// What a close saved is what the next start gets.
func TestWindowStoreKeepsTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	load := func() (mygo.WindowState, bool) {
		t.Helper()
		states, err := testWindowStore(path, nil).LoadWindowStates()
		if err != nil {
			t.Fatal(err)
		}
		st, ok := states[windowKey]
		return st, ok
	}
	if st, ok := load(); ok {
		t.Fatalf("a first start has %+v", st)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("reading made the file")
	}
	s := testWindowStore(path, nil)
	st := stateAt(300, 200, 1000, 700, 1)
	st.FullScreen = true
	save(t, s, st)
	s.wait(10 * time.Second)
	if got, ok := load(); !ok || got != stateAt(300, 200, 1000, 700, 1) {
		t.Errorf("got %+v", got)
	}
}

// fakeWindow closes as MyGo's does: it tells its listeners, then saves the
// state MyGo has of it, if that changed.
type fakeWindow struct {
	full    bool
	onClose []func(*mygo.CloseEvent)
}

func (w *fakeWindow) NativeHandle() uintptr { return 0 }
func (w *fakeWindow) IsFullScreen() bool    { return w.full }
func (w *fakeWindow) OnClose(fn func(*mygo.CloseEvent)) func() {
	w.onClose = append(w.onClose, fn)
	return func() {}
}

func (w *fakeWindow) close(s *windowStore, changed *mygo.WindowState) {
	for _, fn := range w.onClose {
		fn(&mygo.CloseEvent{})
	}
	if changed != nil {
		_ = s.SaveWindowStates(map[string]mygo.WindowState{windowKey: *changed})
	}
}

// MyGo has the state of a maximized window from before: the display it is on
// and where it goes back to are Windows'.
func TestWindowStoreAsksForAMaximizedWindow(t *testing.T) {
	// 1920×1080 at 150%, and right of it a screen at 100%.
	screens := []mygo.Display{screenAt(0, 0, 1280, 720, 1.5, true), screenAt(1920, 0, 1920, 1080, 1, false)}
	one := pixelRect{0, 0, 1920, 1008}
	two := pixelRect{1920, 0, 1920, 1032}
	maximized := func(st mygo.WindowState) *mygo.WindowState {
		st.Maximized = true
		return &st
	}
	before := stateAt(150, 90, 900, 600, 1.5)
	dragged := stateAt(150, -40, 900, 600, 1.5)
	other := stateAt(400, 200, 700, 500, 1.5)
	large := stateAt(0, 0, 1280, 672, 1.5)
	for _, tt := range []struct {
		name    string
		loaded  mygo.WindowState
		at      *maximizedPlace // nil while Windows does not call it maximized
		changed *mygo.WindowState
		full    bool
		want    mygo.WindowState
	}{
		{name: "nothing changed", loaded: before, want: before},
		{name: "still maximized", loaded: *maximized(before), at: &maximizedPlace{150, 90, one, 1.5}, want: *maximized(before)},
		{name: "maximized by a drag to the top", loaded: other, at: &maximizedPlace{150, 90, one, 1.5}, changed: maximized(dragged),
			want: *maximized(before)},
		{name: "minimized from maximized", loaded: before, at: &maximizedPlace{150, 90, one, 1.5}, changed: &before, want: *maximized(before)},
		{name: "no longer maximized", loaded: *maximized(before), changed: &other, want: other},
		{name: "maximized, then moved to the second screen", loaded: before, at: &maximizedPlace{2070, 90, two, 1}, changed: maximized(before),
			want: *maximized(stateAt(2070, 90, 900, 600, 1))},
		{name: "the same, and MyGo saw no change", loaded: *maximized(before), at: &maximizedPlace{2070, 90, two, 1},
			want: *maximized(stateAt(2070, 90, 900, 600, 1))},
		{name: "the same, its normal place still on the first", loaded: *maximized(before), at: &maximizedPlace{150, 90, two, 1},
			want: *maximized(stateAt(1912, 90, 900, 600, 1))},
		{name: "larger than the screen it is maximized on", loaded: large, at: &maximizedPlace{0, 0, pixelRect{1920, 0, 640, 480}, 1}, changed: maximized(large),
			want: mygo.WindowState{X: 1912, Y: -8, Width: 1280, Height: 672, PixelX: 1912, PixelY: -8, PixelWidth: 656, PixelHeight: 496, Maximized: true}},
		{name: "full screen", loaded: before, at: &maximizedPlace{2070, 90, two, 1}, full: true, changed: &other, want: other},
	} {
		path := filepath.Join(t.TempDir(), "window.json")
		open := func() (*windowStore, mygo.WindowState) {
			s := testWindowStore(path, nil)
			s.displays = func() []mygo.Display { return screens }
			states, err := s.LoadWindowStates()
			if err != nil {
				t.Fatal(err)
			}
			return s, states[windowKey]
		}
		s := testWindowStore(path, nil)
		save(t, s, tt.loaded)
		s.wait(10 * time.Second)

		s, loaded := open()
		if loaded != tt.loaded {
			t.Fatalf("%s: loaded %+v", tt.name, loaded)
		}
		win := &fakeWindow{full: tt.full}
		s.watch(win)
		if !tt.full {
			s.maximized = func() (maximizedPlace, bool) {
				if tt.at == nil {
					return maximizedPlace{}, false
				}
				return *tt.at, true
			}
		}
		win.close(s, tt.changed)
		s.wait(10 * time.Second)
		var f windowFile
		if err := s.file.Load(&f); err != nil || f.Window == nil || *f.Window != tt.want {
			t.Errorf("%s: %v\n got %+v\nwant %+v", tt.name, err, f.Window, tt.want)
		}
		if _, got := open(); got.Maximized != tt.want.Maximized || (tt.name != "larger than the screen it is maximized on" && got != tt.want) {
			t.Errorf("%s: the next start gets %+v", tt.name, got)
		}
	}

	// At a first start there is nothing to correct before MyGo saves.
	path := filepath.Join(t.TempDir(), "window.json")
	s, win := testWindowStore(path, nil), &fakeWindow{}
	s.watch(win)
	s.maximized = func() (maximizedPlace, bool) { return maximizedPlace{150, 90, one, 1.5}, true }
	win.close(s, nil)
	s.wait(10 * time.Second)
	if _, err := os.Stat(path); err == nil {
		t.Error("wrote a window without a size")
	}
}

// A file that does not read gives the default window; a newer Keepin's stays.
func TestWindowStoreIgnoresDamage(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		kept bool
	}{
		"not JSON":       {body: "\x00\x00\x00"},
		"empty":          {body: ""},
		"wrong types":    {body: `{"schemaVersion":1,"window":{"x":"left","width":1e99}}`},
		"a list":         {body: `{"schemaVersion":1,"window":[1,2]}`},
		"a newer schema": {body: `{"schemaVersion":2,"window":{"x":1}}`, kept: true},
	} {
		path := filepath.Join(t.TempDir(), "window.json")
		if err := os.WriteFile(path, []byte(tt.body), 0o644); err != nil {
			t.Fatal(err)
		}
		s := testWindowStore(path, nil)
		if states, err := s.LoadWindowStates(); err == nil || len(states) != 0 {
			t.Errorf("%s: %v, %v", name, states, err)
		}
		save(t, s, stateAt(300, 200, 1000, 700, 1))
		s.wait(10 * time.Second)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if kept := string(raw) == tt.body; kept != tt.kept {
			t.Errorf("%s: kept %v", name, kept)
		}
	}
	// A window that is not there is no error.
	path := filepath.Join(t.TempDir(), "window.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if states, err := testWindowStore(path, nil).LoadWindowStates(); err != nil || states != nil {
		t.Errorf("no window: %v, %v", states, err)
	}
}

// A disk that hangs or fails holds up neither the window nor the close, and
// the last state is the one written.
func TestWindowStoreNeverHoldsUpTheClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	held := make(chan struct{})
	s := testWindowStore(path, func(src, dst string) error {
		<-held
		return os.Rename(src, dst)
	})
	start := time.Now()
	save(t, s, stateAt(10, 10, 700, 500, 1))
	save(t, s, stateAt(20, 20, 800, 600, 1))
	last := stateAt(300, 200, 1000, 700, 1)
	save(t, s, last)
	s.wait(50 * time.Millisecond)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("held up for %v", took)
	}
	close(held)
	s.wait(10 * time.Second)
	states, err := testWindowStore(path, nil).LoadWindowStates()
	if err != nil || states[windowKey] != last {
		t.Fatalf("got %+v, %v", states, err)
	}

	failing := testWindowStore(path, func(string, string) error { return errors.New("disk") })
	save(t, failing, stateAt(20, 20, 800, 600, 1))
	failing.wait(10 * time.Second)
	if states, err := testWindowStore(path, nil).LoadWindowStates(); err != nil || states[windowKey] != last {
		t.Fatalf("a failed write changed the file: %+v, %v", states, err)
	}
}

// askedWindow is a minimized window: Focus brings it back, as MyGo's does.
type askedWindow struct {
	minimized bool
	posted    []func()
}

func (w *askedWindow) Update(fn func()) { w.posted = append(w.posted, fn) }
func (w *askedWindow) Focus()           { w.minimized = false }

// The question of a close with jobs running is drawn in the window, so a
// minimized one comes back with it: but only once the close is over, as a
// session that ends closes the window all the same.
func TestCloseQuestionBringsTheWindowBack(t *testing.T) {
	win, e, asked := &askedWindow{minimized: true}, &mygo.CloseEvent{}, false
	askClose(win, e, func() { asked = true })
	if !e.DefaultPrevented() {
		t.Error("the window closes")
	}
	if asked || !win.minimized {
		t.Error("the window came back while it was closing")
	}
	for _, fn := range win.posted {
		fn()
	}
	if !asked || win.minimized {
		t.Errorf("asked %v, still minimized %v", asked, win.minimized)
	}
}
