package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

type fakeUpdater struct {
	mu        sync.Mutex
	off       bool
	st        update.State
	offer     *update.Artifact
	err       error
	checks    int
	downloads int
	hold      chan struct{}
}

func (f *fakeUpdater) On() bool            { return !f.off }
func (f *fakeUpdater) State() update.State { f.mu.Lock(); defer f.mu.Unlock(); return f.st }
func (f *fakeUpdater) Due() bool           { return f.State().CheckedAt.IsZero() }
func (f *fakeUpdater) Shutdown(context.Context) error {
	return nil
}
func (f *fakeUpdater) count() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checks, f.downloads
}
func (f *fakeUpdater) Check(context.Context) (*update.Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.err != nil {
		f.st.FailedAt, f.st.Failure = time.Now(), "refused"
		return nil, f.err
	}
	f.st.CheckedAt, f.st.Failure, f.st.Available = time.Now(), "", f.offer
	return f.offer, nil
}
func (f *fakeUpdater) Download(ctx context.Context, progress func(done, total int64)) (string, error) {
	f.mu.Lock()
	f.downloads++
	hold := f.hold
	f.mu.Unlock()
	progress(5_000_000, 20_000_000)
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Ready = "Keepin-x.apk"
	return "/data/Keepin-x.apk", nil
}

func (p *fakePhone) FollowUpdates(u phone.Updates) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.updates = append(p.updates, u)
	return nil
}

func (p *fakePhone) Decoders() (phone.Decoders, error) {
	if p.decoders == nil {
		return phone.Decoders{AV1: true, H265: true}, nil
	}
	return p.decoders()
}

// followed is what the phone was last told of the updates.
func (p *fakePhone) followed() phone.Updates {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.updates) == 0 {
		return phone.Updates{}
	}
	return p.updates[len(p.updates)-1]
}

func startUpdates(t *testing.T, f *fakeUpdater, p *fakePhone) (*app, *ui.Tester) {
	a := newApp(t.TempDir(), &fakeEngine{}, p)
	a.version = "0.4.0"
	a.updates = newUpdates(f)
	tt := ui.NewTester(a.view, 360, 3200)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.close(ctx)
		tt.Close()
	})
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	tt.Frame()
	return a, tt
}

func offer() *update.Artifact {
	return &update.Artifact{Version: "0.4.1", URL: "https://example.invalid/k.apk", Size: 20_000_000, Notes: "https://example.invalid/notes"}
}

// From the check to Android's installer, which the user first has to allow.
func TestUpdateFromSettings(t *testing.T) {
	f := &fakeUpdater{offer: offer(), hold: make(chan struct{})}
	allowed := false
	var given []string
	p := &fakePhone{install: func(path string) (bool, error) { given = append(given, path); return allowed, nil }}
	a, tt := startUpdates(t, f, p)
	a.page.Set(pageSettings)
	tt.Frame()
	click(t, tt, "Pembaruan aplikasi")
	settled(t, tt, "Keepin 0.4.1 tersedia")
	click(t, tt, "Catatan rilis")
	if len(p.opened) != 1 || p.opened[0] != offer().Notes {
		t.Errorf("opened %v", p.opened)
	}
	click(t, tt, "Unduh dan pasang")
	until(t, tt, "progress", func() bool { return a.updates.done.Peek() == 0.25 })
	click(t, tt, "Batal")
	until(t, tt, "canceled", func() bool { return a.updates.doing.Peek() == updIdle })
	if len(given) != 0 || a.updates.problem.Peek() != "" {
		t.Fatalf("a canceled download installs %v, says %q", given, a.updates.problem.Peek())
	}
	close(f.hold)
	click(t, tt, "Unduh dan pasang")
	until(t, tt, "refusal", func() bool { return tt.HasText("Izinkan Keepin memasang aplikasi, lalu ketuk Pasang lagi.") })
	allowed = true
	click(t, tt, "Pasang")
	// given is the installer's until the app is idle again.
	until(t, tt, "installer", func() bool { return a.updates.doing.Peek() == updIdle && len(given) == 2 })
	if a.updates.problem.Peek() != "" || given[1] != "/data/Keepin-x.apk" {
		t.Errorf("given %v, says %q", given, a.updates.problem.Peek())
	}
}

