package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
	"keepin.my.id/desktop/internal/update"
)

func photo(w, h int, hue uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(60 + 150*x/w), uint8(int(hue) * y / h), uint8(200 - 120*y/h), 255}
			if (x-w/2)*(x-w/2)+(y-h/2)*(y-h/2) < min(w, h)*min(w, h)/9 {
				c = color.RGBA{245, 220, 180, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

type shotEngine struct {
	fakeEngine
	pic []byte
}

func (e *shotEngine) Picture(_ context.Context, _ *platform.Media, ok func([]byte) error) ([]byte, error) {
	if e.pic == nil {
		return nil, apperr.New(apperr.Unavailable, "none")
	}
	return e.pic, ok(e.pic)
}

// TestShots draws the pages into KEEPIN_SHOTS, for people to look at.
func TestShots(t *testing.T) {
	out := os.Getenv("KEEPIN_SHOTS")
	if out == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	kui.RegisterFonts()
	for _, v := range []struct {
		name  string
		w, h  float32
		scale float32
		dark  bool
		lang  string
		short bool
	}{{"kecil", 320, 640, 1, false, "id", true}, {"sedang", 407, 904, 1, true, "id", true}, {"terang", 407, 904, 1, false, "id", false},
		{"panjang", 407, 1400, 1, true, "id", false},
		{"besar", 800, 1100, 1, false, "en", false}, {"huruf", 360, 800, 1.5, true, "id", false},
		{"es", 407, 904, 1, false, "es", false}, {"ru", 407, 904, 1, false, "ru", false}, {"hi", 407, 904, 1, false, "hi", false},
		{"pt-BR", 320, 640, 1.5, false, "pt-BR", false}, {"zh-CN", 407, 904, 1, false, "zh-CN", false}} {
		t.Run(v.name, func(t *testing.T) { shoot(t, out, v.name, v.w, v.h, v.scale, v.dark, v.lang, "", v.short) })
	}
	for _, f := range settings.Fonts()[1:] {
		t.Run(f, func(t *testing.T) { shoot(t, out, "huruf-"+f, 360, 800, 1, false, "id", f, false) })
	}
}

func shoot(t *testing.T, out, name string, w, h, scale float32, dark bool, lang, face string, short bool) {
	// Not t.TempDir, whose removal fails on Windows while a picture is read.
	root, _ := os.MkdirTemp("", "keepin-shots")
	defer os.RemoveAll(root)
	dir, _ := storage(root)
	os.MkdirAll(dir, 0o700)
	os.MkdirAll(filepath.Join(root, "pictures"), 0o700)
	st := settings.Store{Path: filepath.Join(root, "settings.json")}
	st.Update(func(s *settings.Settings) { s.Language, s.Font, s.MaxActive = lang, face, 2 })
	hist := history.New(filepath.Join(root, "history.json"), nil)
	hist.Load()
	now := time.Now()
	titles := []string{"Resep nasi goreng kampung yang gampang dan enak untuk sarapan sekeluarga", "Introducing OpenAI Voyager", "Podcast obrolan malam episode 12", "Cuplikan pertandingan", "Tur kota tua"}
	for i, title := range titles {
		e := history.Entry{Key: fmt.Sprintf("a%d", i), Title: title, Platform: []string{"tiktok", "youtube", "youtube", "x", "instagram"}[i], Format: "MP4 · 1080p", Ext: ".mp4",
			Size: int64(24_100_000 * (i + 1)), Path: filepath.Join(dir, fmt.Sprintf("f%d.mp4", i)), At: now.Add(-time.Duration(i*i*7) * time.Hour), Author: "Dapur Kita", Seconds: 75 * (i + 1)}
		if i == 2 {
			e.Format, e.Ext, e.Path = "M4A", ".m4a", filepath.Join(dir, "f2.m4a")
		}
		if i != 3 {
			f, _ := os.Create(e.Path)
			f.Truncate(e.Size)
			f.Close()
		}
		hist.Add(e)
		if i != 2 {
			size := []int{270, 480}
			if i%2 == 1 {
				size = []int{480, 270}
			}
			os.WriteFile(filepath.Join(root, "pictures", e.Key+".jpg"), photo(size[0], size[1], uint8(60+40*i)), 0o600)
		}
	}
	os.WriteFile(filepath.Join(root, "history-imported"), nil, 0o600)
	pic := photo(1280, 720, 120)
	if short {
		pic = photo(720, 1280, 120)
	}
	n := 0
	e := &shotEngine{pic: pic, fakeEngine: fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) {
			r := video()
			r.Media.Title, r.Media.Author, r.Media.Duration = "Cara membuat rak dinding sederhana dari kayu bekas", "Bengkel Rumah", 185*time.Second
			r.Options = nil
			stream := []platform.Stream{{URL: "https://example.invalid/v"}}
			for i, c := range []int{2160, 1440, 1080, 720, 480, 360, 240, 144} {
				o := planner.Option{ID: fmt.Sprint(c), Kind: planner.Video, Container: planner.MP4, Class: c, Width: c * 16 / 9, Height: c, VideoCodec: "avc1.64001f", Streams: stream, Size: int64(420_000_000 >> i)}
				if i < 2 {
					o.VideoCodec = "av01.0.12M.08"
				}
				r.Options = append(r.Options, o)
			}
			mp3 := video().Options[1]
			mp3.ID, mp3.Container, mp3.AudioCodec = "a-mp3", planner.MP3, "mp3"
			r.Options = append(r.Options, video().Options[1], mp3)
			r.Media.Streams = []platform.Stream{{Width: 1920, Height: 1080}}
			if short {
				r.Media.Streams = []platform.Stream{{Width: 1080, Height: 1920}}
			}
			return r, nil
		},
		run: func(ctx context.Context, job engine.Job, p func(engine.Progress)) (*engine.Result, error) {
			n++
			if n == 2 {
				return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.VerifyHuman}
			}
			p(engine.Progress{Stage: engine.StageDownloading, Done: 48_900_000, Total: 78_200_000})
			<-ctx.Done()
			return nil, context.Cause(ctx)
		},
	}}
	a := newApp(root, e, &fakePhone{})
	a.version = "0.4.0"
	a.updates = newUpdates(&fakeUpdater{channel: "stable", st: update.State{CheckedAt: time.Now(), Available: offer()}})
	tt := ui.NewTesterWith(a.view, w, h, ui.TesterOptions{})
	tt.SetScale(2)
	tt.SetInsets(28, 0, 48, 0)
	tt.SetDark(dark)
	tt.SetPreferences(ui.Preferences{TextScale: scale})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.close(ctx)
		tt.Close()
	}()
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	save := func(page string) {
		for range 30 {
			tt.Advance(100 * time.Millisecond)
			time.Sleep(4 * time.Millisecond)
			tt.Frame()
		}
		f, err := os.Create(filepath.Join(out, name+"-"+page+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("1-awal")
	a.input.Set(watch)
	a.check()
	until(t, tt, "formats", func() bool { return a.lookup.Peek() != nil })
	save("2-pratinjau")
	a.selected.Set(len(a.lookup.Peek().Options) - 1)
	save("2-mp3")
	a.selected.Set(0)
	for i := range 3 {
		a.input.Set(watch)
		a.check()
		a.selected.Set(i + 1)
		a.download()
		if i == 0 {
			until(t, tt, "run", func() bool { return len(a.queue.Snapshot()) > 0 && a.queue.Snapshot()[0].Done > 0 })
		}
	}
	until(t, tt, "failure", func() bool {
		for _, j := range a.queue.Snapshot() {
			if j.State == jobs.Failed {
				return true
			}
		}
		return false
	})
	a.queue.Pause(3)
	time.Sleep(300 * time.Millisecond)
	tt.Advance(6 * time.Second)
	save("3-berjalan")
	a.page.Set(pageQueue)
	save("4-antrean")
	a.page.Set(pageHistory)
	save("5-riwayat")
	a.actions(a.listed.Peek()[0])
	save("6-aksi")
	a.sheet.close()
	a.page.Set(pageSettings)
	save("7-pengaturan")
	a.askLanguage()
	save("7-bahasa")
	a.sheet.close()
	a.askFont()
	save("7-huruf")
	a.sheet.close()
	for range 12 {
		tt.Scroll(ui.Point{X: w / 2, Y: h / 2}, 0, 400)
		tt.Frame()
	}
	save("8-pengaturan-akhir")
	a.showUpdate()
	save("9-pembaruan")
}
