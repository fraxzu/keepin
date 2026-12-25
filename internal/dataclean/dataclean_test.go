package dataclean

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/owned"
)

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// U18 and PRD 9.4 (Codex review RC2-02): only what Keepin can prove is
// its own goes, by its fixed state-file names, its ledger, or its
// component record with the right hash; every other file stays, whatever
// its name, type or folder, cache\ included.
func TestRemoveOnlyWhatKeepinManages(t *testing.T) {
	dir := t.TempDir()
	state := []string{
		"settings.json", "history.json", "queue.json", "window.json", "window.json.damaged",
		ownTemp("settings.json"), "history.json.damaged", ownTemp("queue.json.damaged"), "updates/" + ownTemp("manifest.json"), "logs/" + ownTemp("keepin.log"),
		"logs/keepin.log", "logs/keepin.1.log",
		"updates/update.json", "updates/manifest.json", "updates/manifest-beta.json", "updates/apply.json",
	}
	ledgered := []string{
		"updates/Keepin-0123456789abcdef.exe", "updates/Keepin-0123456789abcdef.exe.part",
		"staging/deno-2.9.9.part", "staging/yt-dlp-2026.12.12.part.json", "staging/ffmpeg-ab12cd/files/ffmpeg.exe",
	}
	recorded := []string{
		"bin/yt-dlp/2026.12.12/yt-dlp.exe",
		"bin/ffmpeg/n9.1-7-gb19b76de55/ffmpeg.exe", "bin/ffmpeg/n9.1-7-gb19b76de55/avcodec-63.dll",
	}
	user := []string{
		"Video saya.mp4", "catatan.txt",
		"logs/rekaman.mp4", "updates/Keepin-setup-lama.exe", "updates/Keepin-0123.exe",
		"updates/Keepin-fedcba9876543210.exe", // named like a download, never Keepin's
		"bin/yt-dlp/2026.12.12/lagu.mp3", "bin/milik-saya/alat.exe",
		"bin/yt-dlp/2026.11.01/yt-dlp.exe", // a version folder no record or ledger proves
		"cache/yt-dlp/youtube-nsig/abc.json", "cache/deno/dep_analysis_cache_v2", "cache/milik-saya.json",
		"staging/simpanan.mp4", "staging/ffmpeg-ab12cd/klip.mp4", "staging/.yt-dlp-2026.12.12.part.json-77",
		// Named like an atomic write's copy, by an earlier Keepin or the
		// user: nothing proves them Keepin's (Codex review RC3-02).
		".settings.json-123456", ".queue.json.damaged-99", ".settings-123.json", ".settings-personal.json",
		".history.json-family.mp4", "updates/.manifest.json-notes.txt", "logs/.keepin.log-photo.jpg",
		"Videos/x/film.mp4",
	}
	l := owned.Open(dir, nil)
	for _, rel := range ledgered {
		if err := l.Reserve(rel); err != nil {
			t.Fatal(err)
		}
		write(t, dir, rel, "keepin")
		// Partial downloads stay open, proven by their confirmed bytes;
		// the rest are sealed.
		if strings.HasSuffix(rel, ".part") {
			prove(t, l, dir, rel)
		} else if err := l.Seal(rel); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range append(state, recorded...) {
		write(t, dir, rel, "keepin")
	}
	for _, rel := range user {
		write(t, dir, rel, "pengguna")
	}
	sum := sha256.Sum256([]byte("keepin"))
	keep := hex.EncodeToString(sum[:])
	write(t, dir, "components.json", `{"schemaVersion":1,"components":{
		"yt-dlp":{"dir":"bin/yt-dlp/2026.12.12","files":{"yt-dlp.exe":"`+keep+`","lagu.mp3":"`+hex64+`"}},
		"ffmpeg":{"dir":"bin/ffmpeg/n9.1-7-gb19b76de55","files":{"ffmpeg.exe":"`+keep+`","avcodec-63.dll":"`+keep+`"}},
		"evil":{"dir":"..","files":{"Video saya.mp4":"`+keep+`"}},
		"../Videos":{"dir":"Videos/x","files":{"film.mp4":"`+keep+`"}},
		"deno":{"dir":"bin/deno/../../Videos/x","files":{"film.mp4":"`+keep+`"}}}}`)
	outside := filepath.Join(t.TempDir(), "di-luar.mp4")
	os.WriteFile(outside, []byte("pengguna"), 0o644)

	rep, err := Remove(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range append(append(append([]string{"components.json", "owned.json"}, state...), ledgered...), recorded...) {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			t.Errorf("Keepin's file kept: %s", rel)
		}
	}
	for _, rel := range user {
		if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err != nil || string(b) != "pengguna" {
			t.Errorf("user file removed or changed: %s (%v)", rel, err)
		}
		if !slices.Contains(rep.Kept, filepath.FromSlash(rel)) {
			t.Errorf("kept list lacks %s", rel)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("a file outside the data folder was touched")
	}
	// Empty folders went; the ones holding user files stayed.
	for _, gone := range []string{"bin/ffmpeg", "staging/deno-2.9.9.part"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(gone))); err == nil {
			t.Errorf("empty folder kept: %s", gone)
		}
	}
}

