package ui

import (
	"errors"
	"image"
	"image/color"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/settings"
)

// The colors that follow the video's picture.

func flat(c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := range 90 {
		for x := range 160 {
			img.Set(x, y, c)
		}
	}
	return pictures.Encode(img)
}

var (
	bluePic  = flat(color.RGBA{30, 60, 220, 255})
	redPic   = flat(color.RGBA{220, 30, 30, 255})
	greenPic = flat(color.RGBA{40, 160, 60, 255})
	grayPic  = flat(color.RGBA{120, 120, 120, 255})
)

const blueTint, redTint, greenTint = "hue:270", "hue:30", "hue:150"

// shows waits for the window to be in the colors of tint.
func (h *harness) shows(tint string) {
	h.t.Helper()
	h.until("the colors of "+tint, func() bool {
		now := h.app.m.ctx.Theme()
		want := Theme(tint, now.Dark)
		return now.Accent == want.Accent && keyOf(now) == keyOf(want)
	})
}

func following() settings.Settings {
	st := settings.Defaults()
	st.Tint, st.FollowPicture = settings.TintForest, true
	return st
}

func TestHuesAreTold(t *testing.T) {
	if len(hues) != 24 {
		t.Fatalf("%d hues", len(hues))
	}
	for h := 0; h < 360; h += pictures.HueStep {
		name := hueTint(h)
		if _, ok := hues[name]; !ok || Theme(name, true).Accent == Theme("", true).Accent {
			t.Errorf("no colors for %s", name)
		}
		if _, _, fill := FieldColors(name, true); fill != hues[name].surface[1] {
			t.Errorf("%s: Android's field has another fill", name)
		}
		// Never saved, never offered.
		if (settings.Settings{Tint: name}).Normalize().Tint != settings.TintKeepin || slices.Contains(settings.Tints(), name) {
			t.Errorf("%s passes for a tint of the settings", name)
		}
	}
}

// The found video's picture comes first, then that of the running job, then
// the chosen tint; a gray one leaves the chosen tint.
func TestColorsFollowThePicture(t *testing.T) {
	pics := &fakePictures{data: map[string][]byte{"b2": redPic, "d4": greenPic}}
	h := newP4Harness(t, p4Opts{pics: pics, st: following()})
	h.shows(settings.TintForest)

	js := picJobs() // b2 runs; d4 waits its turn
	h.jobs.set(js)
	h.shows(redTint)

	h.looker.setPic(bluePic)
	h.search(bunnyURL)
	h.shows(blueTint)
	h.app.m.clear()
	h.shows(redTint)

	h.looker.setPic(grayPic)
	h.search(bunnyURL)
	h.shows(settings.TintForest)
	h.app.m.clear()
	h.shows(redTint)

	// Several links pasted take the found video's place.
	h.looker.setPic(bluePic)
	h.search(bunnyURL)
	h.shows(blueTint)
	h.app.m.onPaste(bunnyURL + "\nhttps://vt.tiktok.com/ZSabc/")
	h.shows(redTint)

	// The next one runs, and then none does.
	js = picJobs()
	js[1].State, js[3].State = jobs.Done, jobs.Downloading
	h.jobs.set(js)
	h.shows(greenTint)
	js = picJobs()
	js[1].State = jobs.Paused
	h.jobs.set(js)
	h.shows(settings.TintForest)
}

// A job's picture may come after it began, and its numbers do not have it
// read again.
func TestLatePictureOfTheRunningJob(t *testing.T) {
	pics := &fakePictures{data: map[string][]byte{}}
	h := newP4Harness(t, p4Opts{pics: pics, jobs: picJobs(), st: following()})
	h.settle()
	h.shows(settings.TintForest)
	pics.add("b2", redPic)
	h.shows(redTint)
	reads := pics.readsOf("b2")
	for n := range 20 {
		js := picJobs()
		js[1].Done += int64(n) * 1e6
		h.jobs.set(js)
		h.tt.Frame()
	}
	if now := pics.readsOf("b2"); now > reads {
		t.Errorf("read %d times more as the numbers changed", now-reads)
	}
	h.shows(redTint)
	h.jobs.set(picJobs()[2:])
	h.shows(settings.TintForest)
	if n := len(h.app.m.jobTints.of); n != 0 {
		t.Errorf("%d jobs remembered after they left", n)
	}
}

func TestFollowSwitch(t *testing.T) {
	const label = "Ikuti gambar video"
	pics := &fakePictures{data: map[string][]byte{"b2": redPic}}
	h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: pics, w: 960, h: 1200})
	h.looker.setPic(bluePic)
	h.search(bunnyURL)
	h.until("picture", func() bool { return h.app.m.thumb.Peek() != nil })
	h.settle()
	h.shows(settings.TintKeepin) // off: nothing changes
	if n := pics.readsOf("b2"); n > 0 {
		t.Errorf("off, a picture was read %d times for its color", n)
	}

	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.has(label) })
	if err := h.reach(label); err != nil {
		t.Fatal(err)
	}
	h.shows(blueTint)
	raw, err := os.ReadFile(h.store.Path)
	if err != nil || !strings.Contains(string(raw), `"followPicture": true`) || strings.Contains(string(raw), "hue:") {
		t.Fatalf("saved %s, %v", raw, err)
	}
	st, err := h.store.Load()
	if err != nil || !st.FollowPicture || st.Tint != settings.TintKeepin {
		t.Fatalf("saved %+v, %v", st, err)
	}
	h.shot("follow-settings-blue")

	// Read again at the next start.
	next := newP4Harness(t, p4Opts{jobs: picJobs(), pics: pics, st: st})
	next.shows(redTint)

	// What could not be saved goes back.
	h.store.Replace = func(string, string) error { return errors.New("disk full") }
	if err := h.reach(label); err != nil {
		t.Fatal(err)
	}
	h.until("the failure", func() bool { return h.app.m.saveErr.Peek() != "" })
	if !h.app.m.follow.Peek() {
		t.Error("off, though that was not saved")
	}
	h.shows(blueTint)
	h.store.Replace = nil
	if err := h.reach(label); err != nil {
		t.Fatal(err)
	}
	h.shows(settings.TintKeepin)
	if st, err := h.store.Load(); err != nil || st.FollowPicture {
		t.Fatalf("saved %+v, %v", st, err)
	}
}

// Pictures of the window in the colors of a video; KEEPIN_SHOTS names the
// folder.
func TestFollowShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	for name, pic := range map[string][]byte{"blue": bluePic, "red": redPic, "green": greenPic,
		"purple": flat(color.RGBA{150, 60, 200, 255}), "yellow": flat(color.RGBA{230, 200, 40, 255})} {
		for _, dark := range []bool{false, true} {
			st := following()
			st.Theme = map[bool]string{false: settings.ThemeLight, true: settings.ThemeDark}[dark]
			h := newP4Harness(t, p4Opts{jobs: picJobs(), pics: somePictures(), st: st, w: 960, h: 760})
			h.looker.setPic(pic)
			h.search(bunnyURL)
			h.until("picture", func() bool { return h.app.m.thumb.Peek() != nil })
			h.settle()
			h.shot("follow-" + name + "-" + st.Theme)
		}
	}
}
