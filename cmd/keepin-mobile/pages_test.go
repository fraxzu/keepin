package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	pics "keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
)

func jpegOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.Black)
	return pics.Encode(img)
}

func files(t *testing.T, root string, names ...string) string {
	t.Helper()
	dir, _ := storage(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("media "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func shows(tt *ui.Tester, page int, a *app) {
	a.page.Set(page)
	tt.Advance(time.Second)
}

// TikTok's covers are WebP, which showed as no picture. What Go cannot read
// goes to Android.
func TestDecodePictures(t *testing.T) {
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	p := newPictures(t.TempDir(), &fakePhone{draw: func(from, to string) (phone.Picture, error) {
		asked++
		if b, _ := os.ReadFile(from); string(b) != "heic" {
			return phone.Picture{}, errors.New("unreadable")
		}
		return phone.Picture{Made: true}, os.WriteFile(to, jpegOf(30, 40), 0o600)
	}}, func(fn func()) { fn() })
	if img, err := p.decode(context.Background(), webp); err != nil || img.Bounds().Dx() != 1 || asked != 0 {
		t.Fatalf("WebP: %v, Android asked %d times", err, asked)
	}
	if img, err := p.decode(context.Background(), []byte("heic")); err != nil || img.Bounds().Dy() != 40 {
		t.Fatalf("HEIC: %v", err)
	}
	if _, err := p.decode(context.Background(), []byte("<html>")); err == nil {
		t.Fatal("a page passed for a picture")
	}
	if left, _ := os.ReadDir(p.dir); len(left) != 0 {
		t.Fatalf("left %d files", len(left))
	}
	if b := pics.Fit(image.NewRGBA(image.Rect(0, 0, 1080, 1920)), 480).Bounds(); b.Dx() != 270 || b.Dy() != 480 {
		t.Fatalf("a tall picture became %v", b)
	}
}

// The cross empties everything of the link, stops its search for good, and
// leaves the queue and the history alone.
func TestClear(t *testing.T) {
	root := t.TempDir()
	files(t, root, "Lama.mp4")
	release := make(chan struct{})
	var calls atomic.Int32
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) {
			if calls.Add(1) == 2 {
				<-release // deaf to being canceled, as a slow platform
			}
			return video(), nil
		},
		run: func(ctx context.Context, _ engine.Job, p func(engine.Progress)) (*engine.Result, error) {
			p(engine.Progress{Stage: engine.StageDownloading, Done: 1, Total: 2})
			<-ctx.Done()
			return nil, context.Cause(ctx)
		},
	}
	a, tt := start(t, root, e, &fakePhone{})
	const cross = "Bersihkan tautan"
	if tt.HasText(cross) {
		t.Fatal("a cross without a link")
	}
	a.input.Set(watch)
	tt.Frame()
	click(t, tt, "Cari")
	until(t, tt, "formats", func() bool { return tt.HasText("Pilih format") })
	a.selected.Set(1)
	click(t, tt, "Unduh audio")
	a.input.Set(watch)
	tt.Frame()
	click(t, tt, "Cari")
	until(t, tt, "formats again", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, cross)
	if a.input.Peek() != "" || a.lookup.Peek() != nil || a.thumb.Peek() != nil || a.shot != nil || a.status.Peek() != "" || a.selected.Peek() != 0 ||
		tt.HasText("Pilih format") || tt.HasText(cross) {
		t.Fatalf("left after clearing: %q", tt.Texts())
	}

	a.input.Set("https://youtu.be/bbbbbbbbbbb")
	tt.Frame()
	click(t, tt, "Cari")
	until(t, tt, "search", func() bool { return calls.Load() == 2 && tt.HasText("Mencari video") })
	click(t, tt, cross)
	if a.looking.Peek() || tt.HasText("Mencari video") {
		t.Fatal("the search goes on")
	}
	close(release)
	time.Sleep(50 * time.Millisecond)
	tt.Frame()
	if a.lookup.Peek() != nil || a.input.Peek() != "" || tt.HasText("Pilih format") {
		t.Fatal("the answer came back after clearing")
	}

	a.input.Set("bukan tautan")
	tt.Frame()
	click(t, tt, "Cari")
	if !tt.HasText("Tautan tidak valid.") {
		t.Fatalf("no error: %q", tt.Texts())
	}
	click(t, tt, cross)
	if tt.HasText("Tautan tidak valid.") {
		t.Fatal("the error stays")
	}
	if len(a.queue.Snapshot()) != 1 || len(a.listed.Peek()) != 1 {
		t.Fatalf("queue %d, history %d", len(a.queue.Snapshot()), len(a.listed.Peek()))
	}
	if _, err := os.Stat(filepath.Join(a.dir, "Lama.mp4")); err != nil {
		t.Fatal(err)
	}
}

// Changing pages keeps each as it was and touches no download; Back leads to
// the first page, and there leaves the app to Android.
func TestNavigation(t *testing.T) {
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, _ engine.Job, p func(engine.Progress)) (*engine.Result, error) {
			p(engine.Progress{Stage: engine.StageDownloading, Done: 1, Total: 4})
			<-ctx.Done()
			return nil, context.Cause(ctx)
		},
	}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.share(watch)
	until(t, tt, "formats", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, "Unduh video")
	a.input.Set("https://youtu.be/ccccccccccc")
	until(t, tt, "badge", func() bool { return tt.HasText("Antrean, 1 unduhan aktif") })
	click(t, tt, "Antrean, 1 unduhan aktif")
	until(t, tt, "job", func() bool { return tt.HasText("25%") && tt.HasExactText("Mengunduh") && tt.HasExactText("Jeda") })
	if tt.HasText("Unduh dari tautan") {
		t.Fatal("two pages at once")
	}
	click(t, tt, "Riwayat")
	click(t, tt, "Pengaturan")
	if !tt.HasText("Unduhan bersamaan") {
		t.Fatalf("settings: %q", tt.Texts())
	}
	a.sheet.show("Uji", func() { ui.Text("Isi lembar") })
	settled(t, tt, "Isi lembar")
	// Frames come one after another while a finger drags it, and only then.
	in, _ := tt.Find("Isi lembar")
	at := ui.Point{X: in.X + 5, Y: in.Y + 5}
	tt.Frame()
	if a.sheet.pace.loop.Running() {
		t.Error("frames go on under a sheet at rest")
	}
	tt.FingerDown(at)
	for range 4 {
		at.Y += 10
		tt.FingerMove(at)
	}
	if !a.sheet.pace.loop.Running() {
		t.Error("no frames asked for ahead while the sheet follows a finger")
	}
	tt.Advance(time.Second)
	if a.sheet.pace.loop.Running() {
		t.Error("frames go on under a finger at rest")
	}
	tt.FingerUp(at)
	settled(t, tt, "Isi lembar")
	tt.Key(0, ui.KeyBack)
	tt.Key(0, ui.KeyEscape) // Android's back reaches the panel as Escape
	tt.Advance(time.Second)
	if tt.HasText("Isi lembar") {
		t.Fatal("Back left the panel")
	}
	a.page.Set(pageSettings)
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.page.Peek() != pageDownload || a.input.Peek() != "https://youtu.be/ccccccccccc" {
		t.Fatalf("page %d, link %q", a.page.Peek(), a.input.Peek())
	}
	if j := a.queue.Snapshot(); len(j) != 1 || j[0].State != jobs.Downloading {
		t.Fatalf("queue %+v", j)
	}
	// A link shared from another app shows, whatever page was open.
	tt.Resize(360, 320)
	tt.Frame()
	tt.Scroll(ui.Point{X: 180, Y: 150}, 0, 600)
	tt.Advance(time.Second)
	if r, ok := tt.Find("Unduh dari tautan"); ok && r.Y >= 0 {
		t.Fatalf("not scrolled: %+v", r)
	}
	a.page.Set(pageHistory)
	a.share("https://youtu.be/ddddddddddd")
	tt.Advance(time.Second)
	if r, ok := tt.Find("Unduh dari tautan"); !ok || r.Y < 0 {
		t.Fatalf("the page stays scrolled past the field: %+v", r)
	}
	if a.page.Peek() != pageDownload {
		t.Fatal("a shared link is looked up out of sight")
	}
	// A message covers no part of the navigation, on any phone.
	tt.SetInsets(24, 0, 48, 0)
	a.toast("Pesan uji", "", nil)
	tt.Advance(500 * time.Millisecond)
	if r, ok := tt.Find("Pesan uji"); !ok {
		t.Fatal("no message")
	} else if bar, _ := tt.Find("Navigasi utama"); r.Y+r.H > bar.Y {
		t.Fatalf("message %+v over the navigation %+v", r, bar)
	}
	// The last controls stay above Android's bar and the keyboard.
	tt.SetInsets(24, 0, 48, 0)
	tt.Resize(360, 640)
	tt.Frame()
	if r, ok := tt.Find("Pengaturan"); !ok || r.Y+r.H > 640-48 {
		t.Fatalf("navigation at %+v", r)
	}
	tt.SetInsets(24, 0, 300, 0)
	tt.Frame()
	if _, ok := tt.Find("Pengaturan"); ok {
		t.Fatal("the navigation stands on the keyboard")
	}
}

