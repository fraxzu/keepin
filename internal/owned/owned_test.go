package owned

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func put(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(dir, rel string) string {
	b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	return string(b)
}

// A file Keepin entered before creating it is its own; one already there
// is someone else's, never reserved, used or removed.
func TestReserveAndForeign(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	put(t, dir, "staging/film.mp4", "personal")
	if err := l.Reserve("staging/film.mp4"); !errors.Is(err, ErrForeign) {
		t.Fatalf("reserving a foreign file: %v", err)
	}
	if err := l.Reserve("staging/yt-dlp-1.part"); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "staging/yt-dlp-1.part", "keepin")
	if !l.Owns("staging/yt-dlp-1.part") || l.Owns("staging/film.mp4") {
		t.Fatal("ownership wrong")
	}
	kept, err := l.RemoveTree("staging")
	if err != nil {
		t.Fatal(err)
	}
	if read(dir, "staging/film.mp4") != "personal" || len(kept) != 1 {
		t.Fatalf("kept %v, film %q", kept, read(dir, "staging/film.mp4"))
	}
	if _, err := os.Stat(filepath.Join(dir, "staging", "yt-dlp-1.part")); err == nil {
		t.Fatal("Keepin's file kept")
	}
}

// A sealed file is Keepin's only while it keeps its size and hash: one
// changed since is not removed.
func TestSealedFileChangedIsNotKeepins(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	l.Reserve("bin/yt-dlp/1/yt-dlp.exe")
	put(t, dir, "bin/yt-dlp/1/yt-dlp.exe", "tool")
	if err := l.Seal("bin/yt-dlp/1/yt-dlp.exe"); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "bin/yt-dlp/1/yt-dlp.exe", "replaced by the user")
	if removed, _ := l.Remove("bin/yt-dlp/1/yt-dlp.exe"); removed || read(dir, "bin/yt-dlp/1/yt-dlp.exe") != "replaced by the user" {
		t.Fatal("a changed sealed file was removed")
	}
}

// The ledger survives a restart; a record proven by another of Keepin's
// records (SealIf) is adopted only with the right hash.
func TestPersistAndSealIf(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	put(t, dir, "bin/ffmpeg/1/ffmpeg.exe", "ff")
	if l.SealIf("bin/ffmpeg/1/ffmpeg.exe", "0000", 2) {
		t.Fatal("adopted with a wrong hash")
	}
	sum, n, _ := hashFile(filepath.Join(dir, "bin", "ffmpeg", "1", "ffmpeg.exe"))
	if !l.SealIf("bin/ffmpeg/1/ffmpeg.exe", sum, n) {
		t.Fatal("not adopted with the right hash")
	}
	if !Open(dir, nil).Owns("bin/ffmpeg/1/ffmpeg.exe") {
		t.Fatal("the ledger was not kept")
	}
}

// Rename carries entries; WriteFile writes atomically and owns the result.
func TestRenameAndWriteFile(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	l.Reserve("staging/x-1/files/a.exe")
	put(t, dir, "staging/x-1/files/a.exe", "a")
	if err := l.Rename("staging/x-1/files", "bin/x/1"); err != nil {
		t.Fatal(err)
	}
	if !l.Owns("bin/x/1/a.exe") {
		t.Fatal("entry not carried")
	}
	if err := l.WriteFile("staging/x-1.part.json", []byte(`{"a":1}`), nil); err != nil {
		t.Fatal(err)
	}
	if !l.Owns("staging/x-1.part.json") || l.Owns("staging/x-1.part.json.new") {
		t.Fatal("WriteFile ownership")
	}
	// A file Keepin cannot prove at a path it needs is moved whole into
	// staging/kept, never removed, and no longer blocks Keepin.
	put(t, dir, "staging/y.json", "personal")
	if err := l.WriteFile("staging/y.json", []byte("{}"), nil); err != nil || read(dir, "staging/y.json") != "{}" {
		t.Fatalf("WriteFile over a foreign file: %v", err)
	}
	kept, _ := filepath.Glob(filepath.Join(dir, "staging", "kept", "*-y.json"))
	if len(kept) != 1 || read(dir, "staging/kept/"+filepath.Base(kept[0])) != "personal" {
		t.Fatalf("the foreign file was not kept whole aside: %v", kept)
	}
}

// A ledger that cannot be read proves nothing: nothing is removed.
func TestDamagedLedgerRemovesNothing(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	l.Reserve("staging/a.part")
	put(t, dir, "staging/a.part", "keepin")
	put(t, dir, File, "{not json")
	l2 := Open(dir, nil)
	if removed, _ := l2.Remove("staging/a.part"); removed {
		t.Fatal("removed with a damaged ledger")
	}
	if read(dir, File) != "{not json" {
		t.Fatal("the damaged ledger was overwritten")
	}
}

// A folder reached through a junction is never followed.
func TestNoLinkFollowed(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	l := Open(dir, nil)
	os.MkdirAll(filepath.Join(dir, "bin", "yt-dlp"), 0o755)
	link := filepath.Join(dir, "bin", "yt-dlp", "1")
	if err := os.Symlink(elsewhere, link); err != nil {
		// The junction case is tested in the host package dataclean
		// (the core runs no process).
		t.Skipf("no symlink here: %v", err)
	}
	put(t, elsewhere, "yt-dlp.exe", "personal")
	l.mu.Lock()
	l.recs["bin/yt-dlp/1/yt-dlp.exe"] = Entry{Open: true}
	l.mu.Unlock()
	if l.Owns("bin/yt-dlp/1/yt-dlp.exe") {
		t.Fatal("owned through a junction")
	}
	l.RemoveTree("bin")
	if read(elsewhere, "yt-dlp.exe") != "personal" {
		t.Fatal("a file behind a junction was removed")
	}
}

