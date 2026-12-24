package ui

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
)

// pickLanguage chooses a language in the choice named label.
func (h *harness) pickLanguage(label, name string) {
	h.t.Helper()
	if err := h.tt.Click(label); err != nil {
		h.t.Fatal(err)
	}
	h.until(name, func() bool { _, ok := h.tt.AccessByRole(ui.RoleListItem, name); return ok })
	if err := h.tt.Click(name); err != nil {
		h.t.Fatal(err)
	}
}

// Every language is offered in Settings under its own name, in order, and
// shows at once in all that is on the screen; the choice is kept. A text a
// language lacks reads in English.
func TestLanguageChoice(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Bahasa") })
	if a, ok := h.tt.AccessByRole(ui.RolePopUpButton, "Bahasa"); !ok || a.Value != "Bahasa Indonesia" {
		t.Fatalf("the choice reads %+v, %v", a, ok)
	}
	label := "Bahasa"
	for _, l := range append(i18n.Languages()[1:], i18n.Languages()[0]) {
		h.pickLanguage(label, l.Name)
		label = i18n.T(l.Lang, "settings.language")
		h.until(l.Name, func() bool {
			return h.tt.HasExactText(i18n.T(l.Lang, "nav.queue")) && h.tt.HasExactText(i18n.T(l.Lang, "settings.theme.dark")) &&
				h.tt.HasExactText(i18n.T(l.Lang, "settings.active"))
		})
		if got := h.app.m.d.Settings.Current().Language; got != string(l.Lang) {
			t.Errorf("%s: saved as %q", l.Name, got)
		}
		if a, ok := h.tt.AccessByRole(ui.RolePopUpButton, label); !ok || a.Value != l.Name {
			t.Errorf("%s: the choice reads %+v, %v", l.Name, a, ok)
		}
	}
	// The question at closing follows too, its buttons included.
	h.pickLanguage(label, "English")
	h.app.AskClose()
	h.until("question", func() bool { return h.tt.HasText("Stay here") && !h.tt.HasText("Tetap di sini") })
}

// The choice works with the keyboard alone, here on the first start's
// screen: opened, moved in and taken, the focus back on it.
func TestLanguageChoiceByKeyboard(t *testing.T) {
	h, _ := newOnboardHarness(t, "id", nil)
	h.until("set-up", func() bool { return h.tt.HasText("Siapkan Keepin untuk mengunduh") })
	if err := h.tt.Focus("Bahasa"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyEnter)
	h.until("Spanish", func() bool { return h.app.m.lang.Peek() == i18n.ES && h.tt.Focused("Idioma") })
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Key(0, ui.KeyEnd)
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()
	if h.app.m.lang.Peek() != i18n.ES {
		t.Error("Escape chose a language")
	}
}

// Pictures of each language; KEEPIN_SHOTS names the folder.
func TestLanguageShots(t *testing.T) {
	if os.Getenv("KEEPIN_SHOTS") == "" {
		t.Skip("set KEEPIN_SHOTS to a folder")
	}
	for _, l := range i18n.Languages() {
		st := settings.Defaults()
		st.Language = string(l.Lang)
		h := newHarness(t, 960, 680, false, st)
		h.tt.SetScale(1.5)
		h.jobs.set(queueFixture())
		h.shot("bahasa-" + st.Language + "-unduh")
		h.tt.Key(ui.Cmd, ui.KeyComma)
		h.tt.Frame()
		if err := h.tt.Click(i18n.T(l.Lang, "settings.language")); err != nil {
			t.Fatal(err)
		}
		h.shot("bahasa-" + st.Language + "-pengaturan")
		n := newHarness(t, 560, 520, true, st)
		n.tt.SetScale(1.5)
		n.shot("bahasa-" + st.Language + "-sempit")
		// The queue and history of each layout, where the buttons are tight.
		for _, layout := range layoutOrder {
			st.Layout = layout
			q := newP4Harness(t, p4Opts{jobs: picJobs(), hist: p4History(), pics: somePictures(), st: st})
			q.tt.Key(ui.Cmd, ui.KeyJ)
			q.settle()
			q.shot("bahasa-" + st.Language + "-antrean-" + layout)
			q.tt.Key(ui.Cmd, ui.KeyH)
			q.settle()
			q.shot("bahasa-" + st.Language + "-riwayat-" + layout)
		}
	}
}
