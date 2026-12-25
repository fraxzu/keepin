package ui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

// Phase 3 Revision 1, review P3-02 and the interface of P3-01 and P3-03.
// Codex's reproduction is kept in review_p3_consent_test.go.

func waiting(id int, title string, tool components.Name) jobs.Job {
	j := jobs.Job{ID: id, Title: title, Tool: string(tool), State: jobs.WaitingTool, Err: apperr.ToolRequired, ETA: -1}
	if tool == components.FFmpeg {
		j.HasOption = true
		j.Option = planner.Option{ID: "a-mp3", Kind: planner.Audio, Container: planner.MP3, Tool: "ffmpeg"}
	}
	return j
}

func frames(h *harness, n int) {
	for i := 0; i < n; i++ {
		h.tt.Frame()
	}
}

// With consent given, jobs that start waiting install the component once
// for all of them: a bulk paste arriving in two snapshots, while the first
// install runs, asks once; so does one MP3 job from the Download button.
func TestConsentInstallsOncePerNeed(t *testing.T) {
	h, c := newToolHarness(t, 960, 680, false, settings.Defaults())
	c.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Granted })
	c.set(components.FFmpeg, func(s *components.Status) { s.Decision = components.Granted })
	h.tt.Frame()
	h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp), waiting(2, "Dua", components.YtDlp)})
	h.until("install", func() bool { return c.count(&c.installs) == 1 })
	h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp), waiting(2, "Dua", components.YtDlp), waiting(3, "Tiga", components.YtDlp)})
	frames(h, 8)
	if got := c.count(&c.installs); got != 1 {
		t.Fatalf("bulk: %d installs, want 1", got)
	}
	// One MP3 job (what Unduh queues for Audio · MP3 without FFmpeg).
	h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp), waiting(2, "Dua", components.YtDlp), waiting(3, "Tiga", components.YtDlp),
		waiting(4, "Lagu", components.FFmpeg)})
	h.until("ffmpeg install", func() bool { return c.count(&c.installs) == 2 })
	frames(h, 8)
	if c.installs[0] != components.YtDlp || c.installs[1] != components.FFmpeg || c.count(&c.installs) != 2 {
		t.Errorf("installs = %v", c.installs)
	}
}

// After a failed install, or Batal, nothing installs again by itself:
// neither for the jobs already waiting nor for new ones, until the user
// presses Coba lagi or Pasang (PRD 9.2.6).
func TestConsentNeverRetriesByItself(t *testing.T) {
	for _, end := range []string{"failure", "cancel"} {
		t.Run(end, func(t *testing.T) {
			h, c := newToolHarness(t, 960, 680, false, settings.Defaults())
			c.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Granted })
			h.tt.Frame()
			h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp)})
			h.until("install", func() bool { return c.count(&c.installs) == 1 })
			if end == "failure" {
				c.set(components.YtDlp, func(s *components.Status) {
					s.Phase, s.Err = components.Absent, apperr.New(apperr.Offline, "cut")
				})
			} else {
				c.Cancel(components.YtDlp)
			}
			frames(h, 4)
			h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp), waiting(2, "Dua", components.YtDlp)})
			frames(h, 8)
			if got := c.count(&c.installs); got != 1 {
				t.Fatalf("installed again by itself after %s: %d", end, got)
			}
			// The waiting job is shown on the main screen, so the user sees
			// what it waits for (the summary no longer hides it).
			h.until("summary", func() bool { return h.tt.HasText("Menunggu yt-dlp") })
			h.tt.Key(ui.Cmd, ui.KeyJ)
			want := "Pasang yt-dlp"
			if end == "failure" {
				want = "Coba lagi"
			}
			h.until("action", func() bool { _, ok := h.tt.AccessNamed(want); return ok })
			h.tt.Click(want)
			if got := c.count(&c.installs); got != 2 {
				t.Errorf("the user's %s: %d installs", want, got)
			}
		})
	}
}

// Nanti and Hapus (consent withdrawn) are respected: waiting jobs ask.
func TestNoConsentNoInstall(t *testing.T) {
	for _, d := range []components.Decision{components.Later, components.Undecided} {
		h, c := newToolHarness(t, 960, 680, false, settings.Defaults())
		c.set(components.YtDlp, func(s *components.Status) { s.Decision = d })
		h.tt.Frame()
		h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp), waiting(2, "Dua", components.YtDlp)})
		frames(h, 8)
		if got := c.count(&c.installs); got != 0 {
			t.Errorf("decision %q: %d installs", d, got)
		}
	}
}

// A removal that could not be saved says so in Settings, with Coba lagi.
func TestSettingsShowFailedRemoval(t *testing.T) {
	h, c := newToolHarness(t, 960, 1200, false, settings.Defaults())
	c.set(components.FFmpeg, func(s *components.Status) {
		s.Phase = components.Ready
		s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
		s.RemoveErr = apperr.New(apperr.StateWriteFailed, "writing components.json")
	})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Komponen") && h.tt.HasText("FFmpeg") })
	h.hasAll("Gagal dihapus", "Perubahan belum tersimpan.", "state_write_failed", "Coba lagi")
	if err := h.reach("Hapus FFmpeg"); err != nil {
		t.Fatal(err)
	}
	if c.count(&c.removes) != 1 {
		t.Error("Coba lagi did not remove again")
	}
}

