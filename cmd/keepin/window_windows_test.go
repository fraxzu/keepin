package main

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The windows are layered ones that were given nothing to draw, so none is
// seen, and they do not take the focus.
func TestMaximizedAt(t *testing.T) {
	const (
		overlapped = 0x00CF0000 // WS_OVERLAPPEDWINDOW
		maximize   = 0x01000000 // WS_MAXIMIZE
		quiet      = 0x08080000 // WS_EX_NOACTIVATE | WS_EX_LAYERED
		x, y       = 60, 50
		w, h       = 600, 430
	)
	class, _ := windows.UTF16PtrFromString("Static")
	for _, tt := range []struct {
		name     string
		style    uintptr
		minimize bool
		want     bool
	}{
		{"normal", 0, false, false},
		{"maximized", maximize, false, true},
		{"minimized", 0, true, false},
		{"minimized from maximized", maximize, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			hwnd, _, err := user32.NewProc("CreateWindowExW").Call(quiet, uintptr(unsafe.Pointer(class)), 0, overlapped|tt.style, x, y, w, h, 0, 0, 0, 0)
			if hwnd == 0 {
				t.Skip(err) // no desktop
			}
			defer user32.NewProc("DestroyWindow").Call(hwnd)
			if tt.minimize {
				user32.NewProc("ShowWindow").Call(hwnd, 7) // SW_SHOWMINNOACTIVE
			}
			at, ok := maximizedAt(hwnd)
			if ok != tt.want {
				t.Fatalf("maximized %v", ok)
			}
			if ok && (at.x != x || at.y != y || at.scale < 1 || at.work.w <= 0 || at.work.h <= 0) {
				t.Errorf("got %+v", at)
			}
		})
	}
	if _, ok := maximizedAt(0); ok {
		t.Error("a window that is gone is maximized")
	}
}
