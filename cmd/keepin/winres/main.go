// Command winres writes Keepin's icon in the forms Windows reads: an object
// file that go build links into Keepin.exe, for Explorer, the Start menu and
// search, and an .ico for the installer. Run it from the repository's root
// after the mark changes:
//
//	go run ./cmd/keepin/winres
package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"log"
	"os"

	kui "keepin.my.id/desktop/internal/ui"
)

const (
	object = "cmd/keepin/icon_windows_amd64.syso"
	ico    = "installer/keepin.ico"
)

// sizes are those Windows shows at its usual scales, in pixels.
var sizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

func main() {
	log.SetFlags(0)
	images, err := render()
	if err == nil {
		err = os.WriteFile(object, coff(images), 0o644)
	}
	if err == nil {
		err = os.WriteFile(ico, icon(images), 0o644)
	}
	if err != nil {
		log.Fatal("winres: ", err)
	}
}

// render draws the icon anew at each size, as PNG.
func render() ([][]byte, error) {
	var out [][]byte
	for _, px := range sizes {
		var b bytes.Buffer
		if err := png.Encode(&b, kui.AppIcon(px)); err != nil {
			return nil, err
		}
		out = append(out, b.Bytes())
	}
	return out, nil
}

var le = binary.LittleEndian

// entry is the start both forms give an image: its size, 0 for 256, no
// palette, one plane of 32 bits, and its bytes.
func entry(px, n int) []byte {
	b := []byte{byte(px), byte(px), 0, 0}
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 32)
	return le.AppendUint32(b, uint32(n))
}

// icon is an .ico file of the images.
func icon(images [][]byte) []byte {
	out := le.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(images)))
	at := 6 + 16*len(images)
	for i, img := range images {
		out = le.AppendUint32(append(out, entry(sizes[i], len(img))...), uint32(at))
		at += len(img)
	}
	return append(out, bytes.Join(images, nil)...)
}

// coff is an object file whose one section, .rsrc, holds the images (type
// 3, numbered from 1) and the group that names them (type 14, number 1).
// See https://learn.microsoft.com/windows/win32/debug/pe-format.
func coff(images [][]byte) []byte {
	group := le.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(images)))
	for i, img := range images {
		group = le.AppendUint16(append(group, entry(sizes[i], len(img))...), uint16(i+1))
	}
	types := []struct {
		id   uint32
		data [][]byte
	}{{3, images}, {14, [][]byte{group}}}

	// Three levels of folders (type, number, language), then an entry for
	// each piece of data, then the data.
	const folder, item, english = 16, 8, 0x409
	n := len(images) + 1
	leaves := folder + item*len(types) + folder*len(types) + item*n // the language folders
	entries := leaves + (folder+item)*n
	table := make([]byte, entries+16*n)
	put := func(at int, id, to uint32) { le.PutUint32(table[at:], id); le.PutUint32(table[at+4:], to) }
	const sub = 1 << 31 // the target is a folder

	var data []byte
	var relocs []uint32
	le.PutUint16(table[14:], uint16(len(types)))
	numbers, leaf := folder+item*len(types), 0
	for i, t := range types {
		put(folder+item*i, t.id, uint32(numbers)|sub)
		le.PutUint16(table[numbers+14:], uint16(len(t.data)))
		for j, d := range t.data {
			lang, at := leaves+(folder+item)*leaf, entries+16*leaf
			put(numbers+folder+item*j, uint32(j+1), uint32(lang)|sub)
			le.PutUint16(table[lang+14:], 1)
			put(lang+folder, english, uint32(at))
			for len(data)%8 != 0 {
				data = append(data, 0)
			}
			put(at, uint32(len(table)+len(data)), uint32(len(d))) // the linker adds the section's address
			relocs = append(relocs, uint32(at))
			data = append(data, d...)
			leaf++
		}
		numbers += folder + item*len(t.data)
	}
	section := append(table, data...)
	for len(section)%4 != 0 {
		section = append(section, 0)
	}

	const head = 20 + 40
	name := []byte(".rsrc\x00\x00\x00")
	relocsAt := head + len(section)
	symbolsAt := relocsAt + 10*len(relocs)
	out := le.AppendUint16(nil, 0x8664) // AMD64
	out = le.AppendUint16(out, 1)       // sections
	out = le.AppendUint32(out, 0)       // no time, so the file is the same each run
	out = le.AppendUint32(out, uint32(symbolsAt))
	out = le.AppendUint32(out, 1) // symbols
	out = le.AppendUint32(out, 0) // no optional header, no flags

	out = append(out, name...)
	for _, v := range []uint32{0, 0, uint32(len(section)), head, uint32(relocsAt), 0, uint32(len(relocs)), 0x40000040} { // initialized data, readable
		out = le.AppendUint32(out, v)
	}
	out = append(out, section...)
	for _, at := range relocs {
		out = le.AppendUint32(out, at)
		out = le.AppendUint32(out, 0)      // the section's symbol
		out = le.AppendUint16(out, 0x0003) // relative to the image
	}
	out = append(out, name...)
	out = le.AppendUint32(out, 0)
	out = le.AppendUint16(out, 1)  // in the first section
	out = append(out, 0, 0, 3, 0)  // static
	return le.AppendUint32(out, 4) // an empty string table
}
