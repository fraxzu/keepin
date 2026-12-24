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

	"keepin.my.id/desktop/internal/engine"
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
				shoot1(t, tt, "segmen-"+name)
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

// TestFormatsAreAlike: the formats of a video are tiles of one size, each row
// as far from the left as from the right, however many there are.
func TestFormatsAreAlike(t *testing.T) {
	for _, look := range []struct{ width, scale float32 }{{320, 1}, {407, 1}, {360, 1.5}} {
		for n := 1; n <= 9; n++ {
			name := fmt.Sprintf("%.0f-%.1f-%d", look.width, look.scale, n)
			t.Run(name, func(t *testing.T) {
				e := &fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
					r := video()
					first := r.Options[0]
					r.Options = nil
					for i, c := range []int{4320, 2160, 1440, 1080, 720, 480, 360, 240, 144}[9-n:] {
						o := first
						o.ID, o.Class, o.Width, o.Height, o.Size, o.FPS = fmt.Sprint(c), c, c*16/9, c, int64(420_000_000>>i), 60
						if c > 1080 {
							o.VideoCodec = "av01.0.12M.08"
						}
						r.Options = append(r.Options, o)
					}
					return r, nil
				}}
				a := newApp(t.TempDir(), e, &fakePhone{})
				tt := ui.NewTester(a.view, look.width, 1400)
				tt.SetPreferences(ui.Preferences{TextScale: look.scale})
				defer func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					a.close(ctx)
					tt.Close()
					a.pictures.reads.Wait()
				}()
				a.input.Set(watch)
				a.check()
				until(t, tt, "formats", func() bool { return a.lookup.Peek() != nil })
				for range 6 {
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
				}
				shoot1(t, tt, "format-"+name)
				lines := map[int][2]float32{} // the free room at both ends
				var size ui.Rect
				for i, o := range a.lookup.Peek().Options {
					info, ok := tt.AccessNamed(optionLabel(o))
					if !ok {
						t.Fatalf("no %q", optionLabel(o))
					}
					b := info.Bounds
					if i == 0 {
						size = b
					}
					if math.Abs(float64(b.W-size.W)) > 1 || math.Abs(float64(b.H-size.H)) > 1 {
						t.Errorf("%s is %.0f x %.0f, the first %.0f x %.0f", o.ID, b.W, b.H, size.W, size.H)
					}
					y := int(math.Round(float64(b.Y)))
					ends, seen := lines[y]
					if !seen {
						ends[0] = b.X
					}
					ends[1] = look.width - b.X - b.W
					lines[y] = ends
				}
				if n == 8 && look.width == 407 && len(lines) != 2 {
					t.Errorf("eight formats stand in %d rows, want four and four", len(lines))
				}
				for _, ends := range lines {
					if math.Abs(float64(ends[0]-ends[1])) > 1 {
						t.Errorf("a row is %.0f from the left and %.0f from the right", ends[0], ends[1])
					}
				}
			})
		}
	}
}

// shoot1 draws the window into KEEPIN_SHOTS, when set.
func shoot1(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("KEEPIN_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
