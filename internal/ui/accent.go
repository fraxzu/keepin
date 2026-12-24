package ui

import (
	"fmt"
	"image"
	"math"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/settings"
)

// The colors that follow a video's picture (Settings > Appearance > Follow
// the video's picture): a palette for each hue pictures.Hue tells apart,
// made as the tints were. Its name, such as "hue:210", is known to Theme
// and FieldColors, but is never saved nor offered as a tint.

// grayPicture is what TintOf says of a picture without a hue.
const grayPicture = "gray"

func hueTint(degrees int) string { return fmt.Sprintf("hue:%d", degrees) }

// hues are the palettes by name.
var hues = func() map[string]colors {
	all := map[string]colors{}
	for h := 0; h < 360; h += pictures.HueStep {
		all[hueTint(h)] = hueColors(float64(h))
	}
	return all
}()

// colorsOf are the colors of a tint or of a hue, Keepin's own for a name it
// does not know.
func colorsOf(tint string) colors {
	if c, ok := tints[tint]; ok {
		return c
	}
	if c, ok := hues[tint]; ok {
		return c
	}
	return tints[settings.TintKeepin]
}

// hueColors gives Keepin's own colors another hue: each role keeps its
// lightness, and with it its contrast, and takes a little chroma.
func hueColors(h float64) colors {
	k := tints[settings.TintKeepin]
	quiet := func(own [2]string, light, dark float64) [2]string {
		return [2]string{oklch(lightness(own[0]), light, h), oklch(lightness(own[1]), dark, h)}
	}
	// What is white in Keepin's own light colors, or nearly, goes a little
	// darker, for its hue to show.
	tinted := func(own [2]string, l, light, dark float64) [2]string {
		return [2]string{oklch(l, light, h), oklch(lightness(own[1]), dark, h)}
	}
	return colors{
		background:  tinted(k.background, 0.988, 0.006, 0.012),
		nav:         tinted(k.nav, 0.962, 0.014, 0.016),
		surface:     [2]string{k.surface[0], oklch(lightness(k.surface[1]), 0.018, h)},
		text:        quiet(k.text, 0.020, 0.012),
		muted:       quiet(k.muted, 0.025, 0.022),
		hairline:    quiet(k.hairline, 0.014, 0.018),
		controlEdge: quiet(k.controlEdge, 0.035, 0.032),
		hover:       quiet(k.hover, 0.014, 0.022),
		pressed:     quiet(k.pressed, 0.022, 0.026),
		track:       quiet(k.track, 0.022, 0.028),
		chosenRow:   tinted(k.chosenRow, 0.972, 0.012, 0.016),
		neutralBg:   quiet(k.neutralBg, 0.016, 0.022),
		primary:     [2]string{oklch(0.45, 0.11, h), oklch(0.80, 0.09, h)},
		onPrimary:   [2]string{"#FFFFFF", oklch(0.19, 0.02, h)},
	}
}

// lightness is the OKLCH lightness of a #rrggbb color.
func lightness(hex string) float64 {
	var r, g, b uint8
	fmt.Sscanf(hex, "#%02X%02X%02X", &r, &g, &b)
	l, _, _ := pictures.OKLab(float64(r)/255, float64(g)/255, float64(b)/255)
	return l
}

// oklch is a color of OKLCH as #rrggbb, with less chroma where sRGB has not
// that much.
func oklch(l, c, h float64) string {
	sin, cos := math.Sincos(h * math.Pi / 180)
	for ; ; c -= 0.001 {
		a, b := c*cos, c*sin
		x := cube(l + 0.3963377774*a + 0.2158037573*b)
		y := cube(l - 0.1055613458*a - 0.0638541728*b)
		z := cube(l - 0.0894841775*a - 1.291485548*b)
		rgb := [3]float64{
			4.0767416621*x - 3.3077115913*y + 0.2309699292*z,
			-1.2684380046*x + 2.6097574011*y - 0.3413193965*z,
			-0.0041960863*x - 0.7034186147*y + 1.707614701*z,
		}
		if c > 0 && (min(rgb[0], rgb[1], rgb[2]) < -1e-4 || max(rgb[0], rgb[1], rgb[2]) > 1.0001) {
			continue
		}
		var out [3]uint8
		for i, v := range rgb {
			v = min(max(v, 0), 1)
			if v <= 0.0031308 {
				v *= 12.92
			} else {
				v = 1.055*math.Pow(v, 1/2.4) - 0.055
			}
			out[i] = uint8(math.Round(v * 255))
		}
		return fmt.Sprintf("#%02X%02X%02X", out[0], out[1], out[2])
	}
}

func cube(v float64) float64 { return v * v * v }

// TintOf names the colors a picture asks for. It takes a few milliseconds:
// call it off the window's thread.
func TintOf(img image.Image) string {
	if h, ok := pictures.Hue(img); ok {
		return hueTint(h)
	}
	return grayPicture
}

// tintOfData is TintOf a picture as a file has it, "" for none.
func tintOfData(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	img, err := pictures.Decode(data)
	if err != nil {
		return ""
	}
	return TintOf(img)
}

// PictureTints knows the colors the pictures of running downloads ask for,
// by the job's key. Each picture is read once. It is the window thread's.
type PictureTints struct {
	read func(key string, got func(data []byte))
	post func(func())
	of   map[string]*ui.Signal[string]
}

// NewPictureTints takes how to read the picture of a key, off the window's
// thread, where got is then called; and how to get back to that thread.
func NewPictureTints(read func(key string, got func(data []byte)), post func(func())) *PictureTints {
	return &PictureTints{read: read, post: post, of: map[string]*ui.Signal[string]{}}
}

// Tint is the tint to show: that of the video found, else that of the first
// running download with a picture, else the chosen one, which also stands
// in for a gray picture. A binding that calls it follows them.
func (p *PictureTints) Tint(chosen, found string, js []jobs.Job) string {
	for i := 0; found == "" && i < len(js); i++ {
		if js[i].State.Busy() && js[i].Key != "" {
			found = p.job(js[i].Key)
		}
	}
	if found == "" || found == grayPicture {
		return chosen
	}
	return found
}

// job is what the picture of a job asks for, "" while there is none.
func (p *PictureTints) job(key string) string {
	sig := p.of[key]
	if sig == nil {
		sig = ui.NewSignal("")
		p.of[key] = sig
		p.load(key, sig)
	}
	return sig.Get()
}

func (p *PictureTints) load(key string, sig *ui.Signal[string]) {
	p.read(key, func(data []byte) {
		if tint := tintOfData(data); tint != "" {
			p.post(func() { sig.Set(tint) })
		}
	})
}

// Give says what a job's picture asks for before the picture is kept.
func (p *PictureTints) Give(key, tint string) {
	if key != "" && tint != "" && p.of[key] == nil {
		p.of[key] = ui.NewSignal(tint)
	}
}

// Renew reads the picture of a key again, if it is in use: it is new.
func (p *PictureTints) Renew(key string) {
	if sig := p.of[key]; sig != nil {
		p.load(key, sig)
	}
}

// Keep forgets the jobs that ended or left the queue.
func (p *PictureTints) Keep(js []jobs.Job) {
	if len(p.of) == 0 {
		return
	}
	open := map[string]bool{}
	for _, j := range js {
		if !j.State.Finished() {
			open[j.Key] = true
		}
	}
	for key := range p.of {
		if !open[key] {
			delete(p.of, key)
		}
	}
}
