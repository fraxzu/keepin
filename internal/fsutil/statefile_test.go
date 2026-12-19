package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type doc struct {
	SchemaVersion int    `json:"schemaVersion"`
	Text          string `json:"text"`
}

// A stop between writing the new copy and moving it leaves the old file
// whole; the copy goes at the next load (PRD 10.2, U16).
func TestStateFileSurvivesAStopWhileSaving(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "queue.json")
	f := &StateFile{Path: p, Schema: 1}
	if err := f.Save(doc{1, "old"}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".queue.json-123456"), []byte(`{"schemaVersion":1,"text":"new, never moved"}`), 0o644)
	os.WriteFile(filepath.Join(dir, ".other.json-123456"), []byte("not ours"), 0o644)
	var d doc
	if err := (&StateFile{Path: p, Schema: 1}).Load(&d); err != nil || d.Text != "old" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".queue.json-123456")); err == nil {
		t.Error("the unmoved copy stayed")
	}
	if _, err := os.Stat(filepath.Join(dir, ".other.json-123456")); err != nil {
		t.Error("another file's copy was removed")
	}
	failing := &StateFile{Path: p, Schema: 1, Replace: func(string, string) error { return errors.New("stopped") }}
	if err := failing.Save(doc{1, "lost"}); err == nil {
		t.Fatal("a failed move reported success")
	}
	if err := (&StateFile{Path: p, Schema: 1}).Load(&d); err != nil || d.Text != "old" {
		t.Fatalf("after a failed move: %+v %v", d, err)
	}
}

// A file that exists but cannot be read is never written over: its
// content is unknown (review of Phase 4: a scanner holding queue.json
// made the first save wipe the queue).
func TestUnreadableStateFileIsNeverWritten(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "queue.json")
	os.Mkdir(p, 0o755) // reading it fails, and not as "missing"
	f := &StateFile{Path: p, Schema: 1}
	var d doc
	if err := f.Load(&d); err == nil {
		t.Fatal("an unreadable file loaded")
	}
	if err := f.Save(doc{1, "new"}); err == nil {
		t.Error("saved over a file that could not be read")
	}
	if err := f.Remove(); err == nil {
		t.Error("removed a file that could not be read")
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		t.Error("the unreadable file was replaced")
	}
}

// A profile path with glob characters still has its own leftovers
// cleaned, and only those.
func TestLeftoversInAPathWithBrackets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "John[1]")
	os.Mkdir(dir, 0o755)
	p := filepath.Join(dir, "history.json")
	for _, n := range []string{".history.json-1", ".history.json.damaged-2", ".queue.json-3"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	var d doc
	(&StateFile{Path: p, Schema: 1}).Load(&d)
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != ".queue.json-3" {
		var names []string
		for _, e := range left {
			names = append(names, e.Name())
		}
		t.Errorf("left: %v", names)
	}
}

// Held by another program while read, free when written: still never
// written over this session (the case the review found).
func TestHeldStateFileIsNeverWrittenLater(t *testing.T) {
	p := filepath.Join(t.TempDir(), "queue.json")
	os.WriteFile(p, []byte(`{"schemaVersion":1,"text":"kept"}`), 0o644)
	f := &StateFile{Path: p, Schema: 1, readFile: func(string) ([]byte, error) {
		return nil, errors.New("the process cannot access the file because it is being used by another process")
	}}
	var d doc
	if err := f.Load(&d); !errors.Is(err, ErrUnreadableFile) {
		t.Fatalf("load: %v", err)
	}
	if err := f.Save(doc{1, "empty"}); err == nil {
		t.Error("saved over a file that could not be read")
	}
	if b, _ := os.ReadFile(p); string(b) != `{"schemaVersion":1,"text":"kept"}` {
		t.Errorf("file = %s", b)
	}
}