// By itself, Keepin checks when due and allowed, and opens what it found once.
func TestAutomaticCheck(t *testing.T) {
	f := &fakeUpdater{offer: offer()}
	a, tt := startUpdates(t, f, &fakePhone{})
	a.autoCheck()
	settled(t, tt, "Unduh dan pasang")
	click(t, tt, "Nanti")
	until(t, tt, "closed", func() bool { return !a.sheet.open.Peek() })
	a.autoCheck() // not due
	a.updates.st0(f)
	a.autoCheck() // due again: the user knows
	until(t, tt, "second check", func() bool { n, _ := f.count(); return n == 2 && a.updates.doing.Peek() == updIdle })
	if a.sheet.open.Peek() {
		t.Error("an update put off opens again")
	}
	if _, n := f.count(); n != 0 {
		t.Error("an update is downloaded unasked")
	}
	a.updates.st0(f)
	a.set(func(p *settings.Settings) { off := false; p.AutoUpdate = &off })
	a.autoCheck()
	a.set(func(p *settings.Settings) { p.AutoUpdate = nil })
	a.connectionChanged(phone.Connection{Transport: "offline"})
	a.autoCheck()
	if n, _ := f.count(); n != 2 {
		t.Errorf("%d checks, against the setting or offline", n)
	}
}

// st0 makes a check due.
func (u *updates) st0(f *fakeUpdater) {
	f.mu.Lock()
	f.st.CheckedAt = time.Time{}
	f.mu.Unlock()
}

// The phone looks for new versions while Keepin is closed: where Go does, in
// the language shown, as long as the setting lets it.
func TestUpdateNotice(t *testing.T) {
	t.Cleanup(func() { setLang("id") })
	p := &fakePhone{}
	a, tt := startUpdates(t, &fakeUpdater{offer: offer()}, p)
	want := phone.Updates{On: true, URL: "https://raw.githubusercontent.com/fraxzu/keepin/main/updates/android-stable.json",
		Title: "Keepin %s tersedia", Text: "Ketuk untuk melihat dan memperbarui.", Channel: "Pembaruan"}
	until(t, tt, "the job", func() bool { return p.followed() == want })
	a.set(func(p *settings.Settings) { p.Language = "en" })
	want.Title, want.Text, want.Channel = "Keepin %s is available", "Tap to see it and update.", "Updates"
	until(t, tt, "the words in English", func() bool { return p.followed() == want })
	a.set(func(p *settings.Settings) { off := false; p.AutoUpdate = &off })
	want.On = false
	until(t, tt, "no job", func() bool { return p.followed() == want })
	a.set(func(p *settings.Settings) { p.AutoUpdate = nil })
	a.autoCheck()
	settled(t, tt, "Download and install")
	a.sheet.close()
	want.On, want.Told = true, "0.4.1"
	until(t, tt, "the version told", func() bool { return p.followed() == want })
	if got := manifestURL("0.5.0-beta.2"); !strings.HasSuffix(got, "/android-beta.json") {
		t.Errorf("a pre-release follows %s", got)
	}
}

// A version found while Keepin is out of sight is left to the notification, or
// told of on the way back.
func TestUpdateFoundOutOfSight(t *testing.T) {
	p := &fakePhone{}
	a, tt := startUpdates(t, &fakeUpdater{offer: offer()}, p)
	a.left()
	a.autoCheck()
	until(t, tt, "the check", func() bool { return a.updates.state.Peek().Available != nil })
	if a.sheet.open.Peek() || p.followed().Told != "" {
		t.Error("told with nobody looking")
	}
	a.returned()
	until(t, tt, "the update", func() bool { return a.sheet.open.Peek() })
	a.sheet.close()
	until(t, tt, "the version told", func() bool { return p.followed().Told == "0.4.1" })
}

