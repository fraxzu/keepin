package owned

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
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
	put(t, dir, "staging/y.json", "personal")
	if err := l.WriteFile("staging/y.json", []byte("{}"), nil); !errors.Is(err, ErrForeign) || read(dir, "staging/y.json") != "personal" {
		t.Fatalf("WriteFile over a foreign file: %v", err)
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
