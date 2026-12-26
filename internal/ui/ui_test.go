package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
)

// fakeLooker answers lookups as the engine would, without the network.
type fakeLooker struct {
	mu         sync.Mutex
	thumbBlock chan struct{}
	block      chan struct{}
	err        error
	calls      int
	// videos gives a video ID its own title and formats; late makes the
	// lookup of an ID answer only when its channel closes, even after it
	// was canceled, as a slow server would.
	videos map[string]fakeVideo
	late   map[string]chan struct{}
	// needs is the component every lookup names as finding better.
	needs string
	// media, when set, is what every lookup finds.
	media *platform.Media
	// pic is the picture of every video; nil gives a greenish one.
	pic []byte
}

type fakeVideo struct {
	title string
	opts  []planner.Option
}

func (f *fakeLooker) setPic(b []byte)          { f.mu.Lock(); f.pic = b; f.mu.Unlock() }
func (f *fakeLooker) setBlock(c chan struct{}) { f.mu.Lock(); f.block = c; f.mu.Unlock() }

var bunnyOptions = planner.Options(&platform.Media{Duration: 634566 * time.Millisecond, Streams: []platform.Stream{
	{ID: "401", Container: "mp4", VideoCodec: "av01.0.13M.08", Width: 3840, Height: 2160, FPS: 60, Size: 711_800_000},
	{ID: "299", Container: "mp4", VideoCodec: "avc1.64002A", Width: 1920, Height: 1080, FPS: 60, Size: 282_209_171},
	{ID: "298", Container: "mp4", VideoCodec: "avc1.4D4020", Width: 1280, Height: 720, FPS: 60, Size: 159_981_757},
	{ID: "135", Container: "mp4", VideoCodec: "avc1.4D401F", Width: 854, Height: 480, FPS: 30, Size: 32_178_329},
	{ID: "134", Container: "mp4", VideoCodec: "avc1.4D401E", Width: 640, Height: 360, FPS: 30, Bitrate: 650_000},
	{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 10_271_496, AudioOriginal: true},
	{ID: "251", Container: "webm", AudioCodec: "opus", Size: 10_206_682, AudioOriginal: true},
}})

func (f *fakeLooker) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	f.mu.Lock()
	f.calls++
	block, err, needs, media := f.block, f.err, f.needs, f.media
	var v fakeVideo
	var known bool
	var late chan struct{}
	if l, perr := link.ParseText(text); perr == nil {
		v, known = f.videos[l.ID]
		late = f.late[l.ID]
	}
	f.mu.Unlock()
	if late != nil {
		<-late
	} else if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	l, perr := link.ParseText(text)
	if perr != nil {
		return nil, perr
	}
	if media != nil {
		return &engine.Lookup{Link: l, Media: media, Options: bunnyOptions}, nil
	}
	if known {
		return &engine.Lookup{Link: l, Media: &platform.Media{Platform: "youtube", ID: l.ID, Title: v.title,
			Author: "Keepin", Duration: time.Minute, PageURL: l.URL}, Options: v.opts}, nil
	}
	return &engine.Lookup{Link: l, Media: &platform.Media{Platform: "youtube", ID: l.ID,
		Title:  "Big Buck Bunny 60fps 4K - Official Blender Foundation Short Film",
		Author: "Blender", Duration: 634566 * time.Millisecond, PageURL: l.URL}, Options: bunnyOptions, Needs: needs}, nil
}

// Thumbnail returns a generated 16:9 picture.
func (f *fakeLooker) Thumbnail(ctx context.Context, m *platform.Media) ([]byte, error) {
	f.mu.Lock()
	block, pic := f.thumbBlock, f.pic
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	if pic != nil {
		return pic, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			img.Set(x, y, color.RGBA{uint8(90 + x/4), uint8(140 + y/3), uint8(70 + (x+y)/8), 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	return buf.Bytes(), nil
}

// fakeJobs is a job list the test sets, recording what the UI asks.
type fakeJobs struct {
	allowed  []int // jobs agreed to be saved without audio
	mu       sync.Mutex
	list     []jobs.Job
	listener func([]jobs.Job)
	added    []string
	canceled []int
	retried  []int
	lines    []link.Line
	running  bool
	calls    []string
	saveErr  error
	// maxActive is the last SetMaxActive, from the window's thread.
	maxActive int
}

func (f *fakeJobs) OnChange(fn func([]jobs.Job)) { f.mu.Lock(); f.listener = fn; f.mu.Unlock() }
func (f *fakeJobs) Snapshot() []jobs.Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]jobs.Job(nil), f.list...)
}
func (f *fakeJobs) set(js []jobs.Job) {
	f.mu.Lock()
	f.list = js
	fn := f.listener
	f.mu.Unlock()
	if fn != nil {
		fn(f.Snapshot())
	}
}
func (f *fakeJobs) AddChosen(m *platform.Media, opt planner.Option, dir string) (jobs.Job, error) {
	f.mu.Lock()
	for _, j := range f.list {
		if j.MediaID == m.ID && j.OptionID == opt.ID {
			f.mu.Unlock()
			return j, jobs.ErrDuplicate
		}
	}
	j := jobs.Job{ID: len(f.list) + 1, Title: m.Title, MediaID: m.ID, OptionID: opt.ID, Option: opt, HasOption: true,
		Dir: dir, State: jobs.Waiting, ETA: -1, Attempt: 1}
	f.list = append(f.list, j)
	f.added = append(f.added, opt.ID)
	f.mu.Unlock()
	f.set(f.Snapshot())
	return j, nil
}
func (f *fakeJobs) AddLines(lines []link.Line, pref planner.Preference, dir string) jobs.Summary {
	f.mu.Lock()
	f.lines = lines
	f.mu.Unlock()
	sum := jobs.Summary{Group: 1}
	for _, l := range lines {
		if l.OK() {
			sum.Queued++
		} else {
			sum.Problems = append(sum.Problems, l)
		}
	}
	return sum
}
func (f *fakeJobs) Cancel(id int)                 { f.mu.Lock(); f.canceled = append(f.canceled, id); f.mu.Unlock() }
func (f *fakeJobs) CancelGroup(group int)         {}
func (f *fakeJobs) Retry(id int)                  { f.mu.Lock(); f.retried = append(f.retried, id); f.mu.Unlock() }
func (f *fakeJobs) Confirm(id int)                {}
func (f *fakeJobs) Choose(id int, o string) error { return nil }
func (f *fakeJobs) AllowNoAudio(id int) error {
	f.mu.Lock()
	f.allowed = append(f.allowed, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeJobs) Remove(id int)      {}
func (f *fakeJobs) SetMaxActive(n int) { f.maxActive = n }
func (f *fakeJobs) Running() bool      { f.mu.Lock(); defer f.mu.Unlock(); return f.running }
func (f *fakeJobs) record(what string, id int) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("%s %d", what, id))
	f.mu.Unlock()
}
func (f *fakeJobs) Pause(id int)                 { f.record("pause", id) }
func (f *fakeJobs) Resume(id int)                { f.record("resume", id) }
func (f *fakeJobs) ResumeAll()                   { f.record("resumeall", 0) }
func (f *fakeJobs) PauseAll()                    { f.record("pauseall", 0) }
func (f *fakeJobs) ResumePaused()                { f.record("resumepaused", 0) }
func (f *fakeJobs) ClearFinished()               { f.record("clearfinished", 0) }
func (f *fakeJobs) StartOver(id int)             { f.record("startover", id) }
func (f *fakeJobs) ChangeDir(id int, dir string) { f.record("changedir "+dir, id) }
func (f *fakeJobs) SaveErr() error               { f.mu.Lock(); defer f.mu.Unlock(); return f.saveErr }
func (f *fakeJobs) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