// Back after a failed download the queue comes first, and with a link shared
// to Keepin the link: the update, or the news, waits for the next return.
func TestWelcomeWaits(t *testing.T) {
	for _, news := range []bool{false, true} {
		f := &fakeUpdater{st: update.State{CheckedAt: time.Now(), Available: offer()}}
		a, tt := startUpdates(t, f, &fakePhone{})
		a.sheet.close()
		tt.Frame()
		a.updates.told = ""
		a.set(func(p *settings.Settings) { p.UpdateDismissed = "" })
		want := "Unduh dan pasang"
		if news {
			a.news, want = releasenotes.All()[:1], "Apa yang baru di Keepin "+releasenotes.All()[0].Version
		}
		a.left()
		a.back = wayBack{Failed: "Unduhan gagal: Sintel"}
		a.returned()
		if a.sheet.open.Peek() || a.page.Peek() != pageQueue {
			t.Fatal("a sheet over the downloads that failed")
		}
		a.left()
		a.returned()
		settled(t, tt, want)
		a.share("https://example.invalid/none") // closes it unread
		until(t, tt, "closed", func() bool { return !a.sheet.open.Peek() })
		if a.updates.told != "" || a.prefs.Peek().UpdateDismissed != "" || news != (len(a.news) > 0) {
			t.Fatal("what a link closed counts as seen")
		}
		a.clear()
		a.left()
		a.returned()
		settled(t, tt, want)
	}
}

// Coming back, and a connection that comes back, look for a new version when
// that is due.
func TestCheckOnTheWayBack(t *testing.T) {
	f := &fakeUpdater{}
	a, tt := startUpdates(t, f, &fakePhone{})
	checks := func(want int) {
		t.Helper()
		until(t, tt, "the check", func() bool { n, _ := f.count(); return n == want && a.updates.doing.Peek() == updIdle })
	}
	a.left()
	a.returned()
	checks(1)
	a.updates.st0(f)
	a.connectionChanged(phone.Connection{Transport: "offline"})
	a.connectionChanged(phone.Connection{Transport: "wifi", Validated: true})
	checks(2)
	a.connectionChanged(phone.Connection{Transport: "cellular", Validated: true})
	checks(2)
}

// An update an earlier run found opens at the start, once per version; the
// line on the Download page stays, unless the user turned the checks off.
func TestUpdateFoundEarlier(t *testing.T) {
	f := &fakeUpdater{st: update.State{CheckedAt: time.Now(), Available: offer()}}
	a, tt := startUpdates(t, f, &fakePhone{})
	settled(t, tt, "Unduh dan pasang")
	a.sheet.close()
	settled(t, tt, "Lihat")

	a.updates = newUpdates(f) // the next start
	a.offerUpdate()
	if a.sheet.open.Peek() || !tt.HasText("Keepin 0.4.1 tersedia") {
		t.Error("the update opens twice, or its line is gone")
	}
	click(t, tt, "Keepin 0.4.1 tersedia")
	until(t, tt, "the update from its line", func() bool { return a.sheet.open.Peek() })
	a.sheet.close()
	a.set(func(p *settings.Settings) { off := false; p.AutoUpdate = &off })
	until(t, tt, "no line", func() bool { return a.newer(a.updates.state.Peek(), a.prefs.Peek()) == nil && !tt.HasText("Lihat") })
}

// Someone at work with a link gets a message, and the update another time.
func TestUpdateWhileBusy(t *testing.T) {
	a, tt := startUpdates(t, &fakeUpdater{offer: offer()}, &fakePhone{})
	a.input.Set("https://youtu.be/")
	a.autoCheck()
	until(t, tt, "message", func() bool { return tt.HasText("Keepin 0.4.1 tersedia.") })
	if a.sheet.open.Peek() || a.prefs.Peek().UpdateDismissed != "" {
		t.Error("the update opens over a link, or counts as seen")
	}
	a.input.Set("")
	a.returned()
	until(t, tt, "the update", func() bool { return a.sheet.open.Peek() })
}

