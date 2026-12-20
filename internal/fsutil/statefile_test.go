package fsutil

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type doc struct {
	SchemaVersion int    `json:"schemaVersion"`
	Text          string `json:"text"`
}

// ownTemp is the name WriteAtomic gives a copy of content for base.
func ownTemp(base, content string) string {
	sum := sha256.Sum256([]byte(content))
	return "." + base + "-0123456789abcdef-" + hex.EncodeToString(sum[:]) + ".tmp"
}

// A stop between writing the new copy and moving it leaves the old file
// whole; the copy goes at the next load (PRD 10.2, U16), only when its
// content proves it (Codex review RC3-02).
func TestStateFileSurvivesAStopWhileSaving(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "queue.json")
	f := &StateFile{Path: p, Schema: 1}
	if err := f.Save(doc{1, "old"}); err != nil {
		t.Fatal(err)
	}
	unmoved := `{"schemaVersion":1,"text":"new, never moved"}`
	os.WriteFile(filepath.Join(dir, ownTemp("queue.json", unmoved)), []byte(unmoved), 0o644)
	stay := []string{
		".other.json-123456",
		".queue.json-123456",                   // an earlier Keepin's name: not proven
		ownTemp("queue.json", "other content"), // the hash differs from the content
		ownTemp("other.json", "not ours"),      // another file's copy
		".queue.json-family.mp4",               // the user's
	}
	for _, n := range stay {
		os.WriteFile(filepath.Join(dir, n), []byte("not ours"), 0o644)
	}
	var d doc
	if err := (&StateFile{Path: p, Schema: 1}).Load(&d); err != nil || d.Text != "old" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ownTemp("queue.json", unmoved))); err == nil {
		t.Error("the unmoved copy stayed")
	}
	for _, n := range stay {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err != nil || string(b) != "not ours" {
			t.Errorf("a file that is not the copy was removed: %s", n)
		}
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
	for _, n := range []string{ownTemp("history.json", "x"), ownTemp("history.json.damaged", "x"), ownTemp("queue.json", "x")} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	var d doc
	(&StateFile{Path: p, Schema: 1}).Load(&d)
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != ownTemp("queue.json", "x") {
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

// Codex review RC3-02: the copy a stop leaves behind is the one WriteAtomic
// made, and proves itself by its content; files merely named alike, a
// changed copy, and a link stay.
func TestOnlyAProvenCopyGoes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "history.json")
	var left, content string
	stop := func(src, dst string) error {
		b, _ := os.ReadFile(src)
		left, content = filepath.Base(src), string(b)
		return errors.New("stopped")
	}
	if err := (&StateFile{Path: p, Schema: 1, Replace: stop}).Save(doc{1, "new"}); err == nil {
		t.Fatal("a stopped save reported success")
	}
	if !strings.HasPrefix(left, ".history.json-") || !strings.HasSuffix(left, ".tmp") {
		t.Fatalf("copy named %q", left)
	}
	// As a stop leaves it: the copy, whole, never moved.
	os.WriteFile(filepath.Join(dir, left), []byte(content), 0o644)
	changed := ownTemp("history.json", "x")
	os.WriteFile(filepath.Join(dir, changed), []byte("x, then changed"), 0o644)
	mine := []string{".history.json-family.mp4", ".history.json.damaged-photo.jpg", "history-note.txt", ".history.json-1"}
	for _, n := range mine {
		os.WriteFile(filepath.Join(dir, n), []byte("mine"), 0o644)
	}
	var d doc
	if err := (&StateFile{Path: p, Schema: 1}).Load(&d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, left)); err == nil {
		t.Error("the copy the stop left stayed")
	}
	for _, n := range append(mine, changed) {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("removed: %s", n)
		}
	}
	if OwnTemp(dir, ownTemp("history.json", "y"), "history.json") {
		t.Error("a missing copy is proven")
	}
}

// A link named and hashed as a copy is never followed or removed.
func TestALinkIsNeverACopy(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	target := filepath.Join(elsewhere, "mine.json")
	os.WriteFile(target, []byte("x"), 0o644)
	link := filepath.Join(dir, ownTemp("history.json", "x"))
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
	var d doc
	(&StateFile{Path: filepath.Join(dir, "history.json"), Schema: 1}).Load(&d)
	if _, err := os.Lstat(link); err != nil {
		t.Error("the link was removed")
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "x" {
		t.Error("the file behind the link was touched")
	}
}

// A file held a moment by another program (a scanner) does not fail the
// save: the move is tried again; one held for good fails it, and the old
// file stays.
func TestAMomentarilyHeldFileIsStillSaved(t *testing.T) {
	p := filepath.Join(t.TempDir(), "owned.json")
	held := 2
	replace := func(src, dst string) error {
		if held > 0 {
			held--
			return errors.New("the process cannot access the file because it is being used by another process")
		}
		return os.Rename(src, dst)
	}
	if err := WriteAtomic(p, []byte("new"), replace); err != nil {
		t.Fatalf("held twice: %v", err)
	}
	held = 100
	if err := WriteAtomic(p, []byte("lost"), replace); err == nil {
		t.Fatal("a file held for good was written")
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("content %q", b)
	}
	left, _ := os.ReadDir(filepath.Dir(p))
	if len(left) != 1 {
		t.Errorf("a copy stayed after the failed save: %d files", len(left))
	}
}