// The files of an earlier Keepin join the history once. Entries and files
// go one by one: neither takes the other along.
func TestHistoryAndFiles(t *testing.T) {
	root := t.TempDir()
	dir := files(t, root, "Satu.mp4", "Dua.m4a")
	p := &fakePhone{draw: func(from, to string) (phone.Picture, error) {
		if strings.HasSuffix(from, ".m4a") {
			return phone.Picture{Millis: 5000}, nil
		}
		return phone.Picture{Made: true, Width: 720, Height: 1280, Millis: 61000}, os.WriteFile(to, jpegOf(270, 480), 0o600)
	}}
	a, tt := start(t, root, &fakeEngine{}, p)
	shows(tt, pageHistory, a)
	// A frame of the file stands for the picture it never had.
	until(t, tt, "what the file tells", func() bool { return tt.HasText("MP4\u00a0· 720p") && tt.HasExactText("01:01") })
	pic := a.pictures.path(fileID("Satu.mp4"))
	until(t, tt, "picture", func() bool { _, err := os.Stat(pic); return err == nil })
	act(t, tt, "Satu", "Hapus dari riwayat")
	if _, err := os.Stat(filepath.Join(dir, "Satu.mp4")); err != nil {
		t.Fatal("removing the entry took the file")
	}
	if len(a.listed.Peek()) != 1 || len(a.files.Peek()) != 2 {
		t.Fatalf("%d entries, %d files", len(a.listed.Peek()), len(a.files.Peek()))
	}
	click(t, tt, "File tersimpan")
	if !tt.HasExactText("Satu") {
		t.Fatalf("the file is out of reach: %q", tt.Texts())
	}
	shows(tt, pageHistory, a)
	tt.Advance(5 * time.Second)
	a.clearHistory()
	tt.Frame()
	if len(a.listed.Peek()) != 0 || len(a.files.Peek()) != 2 {
		t.Fatal("clearing the history")
	}

	// The next start imports nothing again.
	b, _ := start(t, root, &fakeEngine{}, p)
	if len(b.listed.Peek()) != 0 || len(b.files.Peek()) != 2 {
		t.Fatalf("after a restart: %d entries, %d files", len(b.listed.Peek()), len(b.files.Peek()))
	}
	if _, err := os.Stat(pic); err != nil {
		t.Fatal("the picture of a kept file went")
	}
}

