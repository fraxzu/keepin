package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

// Phase 4: the queue kept between runs, pause and recovery, and the
// history (PRD 4.4, 5.4, 5.5, 8).

var p4Now = time.Date(2026, 12, 19, 15, 0, 0, 0, time.Local)

type fakeHistory struct {
	mu      sync.Mutex
	entries []history.Entry
	removed []string
	cleared bool
	err     error
}

func (f *fakeHistory) Entries() []history.Entry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]history.Entry(nil), f.entries...)
}
func (f *fakeHistory) Remove(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, key)
	f.entries = slices.DeleteFunc(f.entries, func(e history.Entry) bool { return e.Key == key })
	return f.err
}
func (f *fakeHistory) OnChange(fn func()) {}
func (f *fakeHistory) Clear() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.cleared, f.entries = true, nil
	return nil
}

type p4Opts struct {
	jobs    []jobs.Job
	hist    *fakeHistory
	missing map[string]bool
	st      settings.Settings
	w, h    float32
	dark    bool
	saveErr error
	histErr error
	pics    *fakePictures
	play    func(string) error
	edit    func(*Deps)
}

func newP4Harness(t *testing.T, o p4Opts) *harness {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	if o.w == 0 {
		o.w, o.h = 960, 680
	}
	if o.st.Language == "" {
		o.st = settings.Defaults()
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{list: o.jobs, saveErr: o.saveErr}}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: o.st, DefaultDir: `C:\Users\Anda\Downloads\Keepin`,
		Version: "0.4.0-test", Reveal: func(string) error { return nil }, Clock: func() time.Time { return p4Now },
		Exists:       func(p string) bool { return !o.missing[p] },
		ChooseFolder: func(string) (string, error) { return `D:\Lain`, nil }}
	if o.hist != nil {
		d.History = o.hist
	}
	if o.pics != nil {
		d.Pictures = o.pics
	}
	d.Play, d.HistoryErr, hs.store = o.play, o.histErr, store
	if o.edit != nil {
		o.edit(&d)
	}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), o.w, o.h,
		ui.TesterOptions{Dark: o.dark, Now: p4Now})
	t.Cleanup(hs.tt.Close)
	return hs
}

func p4Opt(fetcher string) planner.Option {
	return planner.Option{ID: "v1080-h264", Kind: planner.Video, Container: planner.MP4, Class: 1080, Width: 1920, Height: 1080,
		Streams: []platform.Stream{{ID: "137", Size: 40e6, Fetcher: fetcher}}}
}

func p4Job(id int, title string, st jobs.State) jobs.Job {
	return jobs.Job{ID: id, Title: title, Platform: "youtube", State: st, Option: p4Opt(""), HasOption: true, ETA: -1, Attempt: 1,
		Dir: `C:\Users\Anda\Downloads\Keepin`}
}

func (h *harness) waitCall(what string) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h.tt.Frame()
		if slices.Contains(h.jobs.callList(), what) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("no %q among %v", what, h.jobs.callList())
}

// Put back after a restart, jobs wait for Lanjutkan (PRD 4.4).
func TestPendingBannerWaitsForTheUser(t *testing.T) {
	a, b := p4Job(1, "Jalan sore", jobs.Paused), p4Job(2, "Teh hangat", jobs.Paused)
	a.Interrupted, b.Interrupted = true, true
	a.Done, a.Total = 12e6, 40e6
	user := p4Job(3, "Dijeda sendiri", jobs.Paused) // paused by the user: not counted
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{a, b, user}})
	h.tt.Frame()
	h.hasAll("2 unduhan tertunda", "Keepin ditutup sebelum unduhan ini selesai.", "0 aktif · 3 menunggu")
	h.shot("60-tertunda-terang")
	if err := h.tt.Click("Lanjutkan"); err != nil {
		t.Fatal(err)
	}
	h.waitCall("resumeall 0")
	h.tt.Frame()
	if h.tt.HasText("2 unduhan tertunda") {
		t.Error("the banner stayed after Lanjutkan")
	}
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Tertunda sejak Keepin ditutup") })
	h.hasAll("12,0 MB dari 40,0 MB tersimpan", "Dijeda")
}