type harness struct {
	t      *testing.T
	tt     *ui.Tester
	looker *fakeLooker
	jobs   *fakeJobs
	app    *App
	quit   bool
	store  *settings.Store
}

func newHarness(t *testing.T, w, h float32, dark bool, st settings.Settings) *harness {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: st, DefaultDir: `C:\Users\Anda\Downloads\Keepin`,
		Version: "0.2.0-test", Reveal: func(string) error { return nil }}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), w, h,
		ui.TesterOptions{Dark: dark, Now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(hs.tt.Close)
	return hs
}

// until runs frames until cond holds, as posts from goroutines arrive.
func (h *harness) until(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s; texts: %v", what, h.tt.Texts())
}

// shot writes the frame as a PNG when KEEPIN_SHOTS names a folder.
func (h *harness) shot(name string) {
	dir := os.Getenv("KEEPIN_SHOTS")
	if dir == "" {
		return
	}
	h.tt.Frame()
	img := h.tt.Image()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		h.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) search(text string) {
	h.t.Helper()
	if err := h.tt.Focus("Tempel tautan"); err != nil {
		h.t.Fatal(err)
	}
	h.tt.Type(text)
	h.tt.Key(0, ui.KeyEnter)
}

const bunnyURL = "https://youtu.be/aqz-KE-bpKQ"

func TestFirstScreen(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.Frame()
	for _, want := range []string{"Unduh dari tautan", "Satu tautan untuk memilih kualitas.", "Simpan ke", "Unduhan › Keepin",
		"Kualitas antrean", "Antrean kosong", "YouTube", "TikTok"} {
		if !h.tt.HasText(want) {
			t.Errorf("first screen lacks %q", want)
		}
	}
	// The link field takes the focus at once (PRD 4.1).
	if !h.tt.Focused("Tempel tautan") {
		t.Error("the link field is not focused at start")
	}
	h.shot("01-awal-terang")
}

func TestSingleLinkFlow(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("Big Buck Bunny") && h.tt.HasText("1920 × 1080") })
	for _, want := range []string{"YouTube · 10:35 · Blender", "MP4 · 2160p (4K)", "MP4 · 1080p", "1920 × 1080 · H.264 · 60 fps", "292 MB", "≈", "Video", "Audio"} {
		if !h.tt.HasText(want) {
			t.Errorf("result lacks %q", want)
		}
	}
	if h.tt.HasText("Tertinggi") {
		t.Error("the Highest badge is still shown (PRD v1.3)")
	}
	if !h.tt.HasText("Ditemukan: Big Buck Bunny") && len(h.tt.Announcements()) == 0 {
		t.Error("the result is not announced")
	}
	h.until("thumbnail", func() bool { return h.tt.HasText("Gambar pratinjau") })
	h.shot("03-hasil-video-terang")
	// The 1080p row, the preference's, downloads: one press, one job.
	if err := h.tt.Click("Unduh MP4 · 1080p, 1920 × 1080, H.264"); err != nil {
		t.Fatal(err)
	}
	h.until("queued", func() bool { return len(h.jobs.added) == 1 })
	if h.jobs.added[0] != "v1080-h264" {
		t.Fatalf("queued %v", h.jobs.added)
	}
	h.tt.Click("Unduh MP4 · 1080p, 1920 × 1080, H.264") // a second press makes no second job
	h.tt.Frame()
	if len(h.jobs.added) != 1 {
		t.Fatalf("double press queued %v", h.jobs.added)
	}
	// The row says it is queued while the job runs, and offers the
	// download again once it is done (seen on the real window).
	h.until("queued label", func() bool { return h.tt.HasText("Masuk antrean") })
	done := h.jobs.Snapshot()
	done[0].State, done[0].Path = jobs.Done, `C:\x\Big Buck Bunny.mp4`
	h.jobs.set(done)
	h.until("label back", func() bool { return !h.tt.HasText("Masuk antrean") })
	// Audio tab by the arrow key.
	h.tt.Focus("Video")
	h.tt.Key(0, ui.KeyRight)
	h.until("audio tab", func() bool { return h.tt.HasText("M4A") || h.tt.HasText(".m4a") })
	h.shot("04-hasil-audio-terang")
}