// What's New shows once after an update, and again from Settings; a new
// installation has no news.
func TestWhatsNew(t *testing.T) {
	newest := releasenotes.All()[0]
	line := newest.Lines("id")[0]
	start := func(root string) (*app, *ui.Tester) {
		a := newApp(root, &fakeEngine{}, &fakePhone{})
		a.version = newest.Version
		a.updates = newUpdates(&fakeUpdater{})
		a.noteVersion()
		tt := ui.NewTester(a.view, 360, 3200)
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			a.close(ctx)
			tt.Close()
		})
		tt.Frame()
		return a, tt
	}
	root := t.TempDir()
	a, tt := start(root)
	if a.sheet.open.Peek() {
		t.Fatal("news in a new installation")
	}
	a.page.Set(pageSettings)
	tt.Frame()
	click(t, tt, "Apa yang baru")
	settled(t, tt, line)

	a.set(func(p *settings.Settings) { p.SeenVersion = "" }) // a Keepin that kept no record
	a, tt = start(root)
	settled(t, tt, "Apa yang baru di Keepin "+newest.Version)
	settled(t, tt, line)
	click(t, tt, "Tutup")
	until(t, tt, "closed", func() bool { return !a.sheet.open.Peek() })
	if a.prefs.Peek().SeenVersion != newest.Version {
		t.Error("news read count as unread")
	}
	if a, _ = start(root); a.sheet.open.Peek() {
		t.Error("news shown twice")
	}
}

// The notification leads to the update, once Go checked it, though that is not
// due; or to what the check came to.
func TestUpdateNoticeTapped(t *testing.T) {
	f := &fakeUpdater{offer: offer(), st: update.State{CheckedAt: time.Now()}}
	a, tt := startUpdates(t, f, &fakePhone{})
	a.updateTapped()
	settled(t, tt, "Keepin 0.4.1 tersedia")
	if n, m := f.count(); n != 1 || m != 0 {
		t.Errorf("%d checks, %d downloads", n, m)
	}
	a.sheet.close()

	f = &fakeUpdater{}
	a, tt = startUpdates(t, f, &fakePhone{})
	a.checkUpdate(false)
	a.updateTapped() // while Keepin checks by itself
	until(t, tt, "nothing newer", func() bool { return tt.HasText("Keepin sudah versi terbaru.") })
	if n, _ := f.count(); n != 1 {
		t.Errorf("%d checks at once", n)
	}

	f = &fakeUpdater{err: errors.New("bad signature")}
	a, tt = startUpdates(t, f, &fakePhone{})
	a.updateTapped()
	until(t, tt, "refusal", func() bool { return tt.HasText("Pembaruan terakhir ditolak") && tt.HasText("Coba lagi") })
	if a.updates.told != "" {
		t.Error("a version nobody saw counts as told")
	}
}

// The phone is asked once for its decoders, again only if it did not answer,
// and is taken to play all until it does.
func TestDecoders(t *testing.T) {
	asked, fail := 0, true
	d := &decoders{phone: &fakePhone{decoders: func() (phone.Decoders, error) {
		if asked++; fail {
			return phone.Decoders{}, errors.New("no answer")
		}
		return phone.Decoders{H265: true}, nil
	}}}
	if got := d.get(); !got.AV1 || !got.H265 {
		t.Errorf("without an answer: %+v", got)
	}
	fail = false
	for range 3 {
		if got := d.get(); got.AV1 || !got.H265 {
			t.Errorf("decoders %+v", got)
		}
	}
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
}

// A video that not every device plays says so, and is not chosen for a phone
// without its decoder, also on the way back from audio.
func TestDecoderNote(t *testing.T) {
	e := &fakeEngine{look: func(context.Context) (*engine.Lookup, error) {
		r := video()
		o := r.Options[0]
		o.ID, o.Class, o.Width, o.Height, o.VideoCodec, o.NoDecoder = "av1", 1080, 1920, 1080, "av01.0.08M.08", true
		r.Options = append([]planner.Option{o}, r.Options...)
		return r, nil
	}}
	a, tt := start(t, t.TempDir(), e, &fakePhone{})
	a.set(func(p *settings.Settings) { p.Quality = string(planner.PrefM4A) })
	a.input.Set(watch)
	click(t, tt, "Cari")
	until(t, tt, "options", func() bool { return tt.HasText("Pilih format") })
	click(t, tt, "Video")
	const note = "HP ini mungkin tidak bisa memutar video AV1."
	if a.selected.Peek() != 1 || tt.HasExactText(note) {
		t.Fatalf("chosen %d, note %v", a.selected.Peek(), tt.HasExactText(note))
	}
	r := a.lookup.Peek()
	click(t, tt, optionLabel(r.Options[0]))
	until(t, tt, "note", func() bool { return tt.HasExactText(note) })
	o := r.Options[0]
	o.NoDecoder = false
	if got := optionNote(o); got != "Video AV1 belum tentu diputar di semua perangkat." {
		t.Errorf("%q", got)
	}
	if got := optionNote(r.Options[1]) + optionNote(r.Options[2]); got != "" {
		t.Errorf("H.264 or audio: %q", got)
	}
}

