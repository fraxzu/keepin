package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
)

type told struct {
	notes   []string
	bar     []string
	focused bool
}

func (o *told) edit(d *Deps) {
	d.Notify = func(title, body, key string) { o.notes = append(o.notes, title+" | "+body+" | "+key) }
	d.Focused = func() bool { return o.focused }
	d.Progress = func(on bool, v float64) { o.bar = append(o.bar, fmt.Sprintf("%v %.2f", on, v)) }
}

func withKey(id int, title string, st jobs.State) jobs.Job {
	j := p4Job(id, title, st)
	j.Key = fmt.Sprintf("a%d", id)
	return j
}

// step hands the interface a new state of the queue and waits for it.
func (h *harness) step(js ...jobs.Job) {
	h.jobs.set(js)
	h.settle()
}

func TestEndOfTheQueueIsToldOnce(t *testing.T) {
	o := &told{}
	h := newP4Harness(t, p4Opts{edit: o.edit})
	a, b := withKey(1, "Satu", jobs.Downloading), withKey(2, "Dua", jobs.Downloading)
	h.step(a, b)
	a.State = jobs.Done
	h.step(a, b)
	if len(o.notes) != 0 {
		t.Fatalf("told while the queue still runs: %v", o.notes)
	}
	b.State, b.Err = jobs.Failed, apperr.Offline
	h.step(a, b)
	h.step(a, b)
	if want := []string{"Antrean Keepin | 1 selesai · 1 gagal | "}; !slices.Equal(o.notes, want) {
		t.Fatalf("told %q, want %q", o.notes, want)
	}
	// One job: its own name and picture.
	c := withKey(3, "Tiga", jobs.Downloading)
	h.step(a, b, c)
	c.State = jobs.Done
	h.step(a, b, c)
	if got := o.notes[len(o.notes)-1]; got != "Unduhan selesai | Tiga.mp4 | a3" {
		t.Fatalf("told %q", got)
	}
}

func TestNotToldWhileInUseOrTurnedOff(t *testing.T) {
	off := false
	for name, set := range map[string]func(*told, *settings.Settings){
		"in use": func(o *told, _ *settings.Settings) { o.focused = true },
		"off":    func(_ *told, st *settings.Settings) { st.Notify = &off },
	} {
		o, st := &told{}, settings.Defaults()
		set(o, &st)
		h := newP4Harness(t, p4Opts{edit: o.edit, st: st})
		a := withKey(1, "Satu", jobs.Downloading)
		h.step(a)
		a.State = jobs.Done
		h.step(a)
		if len(o.notes) != 0 {
			t.Errorf("%s: told %q", name, o.notes)
		}
		// Not told later either, once the window is left.
		o.focused = false
		h.step(a)
		if len(o.notes) != 0 {
			t.Errorf("%s: told late %q", name, o.notes)
		}
	}
}

func TestTaskbarShowsTheRunningDownloads(t *testing.T) {
	o := &told{}
	h := newP4Harness(t, p4Opts{edit: o.edit})
	a, b := withKey(1, "Satu", jobs.Looking), withKey(2, "Dua", jobs.Downloading)
	h.step(a)
	a.State, a.Done, a.Total = jobs.Downloading, 10, 100
	b.Done, b.Total = 90, 300
	h.step(a, b)
	h.step(a, b)
	a.State, b.State = jobs.Paused, jobs.Done
	h.step(a, b)
	if want := []string{"true -0.01", "true 0.25", "false -0.01"}; !slices.Equal(o.bar, want) {
		t.Fatalf("taskbar %q, want %q", o.bar, want)
	}
}

func TestQueueActionsShowWhenUseful(t *testing.T) {
	o := &told{}
	h := newP4Harness(t, p4Opts{jobs: []jobs.Job{withKey(1, "Satu", jobs.Paused)}, edit: o.edit})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.settle()
	for _, n := range []string{"Jeda semua", "Lanjutkan semua", "Bersihkan yang selesai"} {
		if h.tt.HasText(n) {
			t.Errorf("%s shows for one paused job", n)
		}
	}
	h.step(withKey(1, "Satu", jobs.Paused), withKey(2, "Dua", jobs.Paused), withKey(3, "Tiga", jobs.Waiting), withKey(4, "Empat", jobs.Waiting), withKey(5, "Lima", jobs.Done))
	h.shot("76-antrean-semua")
	for n, call := range map[string]string{"Jeda semua": "pauseall 0", "Lanjutkan semua": "resumepaused 0", "Bersihkan yang selesai": "clearfinished 0"} {
		if err := h.tt.Click(n); err != nil {
			t.Fatal(err)
		}
		h.waitCall(call)
	}
}