func TestLookupCanceledByEscapeAndLateAnswerIgnored(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.looker.block = make(chan struct{})
	h.search(bunnyURL)
	h.until("loading", func() bool { return h.tt.HasText("Mencari informasi") })
	h.shot("02-memuat-terang")
	h.tt.Key(0, ui.KeyEscape)
	h.until("idle", func() bool { return h.tt.HasText("Unduh dari tautan") })
	close(h.looker.block)
	for range 20 {
		h.tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if h.tt.HasText("Big Buck Bunny") {
		t.Fatal("a canceled lookup's answer replaced the screen")
	}
}

func TestLookupError(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.looker.err = &apperr.Error{Code: apperr.SourceRefused}
	h.search(bunnyURL)
	h.until("error", func() bool { return h.tt.HasText("Sumber menolak") })
	if !h.tt.HasText("source_refused") {
		t.Error("the error's code is not shown")
	}
	// The alert is named by its message (seen on the real window: an
	// alert group without a name).
	if _, ok := h.tt.AccessByRole(ui.RoleAlert, "Sumber menolak mengirim media ini ke Keepin. Berkas belum disimpan."); !ok {
		t.Error("the alert has no name of its own")
	}
	h.shot("06-galat-terang")
}

func TestBulkPaste(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.SetClipboard("https://youtu.be/aqz-KE-bpKQ\r\nhttps://vt.tiktok.com/ZSabc/\r\n\r\nhttps://www.tiktok.com/@a/video/2\r\nhttps://example.com/x.mp4\r\n")
	h.tt.Focus("Tempel tautan")
	h.tt.Key(ui.Cmd, ui.KeyV)
	h.until("bulk summary", func() bool { return h.tt.HasText("3 masuk antrean · 1 perlu diperiksa") })
	if len(h.jobs.lines) != 4 {
		t.Fatalf("the field flattened the paste: %d lines reached the queue", len(h.jobs.lines))
	}
	if !h.tt.HasText("Baris 5") || !h.tt.HasText("Platform ini belum didukung.") {
		t.Error("the problem line lacks its number or reason")
	}
	h.shot("07-tempel-banyak-terang")
	h.tt.Click("Abaikan Baris 5")
	h.until("ignored", func() bool { return h.tt.HasText("3 masuk antrean") && !h.tt.HasText("perlu diperiksa") })
}

func queueFixture() []jobs.Job {
	v1080, _ := planner.Find(bunnyOptions, "v1080-h264")
	m4a, _ := planner.Find(bunnyOptions, "a-m4a")
	return []jobs.Job{
		{ID: 1, Title: "Jalan sore", Option: v1080, HasOption: true, State: jobs.Downloading, Done: 55_000_000, Total: 100_000_000, Speed: 3_200_000, ETA: 18 * time.Second, Attempt: 1},
		{ID: 2, Title: "https://vt.tiktok.com/ZSabc/", Platform: "tiktok", State: jobs.WaitingTool, Err: apperr.ToolRequired, ETA: -1, Group: 1, Line: 2, Attempt: 1},
		{ID: 3, Title: "Kelas keramik", Option: v1080, HasOption: true, State: jobs.Waiting, ETA: -1, Attempt: 1},
		{ID: 4, Title: "Suasana kota", Option: m4a, HasOption: true, State: jobs.Done, Path: `C:\Users\Anda\Downloads\Keepin\Suasana kota.m4a`, Size: 10_271_496, Done: 10_271_496, Total: 10_271_496, ETA: -1, Attempt: 1},
		{ID: 5, Title: "Teh hangat", Option: v1080, HasOption: true, State: jobs.Failed, Err: apperr.SourceRefused, ETA: -1, Attempt: 1},
		{ID: 6, Title: "Pasar pagi", Option: v1080, HasOption: true, State: jobs.Downloading, Done: 4_500_000, ETA: -1, Attempt: 1},
	}
}

func TestQueueScreenAndSummary(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.jobs.set(queueFixture())
	h.until("summary", func() bool { return h.tt.HasText("Antrean · 2 aktif · 1 menunggu · 2 perlu tindakan") })
	// The active job's numbers, with a fixed-width progress (PRD 5.3).
	for _, want := range []string{"Jalan sore.mp4", "55%", "55,0 MB dari 100 MB", "3,2 MB/dtk", "sisa 00:18"} {
		if !h.tt.HasText(want) {
			t.Errorf("summary lacks %q", want)
		}
	}
	h.shot("05-mengunduh-terang")
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue screen", func() bool { return h.tt.HasText("Menunggu yt-dlp") })
	for _, want := range []string{"Menunggu giliran", "Selesai", "Gagal", "Sumber menolak", "4,5 MB diterima"} {
		if !h.tt.HasText(want) {
			t.Errorf("queue lacks %q", want)
		}
	}
	// An unknown total shows bytes received, never a percentage.
	if h.tt.HasText("Pasar pagi") && strings.Contains(strings.Join(h.tt.Texts(), "|"), "4,5 MB diterima · %") {
		t.Error("a false percentage for an unknown total")
	}
	h.shot("08-antrean-terang")
	if err := h.tt.Click("Batalkan Jalan sore.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.Click("Coba lagi Teh hangat.mp4"); err != nil {
		t.Fatal(err)
	}
	if len(h.jobs.canceled) != 1 || h.jobs.canceled[0] != 1 || len(h.jobs.retried) != 1 || h.jobs.retried[0] != 5 {
		t.Fatalf("canceled %v retried %v", h.jobs.canceled, h.jobs.retried)
	}
	// Filters.
	h.tt.Click("Selesai")
	h.until("done filter", func() bool { return !h.tt.HasText("Kelas keramik") && h.tt.HasText("Suasana kota.m4a") })
}

func TestAnnouncesStageChangesNotBytes(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	js := queueFixture()[:1]
	h.jobs.set(js)
	h.tt.Frame()
	h.tt.Announcements()
	for i := range 10 {
		js[0].Done += int64(i) * 1_000_000
		h.jobs.set(append([]jobs.Job(nil), js...))
		h.tt.Frame()
	}
	if got := h.tt.Announcements(); len(got) != 0 {
		t.Fatalf("bytes were announced: %v", got)
	}
	js[0].State, js[0].Path = jobs.Done, `C:\x\Jalan sore.mp4`
	h.jobs.set(append([]jobs.Job(nil), js...))
	h.tt.Frame()
	if got := h.tt.Announcements(); len(got) != 1 || !strings.Contains(got[0], "Selesai: Jalan sore") {
		t.Fatalf("announcements %v", got)
	}
}

func TestSettingsScreenAndLanguage(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Pekerjaan aktif bersamaan") })
	h.shot("09-pengaturan-terang")
	h.pickLanguage("Bahasa", "English")
	h.until("english", func() bool { return h.tt.HasText("Jobs at once") && h.tt.HasText("Download") })
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Finished downloads will appear here.") })
	h.shot("10-riwayat-inggris-terang")
}

func TestNarrowLayout(t *testing.T) {
	h := newHarness(t, 600, 520, false, settings.Defaults())
	h.tt.Frame()
	// Below 820 the rail becomes tabs; the queue summary stays in view.
	if !h.tt.HasText("Antrean kosong") || !h.tt.HasText("Pengaturan") {
		t.Errorf("narrow window lacks the tabs or the summary: %v", h.tt.Texts())
	}
	h.shot("11-sempit-awal-terang")
	h.search(bunnyURL)
	h.until("narrow result", func() bool { return h.tt.HasText("1920 × 1080") && h.tt.HasText("Gambar pratinjau") })
	h.shot("12-sempit-hasil-terang")
}

func TestDarkShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("screenshots only")
	}
	h := newHarness(t, 960, 680, true, settings.Defaults())
	h.shot("21-awal-gelap")
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	h.until("thumbnail", func() bool { return h.tt.HasText("Gambar pratinjau") })
	h.shot("23-hasil-video-gelap")
	h.jobs.set(queueFixture())
	h.until("summary", func() bool { return h.tt.HasText("Jalan sore") })
	h.shot("25-mengunduh-gelap")
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Menunggu yt-dlp") })
	h.shot("28-antrean-gelap")
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Pekerjaan aktif bersamaan") })
	h.shot("29-pengaturan-gelap")
	n := newHarness(t, 600, 520, true, settings.Defaults())
	n.search(bunnyURL)
	n.until("narrow result", func() bool { return n.tt.HasText("1920 × 1080") && n.tt.HasText("Gambar pratinjau") })
	n.shot("32-sempit-hasil-gelap")
}

