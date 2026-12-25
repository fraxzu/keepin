package main

import (
	"context"
	"image"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/owned"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/settings"
)

// The history's videos get their pictures from the saved files, and with the
// history off nothing is added.
func TestDrawMissing(t *testing.T) {
	dir := t.TempDir()
	hist := history.New(filepath.Join(dir, "history.json"), nil)
	if err := hist.Load(); err != nil {
		t.Fatal(err)
	}
	for _, e := range []history.Entry{{Key: "a1", Path: "a.mp4"}, {Key: "b2", Path: "b.mp3"}} {
		if err := hist.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	store := &settings.Store{Path: filepath.Join(dir, "settings.json")}
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	pics := pictures.New(owned.Open(dir, nil), nil)
	asked := 0
	draw := func(context.Context, string, int) (image.Image, error) {
		asked++
		return image.NewRGBA(image.Rect(0, 0, 16, 9)), nil
	}
	keep := func(on bool) {
		if _, err := store.Update(func(s *settings.Settings) { s.History = &on }); err != nil {
			t.Fatal(err)
		}
	}
	keep(false)
	drawMissing(t.Context(), pics, hist, store, draw)
	if asked != 0 || pics.Has("a1") {
		t.Fatal("drew a picture with the history off")
	}
	keep(true)
	drawMissing(t.Context(), pics, hist, store, draw)
	drawMissing(t.Context(), pics, hist, store, draw)
	if asked != 1 || !pics.Has("a1") || pics.Has("b2") {
		t.Fatalf("drew %d pictures", asked)
	}
}
