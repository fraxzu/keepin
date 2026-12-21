package owned

import (
	"crypto/sha256"
	"encoding/hex"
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

// A stop while a file is rewritten leaves it proven by its content: the
// old sealed content, or the new content WriteFile entered before writing.
// Any other content is not Keepin's, however recent (Codex review RC3-01).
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
	// Stopped after Keepin's new content was in place, before the seal.
	next := `{"stored":2}`
	sum := sha256.Sum256([]byte(next))
	if err := l.Checkpoint("staging/a.part.json", int64(len(next)), hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "staging/a.part.json", next)
	l2 := Open(dir, nil)
	if !l2.Owns("staging/a.part.json") {
		t.Fatal("the new content is not proven")
	}
	if err := l2.WriteFile("staging/a.part.json", []byte(`{"stored":3}`), nil); err != nil {
		t.Fatalf("the next write was refused: %v", err)
	}
	// Entered again, then another file of the same size put there before
	// a stop: recent, and not Keepin's.
	if err := l2.Reserve("staging/a.part.json"); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "staging/a.part.json", `{"stored":9}`)
	l3 := Open(dir, nil)
	if l3.Owns("staging/a.part.json") {
		t.Fatal("a recent file of other content counts as Keepin's after a stop")
	}
	if removed, _ := l3.Remove("staging/a.part.json"); removed || read(dir, "staging/a.part.json") != `{"stored":9}` {
		t.Fatal("the other file was removed")
	}
}

// Codex review RC3-01: an open file replaced while Keepin was stopped is
// not Keepin's, whatever its time: not removed, not gone on from, not
// truncated. A file still holding the bytes Keepin confirmed is, and goes
// on.
func TestReplacementAfterAStopIsNotKeepins(t *testing.T) {
	const rel = "staging/yt-dlp-2026.12.12.part"
	for _, tc := range []struct {
		name, keepin, after string
		proven              bool
	}{
		{"nothing confirmed", "", "other file", false},
		{"other content, same size", "old bytes!", "new bytes!", false},
		{"other content, longer", "old bytes", "old bytez and more", false},
		{"shorter than confirmed", "old bytes", "old byt", false},
		{"what Keepin confirmed", "old bytes", "old bytes", true},
		// Bytes nobody confirmed after Keepin's: the start proves nothing
		// about them (Codex review B1-01).
		{"confirmed, and an unconfirmed tail", "old bytes", "old bytes and the rest", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			l := Open(dir, nil)
			if err := l.Reserve(rel); err != nil {
				t.Fatal(err)
			}
			put(t, dir, rel, tc.keepin)
			if tc.keepin != "" {
				f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := l.Prove(rel, f, int64(len(tc.keepin))); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			if !l.Owns(rel) {
				t.Fatal("the file Keepin is writing is not proven while it runs")
			}
			// Stopped; then the file at that path is the one below.
			put(t, dir, rel, tc.after)
			l2 := Open(dir, nil)
			if got := l2.Owns(rel); got != tc.proven {
				t.Fatalf("proven after a stop: %v, want %v", got, tc.proven)
			}
			reserved := l2.Reserve(rel)
			if tc.proven != (reserved == nil) {
				t.Fatalf("reserve: %v", reserved)
			}
			if !tc.proven {
				if !errors.Is(reserved, ErrForeign) {
					t.Fatalf("reserve: %v, want ErrForeign", reserved)
				}
				l2.RemoveTree("staging")
				if read(dir, rel) != tc.after {
					t.Fatal("the other file was changed or removed")
				}
				return
			}
			// Gone on from: still Keepin's while this run writes it.
			put(t, dir, rel, tc.keepin+" more")
			if !l2.Owns(rel) {
				t.Fatal("the file being gone on with is not proven")
			}
		})
	}
}