func TestCloseWhileRunningAsks(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.jobs.running = true
	h.tt.Frame()
	if !h.app.Running() {
		t.Fatal("running jobs not reported")
	}
	h.app.AskClose()
	h.until("dialog", func() bool { return h.tt.HasText("Masih ada unduhan yang berjalan") })
	h.shot("13-tutup-terang")
	// Enter on the dialog as it opens keeps the downloads (PRD 4.4).
	if !h.tt.Focused("Tetap di sini") {
		t.Error("the safe choice does not have the focus")
	}
	if err := h.tt.Click("Simpan antrean dan keluar"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if !h.quit {
		t.Fatal("quit not confirmed")
	}
}

// TestLoadErrorMessage: a settings file that cannot be read says so, not
// that a change failed to save (found by the UI Automation run).
func TestLoadErrorMessage(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	d := Deps{Looker: &fakeLooker{}, Jobs: &fakeJobs{}, Initial: settings.Defaults(), DefaultDir: `C:\x`,
		LoadErr: errors.New("state_write_failed: settings.json is damaged")}
	tt := ui.NewTester(View(d, nil, nil), 960, 680)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Pengaturan tidak terbaca") || tt.HasText("Perubahan belum tersimpan") {
		t.Fatalf("load error shown as %v", tt.Texts())
	}
}

// TestAccessibilityTree checks that every control the flows use has a
// name and a role screen readers read (PRD 5.8).
func TestAccessibilityTree(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	block := make(chan struct{})
	h.looker.thumbBlock = block
	defer close(block)
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	tree := fmt.Sprintf("%+v", h.tt.Access())
	for _, want := range []string{"Tempel tautan", "Tempel", "Cari", "Navigasi utama", "Unduh MP4 · 1080p, 1920 × 1080, H.264", "Kualitas untuk video ini", "Jenis unduhan", "Ubah folder tujuan", "Memuat gambar pratinjau"} {
		if !strings.Contains(tree, want) {
			t.Errorf("the accessibility tree lacks %q", want)
		}
	}
}

// TestJobNameUsesSavedFile: a saved job is named as its file on disk, which
// may differ from the source title (found by the UI Automation run).
func TestJobNameUsesSavedFile(t *testing.T) {
	j := jobs.Job{Title: "Blending on-the-go  #b3d", HasOption: true, Path: `C:\x\Blending on-the-go #b3d.m4a`}
	if got := jobName(j); got != "Blending on-the-go #b3d.m4a" {
		t.Fatalf("jobName = %q", got)
	}
}

// TestAppearanceFollowsTheme: the window's own parts (the title bar) get
// the theme setting too (seen on the real window: a light title bar over
// the dark theme).
func TestAppearanceFollowsTheme(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	var got []string
	init := settings.Defaults()
	init.Theme = settings.ThemeDark
	d := Deps{Looker: &fakeLooker{}, Jobs: &fakeJobs{}, Initial: init, DefaultDir: `C:\x`,
		Appearance: func(theme string) { got = append(got, theme) }}
	tt := ui.NewTester(View(d, nil, nil), 960, 680)
	defer tt.Close()
	tt.Frame()
	if len(got) == 0 || got[len(got)-1] != settings.ThemeDark {
		t.Fatalf("appearance calls %v", got)
	}
}