// Every file an earlier Keepin left joins the history, whatever its name.
func TestEarlierFilesJoinHistory(t *testing.T) {
	names := []string{"Introducing OpenAI Voyager.mp4", "Introducing OpenAI Voyager (2).mp4", "Sintel - Open Movie by Blender Foundation.mp4",
		"Lebih penting \U0001F639 #masukberanda #foryou #meme.mp4", "Video by some_one_.98.mp4", "Claude - Two much more inte.mp4"}
	root := t.TempDir()
	files(t, root, names...)
	a, _ := start(t, root, &fakeEngine{}, &fakePhone{})
	if len(a.listed.Peek()) != len(names) || len(a.files.Peek()) != len(names) {
		t.Fatalf("%d entries, %d files", len(a.listed.Peek()), len(a.files.Peek()))
	}
}

// A process lives past midnight: coming back the next day, or a download that
// ends then, moves the earlier ones from today to yesterday.
func TestDaysMoveOn(t *testing.T) {
	root := t.TempDir()
	files(t, root, "Satu.mp4")
	noon := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(root, "media", "Satu.mp4"), noon, noon); err != nil {
		t.Fatal(err)
	}
	a, tt := start(t, root, &fakeEngine{}, &fakePhone{})
	now := noon.Add(time.Hour)
	a.now = func() time.Time { return now }
	a.refresh()
	shows(tt, pageHistory, a)
	if !tt.HasExactText("Hari ini") {
		t.Fatalf("on the day: %q", tt.Texts())
	}
	shows(tt, pageDownload, a)
	if tt.HasText("Kemarin") {
		t.Fatalf("latest downloads on the day: %q", tt.Texts())
	}
	now = now.Add(20 * time.Hour)
	a.returned()
	tt.Frame()
	if !tt.HasText("Kemarin") {
		t.Errorf("latest downloads the next day: %q", tt.Texts())
	}
	shows(tt, pageHistory, a)
	if tt.HasExactText("Hari ini") || !tt.HasExactText("Kemarin") {
		t.Errorf("history the next day: %q", tt.Texts())
	}
	now = now.Add(24 * time.Hour)
	a.refresh()
	tt.Frame()
	if tt.HasExactText("Kemarin") || !tt.HasExactText("24 Desember 2026") {
		t.Errorf("after a download two days later: %q", tt.Texts())
	}
}

