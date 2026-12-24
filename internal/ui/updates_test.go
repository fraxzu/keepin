package ui

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

var notesBeta2 = releasenotes.Release{Version: "0.5.0-beta.2", Date: "2027-01-10", Notes: map[string][]string{
	"id": {"Pilih kanal pembaruan Stabil atau Beta.", "Lihat apa yang baru setelah Keepin diperbarui."},
	"en": {"Choose the Stable or Beta update channel.", "See what's new after Keepin is updated."},
}}

type opened struct {
	mu   sync.Mutex
	urls []string
	err  error
}

func (o *opened) open(u string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.urls = append(o.urls, u)
	return o.err
}

// updatesHarness is the app with an update channel, notes to show, and a
// settings file that may already hold version changes.
func updatesHarness(t *testing.T, w, h float32, dark bool, up *fakeUpdates, whatsNew []releasenotes.Release, versions []settings.VersionChange, o *opened) *harness {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if len(versions) > 0 {
		if _, err := store.Update(func(s *settings.Settings) { s.Versions = versions }); err != nil {
			t.Fatal(err)
		}
	}
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	d := Deps{Looker: hs.looker, Jobs: hs.jobs, Settings: store, Initial: store.Current(), DefaultDir: `C:\x`,
		Version: "0.5.0-beta.1", Clock: func() time.Time { return p4Now }, WhatsNew: whatsNew}
	if up != nil {
		d.Updates = up
	}
	if o != nil {
		d.OpenURL = o.open
	}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, nil), w, h, ui.TesterOptions{Dark: dark, Now: p4Now})
	t.Cleanup(hs.tt.Close)
	return hs
}

// After an update, What's New shows once what changed, newest first; Tutup
// closes it and nothing else shows it again by itself.
func TestWhatsNewAfterAnUpdate(t *testing.T) {
	beta1, _ := releasenotes.Get("0.5.0-beta.1")
	h := updatesHarness(t, 960, 680, false, nil, []releasenotes.Release{beta1}, nil, nil)
	h.until("dialog", func() bool { return h.tt.HasText("Apa yang baru di Keepin 0.5.0-beta.1") })
	h.hasAll("Beta publik pertama Keepin Desktop untuk Windows.")
	if !h.tt.Focused("Tutup") {
		t.Error("Tutup does not have the focus")
	}
	if _, ok := h.tt.AccessByRole(ui.RoleDialog, "Apa yang baru di Keepin 0.5.0-beta.1"); !ok {
		t.Error("What's New is not a named dialog")
	}
	if err := h.tt.Click("Tutup"); err != nil {
		t.Fatal(err)
	}
	h.until("closed", func() bool { return !h.tt.HasText("Apa yang baru di Keepin") })
}

// Several releases since the version before each show under their
// version and date; Riwayat pembaruan opens the full history.
func TestWhatsNewOfSeveralReleases(t *testing.T) {
	beta1, _ := releasenotes.Get("0.5.0-beta.1")
	h := updatesHarness(t, 960, 680, false, nil, []releasenotes.Release{notesBeta2, beta1}, nil, nil)
	h.until("dialog", func() bool { return h.tt.HasText("Pilih kanal pembaruan Stabil atau Beta.") })
	h.hasAll("Versi 0.5.0-beta.2 · 2027-01-10", "Versi 0.5.0-beta.1 · 2026-12-21", "Terpasang")
	if err := h.tt.Click("Riwayat pembaruan"); err != nil {
		t.Fatal(err)
	}
	h.until("history", func() bool { return h.tt.HasText("Di komputer ini") })
	if h.tt.HasText("Apa yang baru di Keepin") {
		t.Error("What's New stayed over the history")
	}
}

// No notes to show: no dialog. A new install or the same version gives
// none (cmd/keepin decides; the view shows what it is given).
func TestNoWhatsNewWithoutNotes(t *testing.T) {
	h := updatesHarness(t, 960, 680, false, nil, nil, nil, nil)
	h.tt.Frame()
	if h.tt.HasText("Apa yang baru di Keepin") {
		t.Error("What's New shown with nothing new")
	}
}

