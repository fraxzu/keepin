package dataclean

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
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

// U18 and PRD 9.4: only what Keepin manages goes; the user's files stay
// wherever they are in the data folder, with the folders holding them.
func TestRemoveOnlyWhatKeepinManages(t *testing.T) {
	dir := t.TempDir()
	managed := []string{
		"settings.json", "history.json", "queue.json", "components.json",
		".settings.json-123456", "history.json.damaged", ".queue.json.damaged-99",
		"logs/keepin.log", "logs/keepin.1.log",
		"updates/update.json", "updates/manifest.json", "updates/apply.json",
		"updates/Keepin-0123456789abcdef.exe", "updates/Keepin-0123456789abcdef.exe.part",
		"bin/yt-dlp/2026.12.12/yt-dlp.exe",
		"bin/yt-dlp/2026.11.01/yt-dlp.exe", // an older version the release installs too
		"bin/ffmpeg/n9.1-7-gb19b76de55/ffmpeg.exe", "bin/ffmpeg/n9.1-7-gb19b76de55/avcodec-63.dll",
		"staging/deno-2.9.9.part", "staging/ffmpeg-ab12cd/bin/ffmpeg.exe",
		"cache/yt-dlp/youtube-nsig/abc.json", "cache/deno/dep_analysis_cache_v2", "cache/deno/npm/registry.json",
		".settings-123.json", "staging/yt-dlp-2026.12.12.part.json", "staging/.yt-dlp-2026.12.12.part.json-77",
	}
	user := []string{
		"Video saya.mp4", "catatan.txt",
		"logs/rekaman.mp4", "updates/Keepin-setup-lama.exe", "updates/Keepin-0123.exe",
		"bin/yt-dlp/2026.12.12/lagu.mp3", "bin/milik-saya/alat.exe",
		"cache/yt-dlp/foto.jpg", "cache/milik-saya.json", "staging/simpanan.mp4", "staging/ffmpeg-ab12cd/klip.mp4",
		"Videos/x/film.mp4",
	}
	for _, rel := range managed {
		write(t, dir, rel, "keepin")
	}
	for _, rel := range user {
		write(t, dir, rel, "pengguna")
	}
	write(t, dir, "components.json", `{"schemaVersion":1,"components":{
		"yt-dlp":{"dir":"bin/yt-dlp/2026.12.12","files":{"yt-dlp.exe":"`+hex64+`"}},
		"ffmpeg":{"dir":"bin/ffmpeg/n9.1-7-gb19b76de55","files":{"ffmpeg.exe":"`+hex64+`","avcodec-63.dll":"`+hex64+`"}},
		"evil":{"dir":"..","files":{"Video saya.mp4":"`+hex64+`"}},
		"../Videos":{"dir":"Videos/x","files":{"film.mp4":"`+hex64+`"}},
		"deno":{"dir":"bin/deno/../../Videos/x","files":{"film.mp4":"`+hex64+`"}}}}`)
	outside := filepath.Join(t.TempDir(), "di-luar.mp4")
	os.WriteFile(outside, []byte("pengguna"), 0o644)

	rep, err := Remove(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range managed {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			t.Errorf("managed file kept: %s", rel)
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
	for _, gone := range []string{"bin/ffmpeg", "bin/yt-dlp/2026.11.01"} {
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
	write(t, dir, "staging/deno-2.9.9.part", "x")
	write(t, dir, "staging/deno-2.9.9.part.json", "{}")
	if _, err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("staging left in a bracketed folder")
	}
}
