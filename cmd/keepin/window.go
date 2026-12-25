package main

import (
	"log"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"keepin.my.id/desktop/internal/fsutil"
)

// The window's size at the first start and its smallest, in DIPs.
const (
	windowWidth     = 960
	windowHeight    = 680
	windowMinWidth  = 560
	windowMinHeight = 420
)

// windowKey names the window to MyGo, which gives it back its last size and
// place before it shows (mygo.WindowOptions.StateKey).
const windowKey = "main"

// windowSchema is the version of window.json this Keepin writes.
const windowSchema = 1

type windowFile struct {
	SchemaVersion int               `json:"schemaVersion"`
	Window        *mygo.WindowState `json:"window,omitempty"`
}

// windowStore keeps the window's last normal size and place, and whether it
// was maximized, in window.json (mygo.WindowStateStore). A file that cannot
// be read, or a place that is not on a screen any more, gives the default.
type windowStore struct {
	file     fsutil.StateFile
	displays func() []mygo.Display
	// maximized gives where the window is maximized (maximizedAt), false
	// while it is not. Main thread only.
	maximized func() (maximizedPlace, bool)

	mu      sync.Mutex // guards state, the last loaded or the one to write
	state   mygo.WindowState
	write   sync.Mutex // one write at a time, so that the last state stays
	writing sync.WaitGroup
}

// maximizedPlace is where a maximized window is, or a minimized one that
// comes back maximized, in the screens' pixels.
type maximizedPlace struct {
	x, y  int       // where Windows would put the window back to normal
	work  pixelRect // the work area of the display it is maximized on
	scale float64   // and that display's scale
}

func newWindowStore(path string, replace func(src, dst string) error) *windowStore {
	return &windowStore{file: fsutil.StateFile{Path: path, Schema: windowSchema, Replace: replace},
		displays: mygo.Screen.Displays}
}

// watch keeps up with win. MyGo keeps a maximized window's place from before,
// saves nothing when it was maximized all along, and does not call a
// minimized window maximized, though it comes back so: as win closes, Windows
// is asked.
func (s *windowStore) watch(win interface {
	NativeHandle() uintptr
	IsFullScreen() bool
	OnClose(func(*mygo.CloseEvent)) func()
}) {
	s.maximized = func() (maximizedPlace, bool) {
		if win.IsFullScreen() {
			return maximizedPlace{}, false
		}
		return maximizedAt(win.NativeHandle())
	}
	win.OnClose(func(*mygo.CloseEvent) {
		s.mu.Lock()
		last := s.state
		s.mu.Unlock()
		if last.Width == 0 {
			return // none was loaded, so MyGo saves this one
		}
		if st := s.settle(last); st != last {
			s.keep(st)
		}
	})
}

// settle returns st with what Windows knows of a maximized window: that it is,
// and its normal place, on the display it is maximized on.
func (s *windowStore) settle(st mygo.WindowState) mygo.WindowState {
	st.FullScreen = false
	if s.maximized == nil {
		return st
	}
	at, ok := s.maximized()
	if !ok {
		return st
	}
	st.Maximized = true
	r := pixelRect{float64(at.x), float64(at.y), float64(st.Width) * at.scale, float64(st.Height) * at.scale}
	return placedAt(st, r.inside(at.work, at.scale), at.scale)
}

// LoadWindowStates gives MyGo the saved state, if it still suits the screens.
func (s *windowStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	var f windowFile
	if err := s.file.Load(&f); err != nil {
		log.Printf("keepin: window: %v", err)
		return nil, err
	}
	if f.Window == nil {
		return nil, nil
	}
	st := placeWindow(*f.Window, s.displays())
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
	return map[string]mygo.WindowState{windowKey: st}, nil
}

// SaveWindowStates keeps the state MyGo has of the window as it closes.
func (s *windowStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	if st, ok := states[windowKey]; ok {
		s.keep(s.settle(st))
	}
	return nil
}

// keep writes st beside the window's thread, which is closing the window: a
// slow disk must not hold that up.
func (s *windowStore) keep(st mygo.WindowState) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
	s.writing.Go(func() {
		s.write.Lock()
		defer s.write.Unlock()
		s.mu.Lock()
		st := s.state
		s.mu.Unlock()
		if err := s.file.Save(windowFile{SchemaVersion: windowSchema, Window: &st}); err != nil {
			log.Printf("keepin: window: %v", err)
		}
	})
}

