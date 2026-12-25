// Package pictures keeps a small picture of each video in Keepin's own
// data folder, so that the queue and the history show it offline, after a
// restart and once the platform's address of it expired (PRD 5.4, 10.1).
// It is part of the shared core.
package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // TikTok serves its covers as WebP

	"keepin.my.id/desktop/internal/owned"
)

const (
	// Dir is the folder of the pictures in the data folder.
	Dir = "pictures"
	// Side is the longer side of a kept picture, in pixels.
	Side = 640
	// maxPixels refuses an image that would take too much memory.
	maxPixels = 40_000_000
	// fetchWait bounds the download of one video's picture.
	fetchWait = 40 * time.Second
)

// Store keeps the pictures, by the key of the job and its history entry.
// Its methods are safe for concurrent use.
type Store struct {
	ledger  *owned.Ledger
	replace func(src, dst string) error
	// turns bounds the pictures downloaded at once.
	turns chan struct{}

	mu       sync.Mutex
	listener func(key string)
}

// New returns the store in the ledger's data folder. replace replaces a
// file in one step (os.Rename when nil).
func New(l *owned.Ledger, replace func(src, dst string) error) *Store {
	return &Store{ledger: l, replace: replace, turns: make(chan struct{}, 2)}
}

// OnChange sets what hears of a new picture, from any goroutine.
func (s *Store) OnChange(fn func(key string)) {
	s.mu.Lock()
	s.listener = fn
	s.mu.Unlock()
}

var validKey = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

func rel(key string) string { return Dir + "/" + key + ".jpg" }

// Get returns the picture of key, nil while there is none.
func (s *Store) Get(key string) []byte {
	if !validKey.MatchString(key) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.ledger.Dir(), Dir, key+".jpg"))
	if err != nil {
		return nil
	}
	return b
}

// Has reports whether key has a picture.
func (s *Store) Has(key string) bool {
	if !validKey.MatchString(key) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.ledger.Dir(), Dir, key+".jpg"))
	return err == nil
}

// Put keeps a picture as the platform gave it: made smaller, as JPEG.
func (s *Store) Put(key string, data []byte) error {
	img, err := Decode(data)
	if err != nil {
		return err
	}
	return s.PutImage(key, img)
}

// PutImage is Put for a picture already read.
func (s *Store) PutImage(key string, img image.Image) error {
	if !validKey.MatchString(key) {
		return errors.New("pictures: not a key")
	}
	if err := s.ledger.WriteFile(rel(key), Encode(Fit(img, Side)), s.replace); err != nil {
		return err
	}
	s.mu.Lock()
	fn := s.listener
	s.mu.Unlock()
	if fn != nil {
		fn(key)
	}
	return nil
}

// Fetch keeps the picture from gives, unless key has one. from downloads
// a picture that accept can read. A video without one is no failure.
func (s *Store) Fetch(key string, from func(ctx context.Context, accept func([]byte) error) ([]byte, error)) {
	s.turns <- struct{}{}
	defer func() { <-s.turns }()
	if s.Get(key) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), fetchWait)
	defer cancel()
	data, err := from(ctx, func(b []byte) error { _, err := Decode(b); return err })
	if err == nil {
		_ = s.Put(key, data)
	}
}

// Keep removes every picture but those of keys. Only files Keepin made
// are removed.
func (s *Store) Keep(keys map[string]bool) {
	for _, p := range s.ledger.Paths() {
		name, ok := strings.CutPrefix(p, Dir+"/")
		if key, jpg := strings.CutSuffix(name, ".jpg"); ok && !(jpg && keys[key]) && !strings.HasSuffix(name, ".new") {
			_, _ = s.ledger.Remove(p)
		}
	}
}

// Remove removes the picture of key, if Keepin made it.
func (s *Store) Remove(key string) {
	if validKey.MatchString(key) {
		_, _ = s.ledger.Remove(rel(key))
	}
}

// Decode reads a JPEG, PNG, GIF or WebP of a bearable size.
func Decode(data []byte) (image.Image, error) {
	head, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if head.Width <= 0 || head.Height <= 0 || head.Width > maxPixels/head.Height {
		return nil, errors.New("picture too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// Fit returns img no longer than side.
func Fit(img image.Image, side int) image.Image {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	if long <= side {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, max(b.Dx()*side/long, 1), max(b.Dy()*side/long, 1)))
	draw.BiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	return out
}

// Encode writes img as JPEG, nil when it cannot.
func Encode(img image.Image) []byte {
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}) != nil {
		return nil
	}
	return buf.Bytes()
}
