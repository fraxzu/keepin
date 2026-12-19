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
