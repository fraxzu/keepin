package diag

// Written by the independent review of the Phase 5 groundwork; kept as
// regression tests once the findings were fixed.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersonalValuesAreRefused(t *testing.T) {
	l := &Log{Dir: t.TempDir()}
	for _, v := range []string{
		"rr1---sn-xyz.googlevideo.com",             // a host
		"dQw4w9WgXcQ",                              // a YouTube video ID (what was watched)
		"AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-+.a", // 40-char mixed-case token
		"ya29.a0AfH6SMBx",                          // OAuth-like token prefix
		"budi.santoso",                             // a user name (C:\Users\budi.santoso)
		"keepin.my.id",
	} {
		for _, e := range []Event{{Kind: "job", Stage: v}, {Kind: "job", Platform: v}, {Kind: "job", Code: v}, {Kind: "job", Version: v}} {
			if err := l.Record(e); err == nil {
				t.Errorf("%q taken in %+v", v, e)
			}
		}
	}
	if ev, _ := l.Events(); len(ev) != 0 {
		t.Errorf("%d accepted", len(ev))
	}
}

// An entry older than MaxAge stays on disk while the file keeps being
// written: pruning looks at the file's mtime, not the entries.
func TestOldEntriesLeaveTheDisk(t *testing.T) {
	dir := t.TempDir()
	real := time.Now()
	clock := real.Add(-30 * 24 * time.Hour)
	l := &Log{Dir: dir, Now: func() time.Time { return clock }}
	if err := l.Record(Event{Kind: "start", Version: "0.5.0"}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, current)
	// A file of the user's at the name the rewrite once used (RC3-02).
	mine := filepath.Join(dir, current+".tmp")
	os.WriteFile(mine, []byte("milik pengguna"), 0o644)
	// Every few days another start: the file is never 7 days old.
	for d := 25; d >= 0; d -= 5 {
		clock = real.Add(-time.Duration(d) * 24 * time.Hour)
		os.Chtimes(p, clock.Add(-5*24*time.Hour), clock.Add(-5*24*time.Hour))
		if err := l.Record(Event{Kind: "start", Version: "0.5.0"}); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(mine); err != nil || string(b) != "milik pengguna" {
		t.Error("the rewrite wrote over a file of the user's")
	}
	b, _ := os.ReadFile(p)
	lines := strings.Count(string(b), "\n")
	ev, _ := l.Events()
	if lines > len(ev) {
		t.Errorf("%d entries on disk, %d within 7 days: older ones kept beyond MaxAge", lines, len(ev))
	}
}

// A copy a rewrite left at a stop goes at the first entry when its content
// proves it; files merely named alike stay (Codex review RC3-02).
func TestLeftRewriteCopyGoes(t *testing.T) {
	dir := t.TempDir()
	body := "x\n"
	sum := sha256.Sum256([]byte(body))
	left := "." + current + "-0123456789abcdef-" + hex.EncodeToString(sum[:]) + ".tmp"
	mine := []string{"." + current + "-photo.jpg", current + ".tmp", "." + current + "-0123456789abcdef-" + hex.EncodeToString(sum[:]) + ".jpg"}
	os.WriteFile(filepath.Join(dir, left), []byte(body), 0o644)
	for _, n := range mine {
		os.WriteFile(filepath.Join(dir, n), []byte(body), 0o644)
	}
	l := &Log{Dir: dir}
	if err := l.Record(Event{Kind: "start", Version: "0.5.0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, left)); err == nil {
		t.Error("the copy a stop left stayed")
	}
	for _, n := range mine {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("removed: %s", n)
		}
	}
}
