package owned

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Codex review RC4-01: once Keepin closed a file it wrote, its time proves
// nothing, in the same run too; only the bytes it confirmed do, exactly as
// after a stop.
func TestClosedEndsTheTimeProof(t *testing.T) {
	const rel = "staging/yt-dlp-2026.12.12.part"
	for _, tc := range []struct {
		name, keepin, after string
		proven              bool
	}{
		{"nothing confirmed", "", "other file", false},
		{"other content, same size", "old bytes!", "new bytes!", false},
		{"other content, longer", "old bytes", "old bytez and more", false},
		{"what Keepin confirmed", "old bytes", "old bytes", true},
		{"confirmed, and an unconfirmed tail", "old bytes", "old bytes and the rest", false}, // B1-01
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
				t.Fatal("the file Keepin is writing is not proven")
			}
			l.Closed(rel)
			// Same run: the file at that path is now the one below, with
			// a time after Keepin entered it.
			put(t, dir, rel, tc.after)
			if got := l.Owns(rel); got != tc.proven {
				t.Fatalf("proven after the writer closed it: %v, want %v", got, tc.proven)
			}
			if !tc.proven {
				if err := l.Reserve(rel); !errors.Is(err, ErrForeign) {
					t.Fatalf("reserve: %v, want ErrForeign", err)
				}
				if removed, _ := l.Remove(rel); removed || read(dir, rel) != tc.after {
					t.Fatalf("removed %v; left %q", removed, read(dir, rel))
				}
				return
			}
			// Keepin's own, gone on with in the same run: entered again,
			// proven by its content, then by its writes.
			if err := l.Reserve(rel); err != nil {
				t.Fatalf("reserve of Keepin's own partial: %v", err)
			}
			put(t, dir, rel, tc.after+" more")
			if !l.Owns(rel) {
				t.Fatal("the file being gone on with is not proven")
			}
			// The writer confirms what it wrote before it closes.
			f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := l.Prove(rel, f, int64(len(tc.after+" more"))); err != nil {
				t.Fatal(err)
			}
			f.Close()
			l.Closed(rel)
			if removed, err := l.Remove(rel); !removed {
				t.Fatalf("Keepin's own partial stayed: %v", err)
			}
		})
	}
}

// A replaced file is never reserved in the same run: ErrForeign, as after
// a stop, and it stays whole.
func TestClosedReplacementIsNotReserved(t *testing.T) {
	const rel = "staging/deno-2.1.part"
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	put(t, dir, rel, "Keepin's bytes")
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Prove(rel, f, 14); err != nil {
		t.Fatal(err)
	}
	f.Close()
	l.Closed(rel)
	put(t, dir, rel, "someone's file")
	if err := l.Reserve(rel); !errors.Is(err, ErrForeign) {
		t.Fatalf("reserve: %v, want ErrForeign", err)
	}
	l.RemoveTree("staging")
	if read(dir, rel) != "someone's file" {
		t.Fatal("the other file was changed or removed")
	}
}

// A WriteFile that fails leaves its target proven by its content only, in
// the same run too (RC4-01): a file put there is not Keepin's.
func TestFailedWriteFileIsProvenByContent(t *testing.T) {
	const rel = "staging/yt-dlp-1.part.json"
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.WriteFile(rel, []byte(`{"stored":1}`), nil); err != nil {
		t.Fatal(err)
	}
	fail := func(src, dst string) error { return errors.New("held") }
	if err := l.WriteFile(rel, []byte(`{"stored":2}`), fail); err == nil {
		t.Fatal("the replace did not fail")
	}
	put(t, dir, rel, "milik pengguna")
	if l.Owns(rel) {
		t.Fatal("a file put in place of the record counts as Keepin's")
	}
	l.RemoveTree("staging")
	if read(dir, rel) != "milik pengguna" {
		t.Fatal("the other file was changed or removed")
	}
}

// Independent review of the RC4-01 fix: a Reserve whose ledger cannot be
// saved does not enter the file, so its time proves nothing after.
func TestReserveNotSavedLeavesNoTimeProof(t *testing.T) {
	const rel = "staging/yt-dlp-1.part"
	dir := t.TempDir()
	l := Open(dir, nil)
	if err := l.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	put(t, dir, rel, "Keepin's bytes")
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Prove(rel, f, 14); err != nil {
		t.Fatal(err)
	}
	f.Close()
	l.Closed(rel)
	// The ledger cannot be written from here on.
	ledger := filepath.Join(dir, File)
	if err := os.Chmod(ledger, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(ledger, 0o644)
	if err := l.Reserve(rel); err == nil {
		t.Skip("the ledger could still be saved")
	}
	put(t, dir, rel, "someone's file")
	if l.Owns(rel) {
		t.Fatal("a file put there counts as Keepin's after a Reserve that was not saved")
	}
}
