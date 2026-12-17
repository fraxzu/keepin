package webm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"time"
)

func elem(id uint32, body []byte) []byte {
	var out []byte
	switch {
	case id >= 1<<24:
		out = append(out, byte(id>>24), byte(id>>16), byte(id>>8), byte(id))
	case id >= 1<<16:
		out = append(out, byte(id>>16), byte(id>>8), byte(id))
	case id >= 1<<8:
		out = append(out, byte(id>>8), byte(id))
	default:
		out = append(out, byte(id))
	}
	// 8-byte size
	size := make([]byte, 8)
	binary.BigEndian.PutUint64(size, uint64(len(body)))
	size[0] = 0x01
	out = append(out, size...)
	return append(out, body...)
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func sample(seconds float64, codec string) []byte {
	dur := make([]byte, 8)
	binary.BigEndian.PutUint64(dur, math.Float64bits(seconds*1000))
	ebml := elem(idEBML, elem(idDocType, []byte("webm")))
	info := elem(idInfo, cat(elem(idTimescale, []byte{0x0F, 0x42, 0x40}), elem(idDuration, dur)))
	tracks := elem(idTracks, elem(idTrackEntry, elem(idCodecID, []byte(codec))))
	cluster := elem(idCluster, bytes.Repeat([]byte{0xAA}, 500))
	return cat(ebml, elem(idSegment, cat(info, tracks, cluster, cluster)))
}

func TestCheck(t *testing.T) {
	b := sample(12.5, "A_OPUS")
	rep, err := Check(bytes.NewReader(b), int64(len(b)), "A_OPUS", 12500*time.Millisecond, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Duration != 12500*time.Millisecond || rep.Clusters != 2 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestCheckRejects(t *testing.T) {
	good := sample(12.5, "A_OPUS")
	cases := map[string]struct {
		b        []byte
		expected time.Duration
	}{
		"cut short":      {good[:len(good)-100], 0},
		"other codec":    {sample(12.5, "A_VORBIS"), 0},
		"zero duration":  {sample(0, "A_OPUS"), 0},
		"wrong duration": {good, 20 * time.Second},
		"not webm":       {[]byte("RIFF....WAVEfmt "), 0},
	}
	for name, c := range cases {
		if _, err := Check(bytes.NewReader(c.b), int64(len(c.b)), "A_OPUS", c.expected, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
