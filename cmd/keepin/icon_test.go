package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestAppIconTransparency(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(appIcon()))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	for _, x := range []int{b.Min.X, b.Max.X - 1} {
		for _, y := range []int{b.Min.Y, b.Max.Y - 1} {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				t.Errorf("corner (%d, %d) alpha = %d, want 0", x, y, a)
			}
		}
	}
	if _, _, _, a := img.At(b.Dx()/2, b.Dy()/2).RGBA(); a != 0xffff {
		t.Error("center of icon should be opaque")
	}
}
