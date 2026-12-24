package ui

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
)

const pangram = "Hamburgefonstiv 0123 Qyz"

// sample draws text in a family at a weight, large.
func sample(t testing.TB, family string, w s.Weight, text string) *image.RGBA {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#FFFFFF")), s.Padding(12)).Children(func() {
			ui.Text(text).Style(s.Font(family), s.FontSize(40), s.FontWeight(w), s.TextColor(s.Hex("#000000")), s.SingleLine(true))
		})
	}, 640, 80, ui.TesterOptions{})
	defer tt.Close()
	tt.Frame()
	img := tt.Image()
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

// ink is how much of a sample is black.
func ink(img *image.RGBA) (sum float64) {
	for i := 0; i < len(img.Pix); i += 4 {
		sum += float64(255-img.Pix[i]) / 255
	}
	return
}

// apart is how much two samples differ, as a part of the ink of the first.
func apart(a, b *image.RGBA) float64 {
	d := 0.0
	for i := 0; i < len(a.Pix); i += 4 {
		d += max(float64(a.Pix[i])-float64(b.Pix[i]), float64(b.Pix[i])-float64(a.Pix[i])) / 255
	}
	return d / ink(a)
}

// Every typeface in the program registers and draws its own shapes, at
// three weights where it has them.
func TestFontsRegister(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	if len(typefaces) != len(settings.Fonts()) {
		t.Errorf("%d typefaces for %d choices", len(typefaces), len(settings.Fonts()))
	}
	plain := sample(t, figtree, s.Regular, pangram)
	for _, f := range settings.Fonts() {
		family := FontFamily(f)
		if family != typefaces[f].family {
			t.Errorf("%q is drawn in %s", f, family)
		}
		regular, medium, semibold := sample(t, family, s.Regular, pangram), sample(t, family, s.Medium, pangram), sample(t, family, s.Semibold, pangram)
		t.Logf("%-28s ink %.0f %.0f %.0f", family, ink(regular), ink(medium), ink(semibold))
		if f != settings.FontFigtree && apart(regular, plain) < 0.2 {
			t.Errorf("%s looks like Figtree", family)
		}
		if ink(semibold) < 1.08*ink(regular) {
			t.Errorf("%s: its Semibold is no heavier than its Regular", family)
		}
		if f != settings.FontComic && f != settings.FontSystem && !(ink(medium) > 1.02*ink(regular) && ink(semibold) > 1.02*ink(medium)) {
			t.Errorf("%s: its Medium is not between", family)
		}
		if dir := os.Getenv("KEEPIN_SHOTS"); dir != "" {
			sheet := image.NewRGBA(image.Rect(0, 0, 640, 240))
			for i, img := range []*image.RGBA{regular, medium, semibold} {
				draw.Draw(sheet, image.Rect(0, 80*i, 640, 80*i+80), img, image.Point{}, draw.Src)
			}
			savePNG(t, filepath.Join(dir, "huruf-berat-"+family+".png"), sheet)
		}
	}
	if FontFamily("a later one") != figtree || FontName("en", "a later one") != "Figtree" || len(FontFile("a later one")) == 0 {
		t.Error("an unknown font is not Figtree")
	}
}

