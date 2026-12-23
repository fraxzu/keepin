package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // TikTok serves its covers as WebP
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/hostfs"
)

const (
	// Longer sides, in pixels: of the preview, of the pictures kept for the
	// lists, and of those as a list shows them: cut to a square, a wide one
	// still has the pixels of its place on a dense screen.
	previewSide = 1080
	keptSide    = 480
	rowSide     = 400
	// maxPixels refuses an image that would not fit a phone's memory.
	maxPixels = 40_000_000
	// shownPictures is how many pictures of rows stay in memory.
	shownPictures = 40
)

// pictures keeps a small picture of each video in Keepin's own folder, so
// that the queue and the history show it offline and after the platform's
// address of it expired. A video without one gets a frame of its own file.
//
// Its fields are the window thread's.
type pictures struct {
	dir   string
	phone device
	onUI  func(func())
	// learned hears of a file's size and length, read with its frame.
	learned func(id string, p phone.Picture)

	shown map[string]*shown
	order []string
	// turns bounds the pictures read at once.
	turns chan struct{}
	// reads counts those under way; tests wait for them.
	reads sync.WaitGroup
}

// shown is a picture rows show; framed, that a frame was asked for it.
type shown struct {
	*ui.Signal[*ui.Bitmap]
	framed bool
}

func newPictures(dir string, ph device, onUI func(func())) *pictures {
	return &pictures{dir: dir, phone: ph, onUI: onUI, shown: map[string]*shown{}, turns: make(chan struct{}, 2)}
}

var pictureID = regexp.MustCompile(`^f?[0-9a-f]{1,32}$`)

// fileID names the picture of a file no history entry has.
func fileID(name string) string {
	h := sha256.Sum256([]byte(name))
	return "f" + hex.EncodeToString(h[:12])
}

func (p *pictures) path(id string) string {
	if !pictureID.MatchString(id) {
		return ""
	}
	return filepath.Join(p.dir, id+".jpg")
}

// get returns the picture of id, nil while there is none; a binding calling
// it follows it. media is the file to take a frame of, "" for none.
func (p *pictures) get(id, media string) *ui.Bitmap {
	s := p.shown[id]
	fresh := s == nil
	if fresh {
		s = &shown{Signal: ui.NewSignal[*ui.Bitmap](nil)}
		p.shown[id] = s
		p.order = append(p.order, id)
		if len(p.order) > shownPictures {
			delete(p.shown, p.order[0])
			p.order = p.order[1:]
		}
	}
	if fresh || media != "" && !s.framed && s.Peek() == nil {
		s.framed = media != ""
		p.load(id, media, s.Signal)
	}
	return s.Get()
}

func (p *pictures) load(id, media string, sig *ui.Signal[*ui.Bitmap]) {
	file := p.path(id)
	if file == "" {
		return
	}
	p.reads.Add(1)
	go func() {
		defer p.reads.Done()
		p.turns <- struct{}{}
		defer func() { <-p.turns }()
		data, err := os.ReadFile(file)
		if err != nil && media != "" {
			if data, err = p.frame(id, media, file); err == nil {
				err = os.WriteFile(file, data, 0o600)
			}
		}
		if err != nil || len(data) == 0 {
			return
		}
		bm, err := ui.DecodeBitmapScaled(data, rowSide)
		if err != nil {
			os.Remove(file) // cut short: made again next time
			return
		}
		p.onUI(func() { sig.Set(bm) })
	}()
}

// frame asks Android for a picture out of a media file.
func (p *pictures) frame(id, media, file string) ([]byte, error) {
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return nil, err
	}
	part := file + ".part"
	defer os.Remove(part)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := p.phone.Draw(ctx, media, part, keptSide)
	if err != nil {
		return nil, err
	}
	if p.learned != nil {
		p.onUI(func() { p.learned(id, info) })
	}
	if !info.Made {
		return nil, errors.New("no picture in the file")
	}
	return os.ReadFile(part)
}

// put keeps a picture, from any goroutine.
func (p *pictures) put(id string, jpeg []byte) {
	file := p.path(id)
	if file == "" || len(jpeg) == 0 || os.MkdirAll(p.dir, 0o700) != nil {
		return
	}
	if fsutil.WriteAtomic(file, jpeg, hostfs.Replace) == nil {
		p.onUI(func() { p.renew(id) })
	}
}

// renew reads the picture of id again for what shows it.
func (p *pictures) renew(id string) {
	if s := p.shown[id]; s != nil {
		p.load(id, "", s.Signal)
	}
}

// move gives the picture of one name to another.
func (p *pictures) move(from, to string) {
	a, b := p.path(from), p.path(to)
	if a != "" && b != "" && os.Rename(a, b) == nil {
		p.renew(to)
	}
}

// copy gives a second name to a picture, from any goroutine.
func (p *pictures) copy(from, to string) {
	if file := p.path(from); file != "" {
		if b, err := os.ReadFile(file); err == nil {
			p.put(to, b)
		}
	}
}

func (p *pictures) remove(id string) {
	if f := p.path(id); f != "" {
		os.Remove(f)
	}
}

// each calls fn for every picture kept.
func (p *pictures) each(fn func(id string, size int64)) {
	entries, _ := os.ReadDir(p.dir)
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".jpg")
		if f, err := e.Info(); ok && err == nil && e.Type().IsRegular() && pictureID.MatchString(id) {
			fn(id, f.Size())
		}
	}
}

// prune removes what a stopped process left, and the pictures of nothing
// shown any more.
func (p *pictures) prune(keep map[string]bool) {
	entries, _ := os.ReadDir(p.dir)
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".jpg"); !ok || !keep[id] {
			os.Remove(filepath.Join(p.dir, e.Name()))
		}
	}
}

// clear removes every picture kept.
func (p *pictures) clear() {
	p.each(func(id string, _ int64) { p.remove(id) })
	p.shown, p.order = map[string]*shown{}, nil
}

// decode reads a platform's picture. What Go has no decoder for, such as
// HEIC and AVIF, Android reads.
func (p *pictures) decode(ctx context.Context, data []byte) (image.Image, error) {
	img, err := decodeImage(data)
	if err == nil {
		return img, nil
	}
	if os.MkdirAll(p.dir, 0o700) != nil {
		return nil, err
	}
	in, ferr := os.CreateTemp(p.dir, "in-*")
	if ferr != nil {
		return nil, err
	}
	out := in.Name() + ".out"
	defer os.Remove(in.Name())
	defer os.Remove(out)
	_, werr := in.Write(data)
	if errors.Join(werr, in.Close()) != nil {
		return nil, err
	}
	if made, derr := p.phone.Draw(ctx, in.Name(), out, previewSide); derr != nil || !made.Made {
		return nil, err
	}
	b, rerr := os.ReadFile(out)
	if rerr != nil {
		return nil, err
	}
	return decodeImage(b)
}

func decodeImage(data []byte) (image.Image, error) {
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

// fit returns img no longer than side.
func fit(img image.Image, side int) image.Image {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	if long <= side {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, max(b.Dx()*side/long, 1), max(b.Dy()*side/long, 1)))
	draw.BiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	return out
}

func encode(img image.Image) []byte {
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}) != nil {
		return nil
	}
	return buf.Bytes()
}
