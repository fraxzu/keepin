package ui

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/settings"
)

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