// Settings > Pembaruan offers What's New again and the update history,
// also in a build without an update channel.
func TestUpdateHistoryScreen(t *testing.T) {
	at := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	versions := []settings.VersionChange{{To: "0.5.0-beta.1", At: at}, {From: "0.5.0-beta.1", To: "0.5.0-beta.2", At: at.Add(20 * 24 * time.Hour)}}
	h := updatesHarness(t, 960, 1800, false, &fakeUpdates{}, nil, versions, nil)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Versi ini tidak memeriksa pembaruan") })
	if err := h.tt.Click("Apa yang baru"); err != nil {
		t.Fatal(err)
	}
	h.until("whats new again", func() bool { return h.tt.HasText("Apa yang baru di Keepin 0.5.0-beta.1") })
	h.tt.Click("Tutup")
	h.until("closed", func() bool { return !h.tt.HasText("Apa yang baru di Keepin") })
	if err := h.tt.Click("Riwayat pembaruan"); err != nil {
		t.Fatal(err)
	}
	h.until("history", func() bool { return h.tt.HasText("Di komputer ini") })
	h.hasAll("Keepin 0.5.0-beta.1 → 0.5.0-beta.2", "Mulai memakai Keepin 0.5.0-beta.1", "Catatan rilis",
		"Versi 0.5.0-beta.1 · 2026-12-21", "Beta publik pertama Keepin Desktop untuk Windows.")
	// Newest first.
	texts := h.tt.Texts()
	first, second := -1, -1
	for i, s := range texts {
		if s == "Keepin 0.5.0-beta.1 → 0.5.0-beta.2" && first < 0 {
			first = i
		}
		if s == "Mulai memakai Keepin 0.5.0-beta.1" && second < 0 {
			second = i
		}
	}
	if first < 0 || second < 0 || first > second {
		t.Errorf("not newest first: %d, %d", first, second)
	}
	if b, ok := h.tt.AccessByRole(ui.RoleButton, "Pengaturan"); !ok || !b.Selected {
		t.Error("Settings is not shown as the current place")
	}
	if err := h.tt.Click("Kembali ke Pengaturan"); err != nil {
		t.Fatal(err)
	}
	h.until("back", func() bool { return h.tt.HasText("Pekerjaan aktif bersamaan") })
}

// The history with nothing recorded says so; in English too.
func TestUpdateHistoryEmptyInEnglish(t *testing.T) {
	st := settings.Defaults()
	st.Language = "en"
	h := updatesHarness(t, 960, 1400, false, nil, nil, nil, nil)
	h.app.m.lang.Set(i18n.EN)
	h.app.m.goTo(scrUpdates)
	h.until("history", func() bool { return h.tt.HasText("Update history") })
	h.hasAll("On this computer", "No version change has been recorded yet.", "Release notes", "First public beta of Keepin Desktop for Windows.")
}

// Choosing Beta saves it, follows it and checks it at once; a failed save
// keeps the channel followed.
func TestChooseUpdateChannel(t *testing.T) {
	up := &fakeUpdates{on: true}
	h := updatesHarness(t, 960, 2400, false, up, nil, nil, nil)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Kanal pembaruan") })
	h.hasAll("Stabil", "Beta", "Stabil menerima rilis yang sudah teruji.")
	if err := h.tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	h.until("checked", func() bool { up.mu.Lock(); defer up.mu.Unlock(); return up.checks == 1 })
	if up.Channel() != update.ChannelBeta {
		t.Errorf("following %q", up.Channel())
	}
	st, _ := (&settings.Store{Path: h.app.m.d.Settings.Path}).Load()
	if st.UpdateChannel != update.ChannelBeta {
		t.Errorf("saved %q", st.UpdateChannel)
	}
	// Choosing the channel followed changes nothing.
	h.tt.Click("Beta")
	h.tt.Frame()
	if up.checks != 1 {
		t.Errorf("%d checks", up.checks)
	}
}

func TestChannelSelectionRestoredWhenBusy(t *testing.T) {
	up := &fakeUpdates{on: true}
	h := updatesHarness(t, 960, 2400, false, up, nil, nil, nil)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Kanal pembaruan") })
	h.app.m.updBusy.Set("settings.update.checking")
	if err := h.tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	if up.Channel() != update.ChannelStable {
		t.Fatal("busy checker changed channel")
	}
	h.app.m.updBusy.Set("")
	// A second click must still be a change from Stable.
	if err := h.tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	h.until("beta", func() bool { return up.Channel() == update.ChannelBeta && h.app.m.updBusy.Peek() == "" })
}

