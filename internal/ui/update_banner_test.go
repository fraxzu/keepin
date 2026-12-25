package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

const (
	bannerNotes = "https://github.com/fraxzu/keepin/releases/tag/v0.6.0"
	bannerTitle = "Keepin 0.6.0 tersedia (21,0 MB)"
	bannerClose = "Tutup pemberitahuan pembaruan"
)

func offer060() *update.Artifact {
	return &update.Artifact{Version: "0.6.0", Size: 21e6, Notes: bannerNotes}
}

// bannerHarness is the app on a settings file that stays between two of
// them, as between two runs.
func bannerHarness(t *testing.T, w, h float32, dark bool, up *fakeUpdates, path string, o *opened) *harness {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	if path == "" {
		path = filepath.Join(t.TempDir(), "settings.json")
	}
	store := &settings.Store{Path: path}
	initial, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: initial, DefaultDir: `C:\Users\Anda\Downloads\Keepin`,
		Version: "0.5.0-test", Clock: func() time.Time { return p4Now }, Updates: up}
	if o != nil {
		d.OpenURL = o.open
	}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), w, h, ui.TesterOptions{Dark: dark, Now: p4Now})
	t.Cleanup(hs.tt.Close)
	hs.tt.Frame()
	return hs
}

func (h *harness) banner(title string) bool {
	_, ok := h.tt.AccessByRole(ui.RoleRegion, title)
	return ok
}

func (h *harness) tabTo(name string) {
	h.t.Helper()
	for range 30 {
		if h.tt.Focused(name) {
			return
		}
		h.tt.Key(0, ui.KeyTab)
	}
	h.t.Fatalf("Tab never reaches %q", name)
}

// The day's check shows the update as soon as it is found, with the
// download's progress and the way to it in Settings; the banner goes once
// the update is ready, and a focus in it moves to the link field.
func TestUpdateBannerDuringTheAutomaticDownload(t *testing.T) {
	up := &fakeUpdates{on: true, offer: offer060(), hold: make(chan struct{})}
	h := bannerHarness(t, 960, 680, false, up, "", &opened{})
	if h.banner(bannerTitle) {
		t.Fatal("a banner before any check")
	}
	h.app.AutoCheck(true)
	h.until("banner with progress", func() bool { return h.banner(bannerTitle) && h.tt.HasText("Mengunduh pembaruan… 50%") })
	if _, ok := h.tt.AccessByRole(ui.RoleButton, "Unduh pembaruan"); ok {
		t.Error("the download is offered while it runs")
	}
	if got := h.tt.Announcements(); !slices.Equal(got, []string{bannerTitle}) {
		t.Errorf("announced %q", got)
	}
	if !h.tt.Focused("Tempel tautan") {
		t.Error("the banner took the focus from the link field")
	}
	if err := h.tt.Click("Lihat progres"); err != nil {
		t.Fatal(err)
	}
	h.until("settings", func() bool { return h.app.m.screen.Peek() == scrSettings })
	h.tt.Frame()
	if r, ok := h.tt.Find("Periksa pembaruan otomatis"); !ok || r.Y < 0 || r.Y > 600 {
		t.Errorf("Settings does not open at Pembaruan: %+v", r)
	}
	h.app.m.goTo(scrDownload)
	h.until("banner again", func() bool { return h.banner(bannerTitle) })
	h.tabTo("Lihat progres")
	close(up.hold)
	h.until("ready", func() bool { return !h.banner(bannerTitle) && h.app.m.updBusy.Peek() == "" })
	if !h.tt.Focused("Tempel tautan") {
		t.Error("the focus went with the banner")
	}
	if got := h.tt.Announcements(); len(got) != 1 || !strings.Contains(got[0], "0.6.0 sudah diunduh") {
		t.Errorf("ready: announced %q", got)
	}
	if h.app.m.upd.Peek().Ready == "" || up.downloads != 1 {
		t.Errorf("state %+v, %d downloads", h.app.m.upd.Peek(), up.downloads)
	}
}

