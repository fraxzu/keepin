package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
)

// fakePhone records what the app asks of the phone.
type fakePhone struct {
	mu         sync.Mutex
	shows      []phone.Work
	idles      int
	finished   []string
	told       []string // "title|text"
	copyErr    error
	copyWait   chan struct{} // CopyTo ends once it closes, if set
	gallery    func(name, mime string) (string, error)
	copies     int
	opened     []string
	themes     []string
	texts      phone.Texts
	folder     phone.Folder
	copied     []string // "folder name"
	draw       func(from, to string) (phone.Picture, error)
	install    func(path string) (bool, error)
	bgSnapshot func(interpreterJS, program, globalName string) (string, error)
	bgMint     func(integrityTokenB64, contentBinding string) (string, error)
	old        bool // before Android 10
	updates    []phone.Updates
	decoders   func() (phone.Decoders, error)
}

func (p *fakePhone) Dress(theme string, t phone.Texts) {
	p.themes, p.texts = append(p.themes, theme), t
}
func (p *fakePhone) Draw(_ context.Context, from, to string, _ int) (phone.Picture, error) {
	if p.draw == nil {
		return phone.Picture{}, errors.New("no decoder")
	}
	return p.draw(from, to)
}
func (p *fakePhone) PickFolder(context.Context) (phone.Folder, error) { return p.folder, nil }
func (p *fakePhone) CopyTo(_ context.Context, folder, _, name, _ string) error {
	if p.copyWait != nil {
		<-p.copyWait
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.copied = append(p.copied, folder+" "+name)
	return p.copyErr
}

func (p *fakePhone) Show(w phone.Work) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shows = append(p.shows, w)
	return nil
}
func (p *fakePhone) Idle() error { p.mu.Lock(); defer p.mu.Unlock(); p.idles++; return nil }
func (p *fakePhone) Finished(title, text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.finished, p.told = append(p.finished, text), append(p.told, title+"|"+text)
	return nil
}
func (p *fakePhone) AskNotifications(context.Context) error   { return nil }
func (p *fakePhone) HasGallery(context.Context) (bool, error) { return !p.old, nil }
func (p *fakePhone) Gallery(_ context.Context, _, name, mime string) (string, error) {
	return p.gallery(name, mime)
}
func (p *fakePhone) SaveCopy(string, string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.copies++
	return "content://copy", nil
}
func (p *fakePhone) Share(string) error        { return nil }
func (p *fakePhone) Play(string, string) error { return errors.New("no player") }
func (p *fakePhone) Install(_ context.Context, path string) (bool, error) {
	return p.install(path)
}
func (p *fakePhone) OpenExternal(url string) error {
	p.opened = append(p.opened, url)
	return nil
}
func (p *fakePhone) BGSnapshot(_ context.Context, interpreterJS, program, globalName string) (string, error) {
	if p.bgSnapshot == nil {
		return "", errors.New("no botguard")
	}
	return p.bgSnapshot(interpreterJS, program, globalName)
}
func (p *fakePhone) BGMint(_ context.Context, integrityTokenB64, contentBinding string) (string, error) {
	if p.bgMint == nil {
		return "", errors.New("no botguard")
	}
	return p.bgMint(integrityTokenB64, contentBinding)
}

// fakeEngine answers lookups at once and runs jobs as run says.
type fakeEngine struct {
	look func(ctx context.Context) (*engine.Lookup, error)
	run  func(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error)
}

func (e *fakeEngine) Lookup(ctx context.Context, _ string) (*engine.Lookup, error) {
	return e.look(ctx)
}
func (e *fakeEngine) Run(ctx context.Context, job engine.Job, p func(engine.Progress)) (*engine.Result, error) {
	return e.run(ctx, job, p)
}

func video() *engine.Lookup {
	stream := []platform.Stream{{URL: "https://example.invalid/v"}}
	return &engine.Lookup{
		Media: &platform.Media{ID: "aaaaaaaaaaa", Platform: "youtube", Title: "Video uji", PageURL: "https://www.youtube.com/watch?v=aaaaaaaaaaa"},
		Options: []planner.Option{
			{ID: "720", Kind: planner.Video, Container: planner.MP4, Class: 720, Width: 1280, Height: 720, VideoCodec: "avc1.64001f", Streams: stream, Size: 2_000_000},
			{ID: "m4a", Kind: planner.Audio, Container: planner.M4A, AudioCodec: "mp4a.40.2", Streams: stream, Size: 400_000},
		},
	}
}

const watch = "https://www.youtube.com/watch?v=aaaaaaaaaaa"

func start(t *testing.T, root string, e *fakeEngine, p *fakePhone) (*app, *ui.Tester) {
	t.Helper()
	return startEngine(t, root, e, p)
}

func startEngine(t *testing.T, root string, e jobs.Engine, p *fakePhone) (*app, *ui.Tester) {
	t.Helper()
	a := newApp(root, e, p)
	tt := ui.NewTester(a.view, 360, 2400)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.close(ctx)
		tt.Close()
		a.pictures.reads.Wait() // they write into the test's folder
	})
	return a, tt
}

// until draws frames until ok, which posts of other goroutines bring.
func until(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		tt.Frame()
		if ok() {
			return
		}
	}
	t.Fatalf("no %s; shown: %q", what, tt.Texts())
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; shown: %q", label, err, tt.Texts())
	}
	tt.Frame()
}

// act opens the actions of a download and clicks one.
func act(t *testing.T, tt *ui.Tester, title, action string) {
	t.Helper()
	click(t, tt, "Tindakan untuk "+title)
	settled(t, tt, action)
	click(t, tt, action)
	tt.Advance(time.Second)
}

// settled waits for a sheet to have come up.
func settled(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	until(t, tt, label, func() bool { tt.Advance(100 * time.Millisecond); return tt.HasText(label) })
	tt.Advance(time.Second)
}

func TestNativeOptions(t *testing.T) {
	stream := []platform.Stream{{}}
	all := []planner.Option{{Container: planner.MP3, Tool: "ffmpeg", Streams: stream}, {}, {Streams: stream, Class: 720}}
	if got := available(all, false); len(got) != 1 || got[0].Class != 720 {
		t.Fatalf("options = %+v", got)
	}
	if got := available(all, true); len(got) != 2 || got[0].Container != planner.MP3 || got[0].Tool != "" {
		t.Fatalf("with a converter = %+v", got)
	}
}