// A newer Keepin's record: Settings and the queue explain it and offer no
// install or removal; a damaged record says how to recover.
func TestSettingsExplainTheRecord(t *testing.T) {
	newer := apperr.Wrap(apperr.StateWriteFailed, components.ErrNewerState, "schema 2")
	h, c := newToolHarness(t, 960, 900, false, settings.Defaults())
	c.mu.Lock()
	c.problem = newer
	c.mu.Unlock()
	for _, n := range []components.Name{components.YtDlp, components.FFmpeg, components.Deno} {
		c.set(n, func(s *components.Status) { s.Err = newer })
	}
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Komponen") && h.tt.HasText("FFmpeg") })
	h.hasAll("Data dari Keepin lebih baru", "Data komponen ditulis oleh Keepin yang lebih baru.")
	for _, name := range []string{"Pasang yt-dlp", "Pasang FFmpeg", "Hapus yt-dlp"} {
		if _, ok := h.tt.AccessNamed(name); ok {
			t.Errorf("%q offered for a newer record", name)
		}
	}
	h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp)})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	if _, ok := h.tt.AccessNamed("Pasang yt-dlp"); ok {
		t.Error("the queue offers Pasang for a newer record")
	}
	if c.count(&c.installs) != 0 {
		t.Error("installed over a newer record")
	}

	h2, c2 := newToolHarness(t, 960, 900, false, settings.Defaults())
	c2.mu.Lock()
	c2.problem = apperr.Wrap(apperr.ToolIntegrity, components.ErrDamagedState, "not JSON")
	c2.mu.Unlock()
	h2.tt.Key(ui.Cmd, ui.KeyComma)
	h2.until("settings", func() bool { return h2.tt.HasText("Komponen") })
	h2.hasAll("Catatan komponen rusak", "components.json.damaged")
	if _, ok := h2.tt.AccessNamed("Pasang yt-dlp"); !ok {
		t.Error("no way to install again after a damaged record")
	}
}