// A check by hand shows the banner; Enter on Unduh pembaruan downloads
// once and keeps the focus, a failure says so and offers it again.
func TestUpdateBannerAfterAManualCheck(t *testing.T) {
	up := &fakeUpdates{on: true, offer: offer060(), hold: make(chan struct{})}
	h := bannerHarness(t, 960, 680, false, up, "", nil)
	h.app.m.checkUpdate(false)
	h.until("banner", func() bool { return h.banner(bannerTitle) })
	if up.downloads != 0 {
		t.Fatal("a check by hand downloaded by itself")
	}
	if _, ok := h.tt.AccessNamed("Catatan rilis"); ok {
		t.Error("release notes offered with no way to open them")
	}
	h.tabTo("Unduh pembaruan")
	h.tt.Key(0, ui.KeyEnter)
	h.until("downloading", func() bool { return h.tt.HasText("Mengunduh pembaruan… 50%") })
	if !h.tt.Focused("Lihat progres") {
		t.Error("the focus left the button as the download started")
	}
	h.tt.Key(0, ui.KeyEnter) // held down, or pressed twice
	h.tt.Frame()
	if h.app.m.screen.Peek() != scrDownload {
		t.Fatal("a second press went on to Settings")
	}
	time.Sleep(650 * time.Millisecond)
	h.tt.Key(0, ui.KeyEnter)
	h.until("settings, pressed later", func() bool { return h.app.m.screen.Peek() == scrSettings })
	h.app.m.goTo(scrDownload)
	h.until("banner again", func() bool { return h.banner(bannerTitle) })
	up.mu.Lock()
	up.err = errors.New("offline")
	up.mu.Unlock()
	h.tt.Announcements()
	close(up.hold)
	const failed = "Pembaruan gagal diperiksa atau diunduh. Versi ini tetap dipakai."
	h.until("failure", func() bool { return h.tt.HasText(failed) })
	if got := h.tt.Announcements(); !slices.Equal(got, []string{failed}) {
		t.Errorf("announced %q", got)
	}
	up.mu.Lock()
	up.err, up.hold = nil, nil
	up.mu.Unlock()
	if err := h.tt.Click("Unduh pembaruan"); err != nil {
		t.Fatal(err)
	}
	h.until("ready", func() bool { return !h.banner(bannerTitle) })
	if up.downloads != 2 {
		t.Errorf("%d downloads", up.downloads)
	}
}

// What an earlier run found shows from the start, unless it is ready or
// nothing is offered; a build without a channel shows nothing.
func TestUpdateBannerFromTheStateAtStart(t *testing.T) {
	for _, c := range []struct {
		name string
		up   *fakeUpdates
		want bool
	}{
		{"available", &fakeUpdates{on: true, st: update.State{Available: offer060(), CheckedAt: p4Now}}, true},
		{"none", &fakeUpdates{on: true, st: update.State{CheckedAt: p4Now}}, false},
		{"ready", &fakeUpdates{on: true, st: update.State{Available: offer060(), Ready: "Keepin-x.exe"}}, false},
		{"off", &fakeUpdates{st: update.State{Available: offer060()}}, false},
	} {
		h := bannerHarness(t, 960, 680, false, c.up, "", nil)
		if got := h.banner(bannerTitle); got != c.want {
			t.Errorf("%s: banner %v, want %v", c.name, got, c.want)
		}
		if c.up.checks != 0 || c.up.downloads != 0 {
			t.Errorf("%s: the network was used at start", c.name)
		}
	}
}

func TestUpdateBannerNotes(t *testing.T) {
	up := &fakeUpdates{on: true, st: update.State{Available: offer060()}}
	o := &opened{}
	h := bannerHarness(t, 960, 680, false, up, "", o)
	h.tabTo("Catatan rilis")
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Frame()
	if !slices.Equal(o.urls, []string{bannerNotes}) {
		t.Errorf("opened %q", o.urls)
	}
	o.err = errors.New("no browser")
	h.tt.Click("Catatan rilis")
	const failed = "Catatan rilis tidak dapat dibuka di browser."
	h.tt.Announcements()
	h.until("failure", func() bool { return h.tt.HasText(failed) })
	o.err = nil
	h.tt.Click("Catatan rilis")
	h.until("opened after all", func() bool { return !h.tt.HasText(failed) })

	plain := offer060()
	plain.Notes = ""
	h = bannerHarness(t, 960, 680, false, &fakeUpdates{on: true, st: update.State{Available: plain}}, "", o)
	if _, ok := h.tt.AccessNamed("Catatan rilis"); ok || !h.banner(bannerTitle) {
		t.Error("release notes offered for a release without them")
	}
}

