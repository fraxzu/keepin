//go:build windows

package hostfs

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Each corner of a picture has its own color: upside down, mirrored or with
// red and blue exchanged, it is another picture. Windows draws images too,
// so no video is needed.
func TestShellThumbnail(t *testing.T) {
	red, green, blue, yellow := color.RGBA{220, 20, 20, 255}, color.RGBA{20, 200, 20, 255}, color.RGBA{20, 20, 220, 255}, color.RGBA{230, 230, 20, 255}
	for _, size := range []image.Point{{800, 400}, {300, 900}} {
		img := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
		for y := range size.Y {
			for x := range size.X {
				c := red
				switch left, top := x < size.X/2, y < size.Y/2; {
				case top && !left:
					c = green
				case !top && left:
					c = blue
				case !top:
					c = yellow
				}
				img.SetRGBA(x, y, c)
			}
		}
		path := filepath.Join(t.TempDir(), "sudut é 한.png")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
			t.Fatal(err)
		}
		got, err := shellThumbnail(path, 200)
		if err != nil {
			t.Skipf("the Shell draws no pictures here: %v", err)
		}
		b := got.Bounds()
		if max(b.Dx(), b.Dy()) != 200 || abs(b.Dx()*size.Y-b.Dy()*size.X) > 2*max(size.X, size.Y) {
			t.Errorf("%v became %v", size, b)
		}
		for _, at := range []struct {
			name string
			x, y int
			want color.RGBA
		}{{"top left", 1, 1, red}, {"top right", 3, 1, green}, {"bottom left", 1, 3, blue}, {"bottom right", 3, 3, yellow}} {
			r, g, bl, a := got.At(at.x*b.Dx()/4, at.y*b.Dy()/4).RGBA()
			if abs(int(r>>8)-int(at.want.R)) > 12 || abs(int(g>>8)-int(at.want.G)) > 12 || abs(int(bl>>8)-int(at.want.B)) > 12 || a != 0xffff {
				t.Errorf("%v, %s: %d %d %d %d, want %v", size, at.name, r>>8, g>>8, bl>>8, a>>8, at.want)
			}
		}
	}
}

func abs(n int) int { return max(n, -n) }

// What has no picture gives an error, never the icon of its type.
func TestThumbnailOfNoVideo(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"broken.mp4", "empty.webm", "notes.txt"} {
		body := []byte("not a video")
		if n == "empty.webm" {
			body = nil
		}
		if err := os.WriteFile(filepath.Join(dir, n), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for _, n := range []string{"broken.mp4", "empty.webm", "notes.txt", "gone.mp4"} {
		if img, err := Thumbnail(ctx, filepath.Join(dir, n), 200); err == nil {
			t.Errorf("%s has a picture of %v", n, img.Bounds())
		}
	}
	cancel()
	if _, err := Thumbnail(ctx, filepath.Join(dir, "broken.mp4"), 200); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
}
