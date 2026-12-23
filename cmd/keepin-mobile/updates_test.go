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
	channel   string
	hold      chan struct{}
}

func (f *fakeUpdater) On() bool { return !f.off }
func (f *fakeUpdater) Channel() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channel
}
func (f *fakeUpdater) SetChannel(ch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channel, f.st = ch, update.State{Channel: ch}
	return nil
}
func (f *fakeUpdater) State() update.State { f.mu.Lock(); defer f.mu.Unlock(); return f.st }
func (f *fakeUpdater) Due() bool           { return f.State().CheckedAt.IsZero() }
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

func startUpdates(t *testing.T, f *fakeUpdater, p *fakePhone) (*app, *ui.Tester) {
	a := newApp(t.TempDir(), &fakeEngine{}, p)
	a.version = "0.4.0"
	if f.channel == "" {
		f.channel = update.ChannelStable
	}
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

// By itself, Keepin checks when due and allowed, and says it once.
func TestAutomaticCheck(t *testing.T) {
	f := &fakeUpdater{offer: offer()}
	a, tt := startUpdates(t, f, &fakePhone{})
	a.autoCheck()
	until(t, tt, "message", func() bool { return tt.HasText("Keepin 0.4.1 tersedia.") })
	a.autoCheck() // not due
	a.updates.st0(f)
	a.autoCheck() // due again: the user knows
	until(t, tt, "second check", func() bool { n, _ := f.count(); return n == 2 && a.updates.doing.Peek() == updIdle })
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

func TestUpdateChannelAndFailure(t *testing.T) {
	f := &fakeUpdater{err: errors.New("bad signature")}
	a, tt := startUpdates(t, f, &fakePhone{})
	a.page.Set(pageSettings)
	tt.Frame()
	click(t, tt, "Beta")
	until(t, tt, "refusal", func() bool {
		return tt.HasText("Pembaruan terakhir ditolak: tidak lolos verifikasi. Versi ini tetap dipakai.")
	})
	if a.prefs.Peek().UpdateChannel != update.ChannelBeta || f.Channel() != update.ChannelBeta {
		t.Errorf("channel %q saved, %q followed", a.prefs.Peek().UpdateChannel, f.Channel())
	}
}

// A build without keys, as every one so far, asks nothing.
func TestNoUpdateChannel(t *testing.T) {
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), &fakeEngine{}, p)
	a.updates = newUpdates(newUpdater(t.TempDir(), "0.4.0", ""))
	a.autoCheck()
	if a.updates.On() || a.updates.doing.Peek() != updIdle {
		t.Error("a build without keys checks")
	}
	a.page.Set(pageSettings)
	tt.Frame()
	if tt.HasText("Kanal pembaruan") {
		t.Error("a channel is offered")
	}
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