// Settings says what a check came to, and offers no channel.
func TestUpdateFailure(t *testing.T) {
	f := &fakeUpdater{err: errors.New("bad signature")}
	a, tt := startUpdates(t, f, &fakePhone{})
	a.page.Set(pageSettings)
	tt.Frame()
	click(t, tt, "Pembaruan aplikasi")
	until(t, tt, "refusal", func() bool {
		return tt.HasText("Pembaruan terakhir ditolak: tidak lolos verifikasi. Versi ini tetap dipakai.")
	})
	a.updates.state.Set(update.State{FailedAt: time.Now(), Failure: "none"})
	until(t, tt, "no release", func() bool { return tt.HasText("Belum ada rilis yang diterbitkan. Versi ini tetap dipakai.") })
	for _, gone := range []string{"Kanal pembaruan", "Stabil", "Beta"} {
		if tt.HasText(gone) {
			t.Errorf("Settings still says %q", gone)
		}
	}
}

// A build without keys, as every one so far, asks nothing.
func TestNoUpdateChannel(t *testing.T) {
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), &fakeEngine{}, p)
	a.updates = newUpdates(newUpdater(t.TempDir(), "0.4.0"))
	a.autoCheck()
	if a.updates.On() || a.updates.doing.Peek() != updIdle {
		t.Error("a build without keys checks")
	}
	a.page.Set(pageSettings)
	tt.Frame()
	click(t, tt, "Pembaruan aplikasi")
	if len(p.opened) != 1 || p.opened[0] != releases {
		t.Errorf("opened %v", p.opened)
	}
}

// MP3 says it is converted, and how far that is.
func TestMP3(t *testing.T) {
	step := make(chan struct{})
	e := &fakeEngine{
		look: func(context.Context) (*engine.Lookup, error) {
			r := video()
			o := r.Options[1]
			o.ID, o.Container, o.AudioCodec = "a-mp3", planner.MP3, "mp3"
			r.Options = append(r.Options, o)
			return r, nil
		},
		run: func(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
			progress(engine.Progress{Stage: engine.StageConverting, Done: 45_000_000, Total: 180_000_000})
			<-step
			return nil, errors.New("end")
		},
	}
	defer close(step)
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), e, p)
	a.set(func(p *settings.Settings) { p.Quality = string(planner.PrefMP3) })
	a.input.Set(watch)
	click(t, tt, "Cari")
	until(t, tt, "options", func() bool { return tt.HasText("Pilih format") })
	if a.selected.Peek() != 2 {
		t.Errorf("chosen %d", a.selected.Peek())
	}
	found := false
	for _, s := range tt.Texts() {
		found = found || strings.HasPrefix(s, "Dikonversi di HP ini setelah diunduh.")
	}
	if !found {
		t.Errorf("no word of the conversion: %q", tt.Texts())
	}
	click(t, tt, "Unduh audio")
	until(t, tt, "conversion", func() bool { return tt.HasText("Mengonversi ke MP3 25%") })
	a.page.Set(pageQueue)
	until(t, tt, "percent", func() bool { return tt.HasText("25%") && tt.HasText("Mengonversi") && !tt.HasText("Perlu tindakan") })
	if w := workOf([]jobs.Job{a.queue.Snapshot()[0]}); w == nil || w.Percent != 25 {
		t.Errorf("notification %+v", w)
	}
}