func TestQueueOffersWhatEachStateAllows(t *testing.T) {
	dl := p4Job(1, "Unduhan Keepin", jobs.Downloading)
	dl.Pausable, dl.Done, dl.Total = true, 10e6, 40e6
	tk := p4Job(2, "Unduhan TikTok", jobs.Downloading)
	tk.Option = p4Opt("yt-dlp")
	tk.Platform = "tiktok"
	net := p4Job(3, "Menunggu", jobs.WaitingNetwork)
	net.Err, net.RetryAt, net.Done, net.Total = apperr.Offline, p4Now.Add(15*time.Second), 5e6, 40e6
	chg := p4Job(4, "Berubah", jobs.NeedsAction)
	chg.Err, chg.Total = apperr.RestartNeeded, 40e6
	full := p4Job(5, "Penuh", jobs.NeedsAction)
	full.Err = apperr.DiskFull
	paused := p4Job(6, "Dijeda", jobs.Paused)
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{dl, tk, net, chg, full, paused}, w: 1100, h: 900})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Unduhan Keepin") })
	for _, name := range []string{"Jeda Unduhan Keepin.mp4", "Jeda Menunggu.mp4", "Lanjutkan Dijeda.mp4", "Unduh Berubah.mp4 dari awal", "Ubah folder Penuh.mp4", "Coba lagi Penuh.mp4"} {
		if _, ok := h.tt.AccessNamed(name); !ok {
			t.Errorf("no %q", name)
		}
	}
	if _, ok := h.tt.AccessNamed("Jeda Unduhan TikTok.mp4"); ok {
		t.Error("Jeda offered for a transfer that would start over")
	}
	h.hasAll("Menunggu jaringan", "coba lagi dalam 00:15", "Sumber berubah", "Ruang kosong tidak cukup")
	h.shot("61-antrean-pemulihan-terang")
	for _, c := range []struct{ click, call string }{
		{"Jeda Unduhan Keepin.mp4", "pause 1"}, {"Lanjutkan Dijeda.mp4", "resume 6"}, {"Unduh Berubah.mp4 dari awal", "startover 4"},
		{"Ubah folder Penuh.mp4", `changedir D:\Lain 5`}, {"Coba lagi Penuh.mp4", "resume 5"}, {"Coba sekarang", "resume 3"},
	} {
		if err := h.tt.Click(c.click); err != nil {
			t.Fatal(err)
		}
		h.waitCall(c.call)
	}
}

// Detail: the full name, size and reason, why Jeda is not offered, and
// what a new start costs (PRD 5.4, 8.2.4).
func TestDetailExplains(t *testing.T) {
	tk := p4Job(1, "Unduhan TikTok yang judulnya panjang sekali", jobs.Downloading)
	tk.Option, tk.Platform = p4Opt("yt-dlp"), "tiktok"
	chg := p4Job(2, "Berubah", jobs.NeedsAction)
	chg.Err, chg.Total, chg.Attempt = apperr.RestartNeeded, 40e6, 2
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{tk, chg}})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Berubah") })
	h.tt.Click("Detail Unduhan TikTok yang judulnya panjang sekali.mp4")
	h.tt.Frame()
	h.hasAll("Jeda tidak tersedia", "TikTok", "MP4 · 1080p")
	h.tt.Click("Detail Berubah.mp4")
	h.tt.Frame()
	h.hasAll("Mengunduh dari awal memakai sekitar 40,0 MB data lagi.", "restart_needed", "Percobaan")
	if h.tt.HasText("Jeda tidak tersedia") {
		t.Error("the first detail stayed open")
	}
	h.shot("62-detail-terang")
}

func TestQueueSaveFailureShows(t *testing.T) {
	h := newP4Harness(t, p4Opts{saveErr: errors.New("disk")})
	h.tt.Frame()
	h.hasAll("Antrean belum tersimpan.")
	n := newP4Harness(t, p4Opts{saveErr: fsutil.ErrNewerFile})
	n.tt.Frame()
	n.hasAll("Antrean ditulis Keepin yang lebih baru")
}

func p4History() *fakeHistory {
	return &fakeHistory{entries: []history.Entry{
		{Key: "a", Title: "Jalan sore", Platform: "youtube", Format: "MP4 · 1080p", Size: 42e6, Path: `C:\x\Jalan sore.mp4`, At: p4Now.Add(-2 * time.Hour)},
		{Key: "b", Title: "Teh hangat", Platform: "tiktok", Format: "MP4 · 576p", Size: 3e6, Path: `C:\x\Teh hangat.mp4`, At: p4Now.Add(-26 * time.Hour)},
		{Key: "c", Title: "Kelas keramik", Platform: "youtube", Format: "MP3", Size: 5e6, Path: `C:\x\Kelas keramik.mp3`, At: time.Date(2026, 11, 3, 10, 0, 0, 0, time.Local)},
	}}
}

