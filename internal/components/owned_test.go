package components

import (
	"os"
	"path/filepath"
	"testing"
)

func mine(t *testing.T, p string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("milik pengguna"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stillMine(t *testing.T, p string) {
	t.Helper()
	if b, err := os.ReadFile(p); err != nil || string(b) != "milik pengguna" {
		t.Errorf("the user's file %s changed or went: %q %v", filepath.Base(p), b, err)
	}
}

// Codex review RC2-01: an upgrade removes the old version's files Keepin
// made, and keeps a file the user put in that folder (with the folder).
func TestUpgradeKeepsTheUsersFile(t *testing.T) {
	e := newEnv(t)
	r1 := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r1)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	note := filepath.Join(e.dir, "bin", "yt-dlp", "1", "catatan.txt")
	mine(t, note)
	r2 := e.pub.exeRelease("2", []byte("tool 2"))
	m2 := e.manager(t, r2)
	m2.Install(YtDlp)
	if s := settle(t, m2, YtDlp); s.Phase != Ready || s.Installed.Version != "2" {
		t.Fatalf("upgrade: %+v %v", s, s.Err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")); err == nil {
		t.Error("the old version's file stayed")
	}
	stillMine(t, note)
}

// Hapus removes Keepin's files of the component and keeps the user's.
func TestRemoveKeepsTheUsersFile(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	note := filepath.Join(e.dir, "bin", "yt-dlp", "1", "catatan.txt")
	mine(t, note)
	if err := m.Remove(YtDlp); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")); err == nil {
		t.Error("Keepin's file stayed after Hapus")
	}
	stillMine(t, note)
	// And after a restart's sweep.
	e.manager(t, r)
	stillMine(t, note)
}

// Perbaiki over a changed file: the new file goes in; the changed one,
// which Keepin can no longer prove is its own, is kept whole aside; the
// user's file in the folder stays.
func TestRepairKeepsWhatItCannotProve(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	exe := filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")
	os.WriteFile(exe, []byte("tool 1 changed"), 0o755)
	note := filepath.Join(e.dir, "bin", "yt-dlp", "1", "catatan.txt")
	mine(t, note)
	m2 := e.manager(t, r)
	m2.Verify(YtDlp)
	waitVerified(t, m2, YtDlp)
	m2.Install(YtDlp)
	if s := settle(t, m2, YtDlp); s.Phase != Ready {
		t.Fatalf("repair: %+v %v", s, s.Err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "tool 1" {
		t.Fatalf("repaired file = %q", b)
	}
	stillMine(t, note)
	kept, _ := filepath.Glob(filepath.Join(e.dir, "staging", "kept", "*tool.exe"))
	if len(kept) != 1 {
		t.Fatalf("the changed file was not kept aside: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "tool 1 changed" {
		t.Errorf("kept aside = %q", b)
	}
}

// Reviewer finding: a partial download an earlier Keepin (rc.2) left at
// the fixed path, which the ledger never knew, does not block an install:
// it is moved whole into staging\kept and the install goes on.
func TestEarlierPartialDoesNotBlock(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	part := m.partPath(r)
	os.MkdirAll(filepath.Dir(part), 0o755)
	os.WriteFile(part, []byte("bagian lama"), 0o644)
	os.WriteFile(part+".json", []byte(`{"schemaVersion":1}`), 0o644)
	m = e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("install over an earlier partial: %+v %v", s, s.Err)
	}
	kept, _ := filepath.Glob(filepath.Join(e.dir, "staging", "kept", "*"+filepath.Base(part)))
	if len(kept) != 1 {
		t.Fatalf("the earlier partial was not kept aside: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "bagian lama" {
		t.Errorf("kept aside = %q", b)
	}
}

// Reviewer finding: a ledger of a newer Keepin is held, never written
// over, and still lets this Keepin install and remove what it made now.
func TestHeldLedgerStillInstalls(t *testing.T) {
	e := newEnv(t)
	newer := []byte(`{"schemaVersion":99,"files":{"bin/yt-dlp/9/x":{}}}`)
	os.WriteFile(filepath.Join(e.dir, "owned.json"), newer, 0o644)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("install with a held ledger: %+v %v", s, s.Err)
	}
	if err := m.Remove(YtDlp); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")); err == nil {
		t.Error("what this Keepin made now stayed after Hapus")
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "owned.json")); string(b) != string(newer) {
		t.Errorf("the newer ledger was written over: %s", b)
	}
}

// Reviewer finding: a proven record does not prove the partial bytes
// beside it. Bytes Keepin cannot prove are not gone on from: they are
// kept aside whole and the package is downloaded in full.
func TestUnprovenPartialBytesAreNotUsed(t *testing.T) {
	e, r, h, content := cutEnv(t, 0)
	m := e.manager(t, r)
	part := m.partPath(r)
	os.MkdirAll(filepath.Dir(part), 0o755)
	os.WriteFile(part, content[:1000], 0o644) // not entered in the ledger
	m.savePartial(r, &partial{SchemaVersion: 1, Asset: r.Asset, URL: r.URL, Size: r.Size, SHA256: r.SHA256, ETag: `"v1"`, Stored: 1000})
	e.dec.SetDecision(YtDlp, Granted, r.Publisher)
	m = e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatal(s, s.Err)
	}
	if h.sentBytes() != int64(len(content)) {
		t.Errorf("went on from bytes Keepin cannot prove: %d of %d sent, ranges %q", h.sentBytes(), len(content), h.ranges)
	}
	kept, _ := filepath.Glob(filepath.Join(e.dir, "staging", "kept", "*"+filepath.Base(part)))
	if len(kept) != 1 {
		t.Fatalf("the unproven bytes were not kept aside: %v", kept)
	}
}