// TestKeyboardTraversal: Tab reaches every control of the first screen and
// comes round to the link field (no trap), Shift+Tab goes back, and Ctrl+L
// brings the link field back from another screen (PRD 5.8).
func TestKeyboardTraversal(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	names := []string{"Tempel tautan", "Tempel", "Ubah folder tujuan", "Kualitas antrean", "Lihat antrean",
		"Unduh", "Antrean", "Riwayat", "Pengaturan"}
	at := func() string {
		for _, n := range names {
			if h.tt.Focused(n) {
				return n
			}
		}
		return "?"
	}
	if at() != "Tempel tautan" {
		t.Fatalf("first focus on %q", at())
	}
	var order []string
	seen := map[string]bool{}
	for range 2 * len(names) {
		h.tt.Key(0, ui.KeyTab)
		n := at()
		order = append(order, n)
		seen[n] = true
		if n == "Tempel tautan" {
			break
		}
	}
	for _, n := range names {
		if !seen[n] {
			t.Errorf("Tab never reaches %q; order %v", n, order)
		}
	}
	t.Logf("Tab order: %v", order)
	if order[len(order)-1] != "Tempel tautan" {
		t.Fatalf("Tab does not come round to the link field: %v", order)
	}
	h.tt.Key(ui.Shift, ui.KeyTab)
	if back := at(); back != order[len(order)-2] {
		t.Errorf("Shift+Tab from the link field goes to %q, want %q", back, order[len(order)-2])
	}
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Tampilan") })
	h.tt.Key(ui.Cmd, ui.KeyL)
	h.until("link field", func() bool { return h.tt.Focused("Tempel tautan") && h.tt.HasText("Unduh dari tautan") })
}

