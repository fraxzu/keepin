package main

import (
	"context"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
)

// TestSegmentsAreAlike: the choices of a setting are as large as one another
// and fill their lines, in every language, on narrow phones and with large
// text.
func TestSegmentsAreAlike(t *testing.T) {
	t.Cleanup(func() { setLang("id") })
	for _, l := range i18n.Languages() {
		for _, look := range []struct{ width, scale float32 }{{320, 1}, {407, 1}, {360, 1.5}, {800, 1}} {
			name := fmt.Sprintf("%s-%.0f-%.1f", l.Lang, look.width, look.scale)
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				st := settings.Store{Path: filepath.Join(root, "settings.json")}
				if _, err := st.Update(func(s *settings.Settings) { s.Language = string(l.Lang) }); err != nil {
					t.Fatal(err)
				}
				a := newApp(root, &fakeEngine{}, &fakePhone{})
				tt := ui.NewTester(a.view, look.width, 2800)
				tt.SetPreferences(ui.Preferences{TextScale: look.scale})
				defer func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					a.close(ctx)
					tt.Close()
					a.pictures.reads.Wait()
				}()
				shows(tt, pageSettings, a)
				for range 4 {
					tt.Frame()
				}
				if dir := os.Getenv("KEEPIN_SHOTS"); dir != "" {
					f, err := os.Create(filepath.Join(dir, "segmen-"+name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
				}
				for _, group := range [][]string{
					{trf("Video %s", "Video %s", "MP4"), trf("Audio %s", "Audio %s", "M4A"), trf("Audio %s", "Audio %s", "MP3"), trf("Audio %s", "Audio %s", "WebM")},
					{tr("Tertinggi", "Highest"), "1080p", "720p", "480p"},
					{"1", "2", "3", "4"},
					{tr("Sistem", "System"), tr("Terang", "Light"), tr("Gelap", "Dark")},
				} {
					lines := map[int]int{}
					var first ui.Rect
					for i, choice := range group {
						info, ok := tt.AccessNamed(choice)
						if !ok {
							t.Fatalf("no %q", choice)
						}
						b := info.Bounds
						if i == 0 {
							first = b
						}
						if math.Abs(float64(b.W-first.W)) > 1 || math.Abs(float64(b.H-first.H)) > 1 {
							t.Errorf("%q is %.0f x %.0f, %q %.0f x %.0f", choice, b.W, b.H, group[0], first.W, first.H)
						}
						lines[int(math.Round(float64(b.Y)))]++
					}
					per := len(group) / len(lines)
					for _, n := range lines {
						if n != per {
							t.Errorf("%q stand uneven in their lines: %v", group, lines)
						}
					}
				}
			})
		}
	}
}