func TestFirstChoice(t *testing.T) {
	v := func(id string, class int) planner.Option {
		return planner.Option{ID: id, Kind: planner.Video, Class: class}
	}
	lacking := func(o planner.Option) planner.Option { o.NoDecoder = true; return o }
	audio := planner.Option{ID: "m4a", Kind: planner.Audio, Container: planner.M4A}
	all := []planner.Option{v("2160", 2160), v("1440", 1440), v("1080", 1080), v("720", 720), audio}
	for _, c := range []struct {
		pref planner.Preference
		opts []planner.Option
		want int
	}{
		{planner.Up1080, all, 2}, {planner.Auto, all, 0}, {planner.Up720, all, 3}, {planner.PrefM4A, all, 4},
		{planner.Up480, all, 2},                                       // none as low: the usual choice
		{planner.PrefOpus, all, 2},                                    // not offered
		{planner.Up1080, []planner.Option{v("2160", 2160), audio}, 0}, // nothing lower: the user sees its size
		{planner.Up1080, []planner.Option{audio}, 0},
		{planner.Up1080, []planner.Option{lacking(v("1080", 1080)), v("720", 720), audio}, 1}, // the phone has no decoder
		{planner.Up720, []planner.Option{lacking(v("2160", 2160)), v("1440", 1440)}, 1},
		{planner.Auto, []planner.Option{lacking(v("1080", 1080)), audio}, 0}, // nothing else to offer
	} {
		if got := firstChoice(c.opts, c.pref); got != c.want {
			t.Errorf("%s: choice %d, want %d", c.pref, got, c.want)
		}
	}
}

func TestLibrary(t *testing.T) {
	root := t.TempDir()
	dir, _ := storage(root)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"video.mp4": "ok", ".partial": "unfinished", "claimed.mp4": "", "...dan lalu.mp4": "ok"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := start(t, root, &fakeEngine{}, &fakePhone{})
	files := a.files.Peek()
	names := map[string]bool{}
	for _, f := range files {
		names[f.Name] = true
	}
	if len(files) != 2 || !names["video.mp4"] || !names["...dan lalu.mp4"] {
		t.Fatalf("files = %v", files)
	}
}

// What an ended process left goes, but nothing a saved job goes on with
// and no finished file.
func TestSweep(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".keepin-0a1b", ".keepin-ffff", ".keepin-notes"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{"done.mp4": "x", "orphan.mp4": "", "claimed.mp4": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sweep(dir, jobs.Saved{Jobs: []jobs.Record{{Key: "0a1b", Resume: &engine.Checkpoint{Final: filepath.Join(dir, "claimed.mp4")}}}})
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if got := strings.Join(left, " "); got != ".keepin-0a1b .keepin-notes claimed.mp4 done.mp4" {
		t.Fatalf("left: %s", got)
	}
}

func TestPhoneInput(t *testing.T) {
	// The phone's own engine tells which platforms it reads; no lookup starts.
	a, tt := startEngine(t, t.TempDir(), newEngine(), &fakePhone{})
	if tt.Click("Cari") == nil && a.status.Peek() != "" {
		t.Fatal("searching is offered without a link")
	}
	a.check() // the keyboard's key
	tt.Frame()
	if a.looking.Peek() || !tt.HasText("Tempel tautan videonya dulu") {
		t.Fatalf("empty field: %q", tt.Texts())
	}
	for _, name := range []string{"TikTok", "Facebook", "YouTube"} {
		if !tt.HasText(name) {
			t.Errorf("%s is not named", name)
		}
	}
	if tt.HasText("Instagram") {
		t.Error("a platform the phone cannot read is offered")
	}
	a.input.Set("https://www.instagram.com/reel/ABC123/")
	tt.Frame()
	click(t, tt, "Cari")
	if a.looking.Peek() || !tt.HasText("Instagram belum didukung") {
		t.Fatalf("Instagram: %q", tt.Texts())
	}
	if tt.HasText("tikwm.com") {
		t.Fatal("tikwm named without a TikTok link")
	}
	a.input.Set("https://vt.tiktok.com/ZSabc1234/")
	tt.Frame()
	if !tt.HasText("dikirim ke tikwm.com") {
		t.Fatalf("who gets the link is not told: %q", tt.Texts())
	}
}

// Paste searches at once like the web app; a short TikTok link has no ID,
// so its address names it for the cache, a refusal and the open button.
func TestPasteTikTok(t *testing.T) {
	const short = "https://vt.tiktok.com/ZSabc1234/"
	var calls atomic.Int32
	refuse := atomic.Bool{}
	e := &fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
		calls.Add(1)
		if refuse.Load() {
			return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden}
		}
		r := video()
		r.Media.Platform, r.Media.Title = "tiktok", "Tarian uji"
		return r, nil
	}}
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), e, p)
	a.paste("  ")
	a.paste("bukan link")
	tt.Frame()
	if calls.Load() != 0 || a.input.Peek() != "bukan link" {
		t.Fatal("text without a link was looked up")
	}
	a.paste("Lihat ini " + short)
	until(t, tt, "choices", func() bool { return tt.HasText("Tarian uji") })
	a.paste(short)
	a.check()
	tt.Frame()
	if calls.Load() != 1 || !tt.HasText("hasil sebelumnya") {
		t.Fatalf("%d lookups", calls.Load())
	}
	refuse.Store(true)
	other := "https://vt.tiktok.com/ZSother99/"
	a.paste(other)
	until(t, tt, "refusal", func() bool { return tt.HasText("TikTok menolak akses (HTTP 403)") })
	if tt.HasText("Tarian uji") {
		t.Fatal("the first video's formats stand beside the refusal")
	}
	a.paste(other)
	tt.Frame()
	if a.looking.Peek() || calls.Load() != 2 {
		t.Fatal("pasting the refused link asked again")
	}
	click(t, tt, "Buka di TikTok")
	if len(p.opened) != 1 || p.opened[0] != a.refused.Peek() {
		t.Fatalf("opened %v", p.opened)
	}
}

