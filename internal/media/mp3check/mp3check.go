// Package mp3check verifies an MP3 that FFmpeg wrote before Keepin saves
// it (PRD 8.1, "Memeriksa hasil"): MPEG audio Layer III frames from start
// to end, one sample rate and channel layout throughout, and a duration
// that matches the source audio's. Anything else between the frames, or a
// file that holds video, fails.
package mp3check

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// Report is what the check read.
type Report struct {
	Frames     int
	SampleRate int
	Channels   int
	Duration   time.Duration
	Size       int64
	// Info tells that the first frame is a Xing/Info header.
	Info bool
}

// ErrInvalid marks a file that is not a whole MP3.
var ErrInvalid = errors.New("mp3check: not a valid MP3")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// File checks path; want, when positive, is the source audio's length,
// which the result must match within tolerance.
func File(path string, want, tolerance time.Duration) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	rep, err := Read(bufio.NewReaderSize(f, 64<<10), st.Size())
	if err != nil {
		return nil, err
	}
	if want > 0 && (rep.Duration-want).Abs() > tolerance {
		return rep, invalid("lasts %v, the source %v (±%v)", rep.Duration.Round(time.Millisecond), want.Round(time.Millisecond), tolerance)
	}
	return rep, nil
}

var (
	bitrates = [2][16]int{ // kbit/s, Layer III: MPEG-1, MPEG-2/2.5
		{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, -1},
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, -1},
	}
	rates = [4][3]int{ // by version bits: 2.5, reserved, 2, 1
		{11025, 12000, 8000}, {}, {22050, 24000, 16000}, {44100, 48000, 32000},
	}
)

// Read checks an MP3 of size bytes from r.
func Read(r io.Reader, size int64) (*Report, error) {
	rep := &Report{Size: size}
	var pos int64
	// An ID3v2 tag may come first.
	head := make([]byte, 10)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, invalid("too short")
	}
	if string(head[:3]) == "ID3" {
		n := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		if head[5]&0x10 != 0 {
			n += 10 // footer
		}
		if _, err := io.CopyN(io.Discard, r, n); err != nil {
			return nil, invalid("ID3 tag runs past the end")
		}
		pos = 10 + n
		head = head[:0]
	}
	br := bufio.NewReader(io.MultiReader(bytesReader(head), r))
	var samples int64
	first := true
	hdr := make([]byte, 4)
	for {
		if _, err := io.ReadFull(br, hdr[:1]); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%w: read error at %d: %w", ErrInvalid, pos, err)
		}
		if hdr[0] == 'T' && size-pos == 128 { // ID3v1 at the end
			break
		}
		if _, err := io.ReadFull(br, hdr[1:]); err != nil {
			return nil, invalid("truncated frame header at %d", pos)
		}
		if hdr[0] != 0xff || hdr[1]&0xe0 != 0xe0 {
			return nil, invalid("no frame at byte %d", pos)
		}
		version := int(hdr[1]>>3) & 3
		layer := int(hdr[1]>>1) & 3
		bri := int(hdr[2] >> 4)
		sri := int(hdr[2]>>2) & 3
		pad := int(hdr[2]>>1) & 1
		mode := int(hdr[3] >> 6)
		if version == 1 || layer != 1 || sri == 3 || bri == 0 || bri == 15 {
			return nil, invalid("not a Layer III frame at byte %d", pos)
		}
		rate := rates[version][sri]
		mpeg1 := version == 3
		kbps := bitrates[1][bri]
		perFrame := 576
		if mpeg1 {
			kbps, perFrame = bitrates[0][bri], 1152
		}
		length := perFrame/8*kbps*1000/rate + pad
		channels := 2
		if mode == 3 {
			channels = 1
		}
		if first {
			rep.SampleRate, rep.Channels = rate, channels
		} else if rate != rep.SampleRate || channels != rep.Channels {
			return nil, invalid("frame at byte %d changes the format", pos)
		}
		body := make([]byte, length-4)
		if _, err := io.ReadFull(br, body); err != nil {
			return nil, invalid("frame at byte %d is cut short", pos)
		}
		// The first frame may be a Xing/Info header, which holds no audio.
		if first && (contains(body, "Xing") || contains(body, "Info")) {
			rep.Info = true
		} else {
			rep.Frames++
			samples += int64(perFrame)
		}
		first = false
		pos += int64(length)
	}
	if rep.Frames < 1 {
		return nil, invalid("no audio frames")
	}
	rep.Duration = time.Duration(float64(samples) / float64(rep.SampleRate) * float64(time.Second))
	return rep, nil
}

func contains(b []byte, s string) bool {
	if len(b) > 64 {
		b = b[:64]
	}
	for i := 0; i+len(s) <= len(b); i++ {
		if string(b[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}

type byteSlice struct{ b []byte }

func (s *byteSlice) Read(p []byte) (int, error) {
	if len(s.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.b)
	s.b = s.b[n:]
	return n, nil
}

func bytesReader(b []byte) io.Reader { return &byteSlice{b} }
