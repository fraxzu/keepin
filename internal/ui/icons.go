package ui

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icons are Keepin's own, drawn on a 24 grid with 2-wide strokes. They
// take the color of the text around them.
func icon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

var (
	// Keepin's mark: a download arrow in a rounded square.
	iconLogo     = icon(`<rect x="3" y="3" width="18" height="18" rx="5"/><path d="M12 7v8"/><path d="M8.5 11.5 12 15l3.5-3.5"/><path d="M8 18h8"/>`)
	iconDownload = icon(`<path d="M12 4v11"/><path d="M7 10l5 5 5-5"/><path d="M5 20h14"/>`)
	iconQueue    = icon(`<path d="M8 6h12"/><path d="M8 12h12"/><path d="M8 18h12"/><circle cx="4" cy="6" r="1"/><circle cx="4" cy="12" r="1"/><circle cx="4" cy="18" r="1"/>`)
	iconHistory  = icon(`<path d="M3 12a9 9 0 1 0 3-6.7"/><path d="M3 4v4h4"/><path d="M12 7v5l3 2"/>`)
	iconSettings = icon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>`)
	iconLink     = icon(`<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>`)
	iconPaste    = icon(`<rect x="8" y="3" width="8" height="4" rx="1"/><path d="M16 5h2a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2"/>`)
	iconSearch   = icon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	iconFolder   = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	iconClose    = icon(`<path d="M6 6l12 12"/><path d="M18 6 6 18"/>`)
	iconCheck    = icon(`<path d="m5 12 4.5 4.5L19 7"/>`)
	iconAlert    = icon(`<path d="M12 3 2 20h20z"/><path d="M12 10v4"/><path d="M12 17h.01"/>`)
	iconInfo     = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 8h.01"/>`)
	iconBack     = icon(`<path d="M15 5l-7 7 7 7"/>`)
	iconRetry    = icon(`<path d="M20 11a8 8 0 1 0-2.3 5.7"/><path d="M20 4v7h-7"/>`)
	iconPlay     = icon(`<path d="M7 5v14l11-7z"/>`)
	iconMusic    = icon(`<path d="M9 18V6l10-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="16" r="2.5"/>`)
	iconQuality  = icon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m10 9 5 3-5 3z"/>`)
)

// Glyph returns an icon of Keepin's drawing style from its SVG shapes, for
// a host with controls of its own.
func Glyph(shapes string) *ui.SVG { return icon(shapes) }

// The icons the Android app shares with the desktop.
var (
	IconDownload, IconQueue, IconHistory, IconSettings = iconDownload, iconQueue, iconHistory, iconSettings
	IconLink, IconPaste, IconSearch, IconClose         = iconLink, iconPaste, iconSearch, iconClose
	IconCheck, IconAlert, IconRetry, IconFolder        = iconCheck, iconAlert, iconRetry, iconFolder
)

// StatusColors are the text and fill of a status: "success", "warning",
// "error", "info", or neutral.
func StatusColors(kind string) (fg s.Color, bg func() s.Color) { return statusColors(kind) }

// AppIcon draws Keepin's icon px pixels wide. Call it outside a window's
// frame.
func AppIcon(px int) *image.RGBA {
	return ui.Render(func() {
		// Keep the window background out of the rounded icon's corners.
		theme := ui.LightTheme()
		theme.Background = s.Transparent
		ui.Current().SetTheme(theme)

		ui.Column().Style(s.Width(64), s.Height(64), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Hex("#15110C")), s.Radius(16)).Children(func() {
			LogoMark(s.Hex("#FFFFFF"), 44)
		})
	}, 64, 64, float32(px)/64)
}

// LogoMark shows Keepin's mark in a color.
func LogoMark(color s.Color, size float32) ui.Element {
	return ui.Icon(iconLogo).Style(s.Width(size), s.Height(size), s.TextColor(color))
}
