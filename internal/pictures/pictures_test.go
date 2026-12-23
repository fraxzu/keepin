package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/owned"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func open(t *testing.T) (*Store, string) {
	dir := t.TempDir()
	return New(owned.Open(dir, nil), nil), dir
}

func TestPutMakesItSmallAndTells(t *testing.T) {
	s, _ := open(t)
	var told []string
	s.OnChange(func(k string) { told = append(told, k) })
	if s.Get("a1") != nil {
		t.Fatal("a picture before any was kept")
	}
	if err := s.Put("a1", pngOf(t, 1920, 1080)); err != nil {
		t.Fatal(err)
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(s.Get("a1")))
	if err != nil || kind != "jpeg" || cfg.Width != Side || cfg.Height != 360 {
		t.Fatalf("kept %v %s %v", cfg, kind, err)
	}
	if len(told) != 1 || told[0] != "a1" {
		t.Fatalf("told %v", told)
	}
}

// A key names a file: nothing but Keepin's own keys reaches the disk.
func TestKeysCannotLeaveTheFolder(t *testing.T) {
	s, dir := open(t)
	out := filepath.Join(dir, "queue.jpg")
	if err := os.WriteFile(out, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"", "../queue", `..\queue`, "a/b", "A1", strings.Repeat("a", 65)} {
		if s.Put(k, pngOf(t, 4, 4)) == nil {
			t.Errorf("key %q was taken", k)
		}
		if s.Get(k) != nil {
			t.Errorf("key %q was read", k)
		}
		s.Remove(k)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal("a file outside the folder went")
	}
}

func TestNotAPictureIsRefused(t *testing.T) {
	s, _ := open(t)
	if s.Put("a1", []byte("<html>")) == nil || s.Get("a1") != nil {
		t.Fatal("kept what is no picture")
	}
}

func TestFetchOnceAndFailureIsQuiet(t *testing.T) {
	s, _ := open(t)
	n := 0
	good := pngOf(t, 8, 8)
	from := func(ctx context.Context, accept func([]byte) error) ([]byte, error) {
		n++
		if accept([]byte("no")) == nil || accept(good) != nil {
			t.Error("accept judges wrongly")
		}
		return good, nil
	}
	s.Fetch("b2", func(context.Context, func([]byte) error) ([]byte, error) { return nil, errors.New("offline") })
	if s.Get("b2") != nil {
		t.Fatal("a failed fetch kept something")
	}
	s.Fetch("b2", from)
	s.Fetch("b2", from)
	if n != 1 || s.Get("b2") == nil {
		t.Fatalf("fetched %d times", n)
	}
}

// Keep and Remove take away only what Keepin made (PRD 9.6).
func TestKeepRemovesOnlyItsOwn(t *testing.T) {
	s, dir := open(t)
	for _, k := range []string{"a1", "b2", "c3"} {
		if err := s.Put(k, pngOf(t, 8, 8)); err != nil {
			t.Fatal(err)
		}
	}
	theirs := filepath.Join(dir, Dir, "d4.jpg")
	if err := os.WriteFile(theirs, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Remove("c3")
	s.Keep(map[string]bool{"a1": true})
	if s.Get("a1") == nil || s.Get("b2") != nil || s.Get("c3") != nil {
		t.Fatal("kept the wrong pictures")
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Fatal("a file Keepin did not make was removed")
	}
}