// A stop between rewriting a file and sealing it leaves it proven, by its
// new content (written after it was entered) or by its old one (Codex
// review: ledger saved before the move).
func TestStopBetweenWriteAndSeal(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.WriteFile("staging/a.part.json", []byte(`{"stored":1}`), nil); err != nil {
		t.Fatal(err)
	}
	// Entered for the next write, stopped before the file changed.
	if err := l.Reserve("staging/a.part.json"); err != nil {
		t.Fatal(err)
	}
	if !Open(dir, nil).Owns("staging/a.part.json") {
		t.Fatal("the old content no longer proves the file")
	}
	// Stopped after the file changed, before the seal.
	time.Sleep(10 * time.Millisecond)
	put(t, dir, "staging/a.part.json", `{"stored":2}`)
	l2 := Open(dir, nil)
	if !l2.Owns("staging/a.part.json") {
		t.Fatal("the new content is not proven")
	}
	if err := l2.WriteFile("staging/a.part.json", []byte(`{"stored":3}`), nil); err != nil {
		t.Fatalf("the next write was refused: %v", err)
	}
}

// A rename saves the target's entries first: after the move, a new
// session proves the file at its new place.
func TestRenameSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	l.Reserve("staging/x/f.exe")
	put(t, dir, "staging/x/f.exe", "tool")
	l.Seal("staging/x/f.exe")
	if err := l.Rename("staging/x/f.exe", "bin/x/1/f.exe"); err != nil {
		t.Fatal(err)
	}
	if !Open(dir, nil).Owns("bin/x/1/f.exe") {
		t.Fatal("the moved file is not proven after a restart")
	}
}

// A ledger of a newer Keepin is never written over; what this session
// enters is still proven, so Keepin keeps working.
func TestNewerLedgerHeldButSessionWorks(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, File, `{"schemaVersion":9,"files":{}}`)
	l := Open(dir, nil)
	if err := l.Reserve("staging/a.part"); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "staging/a.part", "keepin")
	if !l.Owns("staging/a.part") {
		t.Fatal("this session's file is not proven")
	}
	if err := l.WriteFile("staging/a.part.json", []byte("{}"), nil); err != nil {
		t.Fatalf("WriteFile with a held ledger: %v", err)
	}
	if read(dir, File) != `{"schemaVersion":9,"files":{}}` {
		t.Fatal("a newer ledger was written over")
	}
}

// A damaged ledger is kept as owned.json.damaged and a new one begins:
// Keepin goes on, and what the damaged one held stays on disk.
func TestDamagedLedgerStartsAnew(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "staging/old.part", "earlier")
	put(t, dir, File, "{damaged")
	l := Open(dir, nil)
	if l.Owns("staging/old.part") {
		t.Fatal("a file the damaged ledger held is proven")
	}
	if err := l.Reserve("staging/new.part"); err != nil {
		t.Fatal(err)
	}
	if read(dir, File+".damaged") != "{damaged" {
		t.Fatal("the damaged ledger was not kept beside the new one")
	}
	put(t, dir, "staging/new.part", "x")
	if !Open(dir, nil).Owns("staging/new.part") {
		t.Fatal("the new ledger does not prove what was entered in it")
	}
	if read(dir, "staging/old.part") != "earlier" {
		t.Fatal("a file was removed")
	}
}

// Reviewer finding: two files of one name set aside within one clock
// tick both stay whole (Rename on Windows replaces a file already there).
func TestSetAsideNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, nil)
	tick := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return tick }
	put(t, dir, "bin/a/LICENSE.txt", "satu")
	put(t, dir, "bin/b/LICENSE.txt", "dua")
	for _, rel := range []string{"bin/a/LICENSE.txt", "bin/b/LICENSE.txt"} {
		if _, err := l.SetAside(rel); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]bool{}
	entries, _ := os.ReadDir(filepath.Join(dir, "staging", "kept"))
	for _, e := range entries {
		got[read(dir, "staging/kept/"+e.Name())] = true
	}
	if !got["satu"] || !got["dua"] {
		t.Fatalf("a file set aside was replaced: %v", got)
	}
}

// Reviewer finding: an entry whose file never came (a stop between
// Reserve and the write) expires at the next start, so a file someone
// puts there later does not count as Keepin's for its recent time.
func TestOpenEntryWithoutAFileExpires(t *testing.T) {
	dir := t.TempDir()
	if err := Open(dir, nil).Reserve("staging/klip.mp4"); err != nil {
		t.Fatal(err)
	}
	l := Open(dir, nil)
	put(t, dir, "staging/klip.mp4", "milik pengguna")
	if l.Owns("staging/klip.mp4") {
		t.Fatal("a file put later at an expired entry counts as Keepin's")
	}
	l.RemoveTree("staging")
	if read(dir, "staging/klip.mp4") != "milik pengguna" {
		t.Fatal("the user's file was removed")
	}
}
