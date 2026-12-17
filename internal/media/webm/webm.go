// Package webm verifies a WebM audio file before it is published: the
// EBML header names WebM, the Segment fits in the file, its Info states a
// positive duration, its Tracks hold the expected codec, and media
// clusters follow. Keepin saves YouTube's Opus streams as the source gives
// them (PRD 6.2: the real extension is .webm), so this check is what keeps
// a cut or wrong file from counting as a result.
package webm

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

// ErrInvalid marks a file that is not a whole WebM of the expected kind.
var ErrInvalid = errors.New("webm: invalid")

const (
	idEBML        = 0x1A45DFA3
	idDocType     = 0x4282
	idSegment     = 0x18538067
	idInfo        = 0x1549A966
	idTimescale   = 0x2AD7B1
	idDuration    = 0x4489
	idTracks      = 0x1654AE6B
	idTrackEntry  = 0xAE
	idCodecID     = 0x86
	idCluster     = 0x1F43B675
	unknownSize   = -1
	maxHeaderElem = 1 << 20
)

// Report is what the check read.
type Report struct {
	Duration time.Duration
	Codecs   []string
	Clusters int
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// File checks the WebM at path. codec is the expected CodecID, such as
// "A_OPUS". expected, when positive, is the reference duration, matched
// within tolerance.
func File(path, codec string, expected, tolerance time.Duration) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return Check(f, st.Size(), codec, expected, tolerance)
}

type reader struct {
	r   io.ReadSeeker
	br  *bufio.Reader
	pos int64
}

func (r *reader) seek(pos int64) error {
	if _, err := r.r.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	r.br.Reset(r.r)
	r.pos = pos
	return nil
}

func (r *reader) byte() (byte, error) {
	b, err := r.br.ReadByte()
	if err == nil {
		r.pos++
	}
	return b, err
}

// vint reads an EBML variable-length integer; keepMarker keeps the length
// marker bit (element IDs keep it, sizes do not).
func (r *reader) vint(keepMarker bool, maxLen int) (int64, error) {
	first, err := r.byte()
	if err != nil {
		return 0, err
	}
	n := 1
	for mask := byte(0x80); n <= maxLen && first&mask == 0; mask >>= 1 {
		n++
	}
	if n > maxLen {
		return 0, invalid("bad variable-length integer at %d", r.pos-1)
	}
	v := int64(first)
	if !keepMarker {
		v &= int64(0xFF >> n)
	}
	allOnes := v == int64(0xFF>>n)
	for i := 1; i < n; i++ {
		b, err := r.byte()
		if err != nil {
			return 0, err
		}
		v = v<<8 | int64(b)
		allOnes = allOnes && b == 0xFF
	}
	if !keepMarker && allOnes {
		return unknownSize, nil
	}
	return v, nil
}

func (r *reader) header() (id, size int64, err error) {
	if id, err = r.vint(true, 4); err != nil {
		return 0, 0, err
	}
	size, err = r.vint(false, 8)
	return id, size, err
}

func (r *reader) payload(size int64) ([]byte, error) {
	if size < 0 || size > maxHeaderElem {
		return nil, invalid("element of size %d", size)
	}
	b := make([]byte, size)
	_, err := io.ReadFull(r.br, b)
	r.pos += int64(len(b))
	return b, err
}

// Check checks a WebM read from rs of the given size.
func Check(rs io.ReadSeeker, size int64, codec string, expected, tolerance time.Duration) (*Report, error) {
	r := &reader{r: rs, br: bufio.NewReader(rs)}
	if err := r.seek(0); err != nil {
		return nil, err
	}
	id, hsize, err := r.header()
	if err != nil || id != idEBML {
		return nil, invalid("no EBML header")
	}
	end := r.pos + hsize
	docType := ""
	for r.pos < end {
		cid, csize, err := r.header()
		if err != nil {
			return nil, invalid("EBML header cut short")
		}
		b, err := r.payload(csize)
		if err != nil {
			return nil, invalid("EBML header cut short")
		}
		if cid == idDocType {
			docType = string(b)
		}
	}
	if docType != "webm" {
		return nil, invalid("doc type %q is not webm", docType)
	}
	id, segSize, err := r.header()
	if err != nil || id != idSegment {
		return nil, invalid("no Segment")
	}
	segEnd := size
	if segSize != unknownSize {
		segEnd = r.pos + segSize
		if segEnd > size {
			return nil, invalid("Segment ends at %d, past the file's %d bytes: cut short", segEnd, size)
		}
	}
	rep := &Report{}
	timescale := int64(1_000_000)
	var duration float64
	for r.pos < segEnd {
		start := r.pos
		cid, csize, err := r.header()
		if err != nil {
			return nil, invalid("Segment child cut short at %d", start)
		}
		if csize == unknownSize {
			if cid == idCluster {
				rep.Clusters++
				break // a live-style cluster runs to the end
			}
			return nil, invalid("element of unknown size")
		}
		bodyEnd := r.pos + csize
		if bodyEnd > segEnd {
			return nil, invalid("element at %d runs past the Segment: cut short", start)
		}
		switch cid {
		case idInfo:
			for r.pos < bodyEnd {
				iid, isize, err := r.header()
				if err != nil {
					return nil, invalid("Info cut short")
				}
				b, err := r.payload(isize)
				if err != nil {
					return nil, invalid("Info cut short")
				}
				switch iid {
				case idTimescale:
					timescale = int64(uintOf(b))
				case idDuration:
					duration = floatOf(b)
				}
			}
		case idTracks:
			for r.pos < bodyEnd {
				tid, tsize, err := r.header()
				if err != nil {
					return nil, invalid("Tracks cut short")
				}
				if tid != idTrackEntry {
					if err := r.seek(r.pos + tsize); err != nil {
						return nil, err
					}
					continue
				}
				entryEnd := r.pos + tsize
				for r.pos < entryEnd {
					eid, esize, err := r.header()
					if err != nil {
						return nil, invalid("TrackEntry cut short")
					}
					b, err := r.payload(esize)
					if err != nil {
						return nil, invalid("TrackEntry cut short")
					}
					if eid == idCodecID {
						rep.Codecs = append(rep.Codecs, string(b))
					}
				}
			}
		case idCluster:
			rep.Clusters++
		}
		if err := r.seek(bodyEnd); err != nil {
			return nil, err
		}
	}
	if timescale <= 0 {
		return nil, invalid("timestamp scale %d", timescale)
	}
	rep.Duration = time.Duration(duration * float64(timescale))
	if rep.Duration <= 0 {
		return nil, invalid("no positive duration")
	}
	if len(rep.Codecs) != 1 || rep.Codecs[0] != codec {
		return nil, invalid("tracks %v, expected one %s", rep.Codecs, codec)
	}
	if rep.Clusters == 0 {
		return nil, invalid("no media clusters")
	}
	if expected > 0 {
		if tolerance <= 0 {
			tolerance = 500 * time.Millisecond
		}
		if (rep.Duration - expected).Abs() > tolerance {
			return nil, invalid("lasts %v, expected %v", rep.Duration.Round(time.Millisecond), expected.Round(time.Millisecond))
		}
	}
	return rep, nil
}

func uintOf(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func floatOf(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}
