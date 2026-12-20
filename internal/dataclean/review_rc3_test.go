package dataclean

import (
	"os"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/owned"
)

func TestReviewRC3OpenReplacement(t *testing.T) {
	for _, mode := range []string{"startup", "uninstall", "sealed-control"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			rel := "staging/yt-dlp-2026.12.12.part"
			target := filepath.Join(dir, filepath.FromSlash(rel))
			l := owned.Open(dir, nil)
			if err := l.Reserve(rel); err != nil {
				t.Fatal(err)
			}
			write(t, dir, rel, "old bytes")
			if mode == "sealed-control" {
				if err := l.Seal(rel); err != nil {
					t.Fatal(err)
				}
			}
			// Simulate shutdown during a transfer, then a different file at the same name.
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			write(t, dir, rel, "other file")
			if mode == "startup" {
				if _, err := components.New(components.Config{Dir: dir}); err != nil {
					t.Fatal(err)
				}
			} else if _, err := Remove(dir); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != "other file" {
				t.Error("unrelated replacement lost after interrupted transfer")
			}
		})
	}
}

func TestReviewRC3Lookalikes(t *testing.T) {
	dir := t.TempDir()
	names := []string{".settings-personal.json", ".history.json-family.mp4", "updates/.manifest.json-notes.txt", "logs/.keepin.log-photo.jpg", "cache/deno/holiday.m4v"}
	for _, name := range names {
		write(t, dir, name, "mine")
	}
	write(t, dir, "settings.json", "{}")
	if _, err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("control: settings not removed")
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(data) != "mine" {
			t.Errorf("personal file was deleted: %s", name)
		}
	}
}
func TestReviewRC3LoadLookalikes(t *testing.T) {
	d := t.TempDir()
	names := []string{".history.json-family.mp4", ".history.json.damaged-photo.jpg", "history-note.txt"}
	for _, name := range names {
		write(t, d, name, "mine")
	}
	f := fsutil.StateFile{Path: filepath.Join(d, "history.json"), Schema: 1}
	var v struct{ SchemaVersion int }
	if err := f.Load(&v); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(d, name))
		if err != nil || string(data) != "mine" {
			t.Errorf("personal file was deleted on Load: %s", name)
		}
	}
}
