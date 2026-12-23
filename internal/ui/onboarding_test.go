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
	hs.looker.videos = map[string]fakeVideo{tiktokID: tiktokVideo()}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: st, Components: comps,
		DefaultDir: `C:\Users\Anda\Downloads\Keepin`, Version: "0.5.0-test", Reveal: func(string) error { return nil }}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), 960, 760,
		ui.TesterOptions{Now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(hs.tt.Close)
	return hs, comps
}

// readyStatus is yt-dlp installed and checked.
func readyStatus(s *components.Status) {
	s.Phase, s.Decision, s.Err, s.Verifying = components.Ready, components.Granted, nil, false
	s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
}

const bunnyTitle = "Big Buck Bunny 60fps 4K - Official Blender Foundation Short Film"

func i18nT(key string) string { return i18n.T(i18n.ID, key) }

func (h *harness) lookups() int {
	h.looker.mu.Lock()
	defer h.looker.mu.Unlock()
	return h.looker.calls
}

func (h *harness) announced(sub string) bool {
	return slices.ContainsFunc(h.tt.Announcements(), func(a string) bool { return strings.Contains(a, sub) })
}

// PRD 5.6: a new profile opens on the set-up with the language, what yt-dlp
// is for, its publisher, version, sizes and Wajib, then Nanti and Pasang &
// Lanjutkan, focused. Nothing is downloaded before it; after it the
// transfer shows its percentage and Batal, the stages are announced, and
// Keepin goes on once yt-dlp is ready.
func TestSetUpOnANewProfile(t *testing.T) {
	for _, c := range []struct{ lang, title, install, later, cancel, field, required string }{
		{"id", "Siapkan Keepin untuk mengunduh", "Pasang & Lanjutkan", "Nanti", "Batal", "Tempel tautan", "Wajib"},
		{"en", "Set up Keepin for downloading", "Install & Continue", "Later", "Cancel", "Paste a link", "Required"},
	} {
		h, comps := newOnboardHarness(t, c.lang, nil)
		h.until("set-up", func() bool { return h.tt.HasText(c.title) })
		h.hasAll("yt-dlp/yt-dlp", "2026.12.12", c.required)
		for _, b := range []string{c.later, c.install, "Indonesia", "English"} {
			if _, ok := h.tt.AccessNamed(b); !ok {
				t.Errorf("%s: no %q", c.lang, b)
			}
		}
		h.until("focus", func() bool { return h.tt.Focused(c.install) })
		if h.tt.HasText(c.field) || comps.count(&comps.installs) != 0 {
			t.Fatalf("%s: the screens or a download before consent", c.lang)
		}
		if c.lang == "id" {
			h.shot("80-siapkan-keepin-terang")
		}
		h.tt.Key(0, ui.KeyEnter)
		if comps.count(&comps.installs) != 1 {
			t.Fatalf("installs = %v", comps.installs)
		}
		h.until("Batal focused", func() bool { return h.tt.Focused(c.cancel) })
		var pct string
		comps.set(components.YtDlp, func(s *components.Status) { s.Done = s.Total * 35 / 100; pct = i18n.Percent(s.Done, s.Total) })
		h.until("percent", func() bool { return h.tt.HasText(pct) })
		comps.set(components.YtDlp, func(s *components.Status) { s.Phase = components.Checking })
		h.tt.Frame()
		comps.set(components.YtDlp, readyStatus)
		h.until("Keepin", func() bool { return h.tt.HasText(c.field) })
		if !h.announced("yt-dlp") {
			t.Errorf("%s: no announcement: %v", c.lang, h.tt.Announcements())
		}
	}
}

