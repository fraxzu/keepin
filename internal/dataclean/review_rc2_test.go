package dataclean

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReviewRC2Uninstall(t *testing.T) {
	d := t.TempDir()
	files := []string{"cache/yt-dlp/my-videos/footage.m4v", "cache/deno/holiday.webm", "cache/deno/project/subtitles.srt", "cache/yt-dlp/my-videos/holiday.mp4", "cache/deno/budget.xlsx", "staging/film.mp4", "photos/home.jpg"}
	for _, f := range files {
		write(t, d, f, "personal")
	}
	write(t, d, "settings.json", "{}")
	if _, err := Remove(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("control: settings not removed")
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(d, filepath.FromSlash(f)))
		if err != nil || string(b) != "personal" {
			t.Errorf("personal file removed: %s", f)
		} else {
			t.Logf("preserved %s", f)
		}
	}
}
