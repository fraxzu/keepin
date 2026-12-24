package dataclean

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/owned"
	"keepin.my.id/desktop/internal/pictures"
)

// The videos' pictures go with Keepin's data; a picture the user put beside
// them stays.
func TestPicturesGoTheirsStay(t *testing.T) {
	for _, theirs := range []bool{false, true} {
		dir := t.TempDir()
		s := pictures.New(owned.Open(dir, nil), nil)
		if err := s.Put("a1", pictures.Encode(image.NewRGBA(image.Rect(0, 0, 8, 8)))); err != nil {
			t.Fatal(err)
		}
		mine := filepath.Join(dir, pictures.Dir, "liburan.jpg")
		if theirs {
			if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Remove(dir); err != nil {
			t.Fatal(err)
		}
		if s.Get("a1") != nil {
			t.Error("Keepin's picture stayed")
		}
		_, err := os.Stat(filepath.Join(dir, pictures.Dir))
		if theirs != (err == nil) {
			t.Errorf("theirs %v: folder %v", theirs, err)
		}
		if _, err := os.Stat(mine); theirs && err != nil {
			t.Error("the user's picture went")
		}
	}
}