// The list stays where it was when midnight renames its headings, one of them
// the first row in view.
func TestPlaceStaysPastMidnight(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 0, 0, 0, time.Local)
	a := newApp(t.TempDir(), &fakeEngine{}, &fakePhone{})
	a.now = func() time.Time { return now }
	for i := range 60 {
		if err := a.history.Add(history.Entry{Key: "v" + number(i), Title: "V" + number(100+i), Ext: ".mp4", Format: "MP4",
			Path: filepath.Join(a.dir, number(i)+".mp4"), At: now.AddDate(0, 0, i/20-2).Add(time.Duration(i-60) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	a.refresh()
	tt := ui.NewTester(a.view, 360, 700)
	t.Cleanup(func() { a.close(context.Background()); tt.Close(); a.pictures.reads.Wait() })
	shows(tt, pageHistory, a)
	list, _ := tt.Find("Unduhan")
	heading := func() bool { r, ok := tt.Find("Kemarin"); return ok && r.Y <= list.Y }
	for range 500 {
		if heading() {
			break
		}
		tt.Scroll(ui.Point{X: 180, Y: 500}, 0, 10)
		tt.Frame()
	}
	was, ok := tt.Find("V139")
	if !heading() || !ok {
		t.Fatalf("no heading at the top: %q", tt.Texts())
	}
	now = now.Add(2 * time.Hour)
	a.left()
	a.returned()
	tt.Advance(time.Second)
	if got, _ := tt.Find("V139"); got != was || !tt.HasExactText("23 Desember 2026") {
		t.Errorf("the list moved from %v to %v: %q", was, got, tt.Texts())
	}
}

// A picture fetched for the preview is kept for the queue and the history,
// and is there offline after a restart.
func TestPictureStays(t *testing.T) {
	root := t.TempDir()
	e := &picEngine{pics: make(chan []byte, 1), fakeEngine: fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) {
			r := video()
			r.Media.Platform, r.Media.Author, r.Media.Duration = "tiktok", "Dapur Kita", 14700*time.Millisecond
			return r, nil
		},
		run: func(_ context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
			path := filepath.Join(job.Dir, "Video uji.mp4")
			_ = os.MkdirAll(job.Dir, 0o700)
			return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
		},
	}}
	e.pics <- jpegOf(720, 1280)
	a, tt := startEngine(t, root, e, &fakePhone{})
	a.share(watch)
	until(t, tt, "picture", func() bool { return a.thumb.Peek() != nil })
	click(t, tt, "Unduh video")
	until(t, tt, "entry", func() bool { return len(a.listed.Peek()) == 1 })
	r := a.listed.Peek()[0]
	if r.Author != "Dapur Kita" || r.Seconds != 15 || r.Platform != "tiktok" || r.Format != "MP4 · 720p" || r.Name == "" {
		t.Fatalf("entry %+v", r)
	}
	until(t, tt, "kept picture", func() bool { _, err := os.Stat(a.pictures.path(r.Key)); return err == nil })
	b, tt2 := start(t, root, &fakeEngine{}, &fakePhone{})
	shows(tt2, pageHistory, b)
	until(t, tt2, "picture after a restart", func() bool { s := b.pictures.shown[r.Key]; return s != nil && s.Peek() != nil })

	// The file goes: the entry says so and keeps its picture.
	if err := os.Remove(filepath.Join(b.dir, r.Name)); err != nil {
		t.Fatal(err)
	}
	b.refresh()
	tt2.Frame()
	if !tt2.HasText("File sudah dihapus") || b.pictures.shown[r.Key].Peek() == nil {
		t.Fatalf("a missing file: %q", tt2.Texts())
	}
	// Another download under the same name is not the old entry's file.
	files(t, root, r.Name)
	if err := b.history.Add(history.Entry{Key: "beef", Title: "Baru", Path: filepath.Join(b.dir, r.Name), At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b.refresh()
	if l := b.listed.Peek(); l[0].Name == "" || l[1].Name != "" {
		t.Fatalf("whose file: %+v", l)
	}
}

func TestSearchAndFilter(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)
	rows := []row{
		{Entry: history.Entry{Key: "1", Title: "Nasi Goreng", Platform: string(link.TikTok), At: now}},
		{Entry: history.Entry{Key: "2", Title: "Kota tua", Author: "Goreng Studio", Platform: string(link.X), At: now.Add(-10 * time.Hour)}},
		{Entry: history.Entry{Key: "3", Title: "Lain", Platform: string(link.X), At: now.AddDate(0, 0, -9)}},
	}
	text := func(ls []line) string {
		var out []string
		for _, l := range ls {
			if l.day != "" {
				out = append(out, l.day)
			} else {
				out = append(out, l.row.Key)
			}
		}
		return strings.Join(out, "|")
	}
	for _, c := range []struct{ query, platform, want string }{
		{"", "", "Hari ini|1|Kemarin|2|13 Desember 2026|3"}, {"goreng", "", "Hari ini|1|Kemarin|2"},
		{"goreng", "x", "Kemarin|2"}, {"tidak ada", "", ""},
	} {
		if got := text(lines(rows, c.query, c.platform, now)); got != c.want {
			t.Errorf("%q %q: %s", c.query, c.platform, got)
		}
	}
}

// Each setting does something at once and is there after a restart.
func TestSettings(t *testing.T) {
	root := t.TempDir()
	var running atomic.Int32
	finish := make(chan struct{})
	e := &fakeEngine{run: func(ctx context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
		running.Add(1)
		defer running.Add(-1)
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-finish:
		}
		path := filepath.Join(job.Dir, job.Option.ID+".mp4")
		_ = os.MkdirAll(job.Dir, 0o700)
		return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
	}}
	var gallery atomic.Int32
	p := &fakePhone{folder: phone.Folder{URI: "content://tree/a", Name: "Video saya"}, gallery: func(string, string) (string, error) {
		gallery.Add(1)
		return "Movies/Keepin", nil
	}}
	a, tt := start(t, root, e, p)
	if a.prefs.Peek().MaxActive != 1 {
		t.Fatalf("%d downloads at once before the user chose", a.prefs.Peek().MaxActive)
	}
	r := video()
	for _, o := range r.Options {
		if _, err := a.queue.AddChosen(r.Media, o, a.dir); err != nil {
			t.Fatal(err)
		}
	}
	until(t, tt, "one download", func() bool { return running.Load() == 1 })
	shows(tt, pageSettings, a)
	click(t, tt, "2")
	until(t, tt, "two downloads", func() bool { return running.Load() == 2 })
	click(t, tt, "720p")
	click(t, tt, "Simpan otomatis ke galeri")
	click(t, tt, "Simpan riwayat")
	click(t, tt, "Lokasi simpan")
	settled(t, tt, "Pilih folder…")
	click(t, tt, "Pilih folder…")
	until(t, tt, "folder", func() bool { return tt.HasText("Video saya") })
	tt.Advance(time.Second)
	click(t, tt, "Gelap")
	click(t, tt, "Bahasa")
	settled(t, tt, "English")
	click(t, tt, "English")
	if !tt.HasExactText("Settings") || tt.HasText("Pengaturan") || p.texts.Pause != "Pause" || p.themes[len(p.themes)-1] != settings.ThemeDark {
		t.Fatalf("language or theme: %q, %+v, %v", tt.Texts(), p.texts, p.themes)
	}
	t.Cleanup(func() { setLang("id") })
	close(finish)
	until(t, tt, "copies", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.copied) == 2 && gallery.Load() == 2 })
	until(t, tt, "files", func() bool { return len(a.files.Peek()) == 2 })
	if len(a.listed.Peek()) != 0 {
		t.Fatal("recorded with the history off")
	}
	b, tt2 := start(t, root, &fakeEngine{}, &fakePhone{})
	now := b.prefs.Peek()
	if now.MaxActive != 2 || now.Quality != "720" || !now.Gallery || now.KeepHistory() || now.CopyToName != "Video saya" || now.Theme != "dark" || now.Language != "en" {
		t.Fatalf("after a restart: %+v", now)
	}
	if !tt2.HasText("Download from a link") {
		t.Fatalf("language after a restart: %q", tt2.Texts())
	}
}