// A translation no native speaker read yet asks for corrections.
func TestDraftLanguageAsksForCorrections(t *testing.T) {
	var opened string
	st := settings.Defaults()
	st.Language = "es"
	h := newP4Harness(t, p4Opts{st: st, w: 960, h: 900, edit: func(d *Deps) {
		(&told{}).edit(d)
		d.OpenURL = func(u string) error { opened = u; return nil }
	}})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("the note", func() bool { return h.tt.HasText("Cuéntanos") })
	h.shot("77-terjemahan")
	if err := h.tt.Click("Cuéntanos"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(opened, "https://github.com/fraxzu/keepin/issues/new?") {
		t.Fatalf("opened %q", opened)
	}
	st.Language = "en"
	h = newP4Harness(t, p4Opts{st: st, w: 960, h: 900, edit: func(d *Deps) { d.OpenURL = func(string) error { return nil } }})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Jobs at once") })
	if h.tt.HasText("Tell us") {
		t.Error("English asks for corrections")
	}
}

func TestNotifySwitchSaves(t *testing.T) {
	h := newP4Harness(t, p4Opts{w: 960, h: 900, edit: (&told{}).edit})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.has("Beri tahu saat selesai") })
	if err := h.tt.Click("Beri tahu saat selesai"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if st, err := h.store.Load(); err != nil || st.Notifies() {
		t.Fatalf("saved %v, %v", st.Notify, err)
	}
}

func TestAJobRetriedIsCountedOnce(t *testing.T) {
	o := &told{}
	h := newP4Harness(t, p4Opts{edit: o.edit})
	a, b := withKey(1, "Satu", jobs.Downloading), withKey(2, "Dua", jobs.Downloading)
	h.step(a, b)
	for range 2 {
		b.State = jobs.Downloading
		h.step(a, b)
		b.State, b.Err = jobs.Failed, apperr.Offline
		h.step(a, b)
	}
	a.State = jobs.Done
	h.step(a, b)
	if want := []string{"Antrean Keepin | 1 selesai · 1 gagal | "}; !slices.Equal(o.notes, want) {
		t.Fatalf("told %q, want %q", o.notes, want)
	}
}

// A component Keepin installs by itself asks nothing of the user; one whose
// install fails leaves the queue at rest, which is told then.
func TestToldOnceAnInstallFails(t *testing.T) {
	o, comps := &told{}, newFakeComps(t)
	comps.set(components.FFmpeg, func(s *components.Status) { s.Decision = components.Granted })
	h := newP4Harness(t, p4Opts{edit: func(d *Deps) { o.edit(d); d.Components = comps }})
	a := withKey(1, "Satu", jobs.Looking)
	h.step(a)
	a.State, a.Tool = jobs.WaitingTool, string(components.FFmpeg)
	h.step(a)
	if len(o.notes) != 0 {
		t.Fatalf("told while Keepin starts the install: %q", o.notes)
	}
	comps.set(components.FFmpeg, func(s *components.Status) { s.Phase = components.Fetching })
	h.settle()
	h.step(a)
	if len(o.notes) != 0 {
		t.Fatalf("told while it installs: %q", o.notes)
	}
	comps.set(components.FFmpeg, func(s *components.Status) {
		s.Phase, s.Err = components.Absent, apperr.New(apperr.Offline, "no network")
	})
	h.settle()
	if want := []string{"Unduhan menunggu Anda | Satu.mp4 | a1"}; !slices.Equal(o.notes, want) {
		t.Fatalf("told %q, want %q", o.notes, want)
	}
}

func TestNotifySavedClearsTheOldFailure(t *testing.T) {
	h := newP4Harness(t, p4Opts{edit: (&told{}).edit})
	h.app.m.saveErr.Set("gagal")
	h.app.m.setNotify(false)
	if got := h.app.m.saveErr.Peek(); got != "" {
		t.Fatalf("still says %q", got)
	}
}
