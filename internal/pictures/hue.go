package pictures

import (
	"image"
	"math"
)

const (
	// hueSamples is how many points of each side Hue looks at.
	hueSamples = 64
	// HueStep is the distance between the hues Hue tells apart, in degrees.
	HueStep = 15
	// hueBin is the width of a bar of the histogram, and hueReach how far
	// from a hue its neighbors still count for it.
	hueBin, hueReach = 5, 30
	// A point counts between these lightnesses and from this chroma on:
	// near-black, near-white and gray have no hue to speak of.
	minLight, maxLight, minChroma = 0.2, 0.975, 0.04
	// minColor is the least chroma of one hue, over all points, that makes a
	// picture colorful: that of a vivid subject on about 1.5% of it.
	minColor = 0.003
)

// Hue is the main hue of a picture, in degrees of OKLCH and steps of
// HueStep; ok is false for a gray one. The more colorful a point, the more
// it counts. It takes a few milliseconds: call it off the window's thread.
func Hue(img image.Image) (degrees int, ok bool) {
	b := img.Bounds()
	nx, ny := min(b.Dx(), hueSamples), min(b.Dy(), hueSamples)
	if nx <= 0 || ny <= 0 {
		return 0, false
	}
	const bins = 360 / hueBin
	var bars [bins]float64
	for j := range ny {
		for i := range nx {
			// A point is the mean of a few within its cell, which evens out
			// the noise of a film.
			var r, g, bl, a uint32
			for k := range uint32(4) {
				pr, pg, pb, pa := img.At(b.Min.X+(4*i+1+2*int(k%2))*b.Dx()/(4*nx), b.Min.Y+(4*j+1+2*int(k/2))*b.Dy()/(4*ny)).RGBA()
				r, g, bl, a = r+pr, g+pg, bl+pb, a+pa
			}
			if a < 2*0xffff {
				continue // see-through
			}
			l, ca, cb := OKLab(float64(r)/(4*0xffff), float64(g)/(4*0xffff), float64(bl)/(4*0xffff))
			c := math.Hypot(ca, cb)
			if l < minLight || l > maxLight || c < minChroma {
				continue
			}
			h := math.Atan2(cb, ca) * 180 / math.Pi
			bars[(int(math.Round(h/hueBin))+bins)%bins] += c
		}
	}
	// Each hue with its neighbors, the nearer the more, so that one color in
	// several shades wins over a purer one that is rare.
	const reach = hueReach / hueBin
	best, most := 0, 0.0
	for k := range bins {
		sum := 0.0
		for d := -reach; d <= reach; d++ {
			sum += bars[(k+d+bins)%bins] * float64(reach+1-max(d, -d)) / (reach + 1)
		}
		if sum > most {
			best, most = k, sum
		}
	}
	if most < minColor*float64(nx*ny) {
		return 0, false
	}
	return (best*hueBin + HueStep/2) / HueStep * HueStep % 360, true
}

// OKLab gives the lightness and the two color axes of an sRGB color whose
// parts run from 0 to 1.
func OKLab(r, g, b float64) (l, ca, cb float64) {
	r, g, b = linear(r), linear(g), linear(b)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*x + 0.793617785*y - 0.0040720468*z,
		1.9779984951*x - 2.428592205*y + 0.4505937099*z,
		0.0259040371*x + 0.7827717662*y - 0.808675766*z
}

func linear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}
