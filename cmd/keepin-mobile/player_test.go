package main

import (
	"context"
	"errors"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
)

// fakePlayer is Android's player of one file. It does what it is asked at
// once, and says so.
type fakePlayer struct {
	path   string
	src    phone.Source
	told   func(phone.PlayerState)
	st     phone.PlayerState
	seeks  []time.Duration
	closed int
	shown  int // the elements that show it now
}

func (p *fakePlayer) tell(edit func(*phone.PlayerState)) {
	edit(&p.st)
	if p.closed == 0 {
		p.told(p.st)
	}
}
func (p *fakePlayer) Picture() {
	p.shown++
	ui.OnCleanup(func() { p.shown-- })
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#3060A0"))).Label("gambar bergerak")
}
func (p *fakePlayer) Play() {
	p.tell(func(st *phone.PlayerState) { st.Playing, st.Ended = st.Ready && st.Failed == "", false })
}
func (p *fakePlayer) Pause() { p.tell(func(st *phone.PlayerState) { st.Playing = false }) }
func (p *fakePlayer) Seek(to time.Duration) {
	p.seeks = append(p.seeks, to)
	p.tell(func(st *phone.PlayerState) { st.Position = to })
}
func (p *fakePlayer) SetMuted(on bool) { p.tell(func(st *phone.PlayerState) { st.Muted = on }) }
func (p *fakePlayer) Close()           { p.closed++ }

// prepared tells that the file can play, and plays it.
func (p *fakePlayer) prepared(w, h int) {
	p.tell(func(st *phone.PlayerState) {
		*st = phone.PlayerState{Ready: true, Playing: true, Picture: w > 0, Drawn: w > 0, Width: w, Height: h, Position: 2 * time.Second, Duration: 12 * time.Second}
	})
}

// playing gives a a phone that plays, and returns the players it made.
func playing(a *app) *[]*fakePlayer {
	var made []*fakePlayer
	a.player.open = func(src phone.Source, told func(phone.PlayerState)) (nativePlayer, error) {
		p := &fakePlayer{path: src.Path, src: src, told: told}
		made = append(made, p)
		return p, nil
	}
	return &made
}