// wait gives a write under way until limit to end.
func (s *windowStore) wait(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		s.writing.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// windowBorder is, in DIPs, a little more than the invisible border Windows
// counts around a window, which reaches past the screen's edge beside it.
const windowBorder = 8

// placeWindow returns the state st gives the window on these displays: its
// size, and its place moved inside the display most of it is on. One that is
// on none, or no longer fits, gets the default size in the middle, of the
// primary display in the first case, and stays maximized. Without a display
// it returns no state.
func placeWindow(st mygo.WindowState, displays []mygo.Display) mygo.WindowState {
	st.FullScreen = false
	i := windowDisplay(st, displays)
	if i >= 0 {
		d := displays[i]
		_, work := displayPixels(displays, i)
		if st.Width <= d.WorkArea.Width+2*windowBorder && st.Height <= d.WorkArea.Height+2*windowBorder {
			// MyGo gives the window its size in the display's scale now,
			// at the pixels it had.
			r := pixelRect{float64(st.PixelX), float64(st.PixelY), float64(st.Width) * d.ScaleFactor, float64(st.Height) * d.ScaleFactor}
			return placedAt(st, r.inside(work, d.ScaleFactor), d.ScaleFactor)
		}
	} else if i = slices.IndexFunc(displays, func(d mygo.Display) bool { return d.Primary }); i < 0 {
		return mygo.WindowState{}
	}
	d := displays[i]
	_, work := displayPixels(displays, i)
	st.Width, st.Height = min(windowWidth, d.WorkArea.Width), min(windowHeight, d.WorkArea.Height)
	r := pixelRect{w: float64(st.Width) * d.ScaleFactor, h: float64(st.Height) * d.ScaleFactor}
	r.x, r.y = work.x+(work.w-r.w)/2, work.y+(work.h-r.h)/2
	return placedAt(st, r, d.ScaleFactor)
}

// windowDisplay returns the display with the most of a window at st, as MyGo
// chooses it, or -1 when it is on none or st is not a window's.
func windowDisplay(st mygo.WindowState, displays []mygo.Display) int {
	const far = 1 << 16 // beyond any desktop
	for _, v := range []int{st.PixelX, st.PixelY, st.PixelWidth, st.PixelHeight, st.Width, st.Height} {
		if v < -far || v > far {
			return -1
		}
	}
	if st.Width < windowMinWidth || st.Height < windowMinHeight {
		return -1
	}
	saved := pixelRect{float64(st.PixelX), float64(st.PixelY), float64(st.PixelWidth), float64(st.PixelHeight)}
	on, most := -1, 0.0
	for i := range displays {
		bounds, _ := displayPixels(displays, i)
		if area := saved.overlap(bounds); area > most {
			on, most = i, area
		}
	}
	return on
}

// placedAt returns st at r on a display of that scale. MyGo goes by the
// pixels on Windows, and by X and Y only without them.
func placedAt(st mygo.WindowState, r pixelRect, scale float64) mygo.WindowState {
	round := func(v float64) int { return int(math.Round(v)) }
	st.X, st.Y = round(r.x/scale), round(r.y/scale)
	st.PixelX, st.PixelY, st.PixelWidth, st.PixelHeight = round(r.x), round(r.y), round(r.w), round(r.h)
	return st
}

// pixelRect is an area of the desktop in the screens' pixels.
type pixelRect struct{ x, y, w, h float64 }

// overlap returns the area r and o share.
func (r pixelRect) overlap(o pixelRect) float64 {
	return max(0, min(r.x+r.w, o.x+o.w)-max(r.x, o.x)) * max(0, min(r.y+r.h, o.y+o.h)-max(r.y, o.y))
}

// inside returns the window r moved into the work area of a display of that
// scale, all but its invisible border, and no larger than it.
func (r pixelRect) inside(work pixelRect, scale float64) pixelRect {
	b := windowBorder * scale
	r.w, r.h = min(r.w, work.w+2*b), min(r.h, work.h+2*b)
	r.x = max(work.x-b, min(r.x, work.x+work.w+b-r.w))
	// There is no such border above the title bar: only a window taller than
	// the work area begins above it, as one that MyGo centers.
	top := min(work.y, work.y+(work.h-r.h)/2)
	r.y = max(top, min(r.y, work.y+work.h+b-r.h))
	return r
}

// displayPixels returns the bounds and the work area of display i in pixels,
// to within one. MyGo gives them in DIPs: a display's corner in the smallest
// scale of all, and what is inside it in its own.
func displayPixels(displays []mygo.Display, i int) (bounds, work pixelRect) {
	least := displays[0].ScaleFactor
	for _, d := range displays {
		least = min(least, d.ScaleFactor)
	}
	d := displays[i]
	b, a, s := d.Bounds, d.WorkArea, d.ScaleFactor
	x, y := float64(b.X)*least, float64(b.Y)*least
	return pixelRect{x, y, float64(b.Width) * s, float64(b.Height) * s},
		pixelRect{x + float64(a.X-b.X)*s, y + float64(a.Y-b.Y)*s, float64(a.Width) * s, float64(a.Height) * s}
}

// askClose keeps win open and asks first. The question is drawn in the
// window, so one that is minimized or behind others comes to the front with
// it; not while win closes, as a session that ends takes it away anyway.
func askClose(win interface {
	Update(func())
	Focus()
}, e *mygo.CloseEvent, ask func()) {
	e.PreventDefault()
	win.Update(func() {
		ask()
		win.Focus()
	})
}
