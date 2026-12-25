package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/i18n"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	st := &Store{Path: filepath.Join(t.TempDir(), "Keepin", "settings.json")}
	s, err := st.Load()
	if err != nil || !reflect.DeepEqual(s, Defaults()) {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	if s.Quality != "1080" || s.MaxActive != 2 || s.Language != "id" || s.Theme != ThemeSystem {
		t.Fatalf("defaults = %+v", s)
	}
}

func TestSaveAndReload(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "Keepin", "settings.json")}
	want := Settings{Language: "en", Theme: ThemeDark, Tint: TintSea, FollowPicture: true, Font: FontLora, Quality: "720", MaxActive: 3, Folder: dir}
	if err := st.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := (&Store{Path: st.Path}).Load()
	want.SchemaVersion = SchemaVersion
	if err != nil || !reflect.DeepEqual(got, want) {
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
	s := Settings{Language: "fr", Theme: "neon", Tint: "plaid", Font: "papyrus", Quality: "4k", MaxActive: 9, Folder: "relative/dir"}.Normalize()
	d := Defaults()
	if s.Language != d.Language || s.Theme != d.Theme || s.Tint != TintKeepin || s.Font != FontFigtree || s.Quality != d.Quality || s.MaxActive != d.MaxActive || s.Folder != "" {
		t.Fatalf("normalized %+v", s)
	}
}

