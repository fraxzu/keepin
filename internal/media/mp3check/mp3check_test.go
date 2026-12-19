package mp3check

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// frame builds one MPEG-1 Layer III frame: 44.1 kHz, 128 kbit/s, stereo
// (417 bytes, 418 padded), its body zero or a Xing header.
func frame(pad bool, xing bool) []byte {
	n := 417
	h := []byte{0xff, 0xfb, 0x90, 0x00}
	if pad {
		n++
		h[2] |= 0x02
	}
	b := make([]byte, n)
	copy(b, h)
	if xing {
		copy(b[36:], "Xing")
	}
	return b
}

func mp3(frames int, xing, id3 bool) []byte {
	var buf bytes.Buffer
	if id3 {
		buf.Write([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, 20})
		buf.Write(make([]byte, 20))
	}
	if xing {
		buf.Write(frame(false, true))
	}
	for i := range frames {
		buf.Write(frame(i%3 == 0, false))
	}
	return buf.Bytes()
}

func TestValid(t *testing.T) {
	data := mp3(383, true, true) // 383 × 1152 / 44100 ≈ 10.005 s
	rep, err := Read(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Frames != 383 || !rep.Info || rep.SampleRate != 44100 || rep.Channels != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if d := rep.Duration; d < 10*time.Second || d > 10010*time.Millisecond {
		t.Errorf("duration %v", d)
	}
	p := filepath.Join(t.TempDir(), "a.mp3")
	os.WriteFile(p, append(data, append([]byte("TAG"), make([]byte, 125)...)...), 0o644)
	if _, err := File(p, 10*time.Second, 500*time.Millisecond); err != nil {
		t.Errorf("with ID3v1: %v", err)
	}
	if _, err := File(p, 12*time.Second, 500*time.Millisecond); !errors.Is(err, ErrInvalid) {
		t.Errorf("2 s short passed: %v", err)
	}
}

func TestInvalid(t *testing.T) {
	good := mp3(10, false, false)
	cut := good[:len(good)-100]
	junk := append(bytes.Clone(good[:418*2]), []byte("not audio at all, a video perhaps")...)
	mixed := append(bytes.Clone(good), func() []byte { f := frame(false, false); f[2] = 0x94; return f }()...) // 48 kHz frame
	layer2 := bytes.Clone(good)
	layer2[1] = 0xfd
	for name, b := range map[string][]byte{"cut": cut, "junk": junk, "rate change": mixed, "layer II": layer2,
		"mp4": []byte("\x00\x00\x00\x20ftypisom\x00\x00\x00\x00isomiso2avc1mp41"), "empty": nil} {
		if _, err := Read(bytes.NewReader(b), int64(len(b))); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
