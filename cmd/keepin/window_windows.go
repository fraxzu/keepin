package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo     = user32.NewProc("GetMonitorInfoW")
	procGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
)

// maximizedAt asks Windows for the normal place of the window hwnd while it
// is maximized, or minimized and to come back so.
func maximizedAt(hwnd uintptr) (maximizedPlace, bool) {
	const (
		showMinimized      = 2 // SW_SHOWMINIMIZED
		showMaximized      = 3 // SW_SHOWMAXIMIZED
		restoreToMaximized = 2 // WPF_RESTORETOMAXIMIZED
		nearest            = 2 // MONITOR_DEFAULTTONEAREST
	)
	p := struct {
		length, flags, showCmd uint32
		min, max               [2]int32
		normal                 windows.Rect
	}{}
	p.length = uint32(unsafe.Sizeof(p))
	if r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p))); r == 0 {
		return maximizedPlace{}, false
	}
	if p.showCmd != showMaximized && (p.showCmd != showMinimized || p.flags&restoreToMaximized == 0) {
		return maximizedPlace{}, false
	}
	m := struct {
		size          uint32
		monitor, work windows.Rect
		flags         uint32
	}{}
	m.size = uint32(unsafe.Sizeof(m))
	monitor, _, _ := procMonitorFromWindow.Call(hwnd, nearest)
	if r, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&m))); r == 0 {
		return maximizedPlace{}, false
	}
	if procGetDpiForWindow.Find() != nil { // before Windows 10 1607
		return maximizedPlace{}, false
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return maximizedPlace{}, false
	}
	// The place leaves out a taskbar at the top or left (workspace
	// coordinates).
	return maximizedPlace{
		x:     int(p.normal.Left + m.work.Left - m.monitor.Left),
		y:     int(p.normal.Top + m.work.Top - m.monitor.Top),
		work:  pixelRect{float64(m.work.Left), float64(m.work.Top), float64(m.work.Right - m.work.Left), float64(m.work.Bottom - m.work.Top)},
		scale: float64(dpi) / 96,
	}, true
}