// The whole way: a link, a choice, progress, and the file in the list.
func TestDownload(t *testing.T) {
	root := t.TempDir()
	dir, _ := storage(root)
	step := make(chan struct{})
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
			if job.Option.ID != "m4a" {
				t.Errorf("option %s", job.Option.ID)
			}
			progress(engine.Progress{Stage: engine.StageDownloading, Done: 100_000, Total: 400_000})
			<-step
			path := filepath.Join(job.Dir, "Video uji.m4a")
			if err := os.MkdirAll(job.Dir, 0o700); err != nil {
				return nil, err
			}
			return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("audio"), 0o600)
		},
	}
	p := &fakePhone{gallery: func(name, mime string) (string, error) { return "Music/Keepin", nil }}
	a, tt := start(t, root, e, p)
	a.input.Set(watch)
	click(t, tt, "Cari")
	until(t, tt, "options", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, "Audio")
	click(t, tt, a.lookup.Peek().Options[1].Label()+" · 400 KB")
	click(t, tt, "Unduh audio")
	until(t, tt, "progress", func() bool { return tt.HasText("Mengunduh 25%") })
	until(t, tt, "service", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.shows) > 0 && p.shows[len(p.shows)-1].Percent == 25
	})
	close(step)
	until(t, tt, "file", func() bool { return tt.HasText("Terakhir diunduh") && !tt.HasText("Sedang berjalan") })
	until(t, tt, "service end", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.idles == 1 && len(p.finished) == 1 })
	click(t, tt, "Riwayat")
	act(t, tt, "Video uji", "Simpan ke galeri")
	until(t, tt, "gallery", func() bool { return tt.HasText("Tersimpan di Music/Keepin.") })
	act(t, tt, "Video uji", "Putar")
	until(t, tt, "no player", func() bool { return tt.HasText("Tidak ada aplikasi") })
	act(t, tt, "Video uji", "Hapus file")
	settled(t, tt, "Ya, hapus")
	if _, err := os.Stat(filepath.Join(dir, "Video uji.m4a")); err != nil {
		t.Fatal("deleted before the user confirmed")
	}
	click(t, tt, "Ya, hapus")
	until(t, tt, "the entry of a file that is gone", func() bool { return tt.HasText("File sudah dihapus") })
	if _, err := os.Stat(filepath.Join(dir, "Video uji.m4a")); err == nil {
		t.Fatal("the file is still there")
	}
	tt.Advance(time.Second)
	act(t, tt, "Video uji", "Hapus dari riwayat")
	until(t, tt, "empty list", func() bool { return tt.HasText("Belum ada unduhan") })
}

// notices are the notifications asked for so far.
func (p *fakePhone) notices() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.told)
}

// Downloads that end without a file while Keepin is out of sight are one
// notification once the queue rests, and coming back leads to them.
func TestFailuresInTheBackground(t *testing.T) {
	gate := make(chan error)
	e := &fakeEngine{run: func(context.Context, engine.Job, func(engine.Progress)) (*engine.Result, error) { return nil, <-gate }}
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), e, p)
	n := 0
	add := func(titles ...string) {
		t.Helper()
		for _, title := range titles {
			m := *video().Media
			n++
			m.ID, m.Title = "aaaaaaaaaa"+number(n), title
			if _, err := a.queue.AddChosen(&m, video().Options[0], a.dir); err != nil {
				t.Fatal(err)
			}
		}
	}
	rests := func() bool { return len(a.jobs.Peek()) == n && workOf(a.jobs.Peek()) == nil }
	bad, full := apperr.New(apperr.NoFormat, "x"), apperr.New(apperr.DiskFull, "x")

	// The user sees it happen.
	add("Dilihat")
	gate <- bad
	until(t, tt, "a failure in front", rests)
	a.left()
	a.returned()
	if tt.Frame(); a.page.Peek() != pageDownload {
		t.Fatal("moved to another page for what was seen")
	}

	a.left()
	add("Satu")
	gate <- bad
	until(t, tt, "one notification", func() bool { return len(p.notices()) > 0 })
	if got := p.notices(); !slices.Equal(got, []string{"Unduhan gagal|Satu"}) {
		t.Fatalf("one failure: %q", got)
	}
	until(t, tt, "the way back", a.waits)
	a.returned()
	if tt.Frame(); a.page.Peek() != pageQueue {
		t.Fatal("coming back does not lead to the queue")
	}
	a.page.Set(pageSettings)
	a.left()
	a.returned()
	if a.page.Peek() != pageSettings {
		t.Fatal("led to the queue twice")
	}

	a.left()
	add("Dua", "Tiga", "Empat")
	gate <- bad
	gate <- full
	time.Sleep(50 * time.Millisecond)
	if got := p.notices(); len(got) != 1 {
		t.Fatalf("told while the queue goes on: %q", got)
	}
	gate <- bad
	until(t, tt, "one notification for three", func() bool { return len(p.notices()) > 1 })
	time.Sleep(50 * time.Millisecond)
	if got := p.notices()[1:]; !slices.Equal(got, []string{"Antrean Keepin|2 gagal · 1 perlu tindakan"}) {
		t.Fatalf("three failures: %q", got)
	}
	// A link shared to Keepin brings it back for that link.
	until(t, tt, "the way back", a.waits)
	a.share("bukan tautan")
	a.returned()
	if tt.Frame(); a.page.Peek() != pageDownload || !tt.HasText("2 gagal · 1 perlu tindakan") {
		t.Fatalf("the shared link: page %d, %q", a.page.Peek(), tt.Texts())
	}
	click(t, tt, "Lihat")
	if a.page.Peek() != pageQueue {
		t.Fatal("the message does not lead to the queue")
	}

	// Back while another still runs, as by the notification of its progress.
	// Nothing told of the failure yet.
	early := func(title string) {
		t.Helper()
		a.page.Set(pageSettings)
		told := len(p.notices())
		a.left()
		add(title, "Berjalan")
		gate <- bad
		until(t, tt, "the failure", func() bool { a.service.mu.Lock(); defer a.service.mu.Unlock(); return len(a.service.missed) == 1 })
		if len(p.notices()) != told {
			t.Fatal("told while the queue goes on")
		}
	}
	early("Lima")
	a.returned()
	if tt.Frame(); a.page.Peek() != pageQueue {
		t.Fatal("back early does not lead to the queue")
	}
	gate <- bad
	until(t, tt, "the end", rests)
	early("Enam")
	a.share("bukan tautan")
	a.returned()
	if tt.Frame(); a.page.Peek() != pageDownload || !tt.HasText("Unduhan gagal: Enam") {
		t.Fatalf("back early by a link: page %d, %q", a.page.Peek(), tt.Texts())
	}
	gate <- bad
	until(t, tt, "the end", rests)

	// Back in the moment between the service and its notification.
	a.left()
	a.returned()
	a.tellMissed([]jobs.Job{{ID: 99, Title: "Tujuh", State: jobs.Failed}}, nil)
	until(t, tt, "the queue", func() bool { return a.page.Peek() == pageQueue })
}

