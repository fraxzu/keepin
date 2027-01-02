package ui

import (
	"testing"

	s "github.com/egoist/mygo/style"

	"keepin.my.id/desktop/internal/settings"
)

// The pointer is a hand over what can be clicked, and an arrow over text.
func TestPointerOverControls(t *testing.T) {
	h := newHarness(t, 960, 680, false, settings.Defaults())
	h.tt.Frame()
	over := func(name string, want s.CursorShape) {
		t.Helper()
		if err := h.tt.Hover(name); err != nil {
			t.Fatal(err)
		}
		if got := h.tt.Cursor(); got != want {
			t.Errorf("pointer over %q = %v, want %v", name, got, want)
		}
	}
	for _, name := range []string{"Antrean", "Riwayat", "Pengaturan", "Tempel"} {
		over(name, s.CursorPointer)
	}
	over("Unduh dari tautan", s.CursorDefault)

	if err := h.tt.Click("Pengaturan"); err != nil {
		t.Fatal(err)
	}
	h.tt.Frame()
	for _, name := range []string{"Terang", "Gelap"} {
		over(name, s.CursorPointer)
	}
}