func TestDamagedFileKeepsDefaultsAndIsNotOverwrittenOnLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	s, err := (&Store{Path: p}).Load()
	if apperr.CodeOf(err) != apperr.StateWriteFailed || !reflect.DeepEqual(s, Defaults()) {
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

// TestUpdateKeepsComponentChoices: the interface and the component manager
// both write through Update, and neither loses the other's change.
func TestUpdateKeepsComponentChoices(t *testing.T) {
	st := &Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	if _, err := st.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Update(func(s *Settings) {
		s.Components = map[string]Choice{"yt-dlp": {"granted", "yt-dlp/yt-dlp"}}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Update(func(s *Settings) { s.Language = "en" }); err != nil {
		t.Fatal(err)
	}
	back, err := (&Store{Path: st.Path}).Load()
	if err != nil || back.Language != "en" || back.Components["yt-dlp"].Decision != "granted" {
		t.Fatalf("after restart = %+v %v", back, err)
	}
	// Concurrent updates lose nothing.
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st.Update(func(s *Settings) {
				if s.Components == nil {
					s.Components = map[string]Choice{}
				}
				s.Components[fmt.Sprintf("c%d", i)] = Choice{"later", "p"}
			})
		}()
	}
	wg.Wait()
	if n := len(st.Current().Components); n != 21 {
		t.Errorf("%d choices kept, want 21", n)
	}
}

func TestBadChoicesAreNoConsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"schemaVersion":1,"components":{"yt-dlp":{"decision":"yes","publisher":"yt-dlp/yt-dlp"},"ffmpeg":{"decision":"granted"},"deno":{"decision":"later","publisher":"denoland/deno"}}}`), 0o644)
	s, err := (&Store{Path: path}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Components) != 1 || s.Components["deno"].Decision != "later" {
		t.Errorf("choices = %+v", s.Components)
	}
}

func TestFailedUpdateChangesNothing(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	st.Load()
	st.Update(func(s *Settings) { s.Theme = ThemeDark })
	st.Replace = func(src, dst string) error { return errors.New("disk said no") }
	if _, err := st.Update(func(s *Settings) { s.Components = map[string]Choice{"yt-dlp": {"granted", "p"}} }); err == nil {
		t.Fatal("update reported success")
	}
	if c := st.Current(); c.Components != nil || c.Theme != ThemeDark {
		t.Errorf("memory changed: %+v", c)
	}
}

// A newer Keepin may give any member another shape: the file is still
// recognised as newer and never overwritten, and what still reads is used
// (review P3-R1-01).
func TestNewerFileOfAnotherShapeIsNeverOverwritten(t *testing.T) {
	for _, body := range []string{
		`{"schemaVersion": 2, "language": "en", "components": [{"name": "yt-dlp", "decision": "granted"}]}`,
		`{"schemaVersion": 2, "language": "en", "maxActive": "four", "theme": {"mode": "dark"}}`,
		`{"schemaVersion": 2.5, "language": "en"}`,
		"\xef\xbb\xbf" + `{"language": "en", "schemaVersion": 1e999, "quality": ["720"]}`,
	} {
		t.Run(body, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "settings.json")
			os.WriteFile(p, []byte(body), 0o644)
			st := &Store{Path: p}
			s, err := st.Load()
			if !errors.Is(err, ErrNewer) || s.Language != "en" {
				t.Fatalf("newer: %+v, %v", s, err)
			}
			if s.MaxActive != Defaults().MaxActive || s.Components != nil {
				t.Errorf("a member of another shape was not left at its default: %+v", s)
			}
			if err := st.Save(Defaults()); !errors.Is(err, ErrNewer) {
				t.Errorf("Save over a newer file: %v", err)
			}
			if _, err := st.Update(func(s *Settings) { s.Theme = ThemeDark }); !errors.Is(err, ErrNewer) {
				t.Errorf("Update over a newer file: %v", err)
			}
			if b, _ := os.ReadFile(p); string(b) != body {
				t.Fatal("newer file overwritten")
			}
		})
	}
}

// A file without a schema is still read as this one's: settings from
// before the schema existed keep working.
func TestFileWithoutSchemaIsRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte(`{"language": "en", "maxActive": 3}`), 0o644)
	st := &Store{Path: p}
	s, err := st.Load()
	if err != nil || s.Language != "en" || s.MaxActive != 3 {
		t.Fatalf("%+v, %v", s, err)
	}
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
}

// The schema key is matched as encoding/json matches it, ignoring case and
// taking the last one (independent review of Revision 2).
func TestNewerFileKeyedInAnotherCaseIsNeverOverwritten(t *testing.T) {
	for _, body := range []string{
		`{"SchemaVersion": 2, "language": "en"}`,
		`{"SCHEMAVERSION": 2, "language": "en"}`,
		`{"schemaVersion": 1, "SchemaVersion": 2, "language": "en"}`,
		`{"schemaVersion": 2, "language": "en", "schemaVersion": null}`,
	} {
		t.Run(body, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "settings.json")
			os.WriteFile(p, []byte(body), 0o644)
			st := &Store{Path: p}
			if _, err := st.Load(); !errors.Is(err, ErrNewer) {
				t.Errorf("Load = %v", err)
			}
			st.Save(Defaults())
			if b, _ := os.ReadFile(p); string(b) != body {
				t.Error("newer file overwritten")
			}
		})
	}
}

// The update channel, which Keepin could choose up to 0.5.1, is ignored
// whatever it holds: the rest is read, and the next save leaves it out, which
// 0.5.1 reads as its version's own.
func TestOldUpdateChannelIsIgnored(t *testing.T) {
	for _, old := range []string{`"beta"`, `"stable"`, `"nightly"`, `7`, `null`} {
		p := filepath.Join(t.TempDir(), "settings.json")
		body := `{"schemaVersion":1,"language":"en","theme":"dark","quality":"720","maxActive":3,"autoUpdate":false,"updateChannel":` + old + `,"seenVersion":"0.5.1"}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		st := &Store{Path: p}
		s, err := st.Load()
		if err != nil || s.Language != "en" || s.Theme != ThemeDark || s.MaxActive != 3 || s.AutoUpdates() || s.SeenVersion != "0.5.1" {
			t.Fatalf("%s: %+v, %v", old, s, err)
		}
		if _, _, err := st.NoteVersion("0.5.2", time.Now()); err != nil {
			t.Fatal(err)
		}
		if raw, err := os.ReadFile(p); err != nil || strings.Contains(string(raw), "updateChannel") {
			t.Errorf("%s: saved %s, %v", old, raw, err)
		}
		again, err := (&Store{Path: p}).Load()
		if err != nil || again.Language != "en" || again.MaxActive != 3 || again.AutoUpdates() || again.SeenVersion != "0.5.2" {
			t.Errorf("%s: read again %+v, %v", old, again, err)
		}
	}
}