// Tutup, by the keyboard, hides the banner for that version, in this run
// and the next; only a newer one brings it back. The download goes on and
// Settings offers the update all the same.
func TestUpdateBannerDismissedPerVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	up := &fakeUpdates{on: true, offer: offer060(), hold: make(chan struct{})}
	h := bannerHarness(t, 960, 680, false, up, path, nil)
	h.app.AutoCheck(true)
	h.until("banner", func() bool { return h.tt.HasText("Mengunduh pembaruan… 50%") })
	h.tabTo(bannerClose)
	h.tt.Key(0, ui.KeyEnter)
	h.until("closed", func() bool { return !h.banner(bannerTitle) })
	if !h.tt.Focused("Tempel tautan") {
		t.Error("Tutup left the focus nowhere")
	}
	if st, _ := (&settings.Store{Path: path}).Load(); st.UpdateDismissed != "0.6.0" {
		t.Fatalf("saved %q", st.UpdateDismissed)
	}
	up.mu.Lock()
	up.err = errors.New("offline")
	up.mu.Unlock()
	close(up.hold)
	h.until("download ended", func() bool { return h.app.m.updBusy.Peek() == "" })
	up.mu.Lock()
	up.err, up.hold = nil, nil
	up.mu.Unlock()
	h.app.m.checkUpdate(false)
	h.until("checked", func() bool { return h.app.m.updBusy.Peek() == "" })
	if h.banner(bannerTitle) {
		t.Error("the same version came back after a check")
	}
	h.app.m.seeUpdate()
	h.until("settings", func() bool { return h.tt.HasText("Versi 0.6.0 tersedia (21,0 MB).") && h.tt.HasText("Unduh pembaruan") })

	for v, want := range map[string]bool{"0.6.0": false, "0.6.0-beta.2": false, "0.5.9": false, "0.6.1-beta.1": true, "0.7.0": true} {
		next := bannerHarness(t, 960, 680, false, &fakeUpdates{on: true, st: update.State{Available: &update.Artifact{Version: v, Size: 21e6}}}, path, nil)
		if got := next.banner("Keepin " + v + " tersedia (21,0 MB)"); got != want {
			t.Errorf("%s after closing 0.6.0: banner %v, want %v", v, got, want)
		}
	}
}

// A closed version that cannot be read counts as none; a Tutup that
// cannot be saved still closes the banner for this run, and says so.
func TestUpdateBannerDismissalNotReadOrSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"updateDismissed":"nonsense"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	up := &fakeUpdates{on: true, st: update.State{Available: offer060()}}
	h := bannerHarness(t, 960, 680, false, up, path, nil)
	if !h.banner(bannerTitle) {
		t.Fatal("an unreadable closed version hides the banner")
	}
	h.app.m.d.Settings.Replace = func(string, string) error { return errors.New("disk full") }
	if err := h.tt.Click(bannerClose); err != nil {
		t.Fatal(err)
	}
	h.until("closed", func() bool { return !h.banner(bannerTitle) })
	if got := h.tt.Announcements(); h.app.m.saveErr.Peek() == "" || !slices.Contains(got, h.app.m.saveErr.Peek()) {
		t.Errorf("the failed save is not told: %q", got)
	}
}

// An update known from an earlier run is announced once, whether or not a
// check is due; a check leaves the keyboard focus in the banner.
func TestUpdateBannerToldOnceAndKeepsTheFocus(t *testing.T) {
	up := &fakeUpdates{on: true, st: update.State{Available: offer060()}, offer: offer060()}
	h := bannerHarness(t, 960, 680, false, up, "", nil)
	h.app.AutoCheck(false)
	h.app.AutoCheck(false)
	h.tabTo("Unduh pembaruan")
	h.app.m.updBusy.Set("settings.update.checking")
	h.tt.Frame()
	h.app.m.updBusy.Set("")
	h.app.m.checkUpdate(false)
	h.until("checked", func() bool { return h.app.m.updBusy.Peek() == "" && up.checks == 1 })
	if !h.tt.Focused("Unduh pembaruan") {
		t.Error("the check took the focus out of the banner")
	}
	if got := h.tt.Announcements(); !slices.Equal(got, []string{bannerTitle}) {
		t.Errorf("announced %q", got)
	}
}