// The font chosen shows at once, in Android's own field too, and is there
// after a restart.
func TestFontChoice(t *testing.T) {
	root := t.TempDir()
	p := &fakePhone{}
	a, tt := start(t, root, &fakeEngine{}, p)
	shows(tt, pageSettings, a)
	theme := func(a *app) string { return a.ctx.Theme().Font }
	if theme(a) != "Figtree" {
		t.Fatalf("a new profile is in %s", theme(a))
	}
	files := map[string]bool{}
	fonts := settings.Fonts()
	for _, f := range append(fonts[1:], fonts[0], settings.FontNunito) {
		click(t, tt, "Jenis huruf")
		settled(t, tt, "Font perangkat")
		until(t, tt, "the choice", func() bool { _, ok := tt.AccessByRole(ui.RoleRadio, fontName(f)); return ok })
		click(t, tt, fontName(f))
		settled(t, tt, fontName(f))
		if got := a.prefs.Peek().Font; got != f || theme(a) != kui.FontFamily(f) {
			t.Fatalf("chose %q: %q in %s", f, got, theme(a))
		}
		if f == settings.FontSystem {
			if p.texts.Font != "" {
				t.Errorf("the link field has %s, not the device's own font", p.texts.Font)
			}
			continue
		}
		b, err := os.ReadFile(p.texts.Font)
		if err != nil || !bytes.Equal(b, kui.FontFile(f)) || filepath.Dir(p.texts.Font) != root {
			t.Errorf("%q: the link field has %s, %v", f, p.texts.Font, err)
		}
		files[p.texts.Font] = true
	}
	if len(files) != len(fonts)-1 {
		t.Errorf("%d files: %v", len(files), files)
	}
	q := &fakePhone{}
	b, _ := start(t, root, &fakeEngine{}, q)
	b.dress()
	if b.prefs.Peek().Font != settings.FontNunito || theme(b) != "Nunito" || q.texts.Font != p.texts.Font {
		t.Errorf("after a restart: %q in %s, %s", b.prefs.Peek().Font, theme(b), q.texts.Font)
	}
}

