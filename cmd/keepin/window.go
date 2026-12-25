package main

import (
	"log"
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
	// minimized reports whether the window is minimized now, and maximized
	// holds whether it was maximized before. Main thread only.
	minimized func() bool
	maximized bool

	mu      sync.Mutex // guards state, the one to write
	state   mygo.WindowState
	write   sync.Mutex // one write at a time, so that the last state stays
	writing sync.WaitGroup
}

func newWindowStore(path string, replace func(src, dst string) error) *windowStore {
	return &windowStore{file: fsutil.StateFile{Path: path, Schema: windowSchema, Replace: replace},
		displays: mygo.Screen.Displays}
}

// watch follows whether win is maximized. Windows does not call a minimized
// window maximized, though it comes back so.
func (s *windowStore) watch(win *mygo.Window) {
	s.minimized = win.IsMinimized
	win.OnMaximize(func() { s.maximized = true })
	win.OnUnmaximize(func() { s.maximized = false })
	win.OnRestore(func() { s.maximized = win.IsMaximized() })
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
	return map[string]mygo.WindowState{windowKey: placeWindow(*f.Window, s.displays())}, nil
}

// SaveWindowStates writes the state beside the window's thread: MyGo calls it
// as the window closes, which a slow disk must not hold up.
func (s *windowStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	st, ok := states[windowKey]
	if !ok {
		return nil
	}
	st.FullScreen = false
	if s.minimized != nil && s.minimized() {
		st.Maximized = s.maximized
	}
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
	return nil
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

// placeWindow returns the state st gives the window on these displays: st
// itself while it fits, else the default size in the middle of the primary
// display, maximized if st is. Without a display it returns no state.
func placeWindow(st mygo.WindowState, displays []mygo.Display) mygo.WindowState {
	st.FullScreen = false
	if windowFits(st, displays) {
		return st
	}
	for _, d := range displays {
		if d.Primary {
			a := d.WorkArea
			w, h := min(windowWidth, a.Width), min(windowHeight, a.Height)
			return mygo.WindowState{X: a.X + (a.Width-w)/2, Y: a.Y + (a.Height-h)/2, Width: w, Height: h, Maximized: st.Maximized}
		}
	}
	return mygo.WindowState{}
}

// windowFits reports whether a window at st is no larger than its display and
// has its title bar in reach on one. MyGo places it at its pixels, with its
// size in the scale of the display most of it is on, and checks only that a
// corner shows.
func windowFits(st mygo.WindowState, displays []mygo.Display) bool {
	const (
		far = 1 << 16 // beyond any desktop
		// Windows counts a border of about 7 DIPs around the visible
		// window, which reaches past the screen's edge beside it.
		border = 8
		grabX  = 200 // enough of the title bar left of its buttons
		grabY  = 60
	)
	for _, v := range []int{st.PixelX, st.PixelY, st.PixelWidth, st.PixelHeight, st.Width, st.Height} {
		if v < -far || v > far {
			return false
		}
	}
	if st.Width < windowMinWidth || st.Height < windowMinHeight || st.PixelWidth <= 0 || st.PixelHeight <= 0 {
		return false
	}
	saved := pixelRect{float64(st.PixelX), float64(st.PixelY), float64(st.PixelWidth), float64(st.PixelHeight)}
	var on *mygo.Display
	most := 0.0
	for i := range displays {
		bounds, _ := displayPixels(displays, i)
		if w, h := saved.overlap(bounds); w*h > most {
			on, most = &displays[i], w*h
		}
	}
	if on == nil || st.Width > on.WorkArea.Width+2*border || st.Height > on.WorkArea.Height+2*border {
		return false
	}
	saved.w, saved.h = float64(st.Width)*on.ScaleFactor, float64(st.Height)*on.ScaleFactor
	for i, d := range displays {
		_, work := displayPixels(displays, i)
		w, _ := saved.overlap(work)
		if w >= grabX*d.ScaleFactor && saved.y >= work.y-border*d.ScaleFactor && saved.y+grabY*d.ScaleFactor <= work.y+work.h {
			return true
		}
	}
	return false
}

// pixelRect is an area of the desktop in the screens' pixels.
type pixelRect struct{ x, y, w, h float64 }

func (r pixelRect) overlap(o pixelRect) (w, h float64) {
	return max(0, min(r.x+r.w, o.x+o.w)-max(r.x, o.x)), max(0, min(r.y+r.h, o.y+o.h)-max(r.y, o.y))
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
