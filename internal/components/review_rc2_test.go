package components

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReviewRC2Startup(t *testing.T) {
	d := t.TempDir()
	files := []string{"staging/film.mp4", "staging/project/pribadi.mp3", "bin/yt-dlp/old/klip.mp4", "bin/ffmpeg/music/lokal.m4a", "videos/film.mp4"}
	for _, f := range files {
		p := filepath.Join(d, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("personal"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := New(Config{Dir: d}); err != nil {
		t.Fatal(err)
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
