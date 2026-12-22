//go:build cgo

package mp3

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/media/mp3check"
)

// Runs on a device with sound to convert, whose folder KEEPIN_MP3_IN names:
// see docs/DEVELOPMENT.md.
func TestConvert(t *testing.T) {
	dir := os.Getenv("KEEPIN_MP3_IN")
	if dir == "" {
		t.Skip("KEEPIN_MP3_IN names no folder")
	}
	if !Available() {
		t.Fatal("built without LAME: run cmd/keepin-mobile/fetch first")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	whole := ""
	for _, in := range files {
		if filepath.Ext(in) != ".bad" {
			whole = in
		}
		t.Run(filepath.Base(in), func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out.mp3")
			var last int64
			began := time.Now()
			err := Convert(context.Background(), in, out, func(us int64) {
				if us < last {
					t.Errorf("progress went back from %d to %d", last, us)
				}
				last = us
			})
			if filepath.Ext(in) == ".bad" {
				if !errors.Is(err, ErrMedia) {
					t.Fatalf("a damaged file: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			rep, err := mp3check.File(out, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if keep := os.Getenv("KEEPIN_MP3_OUT"); keep != "" {
				b, _ := os.ReadFile(out)
				_ = os.WriteFile(filepath.Join(keep, filepath.Base(in)+".mp3"), b, 0o644)
			}
			t.Logf("%v at %d Hz, %d channels, %d bytes, in %v", rep.Duration, rep.SampleRate, rep.Channels, rep.Size, time.Since(began))

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			began = time.Now()
			if err := Convert(ctx, in, out, func(int64) {}); err != nil && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("stopped: %v", err)
			}
			if d := time.Since(began); d > 3*time.Second {
				t.Errorf("stopping took %v", d)
			}
		})
	}
	if err := Convert(context.Background(), whole, filepath.Join(t.TempDir(), "none", "out.mp3"), func(int64) {}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is not there: %v", err)
	}
}
