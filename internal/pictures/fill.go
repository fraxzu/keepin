package pictures

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
	"time"
)

const (
	// drawWait bounds the picture of one file, and drawRest is the pause
	// after each, so that a long history is no burst of work.
	drawWait = 20 * time.Second
	drawRest = 150 * time.Millisecond
)

// Saved is a finished download whose picture may be missing.
type Saved struct{ Key, Path string }

// Draw makes a picture from a saved video, no longer than side. It returns
// once ctx ends, also when the system never answers.
type Draw func(ctx context.Context, path string, side int) (image.Image, error)

// Fill gives the videos among files that have no picture one drawn from the
// file itself: those saved before Keepin kept pictures, or while the
// platform's could not be had. It works through them one at a time until ctx
// ends, tries each once and passes over what fails. wanted reports whether
// the history still holds a key; what left it meanwhile keeps no picture.
func (s *Store) Fill(ctx context.Context, files []Saved, wanted func(key string) bool, draw Draw) {
	stuck := map[string]bool{} // drives that did not answer
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		drive := filepath.VolumeName(f.Path)
		if !video(f.Path) || stuck[drive] || s.Has(f.Key) || !wanted(f.Key) {
			continue
		}
		one, cancel := context.WithTimeout(ctx, drawWait)
		img, err := draw(one, f.Path, Side)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			stuck[drive] = true // whoever asked it still waits: nobody else does
		}
		if err == nil && img != nil && ctx.Err() == nil && wanted(f.Key) && s.PutImage(f.Key, img) == nil && !wanted(f.Key) {
			s.Remove(f.Key) // it left while its picture was written
		}
		select {
		case <-ctx.Done():
		case <-time.After(drawRest):
		}
	}
}

// video reports a file that has a picture to draw: sound keeps its note.
func video(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".webm":
		return true
	}
	return false
}