// Diagnostics hold codes, never what was downloaded.
func TestDiagnosticsAreAnonymous(t *testing.T) {
	e := &fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
		return nil, apperr.New(apperr.Unavailable, "rahasia "+watch)
	}}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.share(watch)
	until(t, tt, "failure", func() bool { return a.status.Peek() != "" })
	events, err := a.diag.Events()
	if err != nil || len(events) != 1 {
		t.Fatalf("%d events, %v", len(events), err)
	}
	if l := diagLine(events[0]); !strings.Contains(l, "unavailable · youtube · looking") || strings.Contains(l, "rahasia") || strings.Contains(l, "aaaa") {
		t.Fatal(l)
	}
	shows(tt, pageSettings, a)
	click(t, tt, "Diagnostik lokal")
	settled(t, tt, "unavailable")
	click(t, tt, "Hapus catatan")
	if events, _ = a.diag.Events(); len(events) != 0 {
		t.Fatal("kept after deleting")
	}
}

func TestReportInEnglish(t *testing.T) {
	const report = "Sesi pengunjung dipakai lagi\nSesi · HTTP/2.0 200\nPlayer · tanpa respons\nKoneksi dipakai lagi"
	if reportText(report) != report {
		t.Error("changed in Indonesian")
	}
	setLang("en")
	defer setLang("id")
	if got := reportText(report); got != "Visitor session used again\nSession · HTTP/2.0 200\nPlayer · no answer\nConnection used again" {
		t.Errorf("%q", got)
	}
}

