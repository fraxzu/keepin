package main

import (
	"bytes"
	"debug/pe"
	"image/png"
	"os"
	"testing"
)

// The committed files hold the icon at every size, its corners clear.
func TestCommittedIcon(t *testing.T) {
	file, err := os.ReadFile("../../../" + ico)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := pe.Open("../../../" + object)
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Close()
	section := obj.Section(".rsrc")
	if section == nil || int(section.NumberOfRelocations) != len(sizes)+2 {
		t.Fatalf("section %+v", section)
	}
	resources, err := section.Data()
	if err != nil {
		t.Fatal(err)
	}
	// Notifications and Task Manager name the program by the first, and its
	// properties the maker by the second.
	for _, name := range []string{"FileDescription", "CompanyName"} {
		if !bytes.Contains(resources, block(name, true, wide("Keepin"))) {
			t.Errorf("the program has no %s", name)
		}
	}
	if n := int(le.Uint16(file[4:])); n != len(sizes) {
		t.Fatalf("%d images", n)
	}
	for i, px := range sizes {
		e := file[6+16*i:]
		at, n := le.Uint32(e[12:]), le.Uint32(e[8:])
		data := file[at : at+n]
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != px || b.Dy() != px {
			t.Errorf("%v, want %d pixels", b, px)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%d pixels: the corner is not clear", px)
		}
		if _, _, _, a := img.At(px/2, px/8).RGBA(); a != 0xffff {
			t.Errorf("%d pixels: the icon is not opaque", px)
		}
		if !bytes.Contains(resources, data) {
			t.Errorf("%d pixels: not in the object file", px)
		}
	}
}