func TestPlayerFromTheHistory(t *testing.T) {
	root := t.TempDir()
	dir := files(t, root, "Senja.mp4", "Lagu.mp3")
	ph := &fakePhone{}
	a, tt := start(t, root, &fakeEngine{}, ph)
	made := playing(a)
	var full [][2]bool
	a.player.fullScreen = func(on, wide bool) { full = append(full, [2]bool{on, wide}) }
	tt.Resize(360, 800)
	shows(tt, pageHistory, a)
	act(t, tt, "Senja", "Putar")
	if len(*made) != 1 || (*made)[0].path != filepath.Join(dir, "Senja.mp4") {
		t.Fatalf("players %+v", *made)
	}
	p := (*made)[0]
	settled(t, tt, "Buka di aplikasi lain")
	p.prepared(1920, 1080)
	tt.Frame()
	for _, name := range []string{"Jeda", "Posisi pemutaran", "Matikan suara", "Layar penuh", "Tutup"} {
		if _, ok := tt.AccessNamed(name); !ok {
			t.Errorf("no control named %s", name)
		}
	}
	if !tt.HasText("00:02 / 00:12") {
		t.Errorf("no clock: %q", tt.Texts())
	}
	// The smallest phones have the whole bar too, also of an hour.
	for _, long := range []time.Duration{12 * time.Second, 70 * time.Minute} {
		p.tell(func(st *phone.PlayerState) { st.Duration = long })
		for _, w := range []float32{320, 360, 412} {
			tt.Resize(w, 800)
			tt.Frame()
			if full, ok := tt.Find("Layar penuh"); !ok || full.X+full.W > w-gutter-10 {
				t.Errorf("%v at %v wide: the last button at %+v", long, w, full)
			}
		}
	}
	p.tell(func(st *phone.PlayerState) { st.Duration = 12 * time.Second })
	tt.Resize(360, 800)
	tt.Frame()
	click(t, tt, "Jeda")
	if p.st.Playing {
		t.Error("Jeda did not pause")
	}
	click(t, tt, "Putar")
	click(t, tt, "Matikan suara")
	if !p.st.Playing || !p.st.Muted {
		t.Errorf("after Putar and Matikan suara: %+v", p.st)
	}
	click(t, tt, "Nyalakan suara")

	// A finger on the slider: the sheet stays, the video follows.
	r, _ := tt.Find("Posisi pemutaran")
	y := r.Y + r.H/2
	tt.FingerDown(ui.Point{X: r.X + r.W*0.25, Y: y})
	tt.FingerMove(ui.Point{X: r.X + r.W*0.5, Y: y})
	tt.FingerMove(ui.Point{X: r.X + r.W*0.75, Y: y + 3})
	tt.FingerUp(ui.Point{X: r.X + r.W*0.75, Y: y + 3})
	if n := len(p.seeks); n == 0 || p.seeks[n-1] != 9*time.Second || !a.sheet.open.Peek() {
		t.Fatalf("seeks %v, sheet open %v", p.seeks, a.sheet.open.Peek())
	}

	// The whole screen and back, the same player going on.
	click(t, tt, "Layar penuh")
	tt.Advance(100 * time.Millisecond)
	if pic, _ := tt.Find("gambar bergerak"); pic.W != 360 || pic.H != 800 || p.shown != 1 || p.closed != 0 || !p.st.Playing {
		t.Fatalf("whole screen: picture %+v, shown %d times, closed %d, %+v", pic, p.shown, p.closed, p.st)
	}
	tt.Resize(800, 360)
	tt.SetInsets(0, 30, 20, 40)
	bar, ok := tt.Find("Keluar dari layar penuh")
	if left, _ := tt.Find("Jeda"); !ok || bar.X+bar.W > 800-30 || bar.Y+bar.H > 360-20 || left.X < 40 {
		t.Fatalf("on its side: %+v and %+v", left, bar)
	}
	tt.Advance(4 * time.Second)
	if _, ok := tt.Find("Jeda"); ok {
		t.Fatal("the bar stays over the video")
	}
	click(t, tt, "Tampilkan kontrol")
	if _, ok := tt.Find("Jeda"); !ok || !p.st.Playing {
		t.Fatal("a tap did not only bring the bar back")
	}
	tt.Key(0, ui.KeyEscape) // Android's back
	tt.Frame()
	if a.player.whole.Peek() || !a.sheet.open.Peek() || p.closed != 0 || p.shown != 1 || !p.st.Playing {
		t.Fatalf("after Back: whole %v, sheet %v, closed %d, shown %d", a.player.whole.Peek(), a.sheet.open.Peek(), p.closed, p.shown)
	}
	if !slices.Equal(full, [][2]bool{{true, true}, {false, false}}) {
		t.Fatalf("bars %v", full)
	}
	tt.Resize(360, 800)
	tt.SetInsets(0, 0, 0, 0)

	// Out of sight it pauses, and Back stops it at once.
	a.left()
	if p.st.Playing {
		t.Error("it plays on out of sight")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sheet.open.Peek() || p.closed != 1 || a.player.now.Peek() != nil {
		t.Fatalf("after Back: sheet %v, closed %d", a.sheet.open.Peek(), p.closed)
	}
	tt.Advance(time.Second)
	if p.closed != 1 || p.shown != 0 {
		t.Fatalf("closed %d times, shown %d", p.closed, p.shown)
	}
}

// The sheet taken away while the file is still being opened leaves nothing,
// and so does another file in its place.
func TestPlayerClosesWhilePreparing(t *testing.T) {
	root := t.TempDir()
	files(t, root, "Satu.mp4", "Dua.mp4")
	a, tt := start(t, root, &fakeEngine{}, &fakePhone{})
	made := playing(a)
	one, two := a.files.Peek()[0], a.files.Peek()[1]
	a.playHere(one)
	tt.Frame()
	a.sheet.close()
	tt.Frame()
	if (*made)[0].closed != 1 {
		t.Fatal("the first goes on")
	}
	a.playHere(one)
	tt.Advance(time.Second)
	a.playHere(two)
	tt.Advance(time.Second)
	if p := *made; len(p) != 3 || p[1].closed != 1 || p[2].closed != 0 || a.player.now.Peek() == nil {
		t.Fatalf("players %+v", p)
	}
	// Something else in the sheet.
	a.sheet.show("Uji", func() { ui.Text("Isi lembar") })
	tt.Advance(time.Second)
	if (*made)[2].closed != 1 || a.player.now.Peek() != nil {
		t.Fatal("it plays on under another panel")
	}
}

func TestPlayerFailures(t *testing.T) {
	root := t.TempDir()
	dir := files(t, root, "Berat.mp4")
	a, tt := start(t, root, &fakeEngine{}, &fakePhone{})
	made := playing(a)
	r := a.files.Peek()[0]
	a.playHere(r)
	tt.Advance(time.Second)
	p := (*made)[0]
	p.prepared(1920, 1080)
	click(t, tt, "Layar penuh")
	p.tell(func(st *phone.PlayerState) { *st = phone.PlayerState{Failed: phone.PlayPicture} })
	tt.Advance(time.Second)
	if a.player.whole.Peek() || !tt.HasText("hanya bisa memutar suara file ini") || tt.HasText("Layar penuh") {
		t.Fatalf("a file without its picture: %q", tt.Texts())
	}
	click(t, tt, "Buka di aplikasi lain")
	until(t, tt, "the other app's answer", func() bool { return tt.HasText("Tidak ada aplikasi yang bisa memutar file ini.") })
	p.tell(func(st *phone.PlayerState) { st.Failed = phone.PlayDecode })
	tt.Frame()
	if !tt.HasText("HP ini tidak bisa memutar file ini.") {
		t.Fatalf("no decoder: %q", tt.Texts())
	}
	a.sheet.close()
	tt.Advance(time.Second)

	// A call has the sound.
	a.playHere(r)
	tt.Advance(time.Second)
	(*made)[1].tell(func(st *phone.PlayerState) { st.Ready, st.Busy = true, true })
	tt.Frame()
	if !tt.HasText("Suara sedang dipakai") {
		t.Fatalf("a call: %q", tt.Texts())
	}
	a.sheet.close()
	tt.Advance(time.Second)

	// The view cannot be made: the user's own player is asked instead.
	works := a.player.open
	a.player.open = func(phone.Source, func(phone.PlayerState)) (nativePlayer, error) { return nil, errors.ErrUnsupported }
	a.playHere(r)
	until(t, tt, "the other app", func() bool { return tt.HasText("Tidak ada aplikasi yang bisa memutar file ini.") })
	a.player.open = works
	if err := os.Remove(filepath.Join(dir, "Berat.mp4")); err != nil {
		t.Fatal(err)
	}
	a.playHere(r)
	tt.Frame()
	if len(*made) != 2 || !tt.HasText("File ini sudah tidak ada di Keepin.") {
		t.Fatalf("a deleted file: %d players, %q", len(*made), tt.Texts())
	}
}

// A finished download plays from the queue, sound with its picture kept.
func TestPlayerFromTheQueue(t *testing.T) {
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(_ context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
			path := filepath.Join(job.Dir, "Video uji.m4a")
			if err := os.MkdirAll(job.Dir, 0o700); err != nil {
				return nil, err
			}
			return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("audio"), 0o600)
		},
	}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	made := playing(a)
	a.share(watch)
	until(t, tt, "formats", func() bool { return tt.HasText("Pilih format") })
	a.selected.Set(1)
	click(t, tt, "Unduh audio")
	shows(tt, pageQueue, a)
	until(t, tt, "the file", func() bool { return tt.HasExactText("Berhasil") })
	click(t, tt, "Putar")
	if len(*made) != 1 {
		t.Fatal("no player")
	}
	p := (*made)[0]
	p.prepared(0, 0)
	tt.Advance(time.Second)
	if now := a.player.now.Peek(); now == nil || now.row.Title != "Video uji" || !now.row.audio() || now.drawn.Peek() || !tt.HasText("00:02 / 00:12") {
		t.Fatalf("playing %+v; %q", now, tt.Texts())
	}
	p.tell(func(st *phone.PlayerState) { st.Playing, st.Ended, st.Position = false, true, st.Duration })
	tt.Frame()
	if !tt.HasText("00:12 / 00:12") {
		t.Fatalf("at the end: %q", tt.Texts())
	}
	click(t, tt, "Putar")
	if !p.st.Playing {
		t.Fatal("it does not start again")
	}
}

