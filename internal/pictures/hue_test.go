package pictures

import (
	"image"
	"image/color"
	"math/rand/v2"
	"testing"
)

// drawn is a 320 by 180 picture of what at gives.
func drawn(at func(x, y int) color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			img.Set(x, y, at(x, y))
		}
	}
	return img
}

func plain(c color.Color) func(x, y int) color.Color {
	return func(int, int) color.Color { return c }
}

func TestHue(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	noise := func(v, by int) uint8 { return uint8(min(max(v+rnd.IntN(2*by+1)-by, 0), 255)) }
	for _, c := range []struct {
		name string
		at   func(x, y int) color.Color
		want int
		ok   bool
	}{
		{"red", plain(color.RGBA{220, 30, 30, 255}), 30, true},
		{"blue", plain(color.RGBA{30, 60, 220, 255}), 270, true},
		{"green", plain(color.RGBA{40, 160, 60, 255}), 150, true},
		{"pink, near where degrees start over", plain(color.RGBA{230, 60, 130, 255}), 0, true},
		{"gray", plain(color.RGBA{128, 128, 128, 255}), 0, false},
		{"black", plain(color.Black), 0, false},
		{"white", plain(color.White), 0, false},
		{"blue too dark to see", plain(color.RGBA{0, 0, 24, 255}), 0, false},
		{"see-through", plain(color.RGBA{}), 0, false},
		{"black and white with noise", func(x, y int) color.Color {
			v := 255 * x / 320
			return color.RGBA{noise(v, 24), noise(v, 24), noise(v, 24), 255}
		}, 0, false},
		{"a small vivid subject on black", func(x, y int) color.Color {
			if x > 140 && x < 190 && y > 70 && y < 110 { // 3.5% of it
				return color.RGBA{30, 80, 230, 255}
			}
			return color.RGBA{8, 8, 8, 255}
		}, 270, true},
		{"a dull sky over a vivid field", func(x, y int) color.Color {
			if y > 90 {
				return color.RGBA{50, 160, 50, 255}
			}
			return color.RGBA{150, 165, 185, 255}
		}, 150, true},
	} {
		img := drawn(c.at)
		got, ok := Hue(img)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %d, %v; want %d, %v", c.name, got, ok, c.want, c.ok)
		}
		if ok && got%HueStep != 0 {
			t.Errorf("%s: %d is between steps", c.name, got)
		}
		// As kept: a JPEG, whose own noise changes nothing.
		kept, err := Decode(Encode(img))
		if err != nil {
			t.Fatal(err)
		}
		if again, ok := Hue(kept); again != c.want || ok != c.ok {
			t.Errorf("%s as JPEG: %d, %v", c.name, again, ok)
		}
	}
	for _, r := range []image.Rectangle{{}, image.Rect(5, 5, 6, 6)} {
		if _, ok := Hue(image.NewRGBA(r)); ok {
			t.Errorf("%v has a hue", r)
		}
	}
}

func BenchmarkHue(b *testing.B) {
	img, _ := Decode(Encode(drawn(func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 90, 255} })))
	for b.Loop() {
		Hue(img)
	}
}
