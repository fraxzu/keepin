package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	st := &Store{Path: filepath.Join(t.TempDir(), "Keepin", "settings.json")}
	s, err := st.Load()
	if err != nil || s != Defaults() {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	if s.Quality != "1080" || s.MaxActive != 2 || s.Language != "id" || s.Theme != ThemeSystem {
		t.Fatalf("defaults = %+v", s)
	}
}

func TestSaveAndReload(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "Keepin", "settings.json")}
	want := Settings{Language: "en", Theme: ThemeDark, Quality: "720", MaxActive: 3, Folder: dir}
	if err := st.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := (&Store{Path: st.Path}).Load()
	want.SchemaVersion = SchemaVersion
	if err != nil || got != want {
		t.Fatalf("reloaded %+v, %v; want %+v", got, err, want)
	}
	// No temporary file is left beside it.
	entries, _ := os.ReadDir(filepath.Dir(st.Path))
	if len(entries) != 1 {
		t.Fatalf("settings folder holds %d entries", len(entries))
	}
}

// TestByteOrderMark: a file saved by an editor with a UTF-8 BOM reads as
// it is (found by the Phase 2 UI Automation run).
func TestByteOrderMark(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("\xef\xbb\xbf{\"schemaVersion\": 1, \"language\": \"en\", \"theme\": \"dark\", \"quality\": \"720\", \"maxActive\": 3}"), 0o644)
	s, err := (&Store{Path: p}).Load()
	if err != nil || s.Language != "en" || s.Theme != ThemeDark || s.MaxActive != 3 {
		t.Fatalf("BOM file: %+v, %v", s, err)
	}
}

func TestNormalize(t *testing.T) {
	s := Settings{Language: "fr", Theme: "neon", Quality: "4k", MaxActive: 9, Folder: "relative/dir"}.Normalize()
	d := Defaults()
	if s.Language != d.Language || s.Theme != d.Theme || s.Quality != d.Quality || s.MaxActive != d.MaxActive || s.Folder != "" {
		t.Fatalf("normalized %+v", s)
	}
}

func TestDamagedFileKeepsDefaultsAndIsNotOverwrittenOnLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	s, err := (&Store{Path: p}).Load()
	if apperr.CodeOf(err) != apperr.StateWriteFailed || s != Defaults() {
		t.Fatalf("damaged: %+v, %v", s, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "{not json" {
		t.Fatal("loading changed the damaged file")
	}
}

func TestNewerFileIsNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte(`{"schemaVersion": 7, "language": "en", "theme": "dark", "quality": "720", "maxActive": 1}`), 0o644)
	st := &Store{Path: p}
	s, err := st.Load()
	if !errors.Is(err, ErrNewer) || s.Language != "en" {
		t.Fatalf("newer: %+v, %v", s, err)
	}
	if err := st.Save(Defaults()); apperr.CodeOf(err) != apperr.StateWriteFailed {
		t.Fatalf("saving over a newer file: %v", err)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), `"schemaVersion": 7`) {
		t.Fatal("newer file overwritten")
	}
}

func TestFailedReplaceKeepsOldFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	st := &Store{Path: p}
	if err := st.Save(Defaults()); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(p)
	st.Replace = func(src, dst string) error { return errors.New("disk said no") }
	s := Defaults()
	s.Language = "en"
	if err := st.Save(s); apperr.CodeOf(err) != apperr.StateWriteFailed {
		t.Fatalf("failed replace: %v", err)
	}
	if now, _ := os.ReadFile(p); string(now) != string(old) {
		t.Fatal("old settings changed by a failed save")
	}
	if entries, _ := os.ReadDir(filepath.Dir(p)); len(entries) != 1 {
		t.Fatalf("a failed save left %d entries", len(entries))
	}
}