// Every way a step of the fallback route can end is worded in English.
func TestReportStepsInEnglish(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	yt := youtube.New()
	yt.BaseURL = server.URL
	ctx, seen := youtube.WithDiagnostics(context.Background())
	_, _ = yt.Fetch(ctx, "aaaaaaaaaaa") // steps are shown after a request
	setLang("en")
	defer setLang("id")
	check := func(ctx context.Context, d *youtube.Diagnostics, step youtube.Step, err error, want string) {
		t.Helper()
		youtube.NoteStep(ctx, step, err)
		if got := reportText(d.String()); !strings.HasSuffix(got, "\n"+want) {
			t.Errorf("%q, want %q last", got, want)
		}
	}
	check(ctx, seen, youtube.StepBotGuard, nil, "BotGuard · worked")
	check(ctx, seen, youtube.StepBotGuard, errors.New("x"), "BotGuard · failed")
	check(ctx, seen, youtube.StepYtDlp, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.VerifyHuman}, "yt-dlp · asked to verify")
	check(ctx, seen, youtube.StepYtDlpV4, apperr.New(apperr.SourceRefused, "x"), "yt-dlp IPv4 · refused")
	check(ctx, seen, youtube.StepYtDlpV6, apperr.New(apperr.RateLimited, "x"), "yt-dlp IPv6 · asked to wait")
	check(ctx, seen, youtube.StepYtDlp, apperr.New(apperr.Offline, "x"), "yt-dlp · not connected")
	gone, cancel := context.WithCancel(ctx)
	cancel()
	check(gone, seen, youtube.StepYtDlp, gone.Err(), "yt-dlp · cancelled")
}