// The first copy of a file fails, and the user comes back during the second.
func TestCopyFailsBeforeTheOther(t *testing.T) {
	e := &fakeEngine{run: func(_ context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
		path := filepath.Join(job.Dir, "Video uji.mp4")
		_ = os.MkdirAll(job.Dir, 0o700)
		return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
	}}
	const said = "Gagal menyimpan ke galeri. File tetap ada di Keepin."
	p := &fakePhone{gallery: func(string, string) (string, error) { return "", errors.New("full") }}
	a, tt := start(t, t.TempDir(), e, p)
	a.set(func(s *settings.Settings) { s.Gallery, s.CopyTo = true, "content://folder" })
	a.left()
	copying := make(chan struct{})
	p.copyWait = copying
	if _, err := a.queue.AddChosen(video().Media, video().Options[0], a.dir); err != nil {
		t.Fatal(err)
	}
	until(t, tt, "the failure", func() bool { a.service.mu.Lock(); defer a.service.mu.Unlock(); return len(a.service.missedCopies) == 1 })
	tt.Advance(time.Minute) // the message of the background is over
	a.returned()
	if tt.Frame(); !tt.HasText(said) {
		t.Errorf("back during the other copy: %q", tt.Texts())
	}
	close(copying)
	until(t, tt, "the end of the copies", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.idles == 1 })
	if got := p.notices(); !slices.Equal(got, []string{"Unduhan selesai|Video uji"}) {
		t.Errorf("told of what was said: %q", got)
	}

	// Without the permission to notify, only this says it.
	a.left()
	a.tellMissed(nil, []copyFailure{{1, "Video uji", said}})
	tt.Advance(time.Minute)
	a.share("bukan tautan")
	a.returned()
	if tt.Frame(); a.page.Peek() != pageDownload || !tt.HasText(said) {
		t.Errorf("back by a link: page %d, %q", a.page.Peek(), tt.Texts())
	}
}

// waits tells that coming back leads to something.
func (a *app) waits() bool {
	a.backMu.Lock()
	defer a.backMu.Unlock()
	return a.back != wayBack{}
}

// A finished file that could not be copied out of Keepin says so once, and
// again on the way back: nothing else shows it.
func TestCopyFailsInTheBackground(t *testing.T) {
	e := &fakeEngine{run: func(_ context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
		path := filepath.Join(job.Dir, "Video uji.mp4")
		_ = os.MkdirAll(job.Dir, 0o700)
		return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
	}}
	const gallery, folder = "Gagal menyimpan ke galeri. File tetap ada di Keepin.", "Gagal menyalin ke folder pilihan. File tetap ada di Keepin."
	for name, c := range map[string]struct {
		gallery, folder error
		want            string
	}{
		"gallery": {errors.New("full"), nil, gallery},
		"folder":  {nil, errors.New("gone"), folder},
		"both":    {errors.New("full"), errors.New("gone"), gallery + " " + folder},
		"old":     {errors.ErrUnsupported, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := &fakePhone{copyErr: c.folder, gallery: func(string, string) (string, error) { return "Movies/Keepin", c.gallery }}
			a, tt := start(t, t.TempDir(), e, p)
			a.set(func(s *settings.Settings) { s.Gallery, s.CopyTo = true, "content://folder" })
			a.left()
			if _, err := a.queue.AddChosen(video().Media, video().Options[0], a.dir); err != nil {
				t.Fatal(err)
			}
			until(t, tt, "the end of the copies", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.idles == 1 })
			want := []string{"Unduhan selesai|Video uji"}
			if c.want != "" {
				want = append(want, "Video uji|"+c.want)
			}
			if got := p.notices(); !slices.Equal(got, want) {
				t.Fatalf("told %q, want %q", got, want)
			}
			tt.Advance(time.Minute) // the messages of the background are over
			if tt.HasText("Gagal") {
				t.Fatalf("still said: %q", tt.Texts())
			}
			a.returned()
			tt.Frame()
			if c.want == "" {
				if a.page.Peek() != pageDownload {
					t.Fatal("moved to another page for nothing")
				}
				return
			}
			if a.page.Peek() != pageHistory || !tt.HasText(c.want) {
				t.Fatalf("on the way back: page %d, %q", a.page.Peek(), tt.Texts())
			}
		})
	}
}

// Copies that fail while Keepin is out of sight are one notification once the
// last of them ended, and coming back before that still says it.
func TestCopiesFailTogether(t *testing.T) {
	e := &fakeEngine{run: func(_ context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
		path := filepath.Join(job.Dir, job.Media.ID+".mp4")
		_ = os.MkdirAll(job.Dir, 0o700)
		return &engine.Result{Path: path, Size: 5}, os.WriteFile(path, []byte("video"), 0o600)
	}}
	gate := make(chan error)
	p := &fakePhone{gallery: func(string, string) (string, error) { return "", <-gate }}
	a, tt := start(t, t.TempDir(), e, p)
	a.set(func(s *settings.Settings) { s.Gallery = true })
	n := 0
	add := func(count int) {
		t.Helper()
		for range count {
			m := *video().Media
			n++
			m.ID, m.Title = "aaaaaaaaaa"+number(n), "Video "+number(n)
			if _, err := a.queue.AddChosen(&m, video().Options[0], a.dir); err != nil {
				t.Fatal(err)
			}
		}
		until(t, tt, "the downloads", func() bool { return len(p.notices()) >= n && workOf(a.jobs.Peek()) == nil })
	}
	bad := func() []string {
		return slices.DeleteFunc(p.notices(), func(s string) bool { return strings.HasPrefix(s, "Unduhan selesai|") })
	}
	full := errors.New("full")

	a.left()
	add(5)
	for range 4 {
		gate <- full
	}
	time.Sleep(50 * time.Millisecond)
	if got := bad(); len(got) != 0 {
		t.Fatalf("told while a copy goes on: %q", got)
	}
	gate <- full
	const all = "5 file gagal disalin. Semuanya tetap ada di Keepin."
	until(t, tt, "the notification", func() bool { return len(bad()) > 0 })
	time.Sleep(50 * time.Millisecond)
	if got := bad(); !slices.Equal(got, []string{"Keepin|" + all}) {
		t.Fatalf("five failures: %q", got)
	}
	tt.Advance(time.Minute) // the messages of the background are over
	a.returned()
	if tt.Frame(); a.page.Peek() != pageHistory || !tt.HasText(all) {
		t.Fatalf("on the way back: page %d, %q", a.page.Peek(), tt.Texts())
	}
	tt.Advance(time.Minute)

	// Back before the last copy ended, by no notification: the page stays.
	a.page.Set(pageSettings)
	a.left()
	add(3)
	gate <- full
	gate <- full
	until(t, tt, "two failures", func() bool { a.service.mu.Lock(); defer a.service.mu.Unlock(); return len(a.service.missedCopies) == 2 })
	tt.Advance(time.Minute)
	a.returned()
	if tt.Frame(); a.page.Peek() != pageSettings || !tt.HasText("2 file gagal disalin") {
		t.Fatalf("back early: page %d, %q", a.page.Peek(), tt.Texts())
	}
	gate <- nil
	time.Sleep(50 * time.Millisecond)
	if got := bad(); len(got) != 1 {
		t.Fatalf("told of what was seen: %q", got)
	}
}