func TestHistoryScreen(t *testing.T) {
	hist := p4History()
	h := newP4Harness(t, p4Opts{hist: hist, missing: map[string]bool{`C:\x\Teh hangat.mp4`: true}})
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Jalan sore") })
	// Which files are gone is checked off the window's thread.
	h.until("missing-file check", func() bool { return h.tt.HasText("Berkas tidak ditemukan") })
	h.hasAll("Hari ini", "Kemarin", "3 November 2026", "Berkas tidak ditemukan", "YouTube · MP4 · 1080p · 42,0 MB · 13.00")
	if _, ok := h.tt.AccessNamed("Buka folder Teh hangat"); ok {
		t.Error("Buka folder offered for a file that moved")
	}
	h.shot("63-riwayat-terang")
	// The search and the platform filter.
	if err := h.tt.Focus("Cari judul"); err != nil {
		t.Fatal(err)
	}
	h.tt.Type("keramik")
	h.until("search", func() bool { return !h.tt.HasText("Jalan sore") })
	h.hasAll("Kelas keramik")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Key(0, ui.KeyBackspace)
	h.until("cleared search", func() bool { return h.tt.HasText("Jalan sore") })
	// One entry, never its file.
	if err := h.tt.Click("Hapus catatan Teh hangat"); err != nil {
		t.Fatal(err)
	}
	h.until("forgotten", func() bool { return !h.tt.HasText("Teh hangat") })
	// Clearing says how many entries go and that the media stay.
	if err := h.tt.Click("Bersihkan riwayat"); err != nil {
		t.Fatal(err)
	}
	h.until("dialog", func() bool { return h.tt.HasText("2 catatan dihapus dari riwayat. Berkas media tetap di foldernya.") })
	if !h.tt.Focused("Batal") {
		t.Error("clearing is the default of its dialog")
	}
	h.shot("64-bersihkan-riwayat-terang")
	if err := h.tt.Click("Bersihkan"); err != nil {
		t.Fatal(err)
	}
	h.until("empty", func() bool { return h.tt.HasText("Unduhan yang selesai akan muncul di sini.") })
	if !hist.cleared || len(hist.removed) != 1 {
		t.Errorf("cleared=%v removed=%v", hist.cleared, hist.removed)
	}
}

func TestHistoryShotsDarkAndNarrow(t *testing.T) {
	h := newP4Harness(t, p4Opts{hist: p4History(), dark: true})
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Jalan sore") })
	h.shot("65-riwayat-gelap")
	n := newP4Harness(t, p4Opts{hist: p4History(), w: 600, h: 560})
	n.tt.Key(ui.Cmd, ui.KeyH)
	n.until("history", func() bool { return n.tt.HasText("Jalan sore") })
	n.hasAll("Riwayat", "Cari judul")
	n.shot("66-riwayat-sempit-terang")
	a := p4Job(1, "Jalan sore", jobs.Paused)
	a.Interrupted = true
	d := newP4Harness(t, p4Opts{jobs: []jobs.Job{a}, dark: true})
	d.tt.Frame()
	d.shot("67-tertunda-gelap")
}

func TestHistorySwitchSaves(t *testing.T) {
	h := newP4Harness(t, p4Opts{hist: p4History(), w: 960, h: 2400}) // the whole of Settings in view
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Simpan riwayat") })
	sw, ok := h.tt.AccessByRole(ui.RoleSwitch, "Simpan riwayat")
	if !ok || !sw.Checked {
		t.Fatalf("no switch on: %+v", sw)
	}
	h.tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	h.tt.Frame()
	st, err := (&settings.Store{Path: h.app.m.d.Settings.Path}).Load()
	if err != nil || st.KeepHistory() {
		t.Fatalf("history still on after the switch: %+v %v", st, err)
	}
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Riwayat dimatikan di Pengaturan.") })
	if !strings.Contains(strings.Join(h.tt.Texts(), "\n"), "Jalan sore") {
		t.Error("turning history off hid the history kept")
	}
}