// An update offered with release notes links to them; one that cannot be
// opened says so.
func TestReleaseNotesLink(t *testing.T) {
	notes := "https://github.com/fraxzu/keepin/releases/tag/v0.6.0"
	up := &fakeUpdates{on: true, offer: &update.Artifact{Version: "0.6.0", Size: 21e6, Notes: notes}}
	o := &opened{}
	h := updatesHarness(t, 960, 2400, false, up, nil, nil, o)
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Periksa sekarang") })
	if _, ok := h.tt.AccessNamed("Catatan rilis"); ok {
		t.Error("a notes link with nothing offered")
	}
	h.tt.Click("Periksa sekarang")
	h.until("available", func() bool { return h.tt.HasText("Versi 0.6.0 tersedia (21,0 MB).") })
	if err := h.tt.Click("Catatan rilis"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	o.mu.Lock()
	got := append([]string(nil), o.urls...)
	o.err = errors.New("no browser")
	o.mu.Unlock()
	if len(got) != 1 || got[0] != notes {
		t.Fatalf("opened %v", got)
	}
	h.tt.Click("Catatan rilis")
	h.until("failure", func() bool { return h.tt.HasText("Catatan rilis tidak dapat dibuka di browser.") })
}

// Screenshots for the README and the review of the update features, made
// from the real view with sample data: no screen capture, nothing of
// anyone's. KEEPIN_SHOTS names the folder.
func TestReadmeShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("screenshots only")
	}
	for _, dark := range []bool{false, true} {
		suffix := map[bool]string{false: "light", true: "dark"}[dark]
		// The main screens, in English.
		h := newHarness(t, 1100, 720, dark, settings.Defaults())
		h.search(bunnyURL)
		h.until("result", func() bool { return h.tt.HasText("1920 × 1080") && h.tt.HasText("Gambar pratinjau") })
		h.app.m.lang.Set(i18n.EN)
		h.until("english", func() bool { return h.tt.HasText("Preview image") })
		h.shot("download-" + suffix)
		h.jobs.set(queueFixture())
		h.tt.Key(ui.Cmd, ui.KeyJ)
		h.until("queue", func() bool { return h.tt.HasText("Waiting for yt-dlp") })
		h.shot("queue-" + suffix)

		at := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
		versions := []settings.VersionChange{{To: "0.5.0-beta.1", At: at}}
		up := &fakeUpdates{on: true, channel: update.ChannelBeta, offer: &update.Artifact{Version: "0.5.0-beta.2", Size: 20_700_000,
			Notes: "https://github.com/fraxzu/keepin/releases/tag/v0.5.0-beta.2"}}
		beta1, _ := releasenotes.Get("0.5.0-beta.1")
		for _, lang := range []string{"en", "id"} {
			u := updatesHarness(t, 1100, 1080, dark, up, []releasenotes.Release{beta1}, versions, &opened{})
			u.app.m.lang.Set(i18n.Parse(lang))
			u.until("whats new", func() bool { return u.tt.HasText("Keepin 0.5.0-beta.1") })
			u.shot("whatsnew-" + lang + "-" + suffix)
			u.app.m.whatsNew.Set(false)
			u.tt.Key(ui.Cmd, ui.KeyComma)
			u.until("settings", func() bool {
				return u.tt.HasText(map[string]string{"en": "Update channel", "id": "Kanal pembaruan"}[lang])
			})
			u.app.m.checkUpdate(false)
			u.until("offer", func() bool { return u.tt.HasText("0.5.0-beta.2") })
			u.tt.Scroll(ui.Point{X: 700, Y: 600}, 0, 2000)
			u.tt.Frame()
			u.shot("settings-updates-" + lang + "-" + suffix)
			u.app.m.goTo(scrUpdates)
			u.until("history", func() bool {
				return u.tt.HasText(map[string]string{"en": "On this computer", "id": "Di komputer ini"}[lang])
			})
			u.shot("update-history-" + lang + "-" + suffix)
		}
	}
}
