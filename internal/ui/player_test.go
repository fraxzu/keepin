package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
)

// fakePlayback is a player whose clock the test turns.
type fakePlayback struct {
	playing, muted *ui.Signal[bool]
	at             *ui.Signal[time.Duration]
	err            *ui.Signal[error]
	closed         int
}

func newFakePlayback() *fakePlayback {
	return &fakePlayback{playing: ui.NewSignal(false), muted: ui.NewSignal(false), at: ui.NewSignal(time.Duration(0)), err: ui.NewSignalFunc[error](nil, nil)}
}

func (f *fakePlayback) Picture()                { ui.Box().Style(fill) }
func (f *fakePlayback) Ready() bool             { return true }
func (f *fakePlayback) IsPlaying() bool         { return f.playing.Get() }
func (f *fakePlayback) Ended() bool             { return false }
func (f *fakePlayback) Err() error              { return f.err.Get() }
func (f *fakePlayback) Position() time.Duration { return f.at.Get() }
func (f *fakePlayback) Duration() time.Duration { return 90 * time.Second }
func (f *fakePlayback) Play()                   { f.playing.Set(true) }
func (f *fakePlayback) Pause()                  { f.playing.Set(false) }
func (f *fakePlayback) Seek(d time.Duration)    { f.at.Set(d) }
func (f *fakePlayback) Muted() bool             { return f.muted.Get() }
func (f *fakePlayback) SetMuted(on bool)        { f.muted.Set(on) }
func (f *fakePlayback) Close()                  { f.closed++ }

// A saved video plays in the preview: pause, seek, sound, the whole window
// and back; it stops with the preview, and the screen may sleep again.
func TestSavedVideoPlaysInThePreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		f := newFakePlayback()
		var opened, other []string
		var awake, full []bool
		h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), dark: dark, play: func(p string) error { other = append(other, p); return nil }, edit: func(d *Deps) {
			d.Playback = func(p string) (Playback, error) { opened = append(opened, p); return f, nil }
			d.Awake = func(on bool) { awake = append(awake, on) }
			d.FullScreen = func(on bool) { full = append(full, on) }
		}})
		h.goQueue()
		h.tt.Click("Pratinjau Kelas keramik.mp4")
		h.until("preview", func() bool { return h.has("Putar") })
		h.settle()
		h.shot("73-pemutar-siap")
		if err := h.tt.Click("Putar"); err != nil {
			t.Fatal(err)
		}
		h.until("playing", func() bool { return h.has("Jeda") && h.tt.HasText("00:00 / 01:30") })
		if len(opened) != 1 || opened[0] != `C:\x\Kelas keramik.mp4` {
			t.Fatal("opened", opened)
		}
		f.at.Set(42 * time.Second)
		h.until("the clock", func() bool { return h.tt.HasText("00:42 / 01:30") })
		h.shot("74-pemutar-main")
		h.tt.Click("Matikan suara")
		if !f.muted.Peek() || !h.has("Nyalakan suara") {
			t.Error("the sound stays on")
		}
		h.tt.Click("Layar penuh")
		h.until("whole window", func() bool { return h.has("Keluar dari layar penuh") })
		h.shot("75-pemutar-penuh")
		h.tt.Key(0, ui.KeyEscape)
		h.until("back in the preview", func() bool { return h.has("Layar penuh") && h.has("Tutup") })
		if f.closed != 0 || !f.playing.Peek() {
			t.Error("leaving the whole window stopped the video")
		}
		if got := len(full); got < 2 || full[got-1] || !full[0] {
			t.Error("full screen:", full)
		}
		// Another app plays it alone.
		h.tt.Click("Buka di aplikasi lain")
		if len(other) != 1 || f.playing.Peek() {
			t.Error("both play:", other)
		}
		f.playing.Set(true)
		h.tt.Frame()
		h.tt.Click("Tutup")
		h.until("closed", func() bool { return !h.has("Tutup") })
		if f.closed != 1 || awake[len(awake)-1] {
			t.Error("closed", f.closed, "awake", awake)
		}
	}
}

