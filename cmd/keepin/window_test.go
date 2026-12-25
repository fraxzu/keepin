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
	return mygo.WindowState{X: int(float64(x) / scale), Y: int(float64(y) / scale), Width: w, Height: h,
		PixelX: x, PixelY: y, PixelWidth: int(float64(w) * scale), PixelHeight: int(float64(h) * scale)}
}

func TestPlaceWindow(t *testing.T) {
	full := []mygo.Display{screenAt(0, 0, 1920, 1080, 1, true)}
	laptop := []mygo.Display{screenAt(0, 0, 1280, 720, 1.5, true)} // 1920×1080 at 150%
	// A laptop at 150% with a screen at 100% right of it, whose corner is at
	// pixel 1920, and the reverse with one at 175% left of a 4K at 200%.
	right := []mygo.Display{screenAt(0, 0, 1280, 720, 1.5, true), screenAt(1920, 0, 1920, 1080, 1, false)}
	left := []mygo.Display{screenAt(0, 0, 1920, 1080, 2, true), screenAt(-1463, 370, 1463, 914, 1.75, false)}

	for _, tt := range []struct {
		name  string
		st    mygo.WindowState
		on    []mygo.Display
		keeps bool
	}{
		{"in the middle", stateAt(300, 200, 1000, 700, 1), full, true},
		{"snapped, its borders past the edge", stateAt(-7, 0, 974, 1039, 1), full, true},
		{"the first start's own place at 150%", stateAt(240, -6, 960, 680, 1.5), laptop, true},
		{"150%", stateAt(150, 90, 900, 600, 1.5), laptop, true},
		{"smallest", stateAt(0, 0, windowMinWidth, windowMinHeight, 1), full, true},
		{"partly past the right edge", stateAt(1600, 200, 960, 680, 1), full, true},
		{"on the second screen", stateAt(2200, 100, 1500, 900, 1), right, true},
		{"on the second screen at 175%", stateAt(-2400, 700, 1000, 700, 1.75), left, true},
		{"second screen unplugged", stateAt(2200, 100, 1200, 700, 1), laptop, false},
		{"second screen left unplugged", stateAt(-2400, 700, 1000, 700, 1.75), left[:1], false},
		{"larger than the screen, its scale raised", stateAt(100, 50, 1800, 1000, 1), laptop, false},
		{"too tall for the taskbar", stateAt(0, 0, 1000, 1070, 1), full, false},
		{"fits the big screen, is on the small one", stateAt(100, 0, 1800, 900, 1.5), right, false},
		{"title bar above the screen", stateAt(300, -400, 1000, 700, 1), full, false},
		{"title bar under the taskbar", stateAt(300, 1000, 1000, 700, 1), full, false},
		{"only its buttons in reach", stateAt(-900, 200, 1000, 700, 1), full, false},
		{"no pixels", mygo.WindowState{X: 100, Y: 100, Width: 900, Height: 600}, full, false},
		{"empty", mygo.WindowState{}, full, false},
		{"negative size", stateAt(100, 100, -900, -600, 1), full, false},
		{"tiny", stateAt(100, 100, 5, 5, 1), full, false},
		{"beyond any desktop", mygo.WindowState{X: 1, Y: 1, Width: 900, Height: 600,
			PixelX: 1 << 62, PixelY: 1 << 62, PixelWidth: 1 << 62, PixelHeight: 1 << 62}, full, false},
	} {
		for _, maximized := range []bool{false, true} {
			st := tt.st
			st.Maximized = maximized
			want := st
			if !tt.keeps {
				a := tt.on[0].WorkArea
				w, h := min(windowWidth, a.Width), min(windowHeight, a.Height)
				want = mygo.WindowState{X: (a.Width - w) / 2, Y: (a.Height - h) / 2, Width: w, Height: h, Maximized: maximized}
			}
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
	st := stateAt(300, 200, 1000, 700, 1)
	for _, tt := range []struct {
		name                      string
		maximized, full           bool // as MyGo saw the window at the close
		minimized, before, expect bool // maximized before it was minimized
	}{
		{name: "normal"},
		{name: "maximized", maximized: true, before: true, expect: true},
		{name: "full screen", full: true},
		{name: "minimized", minimized: true},
		{name: "minimized from maximized", minimized: true, before: true, expect: true},
	} {
		s := testWindowStore(path, nil)
		s.maximized, s.minimized = tt.before, func() bool { return tt.minimized }
		at := st
		at.Maximized, at.FullScreen = tt.maximized, tt.full
		save(t, s, at)
		s.wait(10 * time.Second)
		want := st
		want.Maximized = tt.expect
		if got, ok := load(); !ok || got != want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, want)
		}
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