// TestPlayerShots draws the player into KEEPIN_SHOTS, for people to look at.
func TestPlayerShots(t *testing.T) {
	out := os.Getenv("KEEPIN_SHOTS")
	if out == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	kui.RegisterFonts()
	for _, v := range []struct {
		name, lang, fail string
		w, h             float32
		vw, vh           int
		scale            float32
		dark, whole      bool
	}{
		{"lebar", "id", "", 407, 904, 1920, 1080, 1, false, false}, {"tegak", "id", "", 407, 904, 1080, 1920, 1, true, false},
		{"kecil", "ru", "", 320, 640, 1920, 1080, 1.3, false, false}, {"miring", "id", "", 904, 407, 1920, 1080, 1, false, false},
		{"suara", "id", "", 407, 904, 0, 0, 1, false, false}, {"gagal", "ru", phone.PlayPicture, 407, 904, 0, 0, 1, false, false},
		{"penuh", "id", "", 407, 904, 1080, 1920, 1, false, true}, {"penuh-miring", "id", "", 904, 407, 1920, 1080, 1, false, true},
	} {
		t.Run(v.name, func(t *testing.T) {
			root := t.TempDir()
			dir := files(t, root, "Senja di pantai selatan yang tenang.mp4")
			st := settings.Store{Path: filepath.Join(root, "settings.json")}
			st.Update(func(s *settings.Settings) { s.Language = v.lang })
			t.Cleanup(func() { setLang("id") })
			ph := &fakePhone{draw: func(_, to string) (phone.Picture, error) {
				w, h := max(v.vw, 640)/4, max(v.vh, 360)/4
				return phone.Picture{Made: true, Width: w, Height: h, Millis: 12000}, os.WriteFile(to, photo(w, h, 120), 0o600)
			}}
			a, tt := start(t, root, &fakeEngine{}, ph)
			made := playing(a)
			tt.Resize(v.w, v.h)
			tt.SetScale(2)
			tt.SetDark(v.dark)
			tt.SetPreferences(ui.Preferences{TextScale: v.scale})
			tt.SetInsets(28, 0, 24, 0)
			shows(tt, pageHistory, a)
			a.playHere(a.files.Peek()[0])
			(*made)[0].prepared(v.vw, v.vh)
			if v.fail != "" {
				(*made)[0].tell(func(st *phone.PlayerState) { *st = phone.PlayerState{Failed: v.fail} })
			}
			for range 20 {
				tt.Advance(50 * time.Millisecond)
				time.Sleep(5 * time.Millisecond)
			}
			if v.whole {
				a.player.whole.Set(true)
				tt.Advance(200 * time.Millisecond)
			}
			f, err := os.Create(filepath.Join(out, "putar-"+v.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix((*made)[0].path, dir) {
				t.Fatal("not Keepin's file")
			}
		})
	}
}

func TestPlayerBeforeTheDownload(t *testing.T) {
	r := video()
	r.Options[0].Streams[0].Header = http.Header{"Referer": {"https://example.invalid/"}}
	a, tt := start(t, t.TempDir(), &fakeEngine{}, &fakePhone{})
	made := playing(a)
	tt.Resize(360, 800)
	a.show(r)
	a.thumbErr.Set(false) // the fake engine has no pictures
	tt.Frame()
	click(t, tt, "Putar")
	if len(*made) != 1 || (*made)[0].src.Address != "https://example.invalid/v" || (*made)[0].src.Path != "" || (*made)[0].src.Header["Referer"] != "https://example.invalid/" {
		t.Fatalf("players %+v", *made)
	}
	p := (*made)[0]
	settled(t, tt, "Tutup")
	p.prepared(1280, 720)
	tt.Frame()
	if _, ok := tt.AccessNamed("Jeda"); !ok || tt.HasText("Buka di aplikasi lain") {
		t.Fatalf("sheet of a stream: %q", tt.Texts())
	}
	p.tell(func(st *phone.PlayerState) { *st = phone.PlayerState{Failed: phone.PlayOpen} })
	tt.Frame()
	if !tt.HasText("Video ini tidak bisa diputar langsung. Unduh dulu untuk menontonnya.") {
		t.Errorf("no reason: %q", tt.Texts())
	}
	a.sheet.close()
	tt.Advance(time.Second)
	if p.closed != 1 {
		t.Errorf("closed %d times", p.closed)
	}
}

// Back of Android's own, which the view of the player takes.
func TestPlayerBack(t *testing.T) {
	a, tt := start(t, t.TempDir(), &fakeEngine{}, &fakePhone{})
	made := playing(a)
	tt.Resize(360, 800)
	a.watch(video())
	tt.Advance(time.Second)
	p := (*made)[0]
	p.prepared(1280, 720)
	a.player.whole.Set(true)
	tt.Advance(time.Second)
	back := func() {
		p.told(phone.PlayerState{Ready: true, Playing: true, Picture: true, Drawn: true, Width: 1280, Height: 720, Back: true})
	}
	back()
	tt.Advance(time.Second)
	if a.player.whole.Peek() || !a.sheet.open.Peek() || p.closed != 0 {
		t.Fatalf("from the whole screen: whole %v, sheet %v, closed %d", a.player.whole.Peek(), a.sheet.open.Peek(), p.closed)
	}
	back()
	tt.Advance(time.Second)
	if a.sheet.open.Peek() || p.closed != 1 {
		t.Fatalf("from the sheet: sheet %v, closed %d", a.sheet.open.Peek(), p.closed)
	}
}

func TestWatchable(t *testing.T) {
	a, _ := start(t, t.TempDir(), &fakeEngine{}, &fakePhone{})
	if got := a.watchable(video()); got.Address != "" {
		t.Errorf("without a player: %+v", got)
	}
	playing(a)
	for name, edit := range map[string]func(*engine.Lookup){
		"a cookie":   func(r *engine.Lookup) { r.Options[0].Streams[0].Header = http.Header{"Cookie": {"a=b"}} },
		"plain HTTP": func(r *engine.Lookup) { r.Options[0].Streams[0].URL = "http://example.invalid/v" },
		"two files":  func(r *engine.Lookup) { r.Options[0].Streams = append(r.Options[0].Streams, r.Options[0].Streams[0]) },
	} {
		r := video()
		edit(r)
		if got := a.watchable(r); got.Address != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	r := video()
	r.Media.Watch = "https://example.invalid/list.m3u8"
	if got := a.watchable(r); got.Address != r.Media.Watch {
		t.Errorf("a playlist: %+v", got)
	}
}
