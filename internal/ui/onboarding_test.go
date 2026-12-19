package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
)

func i18nT(key string) string { return i18n.T(i18n.ID, key) }

// newOnboardHarness is the tool harness with the first start's set-up, and
// prepare run on the components before the view is made.
func newOnboardHarness(t *testing.T, lang string, prepare func(*fakeComps)) (*harness, *fakeComps) {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	comps := newFakeComps(t)
	if prepare != nil {
		prepare(comps)
	}
	st := settings.Defaults()
	st.Language = lang
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: &toolLooker{hs.looker, comps}, Jobs: hs.jobs, Settings: store, Initial: st, Components: comps,
		DefaultDir: `C:\Users\Anda\Downloads\Keepin`, Version: "0.5.0-test", Reveal: func(string) error { return nil }}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), 960, 680,
		ui.TesterOptions{Now: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(hs.tt.Close)
	return hs, comps
}

func ready(s *components.Status) {
	s.Phase, s.Decision = components.Ready, components.Granted
	s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
}

// yt-dlp is installed at the first start (owner, 2026-12-19): the set-up
// names it, why, its publisher, version and sizes before anything is
// downloaded, offers no Nanti, shows the transfer, and gives way to Keepin
// once it is ready.
func TestOnboardingInstallsYtDlp(t *testing.T) {
	for _, c := range []struct{ lang, title, install, field, later string }{
		{"id", "Siapkan Keepin", "Pasang yt-dlp", "Tempel tautan", "Nanti"},
		{"en", "Set up Keepin", "Install yt-dlp", "Paste a link", "Later"},
	} {
		h, comps := newOnboardHarness(t, c.lang, nil)
		h.until("set-up", func() bool { return h.tt.HasText(c.title) })
		h.hasAll("yt-dlp/yt-dlp", "2026.12.12")
		if _, ok := h.tt.AccessNamed(c.later); ok {
			t.Errorf("%s: %q offered for a component Keepin needs", c.lang, c.later)
		}
		if h.tt.HasText(c.field) {
			t.Errorf("%s: the link field shows before the set-up", c.lang)
		}
		if comps.count(&comps.installs) != 0 {
			t.Fatal("installed before consent")
		}
		if c.lang == "id" {
			h.shot("80-siapkan-keepin-terang")
		}
		if err := h.tt.Click(c.install); err != nil {
			t.Fatal(err)
		}
		if comps.count(&comps.installs) != 1 {
			t.Fatalf("installs = %v", comps.installs)
		}
		comps.set(components.YtDlp, func(s *components.Status) { s.Done = 8_200_000 })
		h.tt.Frame()
		if !h.tt.HasText(c.title) {
			t.Errorf("%s: the set-up left while installing", c.lang)
		}
		comps.set(components.YtDlp, ready)
		h.until("Keepin", func() bool { return h.tt.HasText(c.field) })
	}
}

// With yt-dlp in place there is no set-up.
func TestNoOnboardingOnceYtDlpIsReady(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", func(c *fakeComps) { c.set(components.YtDlp, ready) })
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	if h.tt.HasText("Siapkan Keepin") {
		t.Fatal("set-up shown with yt-dlp ready")
	}
}

// Offline, a failed install offers Pakai YouTube dulu: Keepin opens for
// YouTube, and the set-up waits for the next start. It is not offered
// before a failure.
func TestOnboardingLaterOnlyAfterAFailure(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	if _, ok := h.tt.AccessNamed("Pakai YouTube dulu"); ok {
		t.Fatal("Pakai YouTube dulu offered before any failure")
	}
	h.tt.Click("Pasang yt-dlp")
	comps.set(components.YtDlp, func(s *components.Status) {
		s.Phase, s.Err = components.Absent, apperr.New(apperr.Offline, "no network")
	})
	h.until("failure", func() bool { _, ok := h.tt.AccessNamed("Pakai YouTube dulu"); return ok })
	if _, ok := h.tt.AccessNamed("Coba lagi"); !ok {
		t.Error("no Coba lagi after a failure")
	}
	h.shot("81-siapkan-keepin-gagal-terang")
	if err := h.tt.Click("Pakai YouTube dulu"); err != nil {
		t.Fatal(err)
	}
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
}

// A broken yt-dlp brings the set-up back with Coba lagi, never Hapus.
func TestBrokenYtDlpIsRepairedNotRemoved(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) {
			ready(s)
			s.Phase = components.Broken
		})
	})
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	if _, ok := h.tt.AccessNamed("Coba lagi"); !ok {
		t.Error("no Coba lagi for a broken yt-dlp")
	}
	if _, ok := h.tt.AccessNamed("Hapus"); ok {
		t.Error("Hapus offered for yt-dlp")
	}
}

