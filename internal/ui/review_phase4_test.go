package ui

// Written by the independent review of Phase 4 (UI): Jeda beside a Detail
// that says it is not available, the history switch after a failed save,
// and the damaged-queue notice.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
)

// U1: a TikTok (yt-dlp) job waiting its turn: the row offers Jeda while its
// Detail says Jeda is not available.
func TestNoJedaWherePauseIsNotAvailable(t *testing.T) {
	tk := p4Job(1, "Unduhan TikTok", jobs.Downloading)
	tk.Option, tk.Platform = p4Opt("yt-dlp"), "tiktok"
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{tk}})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Unduhan TikTok") })
	h.tt.Click("Detail Unduhan TikTok.mp4")
	h.tt.Frame()
	_, jeda := h.tt.AccessNamed("Jeda Unduhan TikTok.mp4")
	if jeda || !h.tt.HasText("Jeda tidak tersedia") {
		t.Errorf("downloading through yt-dlp: Jeda offered=%v, or no note why not", jeda)
	}
	// Waiting for its turn, pausing loses nothing: Jeda is offered, and
	// the Detail says nothing against it.
	tk.State = jobs.Waiting
	h.jobs.set([]jobs.Job{tk})
	h.tt.Frame()
	if _, ok := h.tt.AccessNamed("Jeda Unduhan TikTok.mp4"); !ok || h.tt.HasText("Jeda tidak tersedia") {
		t.Errorf("waiting: Jeda offered=%v", ok)
	}
}

// U2: the switch goes back to the saved value when the save fails (PRD 5.5).
func TestHistorySwitchGoesBackAfterAFailedSave(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	store := &settings.Store{Path: filepath.Join(blocker, "sub", "settings.json")}
	st := settings.Defaults()
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: st, DefaultDir: `C:\x`, Version: "t",
		Clock: func() time.Time { return p4Now }, History: &fakeHistory{}}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), 960, 2400, ui.TesterOptions{Now: p4Now})
	t.Cleanup(hs.tt.Close)
	hs.tt.Key(ui.Cmd, ui.KeyComma)
	hs.until("settings", func() bool { return hs.tt.HasText("Simpan riwayat") })
	sw, _ := hs.tt.AccessByRole(ui.RoleSwitch, "Simpan riwayat")
	hs.tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	hs.tt.Frame()
	hs.tt.Frame()
	sw2, _ := hs.tt.AccessByRole(ui.RoleSwitch, "Simpan riwayat")
	t.Logf("before=%v after=%v keepHist=%v", sw.Checked, sw2.Checked, hs.app.m.keepHist.Peek())
	if !hs.tt.HasText("Perubahan belum tersimpan") {
		t.Fatalf("no save error shown: the click did not reach the switch")
	}
	if !sw2.Checked {
		t.Error("the switch shows off although the save failed and history is still on")
	}
}

// U4: a damaged queue.json's notice goes by itself at the first change of
// any job, though the user did nothing about it.
func TestDamagedQueueNoticeStays(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Initial: settings.Defaults(), DefaultDir: `C:\x`, Version: "t",
		Clock: func() time.Time { return p4Now }, QueueErr: fsutil.ErrDamagedFile}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), 960, 680, ui.TesterOptions{Now: p4Now})
	t.Cleanup(hs.tt.Close)
	hs.tt.Frame()
	if !hs.tt.HasText("Antrean tersimpan tidak terbaca") {
		t.Fatal("no damaged notice at start")
	}
	hs.jobs.set([]jobs.Job{p4Job(1, "Baru", jobs.Waiting)})
	for i := 0; i < 10; i++ {
		hs.tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if !hs.tt.HasText("Antrean tersimpan tidak terbaca") {
		t.Error("the damaged-queue notice vanished at the first job change")
	}
}