// U24: Nanti is remembered; Keepin opens with Settings, History and the
// queue, and no platform is contacted: a YouTube link waits with Menunggu
// yt-dlp and Pasang, a mixed list goes to the queue to wait there. The
// set-up is not asked again at the next start.
func TestSetUpNantiHoldsSearch(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	if err := h.tt.Click("Nanti"); err != nil {
		t.Fatal(err)
	}
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	if comps.count(&comps.laters) != 1 || comps.count(&comps.installs) != 0 {
		t.Fatalf("laters %v installs %v", comps.laters, comps.installs)
	}
	h.hasAll("Pencarian dan unduhan menunggu yt-dlp")
	h.shot("82-menunggu-ytdlp-terang")
	h.search(bunnyURL)
	h.until("the request", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	if h.lookups() != 0 {
		t.Fatalf("a YouTube link was looked up without yt-dlp: %d", h.lookups())
	}
	if _, ok := h.tt.AccessNamed("Pasang yt-dlp"); !ok {
		t.Error("no Pasang yt-dlp")
	}
	if comps.count(&comps.installs) != 0 {
		t.Error("installed after Nanti")
	}
	// A mixed list is queued, to wait there (the queue holds it).
	h.tt.SetClipboard(bunnyURL + "\r\n" + tiktokURL + "\r\n")
	h.tt.Focus("Tempel tautan")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Key(ui.Cmd, ui.KeyV)
	h.until("queued", func() bool { h.jobs.mu.Lock(); defer h.jobs.mu.Unlock(); return len(h.jobs.lines) == 2 })
	if h.lookups() != 0 {
		t.Fatalf("lookups = %d", h.lookups())
	}
	// History and Settings open.
	h.tt.Key(ui.Cmd, ui.KeyH)
	h.until("history", func() bool { return h.tt.HasText("Riwayat") })
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Komponen") })

	// The next start, Nanti remembered: no set-up.
	h2, _ := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Later })
	})
	h2.until("Keepin", func() bool { return h2.tt.HasText("Tempel tautan") })
	if h2.tt.HasText("Siapkan Keepin untuk mengunduh") {
		t.Fatal("the set-up asked again after Nanti")
	}
}

// U25: a failure keeps its message with Coba lagi and Nanti; Batal stops
// and keeps the set-up; success goes on. No YouTube-only way exists.
func TestSetUpFailureAndCancel(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	h.tt.Click("Pasang & Lanjutkan")
	comps.set(components.YtDlp, func(s *components.Status) {
		s.Phase, s.Err = components.Absent, apperr.New(apperr.ToolIntegrity, "bad signature")
	})
	h.until("failure", func() bool { _, ok := h.tt.AccessNamed("Coba lagi"); return ok })
	h.hasAll("tool_integrity")
	if _, ok := h.tt.AccessNamed("Nanti"); !ok {
		t.Error("no Nanti after a failure")
	}
	for _, bypass := range []string{"Pakai YouTube dulu", "Lanjut 360p"} {
		if h.tt.HasText(bypass) {
			t.Errorf("%q offered", bypass)
		}
	}
	if !h.announced("tool_integrity") {
		t.Errorf("failure not announced: %v", h.tt.Announcements())
	}
	h.shot("81-siapkan-keepin-gagal-terang")
	h.tt.Click("Coba lagi")
	h.until("Batal", func() bool { _, ok := h.tt.AccessNamed("Batal"); return ok })
	h.tt.Click("Batal")
	h.until("back to Pasang", func() bool { _, ok := h.tt.AccessNamed("Pasang & Lanjutkan"); return ok })
	if !h.tt.HasText("Siapkan Keepin untuk mengunduh") || h.tt.HasText("Tempel tautan") {
		t.Fatal("Batal left the set-up")
	}
	h.tt.Click("Pasang & Lanjutkan")
	comps.set(components.YtDlp, readyStatus)
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	if n := comps.count(&comps.installs); n != 3 {
		t.Errorf("installs = %d, want 3 (one per Pasang/Coba lagi, none by itself)", n)
	}
}

// U25: a link that waited goes on exactly once when yt-dlp is ready.
func TestAWaitingLinkGoesOnOnce(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Later })
	})
	h.search(bunnyURL)
	h.until("the request", func() bool { _, ok := h.tt.AccessNamed("Pasang yt-dlp"); return ok })
	h.tt.Click("Pasang yt-dlp")
	comps.set(components.YtDlp, readyStatus)
	h.until("found", func() bool { return h.tt.HasText(bunnyTitle) })
	comps.set(components.YtDlp, readyStatus) // a second notice
	frames(h, 4)
	if n := h.lookups(); n != 1 {
		t.Fatalf("lookups = %d, want 1", n)
	}
}

// U25: Hapus withdraws the consent and holds search again.
func TestRemovingYtDlpHoldsSearch(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) { c.set(components.YtDlp, readyStatus) })
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { _, ok := h.tt.AccessNamed("Hapus yt-dlp"); return ok })
	h.hasAll("Wajib", i18nT("tool.required.impact"))
	h.shot("83-pengaturan-ytdlp-wajib-terang")
	h.tt.Scroll(ui.Point{X: 600, Y: 300}, 0, 260) // past the layouts
	h.tt.Frame()
	if err := h.tt.Click("Hapus yt-dlp"); err != nil {
		t.Fatal(err)
	}
	if comps.count(&comps.removes) != 1 {
		t.Fatal("not removed")
	}
	h.until("banner", func() bool { return h.tt.HasText("Pencarian dan unduhan menunggu yt-dlp") })
	h.tt.Key(ui.Cmd, ui.KeyL)
	h.search(bunnyURL)
	h.until("the request", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	if h.lookups() != 0 || comps.count(&comps.installs) != 0 {
		t.Fatalf("lookups %d installs %v after Hapus", h.lookups(), comps.installs)
	}
}

