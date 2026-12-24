package varfont

import (
	"os"
	"testing"
)

func file(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../ui/fonts/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// What is not a variable font, or not all of one, is an error and never a
// crash. TestCutWeights of internal/ui looks at the letters themselves.
func TestMalformed(t *testing.T) {
	nunito := file(t, "nunito/Nunito.ttf")
	if _, err := At(file(t, "comic/ComicNeue-Regular.ttf"), 400); err == nil {
		t.Error("a font of one weight was cut")
	}
	for n := 0; n < len(nunito); n += 9973 {
		if _, err := At(nunito[:n], 400); err == nil {
			t.Errorf("%d of %d bytes were enough", n, len(nunito))
		}
	}
	for i := 300; i < len(nunito); i += 7919 {
		b := append([]byte(nil), nunito...)
		b[i] ^= 0xff
		At(b, 600) // whatever it returns
	}
}

func TestAt(t *testing.T) {
	for _, name := range []string{"nunito/Nunito.ttf", "atkinson/Atkinson.ttf", "jetbrains/JetBrainsMono.ttf"} {
		all := file(t, name)
		for _, w := range []int{400, 500, 600} {
			b, err := At(all, w)
			if err != nil {
				t.Fatal(name, err)
			}
			if f := tables(b); int(be.Uint16(f["OS/2"][4:])) != w {
				t.Errorf("%s at %d says it is of another weight", name, w) // Android picks by it
			}
			if checksum(b) != 0xB1B0AFBA || len(b) >= len(all) {
				t.Errorf("%s at %d: %d bytes, sum %x", name, w, len(b), checksum(b))
			}
			if _, err := At(b, w); err == nil {
				t.Errorf("%s at %d is still variable", name, w)
			}
		}
	}
}

func BenchmarkAt(b *testing.B) {
	nunito := file(b, "nunito/Nunito.ttf")
	for b.Loop() {
		if _, err := At(nunito, 600); err != nil {
			b.Fatal(err)
		}
	}
}