// TestSingleLinkByKeyboard: the whole single-link flow with the keyboard
// alone (PRD 13, Phase 2): Ctrl+V pastes and searches, Tab reaches the
// Download of the chosen quality, Enter downloads.
func TestSingleLinkByKeyboard(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.SetClipboard(bunnyURL)
	h.tt.Key(ui.Cmd, ui.KeyV) // the link field has the focus from the start
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	// The quality dropdown comes first, with the preference applied, and
	// its Download right after it.
	const want = "Unduh MP4 · 1080p, 1920 × 1080, H.264"
	for i := 0; i < 30 && !h.tt.Focused(want); i++ {
		h.tt.Key(0, ui.KeyTab)
	}
	if !h.tt.Focused(want) {
		t.Fatalf("Tab never reaches %q", want)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.until("queued", func() bool { return len(h.jobs.added) == 1 })
	if h.jobs.added[0] != "v1080-h264" {
		t.Fatalf("queued %v", h.jobs.added)
	}
}

// Three sources of PRD U22: 3840 × 2160 (with 1080p and 720p), 1280 × 720
// (with 480p) and a 1080 × 1920 Short, made by the real planner.
func u22Videos() map[string]fakeVideo {
	v := func(id string, w, h, fps int, codec string, size int64) platform.Stream {
		return platform.Stream{ID: id, Container: "mp4", VideoCodec: codec, Width: w, Height: h, FPS: fps, Size: size}
	}
	aac := platform.Stream{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 1_000_000, AudioOriginal: true}
	opts := func(streams ...platform.Stream) []planner.Option {
		return planner.Options(&platform.Media{Duration: time.Minute, Streams: append(streams, aac)})
	}
	return map[string]fakeVideo{
		"uhd2160aaaa": {"Sungai 4K", opts(v("401", 3840, 2160, 60, "av01.0.13M.08", 90_000_000),
			v("299", 1920, 1080, 60, "avc1.64002A", 40_000_000), v("298", 1280, 720, 30, "avc1.4D4020", 20_000_000))},
		"hd720bbbbbb": {"Kelas keramik", opts(v("136", 1280, 720, 30, "avc1.4d401f", 12_000_000),
			v("135", 854, 480, 30, "avc1.4d401e", 6_000_000))},
		"short1080cc": {"Pasar pagi", opts(v("137", 1080, 1920, 30, "avc1.640028", 9_000_000))},
	}
}

// pickValue is what the quality dropdown of the result shows.
func (h *harness) pickValue(name string) string {
	a, ok := h.tt.AccessNamed(name)
	if !ok {
		h.t.Fatalf("no element labeled %q", name)
	}
	return a.Value
}

// open replaces the link in the field and searches it.
func (h *harness) open(url string) {
	h.t.Helper()
	if err := h.tt.Focus("Tempel tautan"); err != nil {
		h.t.Fatal(err)
	}
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type(url)
	h.tt.Key(0, ui.KeyEnter)
}

// TestDynamicQualityU22 is PRD U22 in Indonesian: with Auto, the quality
// shown is the video's own (2160p, then 720p, then 1080p for a Short),
// with its real dimensions; there is no Highest badge, no made-up or
// duplicate option, nothing left of the previous video, and a late answer
// for an old link never replaces the new one.
func TestDynamicQualityU22(t *testing.T) {
	st := settings.Defaults()
	st.Quality = string(planner.Auto)
	h := newHarness(t, 960, 680, false, st)
	h.looker.videos = u22Videos()
	const pick = "Kualitas untuk video ini"

	// Before any video: the preference, by name.
	if !h.tt.HasText("MP4 · Otomatis") || !h.tt.HasText("Pilih resolusi MP4 terbesar yang tersedia untuk setiap video.") {
		t.Fatal("before metadata the quality is not MP4 · Otomatis with its explanation")
	}
	block := make(chan struct{})
	h.looker.setBlock(block)
	h.open("https://youtu.be/uhd2160aaaa")
	h.until("loading", func() bool { return h.tt.HasText("Mencari informasi") })
	if h.pickValue(pick) != "MP4 · Otomatis" {
		t.Errorf("while loading the quality shows %q", h.pickValue(pick))
	}
	h.shot("41-memuat-otomatis-terang")
	h.looker.setBlock(nil)
	close(block)

	h.until("4K result", func() bool { return h.tt.HasText("Sungai 4K") })
	if v := h.pickValue(pick); v != "MP4 · 2160p (4K)" {
		t.Errorf("4K video: quality %q", v)
	}
	if !h.tt.HasText("3840 × 2160 · AV1 · 60 fps") || !h.tt.HasText("1280 × 720 · H.264 · 30 fps") {
		t.Error("the rows lack the real dimensions, codec and frame rate")
	}
	if _, ok := h.tt.AccessNamed("Unduh MP4 · 2160p (4K), 3840 × 2160, AV1, belum tentu diputar di semua perangkat"); !ok {
		t.Error("the chosen quality's Download is not named by it")
	}
	h.shot("42-hasil-4k-terang")

	// The link changes: the old result and its resolutions go at once.
	h.tt.Focus("Tempel tautan")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type("https://youtu.be/hd720bbbbbb")
	h.tt.Frame()
	if h.tt.HasText("Sungai 4K") || h.tt.HasText("2160") {
		t.Fatal("the previous video's result stays after the link changed")
	}
	h.tt.Key(0, ui.KeyEnter)
	h.until("720p result", func() bool { return h.tt.HasText("Kelas keramik") })
	if v := h.pickValue(pick); v != "MP4 · 720p" {
		t.Errorf("720p video: quality %q", v)
	}
	if h.tt.HasText("2160") || h.tt.HasText("1080p") {
		t.Error("a resolution the 720p video does not have is shown")
	}

	h.open("https://www.youtube.com/shorts/short1080cc")
	h.until("Short result", func() bool { return h.tt.HasText("Pasar pagi") })
	if v := h.pickValue(pick); v != "MP4 · 1080p" {
		t.Errorf("Short: quality %q", v)
	}
	if !h.tt.HasText("1080 × 1920 · H.264 · 30 fps") || !h.tt.HasText("Vertikal") {
		t.Error("the Short lacks its real dimensions")
	}
	h.shot("43-hasil-short-terang")

	// A late answer for an old link does not replace the video on screen.
	late := make(chan struct{})
	h.looker.mu.Lock()
	h.looker.late = map[string]chan struct{}{"uhd2160aaaa": late}
	h.looker.mu.Unlock()
	h.open("https://youtu.be/uhd2160aaaa")
	h.until("loading", func() bool { return h.tt.HasText("Mencari informasi") })
	h.open("https://youtu.be/hd720bbbbbb")
	h.until("720p again", func() bool { return h.tt.HasText("Kelas keramik") })
	close(late)
	for range 30 {
		h.tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if h.tt.HasText("Sungai 4K") || h.pickValue(pick) != "MP4 · 720p" {
		t.Fatal("a late answer for the old link replaced the video on screen")
	}

	if h.tt.HasText("Tertinggi") {
		t.Error("Tertinggi is shown")
	}
	// No dropdown entry twice, for any of the videos.
	for id, v := range u22Videos() {
		seen := map[string]bool{}
		for _, o := range v.opts {
			n := optionName(i18n.ID, o)
			if seen[n] {
				t.Errorf("%s: %q twice", id, n)
			}
			seen[n] = true
		}
	}
	// The preference is the user's: still Auto.
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Tampilan") })
	if !h.tt.HasText("MP4 · Otomatis") {
		t.Error("the preference changed by itself")
	}
}

// TestDynamicQualityU22English repeats U22 in English, with the
// accessible names.
func TestDynamicQualityU22English(t *testing.T) {
	st := settings.Defaults()
	st.Quality = string(planner.Auto)
	st.Language = string(i18n.EN)
	h := newHarness(t, 960, 680, false, st)
	h.looker.videos = u22Videos()
	if !h.tt.HasText("MP4 · Auto") {
		t.Fatal("before metadata the quality is not MP4 · Auto")
	}
	find := func(url, title, want, download string) {
		t.Helper()
		if err := h.tt.Focus("Paste a link"); err != nil {
			t.Fatal(err)
		}
		h.tt.Key(ui.Cmd, ui.KeyA)
		h.tt.Type(url)
		h.tt.Key(0, ui.KeyEnter)
		h.until(title, func() bool { return h.tt.HasText(title) })
		if v := h.pickValue("Quality for this video"); v != want {
			t.Errorf("%s: quality %q, want %q", title, v, want)
		}
		if _, ok := h.tt.AccessNamed(download); !ok {
			t.Errorf("%s: no button named %q", title, download)
		}
	}
	find("https://youtu.be/uhd2160aaaa", "Sungai 4K", "MP4 · 2160p (4K)", "Download MP4 · 2160p (4K), 3840 × 2160, AV1, may not play on every device")
	h.shot("44-hasil-4k-inggris")
	find("https://youtu.be/hd720bbbbbb", "Kelas keramik", "MP4 · 720p", "Download MP4 · 720p, 1280 × 720, H.264")
	find("https://www.youtube.com/shorts/short1080cc", "Pasar pagi", "MP4 · 1080p", "Download MP4 · 1080p, 1080 × 1920, H.264")
	if h.tt.HasText("Highest") {
		t.Error("Highest is shown")
	}
}

// TestLimitAboveAllAsksToChoose: when every format exceeds the limit, the
// dropdown asks for a choice instead of guessing a number (PRD 6.2).
func TestLimitAboveAllAsksToChoose(t *testing.T) {
	st := settings.Defaults()
	st.Quality = string(planner.Up480)
	h := newHarness(t, 960, 680, false, st)
	h.looker.videos = u22Videos()
	h.open("https://youtu.be/uhd2160aaaa")
	h.until("result", func() bool { return h.tt.HasText("Sungai 4K") })
	if v := h.pickValue("Kualitas untuk video ini"); v != "Pilih kualitas" {
		t.Errorf("quality %q, want Pilih kualitas", v)
	}
	if a, ok := h.tt.AccessNamed("Unduh kualitas terpilih"); !ok || !a.Disabled {
		t.Errorf("Download without a choice: %+v, %v", a, ok)
	}
}

// TestQueueShowsEachItemsQuality is PRD U23 on screen: each queued item
// shows the quality it resolved to on its own, and an item without MP4
// shows none.
func TestQueueShowsEachItemsQuality(t *testing.T) {
	st := settings.Defaults()
	st.Quality = string(planner.Auto)
	h := newHarness(t, 960, 680, false, st)
	vids := u22Videos()
	first := func(id string) planner.Option { return vids[id].opts[0] }
	h.jobs.set([]jobs.Job{
		{ID: 1, Title: "Sungai 4K", State: jobs.Waiting, ETA: -1, HasOption: true, Option: first("uhd2160aaaa"), OptionID: first("uhd2160aaaa").ID},
		{ID: 2, Title: "Kelas keramik", State: jobs.Waiting, ETA: -1, HasOption: true, Option: first("hd720bbbbbb"), OptionID: first("hd720bbbbbb").ID},
		{ID: 3, Title: "Tanpa MP4", State: jobs.NeedsAction, Err: apperr.NoFormat, ETA: -1},
	})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Sungai 4K") })
	for _, want := range []string{"Menunggu giliran · MP4 · 2160p (4K)", "Menunggu giliran · MP4 · 720p"} {
		if !h.tt.HasText(want) {
			t.Errorf("queue lacks %q", want)
		}
	}
	// The item without MP4 shows no MP4 resolution of its own.
	n := 0
	for _, txt := range h.tt.Texts() {
		if strings.Contains(txt, "MP4 · ") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d texts show an MP4 quality, want 2: %v", n, h.tt.Texts())
	}
	h.shot("45-antrean-otomatis-terang")
}

// checkedFormat is the format row the radio group has on, by its name.
func (h *harness) checkedFormat() string {
	for _, a := range h.tt.AccessAll() {
		if a.Role == ui.RoleRadio && a.Checked {
			return a.Name
		}
	}
	return ""
}

// TestTabsAndChoiceStayInStep is review P2-01 and the owner's one-button
// design, both ways: the Audio tab chooses an audio format (never an MP4
// on the main Download), Video gets its last choice back, each tab keeps
// its own, the dropdown and the tabs follow each other, choosing never
// downloads, and the one Download takes the choice of the tab shown.
func TestTabsAndChoiceStayInStep(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	const pick = "Kualitas untuk video ini"
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	if v := h.pickValue(pick); v != "MP4 · 1080p" {
		t.Fatalf("first choice %q", v)
	}
	if c := h.checkedFormat(); !strings.HasPrefix(c, "MP4 · 1080p,") {
		t.Fatalf("checked row %q", c)
	}
	if !h.tt.HasText("1920 × 1080 · H.264 · 60 fps · 292 MB") {
		t.Error("the choice's details are not beside Download")
	}
	// Video → Audio by the arrow: an audio format, and no transfer.
	h.tt.Focus("Video")
	h.tt.Key(0, ui.KeyRight)
	h.until("audio tab", func() bool { return h.pickValue(pick) == "Audio · M4A" })
	if !strings.HasPrefix(h.checkedFormat(), "Audio · M4A,") || len(h.jobs.added) != 0 {
		t.Fatalf("Audio tab: row %q, queued %v", h.checkedFormat(), h.jobs.added)
	}
	if _, ok := h.tt.AccessNamed("Unduh MP4 · 1080p, 1920 × 1080, H.264"); ok {
		t.Fatal("the main Download still offers the MP4 on the Audio tab")
	}
	// Choosing a row does not download.
	if err := h.tt.Click("Audio · Opus"); err != nil {
		t.Fatal(err)
	}
	h.until("opus chosen", func() bool { return h.pickValue(pick) == "Audio · Opus" })
	if len(h.jobs.added) != 0 {
		t.Fatalf("choosing a row queued %v", h.jobs.added)
	}
	// Audio → Video: the video choice comes back.
	h.tt.Focus("Audio")
	h.tt.Key(0, ui.KeyLeft)
	h.until("video again", func() bool { return h.pickValue(pick) == "MP4 · 1080p" })
	// Another video row, then Audio keeps Opus and Video keeps 720p.
	if err := h.tt.Click("MP4 · 720p"); err != nil {
		t.Fatal(err)
	}
	h.until("720p chosen", func() bool { return h.pickValue(pick) == "MP4 · 720p" })
	h.tt.Focus("Video")
	h.tt.Key(0, ui.KeyRight)
	h.until("opus kept", func() bool { return h.pickValue(pick) == "Audio · Opus" })
	h.tt.Focus("Audio")
	h.tt.Key(0, ui.KeyLeft)
	h.until("720p kept", func() bool { return h.pickValue(pick) == "MP4 · 720p" })
	// The dropdown's audio entry shows the Audio tab.
	if err := h.tt.Click(pick); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if err := h.tt.Click("Audio · M4A"); err != nil {
		t.Fatal(err)
	}
	h.until("tab follows the dropdown", func() bool { return strings.HasPrefix(h.checkedFormat(), "Audio · M4A,") })
	// The one Download takes the choice of the tab shown.
	if err := h.tt.Click("Unduh Audio · M4A, AAC"); err != nil {
		t.Fatal(err)
	}
	h.until("queued", func() bool { return len(h.jobs.added) == 1 })
	if h.jobs.added[0] != "a-m4a" {
		t.Fatalf("Download queued %v", h.jobs.added)
	}
	if c := h.tt.Texts(); strings.Contains(strings.Join(c, "|"), "Tertinggi") {
		t.Error("Tertinggi is shown")
	}
}

// TestTabWithoutFormatTurnsDownloadOff: a tab with nothing to save leaves
// Download off and says why, in both languages.
func TestTabWithoutFormatTurnsDownloadOff(t *testing.T) {
	for _, c := range []struct{ lang, why, download, edit string }{
		{"id", "Media ini tidak punya format audio yang bisa disimpan.", "Unduh kualitas terpilih", "Tempel tautan"},
		{"en", "This media has no audio format Keepin can save.", "Download the chosen quality", "Paste a link"},
	} {
		st := settings.Defaults()
		st.Language = c.lang
		h := newHarness(t, 960, 680, false, st)
		h.looker.videos = map[string]fakeVideo{"videoonly11": {"Tanpa audio", planner.Options(&platform.Media{Streams: []platform.Stream{
			{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000},
			{ID: "140", Container: "mp4", AudioCodec: "ac-3", Size: 100}, // AC-3: not offered
		}})}}
		h.tt.Focus(c.edit)
		h.tt.Type("https://youtu.be/videoonly11")
		h.tt.Key(0, ui.KeyEnter)
		h.until("result", func() bool { return h.tt.HasText("Tanpa audio") })
		h.tt.Focus("Video")
		h.tt.Key(0, ui.KeyRight)
		h.until("reason", func() bool { return h.tt.HasText(c.why) })
		if a, ok := h.tt.AccessNamed(c.download); !ok || !a.Disabled {
			t.Errorf("%s: Download %+v, %v; want off", c.lang, a, ok)
		}
	}
}

// silentRunner is the job engine of the consent test: the fake looker,
// and runs that record their AllowNoAudio.
type silentRunner struct {
	*fakeLooker
	mu    sync.Mutex
	quiet []bool
}

func (r *silentRunner) Run(ctx context.Context, j engine.Job, cb func(engine.Progress)) (*engine.Result, error) {
	r.mu.Lock()
	r.quiet = append(r.quiet, j.AllowNoAudio)
	r.mu.Unlock()
	return &engine.Result{Path: filepath.Join(j.Dir, "Hening.mp4"), Size: 18000, Downloaded: 18000}, nil
}

// TestSilentConsentThroughUI is review P2-02 on screen, with the real job
// manager: a source without sound says so before Download, waits in the
// queue for "Save without audio" or Cancel, and runs with AllowNoAudio
// only once agreed; Cancel transfers nothing.
func TestSilentConsentThroughUI(t *testing.T) {
	silent := planner.Options(&platform.Media{Streams: []platform.Stream{
		{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}})
	for _, agree := range []bool{true, false} {
		if err := RegisterFonts(); err != nil {
			t.Fatal(err)
		}
		r := &silentRunner{fakeLooker: &fakeLooker{videos: map[string]fakeVideo{"hening11111": {"Hening", silent}}}}
		mgr := jobs.New(r, 1)
		d := Deps{Looker: r, Jobs: mgr, Initial: settings.Defaults(), DefaultDir: t.TempDir(), Settings: &settings.Store{}}
		tt := ui.NewTesterWith(View(d, nil, nil), 960, 680, ui.TesterOptions{})
		h := &harness{t: t, tt: tt, looker: r.fakeLooker}
		h.search("https://youtu.be/hening11111")
		h.until("result", func() bool { return tt.HasText("Hening") })
		if !tt.HasText("Sumber ini tanpa suara. Setelah Unduh, setujui penyimpanan tanpa audio di antrean.") {
			t.Error("the silent source is not said before Download")
		}
		if err := tt.Click("Unduh MP4 · 1080p, 1920 × 1080, H.264"); err != nil {
			t.Fatal(err)
		}
		h.until("asks", func() bool { return tt.HasText("Sumber tanpa suara: simpan tanpa audio?") })
		if agree {
			h.shot("46-tanpa-suara-terang")
		}
		r.mu.Lock()
		started := len(r.quiet)
		r.mu.Unlock()
		if started != 0 {
			t.Fatal("a transfer started before consent")
		}
		if agree {
			if err := tt.Click("Simpan tanpa audio"); err != nil {
				t.Fatal(err)
			}
			h.until("done", func() bool { return len(mgr.Snapshot()) == 1 && mgr.Snapshot()[0].State == jobs.Done })
		} else {
			if err := tt.Click("Batal"); err != nil {
				t.Fatal(err)
			}
			h.until("canceled", func() bool { return mgr.Snapshot()[0].State == jobs.Canceled })
		}
		r.mu.Lock()
		got := append([]bool(nil), r.quiet...)
		r.mu.Unlock()
		if agree && (len(got) != 1 || !got[0]) {
			t.Errorf("agreed: runs %v, want one with AllowNoAudio", got)
		}
		if !agree && len(got) != 0 {
			t.Errorf("canceled: runs %v, want none", got)
		}
		mgr.Shutdown(context.Background())
		tt.Close()
	}
}

// TestDuplicateAsksBeforeFormat (review P2-R1-01): a job retried beside an
// equal one asks about the duplicate first; its format picker waits until
// the user chooses to download again.
func TestDuplicateAsksBeforeFormat(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	opts := u22Videos()["hd720bbbbbb"].opts
	job := jobs.Job{ID: 1, Group: 1, Title: "Kelas keramik", State: jobs.NeedsAction, Duplicate: true, Err: apperr.NoFormat, ETA: -1, Options: opts}
	h.jobs.set([]jobs.Job{job})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Kelas keramik") })
	h.until("duplicate question", func() bool { return h.tt.HasText("Unduh lagi") && h.tt.HasText("Lewati") })
	if _, ok := h.tt.AccessNamed("Pilih kualitas"); ok {
		t.Error("the format picker shows before the duplicate is answered")
	}
	job.Duplicate = false
	h.jobs.set([]jobs.Job{job})
	h.until("format picker", func() bool { _, ok := h.tt.AccessNamed("Pilih kualitas"); return ok })
}