// U26: files missing at start (Broken) hold search, with Perbaiki, and no
// set-up; checking at start (Verifying) holds it too, then the search
// goes on once.
func TestBrokenOrCheckingAtStartHoldsSearch(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { readyStatus(s); s.Phase = components.Broken })
	})
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	h.hasAll("yt-dlp perlu diperbaiki")
	if _, ok := h.tt.AccessNamed("Perbaiki"); !ok {
		t.Error("no Perbaiki")
	}
	h.search(bunnyURL)
	frames(h, 4)
	if h.lookups() != 0 {
		t.Fatal("searched with a broken yt-dlp")
	}
	_ = comps

	h2, comps2 := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { readyStatus(s); s.Verifying = true })
	})
	h2.until("checking", func() bool { return h2.tt.HasText("Memeriksa yt-dlp…") })
	h2.search(bunnyURL)
	frames(h2, 4)
	if h2.lookups() != 0 {
		t.Fatal("searched while yt-dlp is checked")
	}
	comps2.set(components.YtDlp, readyStatus)
	h2.until("found", func() bool { return h2.tt.HasText(bunnyTitle) })
	if h2.lookups() != 1 {
		t.Errorf("lookups = %d", h2.lookups())
	}
}

// The language can be chosen on the set-up, before the consent.
func TestSetUpLanguage(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	if err := h.tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	h.until("English", func() bool {
		return h.tt.HasText("Set up Keepin for downloading") && h.tt.HasText("Install & Continue")
	})
}

// yt-dlp breaking while Keepin is open does not take the whole window.
func TestYtDlpBreakingLaterKeepsTheScreens(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) { c.set(components.YtDlp, readyStatus) })
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	comps.set(components.YtDlp, func(s *components.Status) { s.Phase = components.Broken })
	frames(h, 4)
	if h.tt.HasText("Siapkan Keepin untuk mengunduh") || !h.tt.HasText("Tempel tautan") {
		t.Fatal("a later break took the window")
	}
}

// A damaged component record is explained on the set-up.
func TestSetUpExplainsADamagedRecord(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", func(c *fakeComps) { c.problem = components.ErrDamagedState })
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	if !h.tt.HasText(i18nT("tool.damaged.note")) {
		t.Error("the damaged record is not explained")
	}
}

// Without a component manager there is no set-up and nothing is held.
func TestNoSetUpWithoutComponents(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
}

// Without a component manager, when the host says yt-dlp cannot be set
// up, search stays held and the banner says why (review of the gate).
func TestNoComponentManagerHoldsSearch(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: settings.Defaults(),
		ComponentsErr: apperr.New(apperr.StateWriteFailed, "components.json unreadable"),
		DefaultDir:    `C:\Users\Anda\Downloads\Keepin`, Version: "0.5.0-test", Reveal: func(string) error { return nil }}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), 960, 760, ui.TesterOptions{})
	t.Cleanup(hs.tt.Close)
	hs.until("banner", func() bool { return hs.tt.HasText(i18nT("yt.banner.unavailable")) })
	hs.search(bunnyURL)
	frames(hs, 4)
	if hs.lookups() != 0 {
		t.Fatal("searched without yt-dlp")
	}
}

// Batal stops the transfer and records Nanti: nothing installs again by
// itself, now or at the next start (PRD 4.3.5).
func TestBatalRecordsLater(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	h.tt.Click("Pasang & Lanjutkan")
	h.until("Batal", func() bool { _, ok := h.tt.AccessNamed("Batal"); return ok })
	h.tt.Click("Batal")
	h.until("Nanti recorded", func() bool { return comps.count(&comps.laters) == 1 })
	if s := comps.All()[0]; s.Decision != components.Later {
		t.Fatalf("decision = %q, want later", s.Decision)
	}
}

// A notice that arrives late with an older status does not undo the live
// one (notices are taken outside the manager's lock).
func TestAStaleNoticeIsNotBelieved(t *testing.T) {
	h, comps := newOnboardHarness(t, "id", func(c *fakeComps) {
		c.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Later })
	})
	h.until("Keepin", func() bool { return h.tt.HasText("Tempel tautan") })
	stale := comps.All()[0]
	stale.Phase = components.Fetching
	comps.set(components.YtDlp, readyStatus)
	comps.mu.Lock()
	fns := slices.Clone(comps.fns)
	comps.mu.Unlock()
	for _, fn := range fns {
		fn(stale) // the older notice, late
	}
	frames(h, 4)
	h.search(bunnyURL)
	h.until("searched", func() bool { return h.lookups() == 1 })
}
