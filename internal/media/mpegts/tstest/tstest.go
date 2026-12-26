// Package tstest writes small MPEG-TS segments as YouTube's HLS has them,
// for tests: one picture or sound frame per PES packet, H.264 with B-frame
// times and AAC at 44.1 kHz.
package tstest

import (
	"encoding/binary"
	"encoding/hex"

	"github.com/Eyevinn/mp4ff/aac"
)

// A valid H.264 High profile SPS and PPS (from mp4ff's tests).
var (
	SPS, _ = hex.DecodeString("6764001eacd940a02ff9610000030001000003003c8f162d96")
	PPS, _ = hex.DecodeString("68ebecb22c")
)

const (
	// Frame is a picture's length and Rate the sound's sample rate.
	Frame = 3000 // 1/30 s
	Rate  = 44100

	pmtPID, videoPID, audioPID = 0xfff, 0x100, 0x101
)

// Video describes a playlist's content: Segments of PerSegment pictures
// each, from Start (in 1/90000 s) on, with sound throughout.
type Video struct {
	Segments, PerSegment int
	Start                int64
}

// Picture is the payload of picture i, a key frame first in each segment.
func (v Video) Picture(i int) []byte {
	b := make([]byte, 400+i%7*100)
	b[0] = 0x41
	if i%v.PerSegment == 0 {
		b[0] = 0x65
	}
	for k := 1; k < len(b); k++ {
		b[k] = byte(i*13+k)%250 + 5 // never a start code
	}
	return b
}

// Sound is the payload of sound frame i.
func (v Video) Sound(i int) []byte {
	b := make([]byte, 90+i%3)
	for k := range b {
		b[k] = byte(i*7 + k)
	}
	return b
}

// Sounds is the number of sound frames up to the end of segment n-1.
func (v Video) Sounds(n int) int { return n * v.PerSegment * Frame * Rate / 90000 / 1024 }

// Segment returns segment n.
func (v Video) Segment(n int) []byte { return v.segment(n, true) }

// Apart returns segment n as a playlist for each track has it: the picture
// in a transport stream, and the sound in an ADTS file whose ID3 tag holds
// its start.
func (v Video) Apart(n int) (picture, sound []byte) {
	tag := append([]byte("com.apple.streaming.transportStreamTimestamp\x00"),
		binary.BigEndian.AppendUint64(nil, uint64(v.Start+int64(v.Sounds(n))*1024*90000/Rate)&(1<<33-1))...)
	sound = append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, byte(len(tag) + 10), 'P', 'R', 'I', 'V', 0, 0, 0, byte(len(tag)), 0, 0}, tag...)
	for i := v.Sounds(n); i < v.Sounds(n+1); i++ {
		sound = append(sound, v.adts(i)...)
	}
	return v.segment(n, false), sound
}

func (v Video) adts(i int) []byte {
	data := v.Sound(i)
	h, _ := aac.NewADTSHeader(Rate, 2, aac.AAClc, uint16(len(data)))
	return append(h.Encode(), data...)
}

func (v Video) segment(n int, sound bool) []byte {
	w := writer{}
	w.table(0, 0x00, []byte{0, 1, 0xe0 | pmtPID>>8, pmtPID & 0xff})
	tracks := []byte{0xe1, 0x00, 0xf0, 0, 0x1b, 0xe0 | videoPID>>8, videoPID & 0xff, 0xf0, 0}
	if sound {
		tracks = append(tracks, 0x0f, 0xe0|audioPID>>8, audioPID&0xff, 0xf0, 0)
	}
	w.table(pmtPID, 0x02, tracks)
	for i := n * v.PerSegment; i < (n+1)*v.PerSegment; i++ {
		es := []byte{0, 0, 0, 1, 9, 0xf0}
		if i%v.PerSegment == 0 {
			es = append(append(append(append(es, 0, 0, 0, 1), SPS...), 0, 0, 0, 1), PPS...)
		}
		es = append(append(es, 0, 0, 1), v.Picture(i)...)
		dts := v.Start + int64(i)*Frame
		w.pes(videoPID, 0xe0, dts+Frame*[]int64{1, 3, 1, 1}[i%4], dts, es)
	}
	for i := v.Sounds(n); sound && i < v.Sounds(n+1); i++ {
		w.pes(audioPID, 0xc0, v.Start+int64(i)*1024*90000/Rate, -1, v.adts(i))
	}
	return w.out
}

type writer struct {
	out     []byte
	counter [0x2000]byte
}

func (w *writer) table(pid int, id byte, body []byte) {
	n := 5 + len(body) + 4
	b := append([]byte{0, id, 0xb0 | byte(n>>8), byte(n), 0, 1, 0xc1, 0, 0}, body...)
	b = append(b, 0, 0, 0, 0) // the CRC, not checked
	for len(b) < 184 {
		b = append(b, 0xff)
	}
	w.packets(pid, b)
}

func (w *writer) pes(pid int, id byte, pts, dts int64, es []byte) {
	stamp := func(mark byte, t int64) []byte {
		t &= 1<<33 - 1
		return []byte{mark<<4 | byte(t>>30)<<1 | 1, byte(t >> 22), byte(t>>15)<<1 | 1, byte(t >> 7), byte(t)<<1 | 1}
	}
	head, flags := stamp(2, pts), byte(0x80)
	if dts >= 0 {
		head, flags = append(stamp(3, pts), stamp(1, dts)...), 0xc0
	}
	n := 3 + len(head) + len(es)
	b := append([]byte{0, 0, 1, id, byte(n >> 8), byte(n), 0x80, flags, byte(len(head))}, head...)
	w.packets(pid, append(b, es...))
}

func (w *writer) packets(pid int, b []byte) {
	for start := byte(0x40); len(b) > 0; start = 0 {
		p := []byte{0x47, start | byte(pid>>8), byte(pid), 0x10 | w.counter[pid]&15}
		w.counter[pid]++
		if fill := 184 - len(b); fill > 0 {
			p[3] |= 0x20
			p = append(p, byte(fill-1))
			for k := 1; k < fill; k++ {
				if k == 1 {
					p = append(p, 0)
				} else {
					p = append(p, 0xff)
				}
			}
		}
		k := min(188-len(p), len(b))
		w.out = append(append(w.out, p...), b[:k]...)
		b = b[k:]
	}
}