// The rows of the formats look the same from both ends where they can, and
// none has one tile alone while another arrangement avoids it.
func TestRowsOf(t *testing.T) {
	for _, c := range []struct {
		n, columns int
		want       []int
	}{{0, 3, nil}, {1, 3, []int{1}}, {2, 3, []int{2}}, {3, 3, []int{3}}, {4, 3, []int{2, 2}}, {5, 3, []int{3, 2}}, {6, 3, []int{3, 3}},
		{7, 3, []int{2, 3, 2}}, {8, 3, []int{3, 2, 3}}, {9, 3, []int{3, 3, 3}},
		{10, 3, []int{2, 3, 3, 2}}, {11, 3, []int{3, 3, 3, 2}}, {4, 2, []int{2, 2}}, {5, 2, []int{2, 1, 2}}, {7, 2, []int{2, 2, 2, 1}},
		{8, 4, []int{4, 4}}, {7, 4, []int{4, 3}}, {6, 4, []int{3, 3}}, {5, 4, []int{3, 2}}, {9, 4, []int{3, 3, 3}}, {10, 4, []int{3, 4, 3}}} {
		if got := rowsOf(c.n, c.columns); !slices.Equal(got, c.want) {
			t.Errorf("%d in %d columns: %v, want %v", c.n, c.columns, got, c.want)
		}
	}
}

// The colors follow the video found, then the one downloading, and Android's
// own field with them, which hears of a change once.
func TestColorsFollowThePicture(t *testing.T) {
	plain := func(r, g, b uint8) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:], []byte{r, g, b, 255})
		}
		return pics.Encode(img)
	}
	step, release := make(chan struct{}), make(chan struct{})
	e := &picEngine{pics: make(chan []byte, 1), fakeEngine: fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, job engine.Job, p func(engine.Progress)) (*engine.Result, error) {
			for n := int64(1); ; n++ {
				p(engine.Progress{Stage: engine.StageDownloading, Done: n, Total: 1000})
				select {
				case <-step:
				case <-release:
					path := filepath.Join(job.Dir, "Video uji.mp4")
					_ = os.MkdirAll(job.Dir, 0o700)
					return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
				case <-ctx.Done():
					return nil, context.Cause(ctx)
				}
			}
		},
	}}
	p := &fakePhone{}
	a, tt := startEngine(t, t.TempDir(), e, p)
	in := func(tint string) {
		t.Helper()
		until(t, tt, "the colors of "+tint, func() bool {
			now := a.ctx.Theme()
			_, _, light := kui.FieldColors(tint, false)
			text, hint, dark := kui.FieldColors(tint, true)
			return now.Accent == kui.Theme(tint, now.Dark).Accent && p.texts.Light.Fill == light &&
				p.texts.Dark.Text == text && p.texts.Dark.Hint == hint && p.texts.Dark.Fill == dark
		})
	}
	const blue = "hue:270"
	e.pics <- plain(30, 60, 220)
	a.share(watch)
	until(t, tt, "picture", func() bool { return a.thumb.Peek() != nil })
	in(settings.TintKeepin) // off: nothing changes

	shows(tt, pageSettings, a)
	click(t, tt, "Ikuti gambar video")
	if !a.prefs.Peek().FollowPicture {
		t.Fatal("the switch is not saved")
	}
	in(blue)
	shows(tt, pageDownload, a)
	click(t, tt, "Unduh video")
	until(t, tt, "download", func() bool { js := a.jobs.Peek(); return len(js) == 1 && js[0].State == jobs.Downloading })
	if a.lookup.Peek() != nil {
		t.Fatal("the result is still shown")
	}
	in(blue)
	told := len(p.themes)
	for n := range int64(20) {
		step <- struct{}{}
		until(t, tt, "progress", func() bool { return a.jobs.Peek()[0].Done >= n+2 })
	}
	if len(p.themes) != told {
		t.Errorf("Android dressed %d times as the numbers changed", len(p.themes)-told)
	}
	// Another tint shows once nothing is downloading.
	a.set(func(s *settings.Settings) { s.Tint = settings.TintSea })
	in(blue)
	close(release)
	in(settings.TintSea)

	// A gray picture leaves the chosen one, and the setting stays.
	e.pics <- plain(90, 90, 90)
	a.recent = lookupCache{}
	a.share("https://www.youtube.com/watch?v=bbbbbbbbbbb")
	until(t, tt, "gray picture", func() bool { return a.thumb.Peek() != nil && a.thumbTint.Peek() != "" })
	in(settings.TintSea)
	if got := a.settings.Current(); !got.FollowPicture || got.Tint != settings.TintSea {
		t.Errorf("saved %+v", got)
	}
}
