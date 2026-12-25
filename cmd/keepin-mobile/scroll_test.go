package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/history"
	kui "keepin.my.id/desktop/internal/ui"
)

// scrollApp shows the app on a phone of 1080 by 2400 pixels, with a hundred
// downloads in its history.
func scrollApp(tb testing.TB) (*app, *ui.Tester) {
	tb.Helper()
	if err := kui.RegisterFonts(); err != nil {
		tb.Fatal(err)
	}
	root, err := os.MkdirTemp("", "keepin-scroll")
	if err != nil {
		tb.Fatal(err)
	}
	dir, _ := storage(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		tb.Fatal(err)
	}
	hist := history.New(filepath.Join(root, "history.json"), nil)
	hist.Load()
	for i := range 100 {
		e := history.Entry{Key: fmt.Sprintf("a%d", i), Title: fmt.Sprintf("Resep nasi goreng kampung %d yang gampang dan enak", i), Platform: "youtube",
			Format: "MP4 · 1080p", Ext: ".mp4", Size: 1000, Path: filepath.Join(dir, fmt.Sprintf("f%d.mp4", i)), At: time.Now().Add(-time.Duration(i) * time.Hour), Author: "Dapur Kita", Seconds: 75}
		if err := os.WriteFile(e.Path, bytes.Repeat([]byte("x"), 1000), 0o600); err != nil {
			tb.Fatal(err)
		}
		if err := hist.Add(e); err != nil {
			tb.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(root, "history-imported"), nil, 0o600)
	a := newApp(root, &fakeEngine{}, &fakePhone{})
	tt := ui.NewTester(a.view, 393, 873)
	tt.SetScale(2.75)
	tt.SetInsets(28, 0, 16, 0)
	tb.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.close(ctx)
		tt.Close()
		a.pictures.reads.Wait()
		os.RemoveAll(root)
	})
	return a, tt
}

// openAt shows a page and waits for what it reads in the background.
func openAt(a *app, tt *ui.Tester, page int) {
	a.page.Set(page)
	for range 10 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
}

var middle = ui.Point{X: 196, Y: 500}

// Scrolling only moves the settings: nothing is laid out by size, no text is
// shaped and no binding runs again.
func TestScrollingSettingsOnlyPaints(t *testing.T) {
	a, tt := scrollApp(t)
	openAt(a, tt, pageSettings)
	before := tt.Stats()
	for range 60 {
		tt.Scroll(middle, 0, 23.7)
	}
	s := tt.Stats()
	if made, measured, shaped, ran := s.Made-before.Made, s.Measured-before.Measured, s.Shaped-before.Shaped, s.Bindings-before.Bindings; made+measured+shaped+ran != 0 {
		t.Errorf("60 frames made %d elements, measured %d, shaped %d texts and ran %d bindings", made, measured, shaped, ran)
	}
}

// The pages have no background of their own: the window's shows, in the
// theme's color, up to its edges.
func TestWindowFillsThePages(t *testing.T) {
	a, tt := scrollApp(t)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		openAt(a, tt, pageSettings)
		tt.Advance(time.Second)
		want := a.ctx.Theme().Background
		img := tt.Image()
		b := img.Bounds()
		for _, p := range [][2]int{{2, 2}, {b.Dx() / 2, 90}, {4, b.Dy() / 2}, {b.Dx() - 3, b.Dy() - 3}} {
			if c := img.RGBAAt(p[0], p[1]); c.R != want.R || c.G != want.G || c.B != want.B || c.A != 255 {
				t.Errorf("dark %v: %v at %v, want %v", dark, c, p, want)
			}
		}
	}
}

func benchScroll(b *testing.B, page int) {
	a, tt := scrollApp(b)
	openAt(a, tt, page)
	b.ReportAllocs()
	before := tt.Stats()
	dy, n := float32(23.7), 0
	for b.Loop() {
		tt.Scroll(middle, 0, dy)
		if n++; n%30 == 0 {
			dy = -dy
		}
	}
	s := tt.Stats()
	b.ReportMetric(float64(s.Painted-before.Painted)/float64(b.N), "painted/op")
	b.ReportMetric(float64(s.Shaped-before.Shaped)/float64(b.N), "shaped/op")
}

func BenchmarkScrollSettings(b *testing.B) { benchScroll(b, pageSettings) }
func BenchmarkScrollHistory(b *testing.B)  { benchScroll(b, pageHistory) }