func savePNG(t testing.TB, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// The weights cut out of a variable font for Android are what DirectWrite
// draws of the same file by itself.
func TestCutWeights(t *testing.T) {
	for _, f := range []string{settings.FontNunito, settings.FontAtkinson, settings.FontJetBrains} {
		face := typefaces[f]
		if !face.cut {
			t.Fatalf("%s is not cut", face.name)
		}
		start := time.Now()
		all, err := cuts(face.files[0])
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d bytes, cut in %v to %d, %d and %d", face.name, len(face.files[0]), time.Since(start), len(all[0]), len(all[1]), len(all[2]))
		for i, w := range []s.Weight{s.Regular, s.Medium, s.Semibold} {
			// Each alone in its family, for Windows to draw it as it is.
			family := fmt.Sprintf("%s Cut %d", face.family, w)
			if err := ui.RegisterFont(all[i], family); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{pangram, "ÅéğßñÇœ—“&@%", "Привет, мир"} {
				if f == settings.FontAtkinson && text[0] == "П"[0] {
					continue // it has no Cyrillic
				}
				a, b := sample(t, FontFamily(f), w, text), sample(t, family, s.Regular, text)
				// The kerning, which stays that of the default weight, and a
				// letter's place between two pixels are all that may differ.
				if d := apart(a, b); d > 0.06 {
					t.Errorf("%s %v %q: %.3f apart", face.name, w, text, d)
				}
			}
		}
	}
}

// The font chosen shows at once, is saved, and goes back when it is not.
func TestFontChoice(t *testing.T) {
	h := newP4Harness(t, p4Opts{jobs: picJobs(), w: 960, h: 900})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.has("Jenis huruf") })
	font := func() string { return h.app.m.ctx.Theme().Font }
	if a, ok := h.tt.AccessByRole(ui.RolePopUpButton, "Jenis huruf"); !ok || a.Value != "Figtree" || font() != figtree {
		t.Fatalf("a new profile has %+v, %v, %s", a, ok, font())
	}
	pick := func(name string) {
		t.Helper()
		if err := h.reach("Jenis huruf"); err != nil {
			t.Fatal(err)
		}
		h.until(name, func() bool { _, ok := h.tt.AccessByRole(ui.RoleListItem, name); return ok })
		if err := h.tt.Click(name); err != nil {
			t.Fatal(err)
		}
		h.tt.Frame()
	}
	order := settings.Fonts()
	for _, f := range append(order[1:], order[0]) {
		name := FontName(i18n.ID, f)
		pick(name)
		if st, err := h.store.Load(); err != nil || st.Font != f {
			t.Fatalf("saved %q, %v; want %q", st.Font, err, f)
		}
		if font() != typefaces[f].family {
			t.Errorf("%s is drawn in %s", name, font())
		}
		if a, ok := h.tt.AccessByRole(ui.RolePopUpButton, "Jenis huruf"); !ok || a.Value != name {
			t.Errorf("%s: the choice reads %+v, %v", name, a, ok)
		}
	}
	pick("Lora")
	h.store.Replace = func(string, string) error { return errors.New("the disk is full") }
	pick("Nunito")
	if h.app.m.saveErr.Peek() == "" || h.app.m.font.Peek() != settings.FontLora || font() != "Lora" {
		t.Errorf("after a failed save: %q, %q, %s", h.app.m.saveErr.Peek(), h.app.m.font.Peek(), font())
	}
	if a, ok := h.tt.AccessByRole(ui.RolePopUpButton, "Jenis huruf"); !ok || a.Value != "Lora" {
		t.Errorf("after a failed save the choice reads %+v, %v", a, ok)
	}
}

// A typeface that cannot be registered leaves the interface in Figtree.
func TestFontRefused(t *testing.T) {
	was := fonts.family
	fonts.family = map[string]string{settings.FontFigtree: figtree}
	registerFont = func([]byte, string) error { return errors.New("not a font") }
	t.Cleanup(func() { fonts.family, registerFont = was, ui.RegisterFont })
	st := settings.Defaults()
	st.Font = settings.FontComic
	h := newP4Harness(t, p4Opts{st: st})
	h.tt.Frame()
	if got := h.app.m.ctx.Theme().Font; got != figtree {
		t.Errorf("drawn in %s", got)
	}
}

// Chinese has its own font after each, for Windows' own choice would mix two.
func TestFontForChinese(t *testing.T) {
	for _, f := range settings.Fonts() {
		if got := fontFor(f, i18n.ZH); got != FontFamily(f)+", Microsoft YaHei UI" {
			t.Errorf("%q: %s", f, got)
		}
		if got := fontFor(f, i18n.RU); got != FontFamily(f) {
			t.Errorf("%q: %s", f, got)
		}
	}
}

// Pictures of every font; KEEPIN_SHOTS names the folder.
func TestFontShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	for _, f := range settings.Fonts() {
		id := "huruf-" + cmp.Or(f, "figtree")
		st := settings.Defaults()
		st.Font = f
		h := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st, w: 960, h: 760})
		h.search(bunnyURL)
		h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
		h.settle()
		h.shot(id + "-unduh")
		h.goQueue()
		h.settle()
		h.shot(id + "-antrean")
		h.tt.Key(ui.Cmd, ui.KeyComma)
		h.settle()
		h.shot(id + "-pengaturan")
		if err := h.reach("Jenis huruf"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.shot(id + "-pilihan")
		for _, lang := range []string{"id", "en", "es", "pt-BR", "ru", "hi", "zh-CN"} {
			st.Language, st.Theme = lang, settings.ThemeDark
			n := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st, w: 560, h: 520})
			n.settle()
			n.shot(id + "-sempit-" + lang + "-unduh")
			n.tt.Key(ui.Cmd, ui.KeyJ)
			n.settle()
			n.shot(id + "-sempit-" + lang + "-antrean")
			n.tt.Key(ui.Cmd, ui.KeyComma)
			n.settle()
			n.tt.Scroll(ui.Point{X: 280, Y: 300}, 0, 330)
			n.settle()
			n.shot(id + "-sempit-" + lang + "-pengaturan")
		}
	}
}