// Android may end the process before the user comes back: the next start
// leads to what went wrong, once, and a shared link goes before it.
func TestWayBackAfterRestart(t *testing.T) {
	const said = "Gagal menyimpan ke galeri. File tetap ada di Keepin."
	root := t.TempDir()
	again := func() (*app, *ui.Tester) {
		return start(t, root, &fakeEngine{}, &fakePhone{})
	}
	failed := []jobs.Job{{ID: 1, Title: "Satu", State: jobs.Failed}}
	copies := []copyFailure{{2, "Dua", said}}

	a, tt := again()
	a.left()
	a.tellMissed(nil, copies)
	a, tt = again()
	if tt.Frame(); a.page.Peek() != pageHistory || !tt.HasText(said) {
		t.Fatalf("after a failed copy: page %d, %q", a.page.Peek(), tt.Texts())
	}
	a, tt = again()
	if tt.Frame(); a.page.Peek() != pageDownload || tt.HasText(said) {
		t.Fatalf("twice: page %d, %q", a.page.Peek(), tt.Texts())
	}

	a.left()
	a.tellMissed(failed, nil)
	a.tellMissed(nil, copies)
	a, tt = again()
	if tt.Frame(); a.page.Peek() != pageQueue || !tt.HasText(said) {
		t.Fatalf("after both: page %d, %q", a.page.Peek(), tt.Texts())
	}

	a.left()
	a.tellMissed(failed, nil)
	a.returned()
	if a, tt = again(); a.page.Peek() != pageDownload {
		t.Fatal("led to the queue again after coming back")
	}

	a.left()
	a.tellMissed(failed, nil)
	a = newApp(root, &fakeEngine{}, &fakePhone{})
	a.share("bukan tautan") // before there is a window
	tt = ui.NewTester(a.view, 360, 2400)
	if tt.Frame(); a.page.Peek() != pageDownload || !tt.HasText("Unduhan gagal: Satu") {
		t.Fatalf("after a shared link: page %d, %q", a.page.Peek(), tt.Texts())
	}
	a.close(context.Background())
	tt.Close()
	if a, tt = again(); a.page.Peek() != pageDownload {
		t.Fatal("led to the queue after a shared link told of it")
	}
	tt.Frame()

	if err := os.WriteFile(a.backFile(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, tt = again(); a.page.Peek() != pageDownload {
		t.Fatal("an unreadable file leads somewhere")
	}
	tt.Frame()
	if _, err := os.Stat(a.backFile()); err == nil {
		t.Fatal("the unreadable file stays")
	}
}

func TestPauseResumeCancel(t *testing.T) {
	runs := make(chan struct{}, 8)
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, _ engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
			progress(engine.Progress{Stage: engine.StageDownloading, Done: 1, Total: 2})
			runs <- struct{}{}
			<-ctx.Done()
			return nil, context.Cause(ctx)
		},
	}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.input.Set(watch)
	a.check()
	until(t, tt, "options", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, "Unduh video")
	<-runs
	a.page.Set(pageQueue)
	until(t, tt, "pause", func() bool { return tt.HasExactText("Jeda") })
	a.pauseAll() // the notification's button
	until(t, tt, "paused", func() bool { return tt.HasText("Dijeda") })
	if w := workOf(a.queue.Snapshot()); w != nil {
		t.Fatalf("a paused queue keeps the service: %+v", w)
	}
	click(t, tt, "Lanjutkan")
	<-runs
	until(t, tt, "running", func() bool { return tt.HasExactText("Jeda") })
	click(t, tt, "Batalkan")
	until(t, tt, "canceled", func() bool { return tt.HasText("Unduhan dibatalkan.") && tt.HasText("Antrean kosong") })
}

// A download cut off as the process ended waits for the user at the next
// start.
func TestRestored(t *testing.T) {
	root := t.TempDir()
	run := make(chan struct{}, 1)
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, _ engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
			run <- struct{}{}
			<-ctx.Done()
			return nil, context.Cause(ctx)
		},
	}
	first := newApp(root, e, &fakePhone{})
	if _, err := first.queue.AddChosen(video().Media, video().Options[0], first.dir); err != nil {
		t.Fatal(err)
	}
	<-run
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first.close(ctx)
	b, tt := start(t, root, e, &fakePhone{})
	b.page.Set(pageQueue)
	until(t, tt, "restored job", func() bool { return tt.HasText("Terhenti saat Keepin ditutup") && tt.HasText("Lanjutkan") })
	click(t, tt, "Lanjutkan")
	<-run
}

// An answer that comes after the lookup was canceled or replaced by a
// shared link is not shown.
func TestStaleLookup(t *testing.T) {
	first := make(chan struct{})
	var n atomic.Int32
	e := &fakeEngine{look: func(ctx context.Context) (*engine.Lookup, error) {
		if n.Add(1) == 1 {
			<-first
			old := video()
			old.Media.Title = "Lama"
			return old, nil
		}
		return video(), nil
	}}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.share("Tonton ini " + watch)
	until(t, tt, "lookup", func() bool { return tt.HasText("Mencari video") && n.Load() == 1 })
	a.share("Tonton ini https://youtu.be/bbbbbbbbbbb")
	until(t, tt, "second answer", func() bool { return tt.HasText("Video uji") })
	close(first)
	time.Sleep(50 * time.Millisecond)
	tt.Frame()
	if tt.HasText("Lama") || !tt.HasText("Video uji") {
		t.Fatalf("shown: %q", tt.Texts())
	}
	// A changed link takes the choices of the old one away.
	a.input.Set("https://youtu.be/ccccccccccc")
	tt.Frame()
	if tt.HasText("Pilih format") {
		t.Fatal("choices of another link")
	}
}