// The start of each version is recorded once: the version before, and
// whether the profile is new.
func TestNoteVersion(t *testing.T) {
	at := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	if _, err := st.Load(); err != nil {
		t.Fatal(err)
	}
	if prev, fresh, err := st.NoteVersion("0.5.0-beta.2", at); err != nil || prev != "" || !fresh {
		t.Fatalf("first start: %q %v %v", prev, fresh, err)
	}
	// The same version again records nothing.
	if prev, _, _ := st.NoteVersion("0.5.0-beta.2", at); prev != "0.5.0-beta.2" || len(st.Current().Versions) != 1 {
		t.Fatalf("same version: %q %+v", prev, st.Current().Versions)
	}
	st2 := &Store{Path: st.Path}
	if _, err := st2.Load(); err != nil {
		t.Fatal(err)
	}
	prev, fresh, err := st2.NoteVersion("0.6.0", at.Add(time.Hour))
	if err != nil || prev != "0.5.0-beta.2" || fresh {
		t.Fatalf("update: %q %v %v", prev, fresh, err)
	}
	vs := st2.Current().Versions
	if len(vs) != 2 || vs[0] != (VersionChange{To: "0.5.0-beta.2", At: at}) || vs[1].From != "0.5.0-beta.2" || vs[1].To != "0.6.0" {
		t.Fatalf("log: %+v", vs)
	}
	// A profile of Keepin 0.5.0-beta.1: settings, no record.
	old := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(old, []byte(`{"schemaVersion":1,"language":"en","theme":"system","quality":"auto","maxActive":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st3 := &Store{Path: old}
	if _, err := st3.Load(); err != nil {
		t.Fatal(err)
	}
	if prev, fresh, _ := st3.NoteVersion("0.5.0-beta.2", at); prev != "" || fresh {
		t.Errorf("profile of 0.5.0-beta.1: %q fresh=%v", prev, fresh)
	}
	if st3.Current().Language != "en" {
		t.Error("recording a version changed another setting")
	}
}

// The log keeps the last MaxVersions changes and drops entries without a
// version.
func TestVersionLogBounded(t *testing.T) {
	var s Settings
	for i := 0; i < MaxVersions+5; i++ {
		s.Versions = append(s.Versions, VersionChange{To: fmt.Sprintf("0.%d.0", i)})
	}
	s.Versions = append(s.Versions, VersionChange{From: "x"})
	n := s.Normalize()
	if len(n.Versions) != MaxVersions || n.Versions[0].To != "0.5.0" || n.Versions[MaxVersions-1].To != fmt.Sprintf("0.%d.0", MaxVersions+4) {
		t.Errorf("kept %d: first %+v", len(n.Versions), n.Versions[0])
	}
}

// Only a folder Android named is one to copy to.
func TestCopyTo(t *testing.T) {
	s := Settings{CopyTo: "content://tree/a", CopyToName: "Video", Gallery: true}.Normalize()
	if s.CopyTo == "" || s.CopyToName != "Video" || !s.Gallery {
		t.Errorf("%+v", s)
	}
	if s = (Settings{CopyTo: `C:\x`, CopyToName: "x"}).Normalize(); s.CopyTo != "" || s.CopyToName != "" {
		t.Errorf("%+v", s)
	}
}

// Every language of the interface is kept as chosen. One this Keepin does
// not know, as an older one reads a newer one's, gives Indonesian, and the
// other settings stay.
func TestLanguages(t *testing.T) {
	for _, l := range i18n.Languages() {
		p := filepath.Join(t.TempDir(), "settings.json")
		if err := (&Store{Path: p}).Save(Settings{Language: string(l.Lang)}); err != nil {
			t.Fatal(err)
		}
		if s, err := (&Store{Path: p}).Load(); err != nil || s.Language != string(l.Lang) {
			t.Errorf("%s: read back %q, %v", l.Lang, s.Language, err)
		}
	}
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(`{"schemaVersion": 1, "language": "xx", "theme": "dark", "maxActive": 3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := (&Store{Path: p}).Load(); err != nil || s.Language != "id" || s.Theme != ThemeDark || s.MaxActive != 3 {
		t.Errorf("%+v, %v", s, err)
	}
}

// hidden puts a folder where the settings file was, so that reading it fails
// as for a file another program holds, and returns what puts the file back.
func hidden(t *testing.T, p string) (back func()) {
	t.Helper()
	if err := os.Rename(p, p+".held"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(p), os.Rename(p+".held", p)); err != nil {
			t.Fatal(err)
		}
	}
}

// A file that cannot be read at start is never written over with the
// defaults: nothing is saved while it stays so, and once it can be read a
// change is made to what it holds.
func TestUnreadableFileIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	kept := Settings{Language: "en", Theme: ThemeLight, Quality: "720", MaxActive: 4, Folder: dir, SeenVersion: "0.5.1",
		Components: map[string]Choice{"yt-dlp": {"granted", "yt-dlp/yt-dlp"}}}
	if err := (&Store{Path: p}).Save(kept); err != nil {
		t.Fatal(err)
	}
	back := hidden(t, p)
	st := &Store{Path: p}
	if s, err := st.Load(); !errors.Is(err, ErrUnreadable) || !reflect.DeepEqual(s, Defaults()) {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	dark := func(s *Settings) { s.Theme = ThemeDark }
	if _, err := st.Update(dark); apperr.CodeOf(err) != apperr.StateWriteFailed || !errors.Is(err, ErrUnreadable) {
		t.Errorf("Update of a file that cannot be read: %v", err)
	}
	if err := st.Save(Defaults()); !errors.Is(err, ErrUnreadable) {
		t.Errorf("Save over a file that cannot be read: %v", err)
	}
	back()
	if err := st.Save(Defaults()); !errors.Is(err, ErrUnreadable) {
		t.Errorf("Save of the defaults over the file: %v", err)
	}
	want := kept
	want.SchemaVersion, want.Theme = SchemaVersion, ThemeDark
	if s, err := st.Update(dark); err != nil || !reflect.DeepEqual(s, want) {
		t.Errorf("Update once it can be read: %+v, %v", s, err)
	}
	if s, err := (&Store{Path: p}).Load(); err != nil || !reflect.DeepEqual(s, want) {
		t.Errorf("read again: %+v, %v", s, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("%d files beside the settings", len(entries)-1)
	}
}

// What a file holds once it can be read counts as at start: a newer
// Keepin's is still never written over.
func TestUnreadableThenNewerFileIsNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	body := `{"schemaVersion": 7, "language": "en"}`
	os.WriteFile(p, []byte(body), 0o644)
	back := hidden(t, p)
	st := &Store{Path: p}
	st.Load()
	back()
	if _, err := st.Update(func(s *Settings) { s.Theme = ThemeDark }); !errors.Is(err, ErrNewer) {
		t.Errorf("Update = %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Error("newer file overwritten")
	}
}

// The first save over a damaged file keeps a copy of it, once.
func TestDamagedFileIsKeptOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	body := "\xef\xbb\xbf" + `{"schemaVersion": 1, "folder": "D:\\Video",`
	os.WriteFile(p, []byte(body), 0o644)
	st := &Store{Path: p}
	st.Load()
	if _, err := os.Stat(p + ".damaged"); err == nil {
		t.Error("loading already wrote the copy")
	}
	st.Replace = func(string, string) error { return errors.New("disk said no") }
	if _, err := st.Update(func(s *Settings) { s.Theme = ThemeDark }); err == nil {
		t.Error("saved without keeping the damaged file")
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Errorf("the damaged file changed: %q", b)
	}
	st.Replace = nil
	for _, theme := range []string{ThemeDark, ThemeLight} {
		if _, err := st.Update(func(s *Settings) { s.Theme = theme }); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(p + ".damaged"); string(b) != body {
			t.Fatalf("the copy holds %q", b)
		}
		if theme == ThemeDark {
			os.Remove(p + ".damaged") // the user's to remove: it does not come back
			body = ""
		}
	}
	if s, err := (&Store{Path: p}).Load(); err != nil || s.Theme != ThemeLight {
		t.Errorf("saved: %+v, %v", s, err)
	}
}