// A download's proof follows its writes and confirms: after a stop, the
// confirmed bytes prove the file, and going on from them proves the rest.
func TestProofFollowsTheWrites(t *testing.T) {
	const rel = "updates/Keepin-0123456789abcdef.exe.part"
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := l.Prove(rel, f, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, chunk := range []string{"first ", "second "} {
		f.Write([]byte(chunk))
		pr.Write([]byte(chunk))
	}
	f.Sync()
	if err := pr.Confirm(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	l2 := Open(dir, nil)
	if !l2.Owns(rel) {
		t.Fatal("the confirmed bytes do not prove the file after a stop")
	}
	// Going on from the confirmed bytes: the proof starts from them.
	if err := l2.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	f, _ = os.OpenFile(p, os.O_RDWR, 0o644)
	f.Truncate(int64(len("first second ")))
	pr, err = l2.Prove(rel, f, int64(len("first second ")))
	if err != nil {
		t.Fatal(err)
	}
	f.Seek(0, 2)
	f.Write([]byte("third"))
	pr.Write([]byte("third"))
	f.Sync()
	pr.Confirm()
	f.Close()
	if !Open(dir, nil).Owns(rel) || read(dir, rel) != "first second third" {
		t.Fatal("the download gone on with is not proven after a stop")
	}
	// The proof cannot start from more bytes than the file holds.
	f, _ = os.Open(p)
	if _, err := l2.Prove(rel, f, 1000); err == nil {
		t.Fatal("a proof started past the end of the file")
	}
	f.Close()
	// Stopped with bytes after the confirmed ones: nothing proves those,
	// so the file is not Keepin's and stays whole (Codex review B1-01).
	f, _ = os.OpenFile(p, os.O_RDWR|os.O_APPEND, 0o644)
	f.Write([]byte(" unconfirmed"))
	f.Close()
	l3 := Open(dir, nil)
	if l3.Owns(rel) {
		t.Fatal("bytes nobody confirmed are proven by the confirmed start")
	}
	if err := l3.Reserve(rel); !errors.Is(err, ErrForeign) {
		t.Fatalf("reserve: %v, want ErrForeign", err)
	}
	l3.RemoveTree("updates")
	if read(dir, rel) != "first second third unconfirmed" {
		t.Fatal("the file with unconfirmed bytes was changed or removed")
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
	if !l.Owns("staging/new.part") {
		t.Fatal("the new ledger does not prove what was entered in it")
	}
	if err := l.Seal("staging/new.part"); err != nil {
		t.Fatal(err)
	}
	if !Open(dir, nil).Owns("staging/new.part") {
		t.Fatal("the new ledger does not prove what was sealed in it after a restart")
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

// Independent review of RC3-01: two stops in a row while a record is
// rewritten. The first leaves Keepin's new content, proven by what it
// entered; the next run enters other content and stops before writing it.
// The content on disk is still Keepin's.
func TestTwoStopsWhileRewriting(t *testing.T) {
	const rel = "staging/a.part.json"
	dir := t.TempDir()
	if err := Open(dir, nil).WriteFile(rel, []byte("A"), nil); err != nil {
		t.Fatal(err)
	}
	enter := func(l *Ledger, body string) {
		t.Helper()
		if err := l.Reserve(rel); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(body))
		if err := l.Checkpoint(rel, int64(len(body)), hex.EncodeToString(sum[:])); err != nil {
			t.Fatal(err)
		}
	}
	enter(Open(dir, nil), "B")
	put(t, dir, rel, "B")      // replaced, then stopped before the seal
	enter(Open(dir, nil), "C") // stopped before the replace
	if !Open(dir, nil).Owns(rel) {
		t.Fatal("Keepin's content after two stops is not proven")
	}
}

// A Writer confirms early (and then every few MB): a stop soon after a
// download began leaves its bytes proven, and Rename carries the mark of
// a file opened in this run only once the file has moved (independent
// reviews of RC3-01).
func TestWriterConfirmsEarly(t *testing.T) {
	const rel = "staging/deno-2.9.9.part"
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	f, _ := os.Create(p)
	pr, err := l.Prove(rel, f, 0)
	if err != nil {
		t.Fatal(err)
	}
	w := pr.Writer(f)
	chunk := make([]byte, 64<<10)
	for i := 0; i < 4; i++ { // 256 KiB, never confirmed by the caller
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if !Open(dir, nil).Owns(rel) {
		t.Fatal("a download stopped once 256 KiB were written is not proven: the early confirm did not come")
	}
	// One more write, stopped before the next confirm: those bytes are
	// nobody's proof, so the file is not proven (Codex review B1-01).
	w.Write(chunk)
	f.Close()
	if Open(dir, nil).Owns(rel) {
		t.Fatal("bytes after the last confirm are proven")
	}

	// Rename: a move that fails marks nothing; one that succeeds moves
	// the mark.
	if err := l.Reserve("staging/none.part"); err != nil {
		t.Fatal(err)
	}
	if err := l.Rename("staging/none.part", "staging/moved.part"); err == nil {
		t.Fatal("a missing file was moved")
	}
	if l.opened["staging/moved.part"] {
		t.Error("a failed move marked its target opened")
	}
	if err := l.Rename(rel, "bin/deno/2.9.9/deno.part"); err != nil {
		t.Fatal(err)
	}
	if l.opened[rel] || !l.opened["bin/deno/2.9.9/deno.part"] {
		t.Error("the opened mark did not move with the file")
	}
}

// Third independent review of RC3-01: a record entered for a rewrite and
// stopped before the replace is still proven, in the next run, by the
// content it replaces; that run rewrites it, and nothing is set aside.
func TestEarlierRewriteProvenByOldContent(t *testing.T) {
	const rel = "staging/a.part.json"
	dir := t.TempDir()
	if err := Open(dir, nil).WriteFile(rel, []byte("A"), nil); err != nil {
		t.Fatal(err)
	}
	l := Open(dir, nil)
	if err := l.Reserve(rel); err != nil { // entered, then stopped
		t.Fatal(err)
	}
	if err := Open(dir, nil).WriteFile(rel, []byte("B"), nil); err != nil {
		t.Fatalf("the next run's write was refused: %v", err)
	}
	if read(dir, rel) != "B" {
		t.Fatal("not rewritten")
	}
	if kept, _ := os.ReadDir(filepath.Join(dir, "staging", "kept")); len(kept) != 0 {
		t.Error("Keepin's own record was set aside")
	}
}