func TestCheckReuse(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	e := &fakeEngine{look: func(ctx context.Context) (*engine.Lookup, error) {
		calls.Add(1)
		select {
		case <-release:
			return video(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	a.share(watch)
	until(t, tt, "first check", func() bool { return calls.Load() == 1 })
	a.share("https://youtu.be/aaaaaaaaaaa?si=test")
	a.check()
	close(release)
	until(t, tt, "choices", func() bool { return tt.HasText("Pilih format") })
	a.selected.Set(1)
	click(t, tt, "Cari")
	if a.selected.Peek() != 1 || !tt.HasText("hasil sebelumnya") || calls.Load() != 1 {
		t.Fatalf("repeated check: %d %q", calls.Load(), tt.Texts())
	}
	a.input.Set("")
	tt.Frame()
	a.share("https://youtu.be/aaaaaaaaaaa")
	tt.Frame()
	if !tt.HasText("Pilih format") || calls.Load() != 1 {
		t.Fatal("cache lost after share")
	}
	a.recent.until = time.Now().Add(-time.Second)
	a.check()
	until(t, tt, "fresh check", func() bool { return calls.Load() == 2 && tt.HasText("Pilih format") })
	a.connectionChanged(phone.Connection{Transport: "cellular", Validated: true})
	tt.Frame()
	// The engine renews what the new network cannot use: nothing to ask again.
	if !tt.HasText("Pilih format") {
		t.Fatalf("changed network: %q", tt.Texts())
	}
	a.page.Set(pageSettings)
	tt.Frame()
	if !tt.HasText("Data seluler · Internet tersambung") {
		t.Fatalf("network not named: %q", tt.Texts())
	}
	a.page.Set(pageDownload)
	tt.Frame()
	a.connectionChanged(phone.Connection{Transport: "offline"})
	a.input.Set("https://youtu.be/bbbbbbbbbbb")
	tt.Frame()
	click(t, tt, "Cari")
	if !tt.HasText("Hubungkan HP") || a.looking.Peek() || calls.Load() != 2 {
		t.Fatal("offline lookup")
	}
}

// Android reports the network again when it only checked it, or a VPN joins.
// A check under way goes on, and its result stays: starting over would ask
// YouTube once more for nothing.
func TestCheckSurvivesNetworkReports(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	e := &movingEngine{fakeEngine: fakeEngine{look: func(ctx context.Context) (*engine.Lookup, error) {
		calls.Add(1)
		select {
		case <-release:
			return video(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}}
	a, tt := startEngine(t, t.TempDir(), e, &fakePhone{})
	a.connectionChanged(phone.Connection{Network: 1, Transport: "wifi", Validated: true})
	a.share(watch)
	until(t, tt, "check", func() bool { return calls.Load() == 1 })
	a.connectionChanged(phone.Connection{Network: 1, Transport: "wifi"})
	a.connectionChanged(phone.Connection{Network: 1, Transport: "wifi", Validated: true})
	if e.moved.Load() != 0 {
		t.Fatal("a network checked again is no other network")
	}
	a.connectionChanged(phone.Connection{Network: 2, Transport: "wifi", Validated: true})
	if e.moved.Load() != 1 {
		t.Fatal("another Wi-Fi network was not told to the engine")
	}
	if !a.looking.Peek() {
		t.Fatal("the check was given up")
	}
	close(release)
	until(t, tt, "choices", func() bool { return tt.HasText("Pilih format") })
	a.connectionChanged(phone.Connection{Network: 3, Transport: "vpn", Validated: true})
	tt.Frame()
	if !tt.HasText("Pilih format") || calls.Load() != 1 {
		t.Fatalf("%d checks, shown %q", calls.Load(), tt.Texts())
	}
}

// movingEngine is a fakeEngine that hears of network changes.
type movingEngine struct {
	fakeEngine
	moved atomic.Int32
}

func (e *movingEngine) NetworkChanged() { e.moved.Add(1) }

// A result is good for as long as its URLs are: the user may take minutes
// to choose, and save the same video in a second format.
func TestResultServesSeveralDownloads(t *testing.T) {
	var calls atomic.Int32
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) {
			calls.Add(1)
			r := video()
			r.Media.Expires = time.Now().Add(6 * time.Hour)
			return r, nil
		},
		run: func(ctx context.Context, _ engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.share(watch)
	until(t, tt, "choices", func() bool { return tt.HasText("Pilih format") })
	if left := time.Until(a.recent.until); left < 50*time.Minute || left > maxReuse {
		t.Fatalf("kept for %v", left)
	}
	click(t, tt, "Unduh video")
	a.share(watch)
	until(t, tt, "choices again", func() bool { return tt.HasText("Pilih format") })
	a.selected.Set(1)
	tt.Frame()
	click(t, tt, "Unduh audio")
	if n := len(a.queue.Snapshot()); n != 2 || calls.Load() != 1 {
		t.Fatalf("%d jobs from %d checks, want 2 from 1", n, calls.Load())
	}
}

// A download waiting for the network goes on when the phone has one, not at
// its next try up to two minutes later.
func TestDownloadGoesOnWhenConnected(t *testing.T) {
	var runs atomic.Int32
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) { return video(), nil },
		run: func(ctx context.Context, _ engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
			if runs.Add(1) == 1 {
				return nil, apperr.New(apperr.Offline, "cut off")
			}
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	var later atomic.Int64
	a.queue.Now = func() time.Time { return time.Now().Add(time.Duration(later.Load())) }
	a.connectionChanged(phone.Connection{Network: 1, Transport: "wifi", Validated: true})
	a.share(watch)
	until(t, tt, "choices", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, "Unduh video")
	until(t, tt, "wait", func() bool { return tt.HasText("Koneksi terputus") })
	a.connectionChanged(phone.Connection{Transport: "offline"})
	a.connectionChanged(phone.Connection{Network: 2, Transport: "wifi"})
	a.connectionChanged(phone.Connection{Network: 2, Transport: "wifi", Validated: true})
	if tt.Frame(); !tt.HasText("Koneksi terputus") || runs.Load() != 1 {
		t.Fatal("a connection that comes and goes tries at once")
	}
	later.Store(int64(20 * time.Second))
	a.connectionChanged(phone.Connection{Network: 2, Transport: "wifi"})
	if tt.Frame(); runs.Load() != 1 {
		t.Fatal("tried before the network had internet")
	}
	a.connectionChanged(phone.Connection{Network: 2, Transport: "wifi", Validated: true})
	until(t, tt, "second run", func() bool { return runs.Load() == 2 })
}

func TestVerificationActions(t *testing.T) {
	var calls atomic.Int32
	e := &fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
		calls.Add(1)
		return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.VerifyHuman}
	}}
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), e, p)
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	a.share("https://youtu.be/aaaaaaaaaaa?si=test")
	until(t, tt, "verification", func() bool { return tt.HasText("Buka di YouTube") })
	if !tt.HasText("bukan bot") || len(p.opened) != 0 || a.recent.result != nil {
		t.Fatalf("unexpected verification: %q", tt.Texts())
	}
	click(t, tt, "Buka di YouTube")
	a.share("https://youtu.be/aaaaaaaaaaa?si=again")
	tt.Frame()
	if a.looking.Peek() || !tt.HasText("bukan bot") {
		t.Fatal("returning from YouTube retried the refusal")
	}
	a.input.Set("")
	tt.Frame()
	a.share("https://youtube.com/shorts/aaaaaaaaaaa")
	tt.Frame()
	if a.looking.Peek() || !tt.HasText("cek terakhir") || calls.Load() != 1 {
		t.Fatal("shared URL variant retried the refusal")
	}
	a.connectionChanged(phone.Connection{Transport: "cellular", Validated: true})
	tt.Frame()
	if len(p.opened) != 1 || p.opened[0] != watch || a.looking.Peek() || calls.Load() != 1 {
		t.Fatalf("open %v, checks %d", p.opened, calls.Load())
	}
	click(t, tt, "Cari")
	until(t, tt, "manual retry", func() bool { return calls.Load() == 2 && tt.HasText("Buka di YouTube") })
	a.input.Set("https://youtu.be/bbbbbbbbbbb")
	tt.Frame()
	if tt.HasText("Buka di YouTube") || tt.HasText("bukan bot") {
		t.Fatal("stale refusal")
	}
}

func TestCheckShowsOnlyCurrentDiagnostics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			io.WriteString(w, `{"responseContext":{"visitorData":"secret"}}`)
			return
		}
		io.WriteString(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"not a bot"}}`)
	}))
	defer server.Close()
	eng := newEngine()
	eng.YouTube.BaseURL = server.URL
	a, tt := start(t, t.TempDir(), &fakeEngine{look: func(ctx context.Context) (*engine.Lookup, error) {
		return eng.Lookup(ctx, watch)
	}}, &fakePhone{})
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	a.share(watch)
	until(t, tt, "diagnostics", func() bool { return tt.HasText("Detail koneksi") })
	if !tt.HasText("LOGIN_REQUIRED") || !tt.HasText("bukan bot") || tt.HasText("secret") {
		t.Fatal(tt.Texts())
	}
	a.connectionChanged(phone.Connection{Transport: "cellular", Validated: true})
	tt.Frame()
	if tt.HasText("Detail koneksi") || !tt.HasText("Buka di YouTube") {
		t.Fatal(tt.Texts())
	}
	a.check()
	until(t, tt, "fresh session after refusal", func() bool { return tt.HasText("Sesi pengunjung baru") })
	a.input.Set("")
	tt.Frame()
	if tt.HasText("Detail koneksi") {
		t.Fatal("old diagnostics still shown")
	}
}

// After a check that worked, the formats come first: the connection's report
// stays folded until asked for.
// picEngine serves each video's picture when the test lets it.
type picEngine struct {
	fakeEngine
	pics  chan []byte // nil fails
	calls atomic.Int32
}

func (e *picEngine) Picture(ctx context.Context, _ *platform.Media, accept func([]byte) error) ([]byte, error) {
	e.calls.Add(1)
	select {
	case b := <-e.pics:
		if b == nil {
			return nil, errors.New("no picture")
		}
		return b, accept(b)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestPicture(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 18))); err != nil {
		t.Fatal(err)
	}
	e := &picEngine{pics: make(chan []byte), fakeEngine: fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
		r := video()
		r.Media.Author, r.Media.Duration = "Kanal uji", 125*time.Second
		r.Media.Expires = time.Now().Add(6 * time.Hour)
		return r, nil
	}}}
	a, tt := startEngine(t, t.TempDir(), e, &fakePhone{})
	a.input.Set(watch)
	click(t, tt, "Cari")
	// The formats do not wait for the picture.
	until(t, tt, "formats", func() bool { return tt.HasText("Pilih format") && tt.HasText("Kanal uji · 02:05") })
	if a.thumb.Peek() != nil || a.thumbErr.Peek() {
		t.Fatal("picture decided before it came")
	}
	e.pics <- buf.Bytes()
	until(t, tt, "picture", func() bool { return a.thumb.Peek() != nil })
	click(t, tt, "Cari") // the same result
	if a.thumb.Peek() == nil || e.calls.Load() != 1 {
		t.Fatalf("picture fetched %d times", e.calls.Load())
	}

	// Another video's picture fails: the old one goes, the formats stay.
	a.input.Set("https://www.youtube.com/watch?v=bbbbbbbbbbb")
	click(t, tt, "Cari")
	until(t, tt, "second formats", func() bool { return e.calls.Load() == 2 && tt.HasText("Pilih format") })
	if a.thumb.Peek() != nil {
		t.Fatal("the first video's picture stands beside the second")
	}
	e.pics <- nil
	until(t, tt, "failure", func() bool { return tt.HasText("Gambar tidak tersedia") })
	if !tt.HasText("Pilih format") {
		t.Fatal("a missing picture took the formats away")
	}
}

func TestDiagnosticsFoldAfterSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			io.WriteString(w, `{"responseContext":{"visitorData":"synthetic"}}`)
			return
		}
		io.WriteString(w, `{"playabilityStatus":{"status":"OK"}}`)
	}))
	defer server.Close()
	eng := newEngine()
	eng.YouTube.BaseURL = server.URL
	a, tt := start(t, t.TempDir(), &fakeEngine{look: func(ctx context.Context) (*engine.Lookup, error) {
		_, _ = eng.Lookup(ctx, watch) // observed by the check's diagnostics
		return video(), nil
	}}, &fakePhone{})
	a.share(watch)
	until(t, tt, "choices", func() bool { return tt.HasText("Pilih format") })
	if tt.HasText("Sesi pengunjung") {
		t.Fatalf("report in the way: %q", tt.Texts())
	}
	click(t, tt, "Detail koneksi")
	if !tt.HasText("Sesi pengunjung") {
		t.Fatalf("report not shown: %q", tt.Texts())
	}
}

func TestRefusedJobOpenKeepsCheckpoint(t *testing.T) {
	root := t.TempDir()
	media, path := storage(root)
	opt := video().Options[0]
	const saved = 58600000
	entry := jobs.Record{ID: 1, Key: "aa0550", PageURL: watch, Dir: media, Option: &opt,
		State: jobs.Failed, Err: apperr.SourceRefused, Refusal: apperr.VerifyHuman, Done: saved, Total: 170000000,
		Resume: &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{{File: "src0.mp4", Stored: saved, Size: 170000000}}}}
	store := jobs.NewFileStore(path, nil)
	if err := store.Save(jobs.Saved{SchemaVersion: jobs.QueueSchema, NextID: 2, Jobs: []jobs.Record{entry}}); err != nil {
		t.Fatal(err)
	}
	p := &fakePhone{}
	a, tt := start(t, root, &fakeEngine{}, p)
	a.connectionChanged(phone.Connection{Transport: "offline"})
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	a.page.Set(pageQueue)
	tt.Frame()
	click(t, tt, "Buka di YouTube")
	j := a.queue.Snapshot()
	if len(j) != 1 || j[0].State != jobs.Failed || j[0].Done != saved || len(p.opened) != 1 || p.opened[0] != watch {
		t.Fatalf("queue %v, opened %v", j, p.opened)
	}
}

func TestGalleryFallback(t *testing.T) {
	root := t.TempDir()
	dir, _ := storage(root)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.mp4"), []byte("v"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &fakePhone{gallery: func(string, string) (string, error) { return "", errors.ErrUnsupported }}
	a, tt := start(t, root, &fakeEngine{}, p)
	a.page.Set(pageHistory)
	tt.Frame()
	act(t, tt, "a", "Simpan ke galeri")
	until(t, tt, "copy", func() bool { return tt.HasText("Salinan tersimpan.") })
}

// Android 8 and 9 have no gallery Keepin can write to: it is not offered,
// nor promised by a setting brought along.
func TestNoGalleryBeforeAndroid10(t *testing.T) {
	a, tt := start(t, t.TempDir(), &fakeEngine{}, &fakePhone{old: true})
	a.set(func(p *settings.Settings) { p.Gallery = true })
	a.page.Set(pageSettings)
	tt.Frame()
	const toggle = "Simpan otomatis ke galeri"
	if !tt.HasText(toggle) || placeText(a.places()) != "Keepin dan galeri" {
		t.Fatal("not offered while the phone has not answered")
	}
	a.askGallery()
	until(t, tt, "no gallery", func() bool { return !tt.HasText(toggle) })
	if got := placeText(a.places()); got != "Keepin" {
		t.Errorf("saved in %q", got)
	}
}

func TestRefusalMessages(t *testing.T) {
	for why, want := range map[apperr.Refusal]string{
		apperr.VerifyHuman: "bukan bot", apperr.Unauthorized: "HTTP 401",
		apperr.Forbidden: "HTTP 403", 0: "Sumber menolak",
	} {
		err := &apperr.Error{Code: apperr.SourceRefused, Refusal: why, Detail: "secret"}
		if text := message(err); !strings.Contains(text, want) || strings.Contains(text, "secret") {
			t.Errorf("lookup: %s", text)
		}
		j := jobs.Job{State: jobs.Failed, Err: apperr.SourceRefused, Refusal: why, Done: 58600000, ErrDetail: "secret"}
		if text := jobText(j); !strings.Contains(text, want) || !strings.Contains(text, "58,6 MB") || strings.Contains(text, "secret") {
			t.Errorf("checkpoint: %s", text)
		}
		j.Done = 0
		if text := jobText(j); !strings.Contains(text, "dari awal") {
			t.Errorf("no checkpoint: %s", text)
		}
	}
}

func TestTexts(t *testing.T) {
	down := jobs.Job{State: jobs.Downloading, Title: "A", Done: 1, Total: 4, ETA: 75 * time.Second}
	if s := jobText(down); !strings.Contains(s, "25%") || !strings.Contains(s, "sisa 01:15") {
		t.Fatal("incorrect progress")
	}
	if s := jobText(jobs.Job{State: jobs.Downloading, Done: 2, ETA: -1}); strings.Contains(s, "%") || strings.Contains(s, "sisa") {
		t.Fatal("unknown length has percentage")
	}
	if message(context.Canceled) != "Dibatalkan." {
		t.Fatal("unexpected cancellation")
	}
	if !strings.Contains(message(apperr.NeedTool("yt-dlp", "required")), "Android") {
		t.Fatal("desktop component prompt")
	}
	if workOf(nil) != nil || workOf([]jobs.Job{{State: jobs.Paused}, {State: jobs.Failed}}) != nil {
		t.Fatal("service without work")
	}
	w := workOf([]jobs.Job{{State: jobs.Waiting, Title: "B"}, down})
	if w == nil || w.Title != "A" || w.Percent != 25 || !strings.Contains(w.Text, "1 lagi") {
		t.Fatalf("work %+v", w)
	}
	for name, want := range map[string]string{"a.MP4": "video/mp4", "a.m4a": "audio/mp4", "a.mp3": "audio/mpeg", "a.webm": "audio/webm", "a": "application/octet-stream"} {
		if got := mimeOf(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// A download that fails while another page is open says so there; the queue
// itself shows it, and one that failed before Keepin started is no news.
func TestFailureIsToldOnOtherPages(t *testing.T) {
	e := &fakeEngine{run: func(context.Context, engine.Job, func(engine.Progress)) (*engine.Result, error) {
		return nil, apperr.New(apperr.SourceRefused, "403")
	}}
	const told = "Unduhan gagal: Video uji"
	root := t.TempDir()
	a, tt := start(t, root, e, &fakePhone{})
	add := func(i int) {
		t.Helper()
		m := *video().Media
		m.ID += strconv.Itoa(i)
		if _, err := a.queue.AddChosen(&m, video().Options[0], a.dir); err != nil {
			t.Fatal(err)
		}
		until(t, tt, "the failure", func() bool {
			js := a.jobs.Peek()
			return len(js) == i && js[i-1].State == jobs.Failed
		})
		tt.Frame()
	}
	add(1)
	if !tt.HasText(told) {
		t.Fatalf("nothing told: %q", tt.Texts())
	}
	tt.Advance(time.Minute)
	a.page.Set(pageQueue)
	tt.Frame()
	add(2)
	if tt.HasText(told) {
		t.Fatalf("told beside the queue: %q", tt.Texts())
	}
	a.queue.Shutdown(context.Background())
	_, tt = start(t, root, e, &fakePhone{})
	tt.Frame()
	if tt.HasText(told) {
		t.Fatalf("told again at the start: %q", tt.Texts())
	}
}