// A full history of 500 entries makes only the rows in view: found by the
// idle benchmark, where drawing them all took the History screen to
// 84-86 MB (PRD 12.1).
func TestFullHistoryMakesOnlyRowsInView(t *testing.T) {
	hist := &fakeHistory{}
	for i := 0; i < history.Limit; i++ {
		hist.entries = append(hist.entries, history.Entry{Key: fmt.Sprint("k", i), Title: fmt.Sprint("Unduhan ", i), Platform: "youtube",
			Format: "MP4 · 720p", Size: 1e6, Path: fmt.Sprint(`C:\x\u`, i, ".mp4"), At: p4Now.Add(-time.Duration(i) * time.Hour)})
	}
	h := newP4Harness(t, p4Opts{hist: hist})
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Unduhan 0") })
	rows := 0
	for _, a := range h.tt.AccessAll() {
		if strings.HasPrefix(a.Name, "Hapus catatan Unduhan ") {
			rows++
		}
	}
	if rows == 0 || rows > 40 {
		t.Errorf("%d rows made for %d entries", rows, history.Limit)
	}
	h.shot("68-riwayat-500-terang")
}

type fakeDiag struct {
	mu      sync.Mutex
	events  []diag.Event
	export  string
	cleared bool
}

func (f *fakeDiag) Record(e diag.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e.At.IsZero() {
		e.At = p4Now
	}
	f.events = append(f.events, e)
	return nil
}
func (f *fakeDiag) Events() ([]diag.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]diag.Event(nil), f.events...), nil
}
func (f *fakeDiag) Export(path string) error { f.mu.Lock(); f.export = path; f.mu.Unlock(); return nil }
func (f *fakeDiag) Clear() error {
	f.mu.Lock()
	f.events, f.cleared = nil, true
	f.mu.Unlock()
	return nil
}

// A job that fails leaves a diagnostic of its code, platform and step,
// never its title or link; Settings shows them, saves a copy only on the
// user's action and clears them (PRD 10.3).
func TestDiagnosticsInSettings(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	dg := &fakeDiag{}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	var saved []string
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")},
		Initial: settings.Defaults(), DefaultDir: `C:\x`, Version: "0.5.0-test", Clock: func() time.Time { return p4Now }, Diag: dg,
		SaveFile: func(name string) (string, error) { saved = append(saved, name); return `D:\salinan.txt`, nil }}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), 960, 2400, ui.TesterOptions{Now: p4Now})
	t.Cleanup(hs.tt.Close)
	run := p4Job(1, "Judul rahasia", jobs.Downloading)
	run.PageURL = "https://youtu.be/rahasia0001"
	hs.jobs.set([]jobs.Job{run})
	failed := run
	failed.State, failed.Err = jobs.Failed, apperr.MediaInvalid
	hs.jobs.set([]jobs.Job{failed})
	hs.until("recorded", func() bool { ev, _ := dg.Events(); return len(ev) == 1 })
	ev, _ := dg.Events()
	if e := ev[0]; e.Kind != "job" || e.Code != "media_invalid" || e.Platform != "youtube" || e.Stage != "download" || e.Version != "0.5.0-test" {
		t.Errorf("event = %+v", e)
	}
	hs.tt.Key(ui.Cmd, ui.KeyComma)
	hs.until("settings", func() bool { return hs.tt.HasText("Data diagnostik") })
	hs.hasAll("Catatan: 1", "tanpa tautan, judul atau jalur")
	if err := hs.tt.Click("Lihat isi"); err != nil {
		t.Fatal(err)
	}
	hs.until("preview", func() bool { return hs.tt.HasText("job · media_invalid · youtube · download · 0.5.0-test") })
	if hs.tt.HasText("Judul rahasia") && strings.Contains(strings.Join(hs.tt.Texts(), "\n"), "rahasia0001") {
		t.Error("the preview shows the job's title or link")
	}
	if err := hs.tt.Click("Simpan salinan"); err != nil {
		t.Fatal(err)
	}
	hs.until("saved", func() bool { return hs.tt.HasText("Salinan disimpan.") })
	dg.mu.Lock()
	exported := dg.export
	dg.mu.Unlock()
	if exported != `D:\salinan.txt` || len(saved) != 1 {
		t.Errorf("export to %q after %v", exported, saved)
	}
	if err := hs.tt.Click("Hapus"); err != nil {
		t.Fatal(err)
	}
	hs.until("cleared", func() bool { return hs.tt.HasText("Catatan: 0") })
}