func TestUnplayableVideoSaysSo(t *testing.T) {
	f := newFakePlayback()
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), play: func(string) error { return nil }, edit: func(d *Deps) {
		d.Playback = func(string) (Playback, error) { return f, nil }
	}})
	h.goQueue()
	h.tt.Click("Pratinjau Kelas keramik.mp4")
	h.until("preview", func() bool { return h.has("Putar") })
	h.tt.Click("Putar")
	f.err.Set(errors.New("0xc00d5212"))
	h.until("why", func() bool {
		return strings.Contains(strings.Join(h.tt.Texts(), "\n"), "Windows tidak bisa memutar file ini")
	})
}

// A found video that streams can be watched before it is saved.
func TestWatchBeforeSaving(t *testing.T) {
	f := newFakePlayback()
	var asked string
	gate := make(chan error, 1)
	h := newP4Harness(t, p4Opts{st: settings.Defaults(), edit: func(d *Deps) {
		d.Stream = func(ctx context.Context, address string) (func() (Playback, error), error) {
			asked = address
			select {
			case err := <-gate:
				return func() (Playback, error) { return f, nil }, err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}})
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("YouTube · 10:35 · Blender") })
	if h.has("Putar") {
		t.Fatal("offers to play a source of separate files")
	}
	h.tt.Click("Hapus")
	watch := bunny()
	watch.Watch = "https://manifest.googlevideo.com/x"
	h.looker.mu.Lock()
	h.looker.media = watch
	h.looker.mu.Unlock()
	h.search(bunnyURL)
	h.until("a way to play", func() bool { return h.has("Putar") })
	h.tt.Click("Putar")
	h.until("preparing", func() bool { return h.has("Menyiapkan video") })
	gate <- nil
	h.until("playing", func() bool { return h.has("Jeda") })
	if asked != watch.Watch || !f.playing.Peek() {
		t.Error("asked", asked)
	}
	h.tt.Click("Tutup")
	h.until("closed", func() bool { return f.closed == 1 && !h.has("Tutup") })
	// Closed while it is being readied, nothing starts later.
	f.playing.Set(false)
	h.tt.Click("Putar")
	h.until("preparing", func() bool { return h.has("Menyiapkan video") })
	h.tt.Click("Tutup")
	h.until("closed", func() bool { return !h.has("Tutup") })
	h.settle()
	if f.playing.Peek() || h.tt.HasText("Video ini tidak bisa diputar langsung. Unduh dulu untuk menontonnya.") {
		t.Error("a closed video plays or complains")
	}
	h.tt.Click("Putar")
	gate <- errors.New("refused")
	h.until("why not", func() bool { return h.has("Video ini tidak bisa diputar langsung. Unduh dulu untuk menontonnya.") })
}

func bunny() *platform.Media {
	return &platform.Media{Platform: "youtube", ID: "aqz-KE-bpKQ", Title: "Big Buck Bunny", Author: "Blender", Duration: 634 * time.Second, PageURL: bunnyURL}
}

// Space on a button of the bar presses that button, not the video.
func TestPlayerButtonsTakeSpace(t *testing.T) {
	f := newFakePlayback()
	f.Play()
	word := func(w string) func() string { return func() string { return w } }
	fulls := 0
	tt := ui.NewTester(func() {
		PlayerStage(f, PlayerWords{Play: word("play"), Pause: word("pause"), Position: word("position"), Mute: word("mute"), Unmute: word("unmute"),
			Full: word("full"), Small: word("small")}, false, false, func() { fulls++ })
	}, 600, 400)
	defer tt.Close()
	tt.Frame()
	seen := map[string]bool{}
	for range 6 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		muted, playing, was := f.muted.Peek(), f.playing.Peek(), fulls
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		switch {
		case f.muted.Peek() != muted:
			seen["mute"] = true
			if f.playing.Peek() != playing {
				t.Error("Space on Mute paused the video too")
			}
		case fulls != was:
			seen["full"] = true
			if f.playing.Peek() != playing {
				t.Error("Space on Full screen paused the video too")
			}
		}
	}
	if !seen["mute"] || !seen["full"] {
		t.Errorf("Space never reached the buttons: %v", seen)
	}
}
