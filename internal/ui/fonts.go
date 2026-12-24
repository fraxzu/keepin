package ui

import (
	_ "embed"
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/varfont"
)

// The typefaces to choose from beside Figtree (Settings > Appearance >
// Font), as google/fonts publishes them under the SIL OFL 1.1, each with
// its license beside it. They stay in the program's file until they are
// needed.
var (
	//go:embed fonts/nunito/Nunito.ttf
	nunito []byte
	//go:embed fonts/lora/Lora.ttf
	lora []byte
	//go:embed fonts/atkinson/Atkinson.ttf
	atkinson []byte
	//go:embed fonts/jetbrains/JetBrainsMono.ttf
	jetbrains []byte
	//go:embed fonts/comic/ComicNeue-Regular.ttf
	comicRegular []byte
	//go:embed fonts/comic/ComicNeue-Bold.ttf
	comicBold []byte
)

const figtree = "Figtree"

// typeface is one of the choices.
type typeface struct {
	name   string   // as people know it
	family string   // as it is registered
	files  [][]byte // the regular one first
	// cut says that each weight is drawn out of the one variable file on
	// Android, which shows such a file at its default weight only:
	// Nunito's is ExtraLight. Lora is not cut, as its license reserves its
	// name to the file as published: its default is Regular, and Android
	// makes the Semibold of that.
	cut bool
}

var typefaces = map[string]typeface{
	settings.FontFigtree:   {name: "Figtree", family: figtree, files: [][]byte{figtreeRegular}},
	settings.FontNunito:    {name: "Nunito", family: "Nunito", files: [][]byte{nunito}, cut: true},
	settings.FontLora:      {name: "Lora", family: "Lora", files: [][]byte{lora}},
	settings.FontAtkinson:  {name: "Atkinson Hyperlegible", family: "Atkinson Hyperlegible Next", files: [][]byte{atkinson}, cut: true},
	settings.FontJetBrains: {name: "JetBrains Mono", family: "JetBrains Mono", files: [][]byte{jetbrains}, cut: true},
	// Without a Medium and a Semibold, Medium text is Regular and Semibold
	// text Bold.
	settings.FontComic:  {name: "Comic Neue", family: "Comic Neue", files: [][]byte{comicRegular, comicBold}},
	settings.FontSystem: {family: "system-ui"},
}

// faces are the files to register.
func (f typeface) faces() ([][]byte, error) {
	if !f.cut || runtime.GOOS != "android" {
		return f.files, nil
	}
	return cuts(f.files[0])
}

// cuts are the weights the interface uses, each a font of its own.
func cuts(file []byte) ([][]byte, error) {
	var out [][]byte
	for _, w := range []int{400, 500, 600} {
		b, err := varfont.At(file, w)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// fonts are the families of the typefaces registered so far.
var fonts = struct {
	sync.Mutex
	family map[string]string
}{family: map[string]string{settings.FontFigtree: figtree}}

var registerFont = ui.RegisterFont // tests replace it

// FontFamily is the family that s.Font and a theme take for a font of
// settings, which it registers the first time it is asked for. One that
// cannot be registered, or that Keepin does not know, is Figtree.
// It is safe from any goroutine.
func FontFamily(font string) string {
	f, ok := typefaces[font]
	if !ok {
		return figtree
	}
	fonts.Lock()
	defer fonts.Unlock()
	if family, ok := fonts.family[font]; ok {
		return family
	}
	files, err := f.faces()
	for _, b := range files {
		if err == nil {
			err = registerFont(b, f.family)
		}
	}
	family := f.family
	if err != nil {
		log.Printf("keepin: %s not registered (%v); Figtree is used", f.name, err)
		family = figtree
	}
	fonts.family[font] = family
	return family
}

// FontName names a font of settings in lang: typefaces have their own names.
func FontName(lang i18n.Lang, font string) string {
	if font == settings.FontSystem {
		return i18n.T(lang, "settings.font.system")
	}
	if f, ok := typefaces[font]; ok {
		return f.name
	}
	return figtree
}

// FontFile is the regular weight of a font of settings as a file, for text
// the system draws itself; nil for the device's own font.
func FontFile(font string) []byte {
	f, ok := typefaces[font]
	switch {
	case !ok:
		return figtreeRegular
	case len(f.files) == 0:
		return nil
	case f.cut:
		if b, err := varfont.At(f.files[0], 400); err == nil {
			return b
		}
		return figtreeRegular
	}
	return f.files[0]
}