type fakeUpdates struct {
	mu        sync.Mutex
	on        bool
	st        update.State
	offer     *update.Artifact
	err       error
	checks    int
	downloads int
	// hold, when set, keeps a download at half until it closes.
	hold chan struct{}
	// owed is a download that failed, due again.
	owed bool
}

func (f *fakeUpdates) On() bool { return f.on }
func (f *fakeUpdates) DownloadDue() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.owed
}
func (f *fakeUpdates) State() update.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}
func (f *fakeUpdates) Check(ctx context.Context) (*update.Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	f.st.CheckedAt = p4Now
	if f.err != nil {
		return nil, f.err
	}
	f.st.Available = f.offer
	return f.offer, nil
}
func (f *fakeUpdates) Download(ctx context.Context, progress func(done, total int64)) (string, error) {
	f.mu.Lock()
	f.downloads++
	f.owed = false
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		progress(1, 2)
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.st.Ready = "Keepin-x.exe"
	return `C:\x\Keepin-x.exe`, nil
}

func (f *fakeUpdates) count() (checks, downloads int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks, f.downloads
}

func newUpdHarness(t *testing.T, up *fakeUpdates) *harness {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")},
		Initial: settings.Defaults(), DefaultDir: `C:\x`, Version: "0.5.0-test", Clock: func() time.Time { return p4Now }, Updates: up}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), 960, 2400, ui.TesterOptions{Now: p4Now})
	t.Cleanup(hs.tt.Close)
	hs.tt.Key(ui.Cmd, ui.KeyComma)
	hs.until("settings", func() bool { return hs.tt.HasText("Pembaruan") })
	return hs
}

// A build without an update channel says so and offers nothing to press.
func TestUpdatesOffWithoutAChannel(t *testing.T) {
	h := newUpdHarness(t, &fakeUpdates{})
	h.hasAll("Versi ini tidak memeriksa pembaruan")
	if _, ok := h.tt.AccessNamed("Periksa sekarang"); ok {
		t.Error("Periksa sekarang offered without a channel")
	}
}

// Periksa sekarang finds a newer Keepin, Unduh downloads and verifies it;
// a failure says the running version stays (PRD 9.4, U18 in part).
func TestCheckNowAndDownload(t *testing.T) {
	up := &fakeUpdates{on: true, offer: &update.Artifact{Version: "0.6.0", Size: 21e6}}
	h := newUpdHarness(t, up)
	h.hasAll("Belum pernah diperiksa.", "Periksa pembaruan otomatis")
	if err := h.tt.Click("Periksa sekarang"); err != nil {
		t.Fatal(err)
	}
	h.until("available", func() bool { return h.tt.HasText("Versi 0.6.0 tersedia (21,0 MB).") })
	if up.downloads != 0 {
		t.Error("Periksa sekarang downloaded by itself")
	}
	if err := h.tt.Click("Unduh pembaruan"); err != nil { // not the navigation's Unduh
		t.Fatal(err)
	}
	h.until("ready", func() bool { return h.tt.HasText("Versi 0.6.0 sudah diunduh dan diverifikasi.") })
	up.mu.Lock()
	up.err = errors.New("offline")
	up.mu.Unlock()
	h.tt.Click("Periksa sekarang")
	h.until("failed", func() bool { return h.tt.HasText("Versi ini tetap dipakai.") })
}

// A check runs by itself only when due and allowed, and then
// downloads too; the switch is saved.
func TestAutoCheck(t *testing.T) {
	up := &fakeUpdates{on: true, offer: &update.Artifact{Version: "0.6.0", Size: 21e6}}
	h := newUpdHarness(t, up)
	h.app.AutoCheck(false)
	h.tt.Frame()
	if up.checks != 0 {
		t.Fatal("checked when not due")
	}
	h.app.AutoCheck(true)
	h.until("downloaded", func() bool { up.mu.Lock(); defer up.mu.Unlock(); return up.downloads == 1 })
	sw, ok := h.tt.AccessByRole(ui.RoleSwitch, "Periksa pembaruan otomatis")
	if !ok || !sw.Checked {
		t.Fatalf("switch: %+v", sw)
	}
	h.tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	h.tt.Frame()
	st, _ := (&settings.Store{Path: h.app.m.d.Settings.Path}).Load()
	if st.AutoUpdates() {
		t.Fatal("the switch was not saved")
	}
	h.app.AutoCheck(true)
	h.tt.Frame()
	if up.checks != 1 {
		t.Errorf("checked by itself while turned off: %d checks", up.checks)
	}
}