// Found by a check in Settings, the version is said there, not twice.
func TestUpdateFoundInSettingsIsToldOnce(t *testing.T) {
	h := bannerHarness(t, 960, 680, false, &fakeUpdates{on: true, offer: offer060()}, "", nil)
	h.app.m.goTo(scrSettings)
	h.until("settings", func() bool { return h.tt.HasText("Periksa pembaruan otomatis") })
	h.app.m.checkUpdate(false)
	h.until("found", func() bool { return h.tt.HasText("Versi 0.6.0 tersedia (21,0 MB).") })
	if got := h.tt.Announcements(); slices.Contains(got, bannerTitle) {
		t.Errorf("announced %q", got)
	}
	h.app.m.goTo(scrDownload)
	h.until("banner", func() bool { return h.banner(bannerTitle) })
}

func TestUpdateBannerInEnglishAndDark(t *testing.T) {
	up := &fakeUpdates{on: true, offer: offer060(), hold: make(chan struct{})}
	h := bannerHarness(t, 960, 680, true, up, "", &opened{})
	h.app.m.lang.Set(i18n.EN)
	h.app.m.checkUpdate(false)
	h.until("banner", func() bool { return h.banner("Keepin 0.6.0 is available (21.0 MB)") })
	h.hasAll("Download the update", "Release notes", "Close")
	if err := h.tt.Click("Download the update"); err != nil {
		t.Fatal(err)
	}
	h.until("progress", func() bool { return h.tt.HasText("Downloading the update… 50%") && h.tt.HasText("View progress") })
	close(up.hold)
	h.until("ready", func() bool { return !h.banner("Keepin 0.6.0 is available (21.0 MB)") })
}

// In the smallest window the banner leaves the link field and its buttons
// in view, and gives way to a result, whose Download stays usable.
func TestUpdateBannerInTheSmallestWindow(t *testing.T) {
	up := &fakeUpdates{on: true, offer: offer060(), hold: make(chan struct{})}
	h := bannerHarness(t, 560, 420, false, up, "", &opened{})
	h.app.AutoCheck(true)
	h.until("banner", func() bool { return h.tt.HasText("Mengunduh pembaruan… 50%") })
	inView := func(name string) {
		t.Helper()
		// The queue's strip starts where the screen ends.
		strip, _ := h.tt.Find("Antrean kosong")
		if r, ok := h.tt.Find(name); !ok || r.Y < 0 || r.Y+r.H > strip.Y {
			t.Errorf("%q out of view: %+v, the strip at %v", name, r, strip.Y)
		}
	}
	for _, name := range []string{"Lihat progres", "Catatan rilis", bannerClose, "Tempel tautan", "Tempel", "Cari"} {
		inView(name)
	}
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("1920 × 1080") })
	h.tt.Frame()
	if h.banner(bannerTitle) {
		t.Error("the banner crowds the result in the smallest window")
	}
	inView("Unduh MP4 · 1080p, 1920 × 1080, H.264")
	h.app.m.clear()
	h.until("banner back", func() bool { return h.banner(bannerTitle) })
	close(up.hold)
	h.until("ready", func() bool { return !h.banner(bannerTitle) })
}

// Pictures for the review of the banner; KEEPIN_SHOTS names the folder.
func TestUpdateBannerShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("screenshots only")
	}
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]float32{{960, 680}, {560, 420}, {820, 420}} {
			for _, lang := range []i18n.Lang{i18n.ID, i18n.EN} {
				name := "banner-" + map[bool]string{false: "light", true: "dark"}[dark] + "-" + string(lang) + "-" +
					map[float32]string{960: "960", 560: "560", 820: "820"}[size[0]]
				a := &update.Artifact{Version: "0.5.0-beta.4", Size: 20_700_000, Notes: bannerNotes}
				up := &fakeUpdates{on: true, st: update.State{Available: a}, offer: a, hold: make(chan struct{})}
				h := bannerHarness(t, size[0], size[1], dark, up, "", &opened{})
				h.app.m.lang.Set(lang)
				h.tt.Frame()
				h.tt.Frame()
				h.shot(name + "-1idle")
				h.app.m.downloadUpdate()
				h.until("half", func() bool { return h.tt.HasText("50%") })
				h.shot(name + "-2downloading")
				h.app.m.input.Set(bunnyURL)
				h.app.m.search()
				h.until("result", func() bool { return h.tt.HasText("1920 × 1080") && h.app.m.thumb.Peek() != nil })
				h.tt.Frame()
				h.shot(name + "-3result")
				h.app.m.clear()
				up.mu.Lock()
				up.err = errors.New("offline")
				up.mu.Unlock()
				close(up.hold)
				h.until("failed", func() bool { return h.app.m.updErr.Peek() != "" })
				h.tt.Frame()
				h.shot(name + "-4failed")
			}
		}
	}
}