// A repair started from the set-up keeps it, with its progress and Batal,
// until yt-dlp is ready (review of the set-up).
func TestARepairStaysOnTheSetUp(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { ready(s); s.Phase = components.Broken })
	})
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	if err := h.tt.Click("Coba lagi"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if !h.tt.HasText("Siapkan Keepin") || h.tt.HasText("Tempel tautan") {
		t.Fatal("the set-up left during the repair")
	}
	if _, ok := h.tt.AccessNamed("Batal"); !ok {
		t.Error("no Batal during the repair")
	}
	comps.set(components.YtDlp, ready)
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
}

// yt-dlp breaking while Keepin is open does not take the whole window.
func TestYtDlpBreakingLaterKeepsTheScreens(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) { c.set(components.YtDlp, ready) })
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	comps.set(components.YtDlp, func(s *components.Status) { s.Phase = components.Broken })
	frames(h, 4)
	if h.tt.HasText("Siapkan Keepin") || !h.tt.HasText("Tempel tautan") {
		t.Fatal("a later break took the window")
	}
}

// After Batal, Pakai YouTube dulu is offered: a slow download never keeps
// the user out.
func TestOnboardingLaterAfterBatal(t *testing.T) {
	h, _ := newOnboardHarness(t, "en", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Set up Keepin") })
	h.tt.Click("Install yt-dlp")
	h.until("installing", func() bool { _, ok := h.tt.AccessNamed("Cancel"); return ok })
	h.tt.Click("Cancel")
	h.until("later offered", func() bool { _, ok := h.tt.AccessNamed("Use YouTube for now"); return ok })
	h.tt.Click("Use YouTube for now")
	h.until("Keepin", func() bool { return h.tt.HasText("Paste a link") })
}

// After Pakai YouTube dulu, yt-dlp is still required where jobs wait for
// it: no Hapus, no Nanti.
func TestYtDlpStaysRequiredAfterTheSetUp(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { ready(s); s.Phase = components.Broken })
	})
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	h.tt.Click("Pakai YouTube dulu")
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	h.jobs.set([]jobs.Job{waiting(1, "Satu", components.YtDlp)})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("the queue's request", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	for _, name := range []string{"Hapus", "Nanti"} {
		if _, ok := h.tt.AccessNamed(name); ok {
			t.Errorf("%q offered for yt-dlp", name)
		}
	}
	if comps.count(&comps.removes) != 0 {
		t.Error("removed")
	}
}

// PRD 5.8: the set-up's action has the focus, Batal takes it during the
// install, and how it ended is announced.
func TestOnboardingFocusAndAnnouncements(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", nil)
	h.until("focus", func() bool { return h.tt.Focused("Pasang yt-dlp") })
	h.tt.Key(0, ui.KeyEnter)
	h.until("Batal focused", func() bool { return h.tt.Focused("Batal") })
	comps.set(components.YtDlp, func(s *components.Status) {
		s.Phase, s.Err = components.Absent, apperr.New(apperr.Offline, "no network")
	})
	h.until("failure announced", func() bool {
		return slices.ContainsFunc(h.tt.Announcements(), func(a string) bool { return strings.Contains(a, "offline") })
	})
	h.until("Coba lagi focused", func() bool { return h.tt.Focused("Coba lagi") })
	h.tt.Click("Coba lagi")
	comps.set(components.YtDlp, ready)
	h.until("ready announced", func() bool {
		return slices.ContainsFunc(h.tt.Announcements(), func(a string) bool { return strings.Contains(a, "yt-dlp") && !strings.Contains(a, "offline") })
	})
}

// The language can be chosen on the set-up, before the consent.
func TestOnboardingLanguage(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	if err := h.tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	h.until("English", func() bool { return h.tt.HasText("Set up Keepin") && h.tt.HasText("Install yt-dlp") })
}

// A damaged component record is explained on the set-up.
func TestOnboardingExplainsADamagedRecord(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", func(c *fakeComps) { c.problem = components.ErrDamagedState })
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin") })
	if !h.tt.HasText(i18nT("tool.damaged.note")) {
		t.Error("the damaged record is not explained")
	}
}

// Without a component manager there is no set-up.
func TestNoOnboardingWithoutComponents(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
}