// A check finds a release whose download failed: it is not fetched again until
// that is due.
func TestAutoCheckLeavesAFailedDownloadWaiting(t *testing.T) {
	offer := &update.Artifact{Version: "0.6.0", Size: 21e6}
	up := &fakeUpdates{on: true, offer: offer, st: update.State{Available: offer, TriedAt: p4Now}}
	h := newUpdHarness(t, up)
	h.app.AutoCheck(true)
	h.until("checked", func() bool { return h.app.m.updBusy.Peek() == "" })
	if checks, downloads := up.count(); checks != 1 || downloads != 0 {
		t.Errorf("%d checks and %d downloads", checks, downloads)
	}
	up.mu.Lock()
	up.owed = true
	up.mu.Unlock()
	h.app.AutoCheck(true)
	h.until("ready", func() bool { return h.tt.HasText("Versi 0.6.0 sudah diunduh dan diverifikasi.") })
	if _, downloads := up.count(); downloads != 1 {
		t.Errorf("%d downloads", downloads)
	}
}

// A download that failed is tried again by itself without another check, once
// it is due and only while updates are allowed.
func TestAutoCheckTriesAFailedDownloadAgain(t *testing.T) {
	offer := &update.Artifact{Version: "0.6.0", Size: 21e6}
	up := &fakeUpdates{on: true, offer: offer, st: update.State{Available: offer, CheckedAt: p4Now}, owed: true}
	h := newUpdHarness(t, up)
	h.app.m.setAutoUpdate(false)
	h.app.AutoCheck(false)
	h.tt.Frame()
	if _, downloads := up.count(); downloads != 0 {
		t.Fatal("downloaded by itself while turned off")
	}
	h.app.m.setAutoUpdate(true)
	h.app.AutoCheck(false)
	h.until("ready", func() bool { return h.tt.HasText("Versi 0.6.0 sudah diunduh dan diverifikasi.") })
	h.app.AutoCheck(false)
	h.tt.Frame()
	if checks, downloads := up.count(); checks != 0 || downloads != 1 {
		t.Errorf("%d checks and %d downloads", checks, downloads)
	}
}

// A check that failed or was refused never reads as up to date, also
// after a restart, and leaves a diagnostic (review of Phase 5 groundwork).
func TestFailedCheckIsShownAsFailed(t *testing.T) {
	up := &fakeUpdates{on: true, st: update.State{CheckedAt: p4Now.Add(-48 * time.Hour), FailedAt: p4Now.Add(-time.Hour), Failure: "refused"}}
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	dg := &fakeDiag{}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")},
		Initial: settings.Defaults(), DefaultDir: `C:\x`, Version: "0.5.0-test", Clock: func() time.Time { return p4Now }, Updates: up, Diag: dg}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), 960, 2400, ui.TesterOptions{Now: p4Now})
	t.Cleanup(hs.tt.Close)
	hs.tt.Key(ui.Cmd, ui.KeyComma)
	hs.until("settings", func() bool { return hs.tt.HasText("Pembaruan terakhir ditolak") })
	if hs.tt.HasText("Keepin sudah versi terbaru") {
		t.Error("a refused check reads as up to date")
	}
	up.mu.Lock()
	up.err = errors.New("offline")
	up.mu.Unlock()
	hs.tt.Click("Periksa sekarang")
	hs.until("failed", func() bool { return hs.tt.HasText("Versi ini tetap dipakai.") })
	ev, _ := dg.Events()
	if len(ev) == 0 || ev[len(ev)-1].Kind != "update" || ev[len(ev)-1].Code != "update_failed" || ev[len(ev)-1].Stage != "check" {
		t.Errorf("diagnostics: %+v", ev)
	}
}