// A change that cannot be saved over a newer settings.json goes back to
// the values read, as the message says (independent review of Revision 2).
func TestFailedSaveOverNewerSettingsGoesBack(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "settings.json")
	body := `{"schemaVersion": 2, "language": "id", "components": [{"name": "yt-dlp"}]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	store := &settings.Store{Path: p}
	st, err := store.Load()
	if !errors.Is(err, settings.ErrNewer) {
		t.Fatalf("Load = %v", err)
	}
	h := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: h.looker, Jobs: h.jobs, Settings: store, Initial: st, DefaultDir: `C:\Users\Anda\Downloads\Keepin`,
		Version: "0.3.0-test", Reveal: func(string) error { return nil }}
	h.tt = ui.NewTesterWith(View(d, func(a *App) { h.app = a }, func() { h.quit = true }), 960, 680,
		ui.TesterOptions{Now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(h.tt.Close)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Pekerjaan aktif bersamaan") })
	h.pickLanguage("Bahasa", "English")
	h.until("message", func() bool {
		return h.tt.HasText("Perubahan belum tersimpan. Pengaturan kembali ke nilai yang tersimpan.")
	})
	if h.tt.HasText("Jobs at once") {
		t.Error("the view kept a language that was not saved")
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Error("the newer settings.json was overwritten")
	}
}

// The same version from another publisher or asset is offered as the
// approved source, not as a version already installed (second review of
// Revision 2).
func TestSameVersionFromAnotherSourceSaysSo(t *testing.T) {
	rel := components.Release{Version: "9.1", Publisher: "BtbN/FFmpeg-Builds", Asset: "a.zip"}
	for _, tc := range []struct {
		inst components.Installed
		want string
	}{
		{components.Installed{Version: "9.1", Publisher: "BtbN/FFmpeg-Builds", Asset: "a.zip"}, "Siap"},
		{components.Installed{Version: "9.1", Publisher: "someone/else", Asset: "a.zip"}, "Versi 9.1 dari sumber resmi tersedia"},
		{components.Installed{Version: "9.0", Publisher: "BtbN/FFmpeg-Builds", Asset: "a.zip"}, "Versi 9.1 tersedia"},
	} {
		inst := tc.inst
		st := components.Status{Release: rel, Installed: &inst, Phase: components.Ready}
		if got, _ := toolPhase("id", st); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.inst, got, tc.want)
		}
	}
}

// settings.json could not be read at start, and can be by the first change:
// only that change is made to it, by the settings screen and by its switches,
// and the view shows what the file holds rather than the defaults.
func TestSavingSettingsReadLateChangesNothingElse(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	p, dir := filepath.Join(t.TempDir(), "settings.json"), t.TempDir()
	if err := os.Mkdir(p, 0o755); err != nil { // reading it fails
		t.Fatal(err)
	}
	store := &settings.Store{Path: p}
	st, err := store.Load()
	if err == nil {
		t.Fatal("a folder was read as the settings")
	}
	h := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: h.looker, Jobs: h.jobs, Settings: store, Initial: st, LoadErr: err, DefaultDir: `C:\x`, Version: "0.5.2-test"}
	h.tt = ui.NewTesterWith(View(d, func(a *App) { h.app = a }, nil), 960, 680, ui.TesterOptions{})
	t.Cleanup(h.tt.Close)
	h.hasAll("Pengaturan tidak terbaca")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	kept := settings.Settings{Language: "en", Theme: settings.ThemeDark, Tint: settings.TintSea, Font: settings.FontLora, Layout: settings.LayoutGallery,
		Folder: dir, Quality: "720", MaxActive: 4}
	if err := (&settings.Store{Path: p}).Save(kept); err != nil {
		t.Fatal(err)
	}
	m := h.app.m
	m.setNotify(false)
	m.tint.Set(settings.TintDusk)
	m.save()
	h.tt.Frame()
	off := false
	want := kept.Normalize()
	want.Notify, want.Tint = &off, settings.TintDusk
	if got, err := (&settings.Store{Path: p}).Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, %v\nwant %+v", got, err, want)
	}
	if m.folder.Peek() != dir || m.maxActive.Peek() != 4 || m.theme.Peek() != settings.ThemeDark || m.lang.Peek() != "en" {
		t.Error("the view still shows the defaults")
	}
	if m.loadErr.Peek() != "" {
		t.Error("the view still says that the defaults are used")
	}
}

// Whichever change reads settings.json late, a switch, the update banner's
// closing or a component decision, all of its settings are in use from then
// on: no check by itself for who turned it off, and no banner closed before.
func TestSettingsReadLateAreInUseAtOnce(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	offer := &update.Artifact{Version: "0.6.0", Size: 21e6}
	for name, change := range map[string]func(m *Model, store *settings.Store, fc *fakeComps){
		"notify":  func(m *Model, _ *settings.Store, _ *fakeComps) { m.setNotify(false) },
		"history": func(m *Model, _ *settings.Store, _ *fakeComps) { m.setKeepHistory(false) },
		"banner":  func(m *Model, _ *settings.Store, _ *fakeComps) { m.dismissUpdate() },
		"component": func(m *Model, store *settings.Store, fc *fakeComps) {
			if _, err := store.Update(func(s *settings.Settings) {
				s.Components = map[string]settings.Choice{string(components.FFmpeg): {Decision: "later", Publisher: "x"}}
			}); err != nil {
				t.Fatal(err)
			}
			m.later(components.FFmpeg)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "settings.json")
			if err := os.Mkdir(p, 0o755); err != nil { // reading it fails
				t.Fatal(err)
			}
			store := &settings.Store{Path: p}
			st, err := store.Load()
			up, fc := &fakeUpdates{on: true, offer: offer, st: update.State{Available: offer}, owed: true}, newFakeComps(t)
			h := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
			d := Deps{Looker: h.looker, Jobs: h.jobs, Settings: store, Initial: st, LoadErr: err, DefaultDir: `C:\x`, Version: "0.5.2-test",
				Updates: up, Components: fc, NoOnboarding: true}
			h.tt = ui.NewTesterWith(View(d, func(a *App) { h.app = a }, nil), 960, 680, ui.TesterOptions{})
			t.Cleanup(h.tt.Close)
			h.hasAll("Pengaturan tidak terbaca")
			m := h.app.m
			// Still held: the change is refused, and the defaults stay in use.
			m.setNotify(false)
			if m.loadErr.Peek() == "" || m.saveErr.Peek() == "" || !m.notify.Peek() {
				t.Fatal("a change to a file that is still held reads as saved")
			}
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			off := false
			if err := (&settings.Store{Path: p}).Save(settings.Settings{Language: "en", Theme: settings.ThemeDark, Quality: "720", MaxActive: 4,
				History: &off, AutoUpdate: &off, UpdateDismissed: "0.6.0"}); err != nil {
				t.Fatal(err)
			}
			change(m, store, fc)
			h.tt.Frame()
			if m.autoUpd.Peek() || m.keepHist.Peek() || m.theme.Peek() != settings.ThemeDark || m.maxActive.Peek() != 4 || m.lang.Peek() != "en" {
				t.Error("the view still shows the defaults")
			}
			if m.loadErr.Peek() != "" {
				t.Error("the view still says that the defaults are used")
			}
			if h.jobs.maxActive != 4 {
				t.Errorf("%d jobs at once, want 4", h.jobs.maxActive)
			}
			if m.updOffer() != nil {
				t.Error("the banner closed in an earlier run shows")
			}
			h.app.AutoCheck(true)
			h.app.AutoCheck(false)
			time.Sleep(50 * time.Millisecond)
			h.tt.Frame()
			if checks, downloads := up.count(); checks != 0 || downloads != 0 {
				t.Errorf("%d checks and %d downloads with automatic updates off", checks, downloads)
			}
		})
	}
}