// A data folder holding only Keepin's files goes entirely.
func TestRemoveEmptiesAKeepinOnlyFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Keepin")
	write(t, dir, "settings.json", "{}")
	write(t, dir, "logs/keepin.log", "x")
	if _, err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("the emptied data folder stayed")
	}
}

// ownTemp is a copy of base an atomic write left, named as WriteAtomic
// names it for the content "keepin".
func ownTemp(base string) string {
	sum := sha256.Sum256([]byte("keepin"))
	return "." + base + "-0123456789abcdef-" + hex.EncodeToString(sum[:]) + ".tmp"
}

// prove records the bytes of the open file rel as confirmed.
func prove(t *testing.T, l *owned.Ledger, dir, rel string) {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	if _, err := l.Prove(rel, f, st.Size()); err != nil {
		t.Fatal(err)
	}
}

const hex64 = "0000000000000000000000000000000000000000000000000000000000000000"

// A version folder that is a junction or link to elsewhere is never
// followed: the files behind it stay.
func TestRemoveNeverFollowsALinkedFolder(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	write(t, elsewhere, "yt-dlp.exe", "pengguna")
	os.MkdirAll(filepath.Join(dir, "bin", "yt-dlp"), 0o755)
	link := filepath.Join(dir, "bin", "yt-dlp", "2026.12.12")
	if err := os.Symlink(elsewhere, link); err != nil {
		// Windows without the symlink privilege: a junction needs none.
		if out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, elsewhere).CombinedOutput(); jerr != nil {
			t.Skipf("no symlink or junction here: %v, %v %s", err, jerr, out)
		}
	}
	write(t, dir, "components.json", `{"schemaVersion":1,"components":{"yt-dlp":{"dir":"bin/yt-dlp/2026.12.12","files":{"yt-dlp.exe":"`+hex64+`"}}}}`)
	if _, err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(elsewhere, "yt-dlp.exe")); err != nil || string(b) != "pengguna" {
		t.Fatal("a file behind a linked folder was removed")
	}
}

// A data folder whose path holds [ ] is read by name, not as a pattern.
func TestRemoveInABracketedFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Keepin [lama]")
	l := owned.Open(dir, nil)
	for _, rel := range []string{"staging/deno-2.9.9.part", "staging/deno-2.9.9.part.json"} {
		l.Reserve(rel)
		write(t, dir, rel, "x")
		prove(t, l, dir, rel)
	}
	if _, err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("staging left in a bracketed folder")
	}
}

// The ledger never follows a junction: an entry reached through one is not
// Keepin's, and the file behind it stays (Codex review RC2-01, RC2-02).
func TestLedgerNeverFollowsAJunction(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	l := owned.Open(dir, nil)
	if err := l.Reserve("staging/x/klip.mp4"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "staging"), 0o755)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "staging", "x"), elsewhere).CombinedOutput(); err != nil {
		t.Skipf("no junction here: %v %s", err, out)
	}
	write(t, elsewhere, "klip.mp4", "pengguna")
	if l.Owns("staging/x/klip.mp4") {
		t.Fatal("owned through a junction")
	}
	l.RemoveTree("staging")
	if b, _ := os.ReadFile(filepath.Join(elsewhere, "klip.mp4")); string(b) != "pengguna" {
		t.Fatal("a file behind a junction was removed")
	}
	// Nor is a file moved through one (reviewer finding: Rename).
	if err := l.Reserve("staging/a.bin"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "staging"), "a.bin", "keepin")
	l.Seal("staging/a.bin")
	if err := l.Rename("staging/a.bin", "staging/x/a.bin"); !errors.Is(err, owned.ErrLink) {
		t.Errorf("a file was moved through a junction, or not reported as one: %v", err)
	}
	// A file behind a junction is not set aside either, and is reported as
	// a link (reviewer finding: not "in use").
	if _, err := l.SetAside("staging/x/klip.mp4"); !errors.Is(err, owned.ErrLink) {
		t.Errorf("set aside through a junction, or not reported as one: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(elsewhere, "a.bin")); err == nil {
		t.Error("a file landed behind a junction")
	}
}

// Reviewer finding: a file is never set aside through a junction at
// staging\kept, which would take it out of the data folder.
func TestSetAsideNeverThroughAJunction(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(dir, "staging"), 0o755)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "staging", "kept"), elsewhere).CombinedOutput(); err != nil {
		t.Skipf("no junction here: %v %s", err, out)
	}
	write(t, dir, "bin/x/catatan.txt", "pengguna")
	l := owned.Open(dir, nil)
	if _, err := l.SetAside("bin/x/catatan.txt"); !errors.Is(err, owned.ErrLink) {
		t.Fatalf("set aside through a junction, or not reported as one: %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatalf("a file landed behind the junction: %v", entries)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bin", "x", "catatan.txt")); string(b) != "pengguna" {
		t.Fatal("the file moved")
	}
}