// The time left to the next try counts down between two snapshots, and
// nothing keeps time once no job waits for one, or the window is away.
func TestRetryCountsDown(t *testing.T) {
	now := p4Now
	net := p4Job(1, "Menunggu", jobs.WaitingNetwork)
	net.Err, net.RetryAt = apperr.Offline, now.Add(2*time.Minute)
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{net}, edit: func(d *Deps) { d.Clock = func() time.Time { return now } }})
	pass := func(d time.Duration) { now = now.Add(d); h.tt.Advance(d) }
	h.goTo(ui.KeyJ, "coba lagi dalam 02:00")
	pass(time.Second)
	h.hasAll("coba lagi dalam 01:59")
	pass(99 * time.Second)
	h.hasAll("coba lagi dalam 00:20")

	h.tt.SetWindowHidden(true)
	if n := h.tt.Timers(); n != 0 {
		t.Errorf("%d timers run while the window is away", n)
	}
	pass(10 * time.Second)
	h.tt.SetWindowHidden(false)
	pass(time.Second)
	h.hasAll("coba lagi dalam 00:09")

	net.State, net.RetryAt = jobs.Paused, time.Time{}
	h.jobs.set([]jobs.Job{net})
	h.until("paused", func() bool { return h.tt.HasText("Dijeda") })
	if n := h.tt.Timers(); n != 0 {
		t.Errorf("%d timers run with no job waiting", n)
	}
}

func (h *harness) goTo(key ui.Key, want string) {
	h.t.Helper()
	h.tt.Key(ui.Cmd, key)
	h.until(want, func() bool { return h.tt.HasText(want) })
}

// A folder that takes no files says so where it was chosen, on the first
// screen and under a result, until another choice or Abaikan.
func TestDeniedFolderIsToldWhereChosen(t *testing.T) {
	const denied = "Keepin tidak bisa menulis ke folder ini."
	for _, result := range []bool{false, true} {
		err := errors.New("read-only")
		h := newP4Harness(t, p4Opts{edit: func(d *Deps) { d.Writable = func(string) error { return err } }})
		if result {
			h.search(bunnyURL)
			h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
		}
		if err := h.tt.Click("Ubah folder tujuan"); err != nil {
			t.Fatal(err)
		}
		h.until("why", func() bool { return h.tt.HasText(denied) })
		if got := h.tt.Announcements(); !slices.Contains(got, denied) {
			t.Errorf("announced %q", got)
		}
		if h.app.m.folder.Peek() != "" {
			t.Error("the folder was taken")
		}
		h.shot(fmt.Sprintf("63-folder-ditolak-%v", result))
		if err := h.tt.Click("Abaikan"); err != nil {
			t.Fatal(err)
		}
		h.until("put away", func() bool { return !h.tt.HasText(denied) })
		h.tt.Click("Ubah folder tujuan")
		h.until("why again", func() bool { return h.tt.HasText(denied) })
		err = nil
		h.tt.Click("Ubah folder tujuan")
		h.until("taken", func() bool { return h.app.m.folder.Peek() == `D:\Lain` && !h.tt.HasText(denied) })
	}
}

// Under a result the button is in the part that scrolls: the reason shows
// whole however far that is scrolled, also in the smallest window.
func TestDeniedFolderIsToldInAScrolledResult(t *testing.T) {
	const denied = "Keepin tidak bisa menulis ke folder ini."
	for _, size := range [][2]float32{{960, 680}, {560, 480}, {560, 420}} {
		clicked := 0
		for _, by := range []float32{0, 90, 180, 240} {
			h := newP4Harness(t, p4Opts{w: size[0], h: size[1], edit: func(d *Deps) {
				d.Writable = func(string) error { return errors.New("read-only") }
			}})
			h.search(bunnyURL)
			h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
			h.tt.Scroll(ui.Point{X: size[0] - 200, Y: size[1] - 100}, 0, by)
			h.tt.Frame()
			if h.tt.Click("Ubah folder tujuan") != nil {
				continue // scrolled out of view
			}
			clicked++
			h.until("why", func() bool { return h.tt.HasText(denied) })
			h.tt.Frame()
			// Bounds is only what shows of it.
			whole, _ := h.tt.Find(denied)
			if a, ok := h.tt.AccessByRole(ui.RoleAlert, denied); !ok || a.Bounds.H < whole.H || whole.H == 0 {
				t.Errorf("%v scrolled by %v: shows %+v of %+v", size, by, a.Bounds, whole)
			}
			if err := h.tt.Click("Abaikan"); err != nil {
				t.Errorf("%v scrolled by %v: %v", size, by, err)
			}
		}
		if clicked == 0 {
			t.Errorf("%v: the button was never in view", size)
		}
	}
}
