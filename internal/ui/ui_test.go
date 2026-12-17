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
}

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
	block, err := f.block, f.err
	f.mu.Unlock()
	if block != nil {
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
	return &engine.Lookup{Link: l, Media: &platform.Media{Platform: "youtube", ID: l.ID,
		Title:  "Big Buck Bunny 60fps 4K - Official Blender Foundation Short Film",
		Author: "Blender", Duration: 634566 * time.Millisecond, PageURL: l.URL}, Options: bunnyOptions}, nil
}

// Thumbnail returns a generated 16:9 picture.
func (f *fakeLooker) Thumbnail(ctx context.Context, m *platform.Media) ([]byte, error) {
	f.mu.Lock()
	block := f.thumbBlock
	f.mu.Unlock()
	if block != nil {
		<-block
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
	mu       sync.Mutex
	list     []jobs.Job
	listener func([]jobs.Job)
	added    []string
	canceled []int
	retried  []int
	lines    []link.Line
	running  bool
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
func (f *fakeJobs) Remove(id int)                 {}
func (f *fakeJobs) SetMaxActive(n int)            {}
func (f *fakeJobs) Running() bool                 { f.mu.Lock(); defer f.mu.Unlock(); return f.running }

type harness struct {
	t      *testing.T
	tt     *ui.Tester
	looker *fakeLooker
	jobs   *fakeJobs
	app    *App
	quit   bool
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
	for _, want := range []string{"YouTube · 10:35 · Blender", "Tertinggi", "292 MB", "≈", "Video", "Audio"} {
		if !h.tt.HasText(want) {
			t.Errorf("result lacks %q", want)
		}
	}
	if !h.tt.HasText("Ditemukan: Big Buck Bunny") && len(h.tt.Announcements()) == 0 {
		t.Error("the result is not announced")
	}
	h.until("thumbnail", func() bool { return h.tt.HasText("Gambar pratinjau") })
	h.shot("03-hasil-video-terang")
	// The 1080p row, the preference's, downloads: one press, one job.
	if err := h.tt.Click("Unduh 1920 × 1080 H.264"); err != nil {
		t.Fatal(err)
	}
	h.until("queued", func() bool { return len(h.jobs.added) == 1 })
	if h.jobs.added[0] != "v1080-h264" {
		t.Fatalf("queued %v", h.jobs.added)
	}
	h.tt.Click("Unduh 1920 × 1080 H.264") // a second press makes no second job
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
	if err := h.tt.Click("English"); err != nil {
		t.Fatal(err)
	}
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
	if err := h.tt.Click("Batalkan dan keluar"); err != nil {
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
	for _, want := range []string{"Tempel tautan", "Tempel", "Cari", "Navigasi utama", "Unduh 1920 × 1080 H.264", "Jenis unduhan", "Ubah folder tujuan", "Memuat gambar pratinjau"} {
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
// preferred format's button, Enter downloads.
func TestSingleLinkByKeyboard(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.SetClipboard(bunnyURL)
	h.tt.Key(ui.Cmd, ui.KeyV) // the link field has the focus from the start
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	const want = "Unduh 1920 × 1080 H.264"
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
