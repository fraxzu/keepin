package watch

import (
	"bytes"
	"encoding/binary"
)

const (
	packet   = 188
	soundPID = 0x1a0
	second   = 90000 // of the times in a transport stream
	clockEnd = 1 << 33
)

// frame is one AAC frame with its header, and when it sounds.
type frame struct {
	at   int64
	data []byte
}

// join puts the frames of audio, an ADTS file with its start time in an ID3
// tag, among the packets of video, a transport stream of one picture track.
func join(video, audio []byte) ([]byte, error) {
	frames, err := adts(audio)
	if err != nil {
		return nil, err
	}
	if len(video) == 0 || len(video)%packet != 0 {
		return nil, ErrUnsupported
	}
	out := make([]byte, 0, len(video)+len(audio)*11/10+len(frames)*packet)
	mapPID, picture := -1, -1
	s := sound{first: true}
	for ; len(video) > 0; video = video[packet:] {
		p := video[:packet]
		if p[0] != 0x47 {
			return nil, ErrUnsupported
		}
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		starts := p[1]&0x40 != 0
		switch body := payload(p); {
		case pid == 0 && starts && mapPID < 0:
			// Program association: pointer, 8 bytes of header, then number and
			// PID of the first program.
			if len(body) < 13 || body[0] != 0 {
				return nil, ErrUnsupported
			}
			mapPID = int(body[11]&0x1f)<<8 | int(body[12])
		case pid == mapPID && starts:
			table, video, ok := withSound(body)
			if !ok {
				return nil, ErrUnsupported
			}
			picture = video
			out = append(out, tablePacket(p, table)...)
			continue
		case pid == picture && starts:
			// The sound of a picture arrives just before it.
			if at, ok := startOf(body); ok {
				n := 0
				for n < len(frames) && since(frames[n].at, at) <= second/10 {
					n++
				}
				out = s.add(out, frames[:n])
				frames = frames[n:]
			}
		}
		out = append(out, p...)
	}
	if picture < 0 {
		return nil, ErrUnsupported
	}
	return s.add(out, frames), nil
}

// since is a - b on a clock of 33 bits.
func since(a, b int64) int64 {
	d := (a - b) & (clockEnd - 1)
	if d >= clockEnd/2 {
		d -= clockEnd
	}
	return d
}

func payload(p []byte) []byte {
	switch p[3] >> 4 & 3 {
	case 1:
		return p[4:]
	case 3:
		if n := 5 + int(p[4]); n < packet {
			return p[n:]
		}
	}
	return nil
}

// withSound returns the program map in body, a table that fits its packet,
// with the sound added, and the PID of the picture.
func withSound(body []byte) (table []byte, picture int, ok bool) {
	if len(body) < 13 || body[0] != 0 || body[1] != 2 {
		return nil, 0, false
	}
	length := int(body[2]&0x0f)<<8 | int(body[3])
	if length < 13 || 4+length > len(body) {
		return nil, 0, false
	}
	t := bytes.Clone(body[1 : 4+length-4]) // without the checksum
	picture = -1
	for i := 12 + int(t[10]&0x0f)<<8 + int(t[11]); i+5 <= len(t); i += 5 + int(t[i+3]&0x0f)<<8 + int(t[i+4]) {
		if t[i] == 0x1b { // H.264
			picture = int(t[i+1]&0x1f)<<8 | int(t[i+2])
		}
	}
	t = append(t, 0x0f, 0xe0|soundPID>>8, soundPID&0xff, 0xf0, 0)
	n := len(t) + 4 - 3
	t[1], t[2] = t[1]&0xf0|byte(n>>8), byte(n)
	return binary.BigEndian.AppendUint32(t, checksum(t)), picture, picture >= 0 && len(t)+4+5 <= packet
}

func tablePacket(p, table []byte) []byte {
	out := bytes.Repeat([]byte{0xff}, packet)
	copy(out, p[:4])
	out[3] = 0x10 | p[3]&0x0f
	out[4] = 0
	copy(out[5:], table)
	return out
}

// startOf is when the picture of a packet that starts one is decoded.
func startOf(pes []byte) (int64, bool) {
	switch {
	case len(pes) >= 19 && pes[7]&0xc0 == 0xc0:
		return stamp(pes[14:]), true
	case len(pes) >= 14 && pes[7]&0x80 != 0:
		return stamp(pes[9:]), true
	}
	return 0, false
}

func stamp(b []byte) int64 {
	return int64(b[0]>>1&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
}

// sound writes the packets of the sound track.
type sound struct {
	first bool
	count byte
}

func (s *sound) add(out []byte, frames []frame) []byte {
	for len(frames) > 0 {
		// Few frames to a packetized element keep the picture's packets near.
		n := min(len(frames), 4)
		var data []byte
		for _, f := range frames[:n] {
			data = append(data, f.data...)
		}
		out = s.element(out, frames[0].at&(clockEnd-1), data)
		frames = frames[n:]
	}
	return out
}

func (s *sound) element(out []byte, at int64, data []byte) []byte {
	n := len(data) + 8
	pes := append(make([]byte, 0, len(data)+14), 0, 0, 1, 0xc0, byte(n>>8), byte(n), 0x84, 0x80, 5,
		0x21|byte(at>>29)&0x0e, byte(at>>22), byte(at>>14)|1, byte(at>>7), byte(at<<1)|1)
	pes = append(pes, data...)
	for start := true; len(pes) > 0; start = false {
		head := [4]byte{0x47, soundPID >> 8, soundPID & 0xff, 0x10 | s.count}
		if start {
			head[1] |= 0x40
		}
		s.count = (s.count + 1) & 0x0f
		room := packet - 4
		var extra []byte
		if s.first {
			// Each segment counts its packets anew, and says so.
			extra = []byte{1, 0x80}
			s.first = false
		}
		if left := room - len(extra) - len(pes); left > 0 {
			// The last packet is filled up in front.
			switch {
			case extra == nil && left == 1:
				extra = []byte{0}
			case extra == nil:
				extra = append([]byte{byte(left - 1), 0}, bytes.Repeat([]byte{0xff}, left-2)...)
			default:
				extra[0] += byte(left)
				extra = append(extra, bytes.Repeat([]byte{0xff}, left)...)
			}
		}
		if extra != nil {
			head[3] |= 0x20
		}
		take := room - len(extra)
		out = append(append(append(out, head[:]...), extra...), pes[:take]...)
		pes = pes[take:]
	}
	return out
}

var rates = []int64{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// adts reads a segment of sound.
func adts(b []byte) ([]frame, error) {
	if len(b) < 10 || string(b[:3]) != "ID3" {
		return nil, ErrUnsupported
	}
	size := 10 + int(b[6])<<21 + int(b[7])<<14 + int(b[8])<<7 + int(b[9])
	name := []byte("com.apple.streaming.transportStreamTimestamp\x00")
	if size > len(b) {
		return nil, ErrUnsupported
	}
	i := bytes.Index(b[:size], name)
	if i < 0 || i+len(name)+8 > size {
		return nil, ErrUnsupported
	}
	start := int64(binary.BigEndian.Uint64(b[i+len(name):])) & (clockEnd - 1)
	var out []frame
	for b = b[size:]; len(b) > 0; {
		if len(b) < 7 || b[0] != 0xff || b[1]&0xf6 != 0xf0 {
			return nil, ErrUnsupported
		}
		n := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5])>>5
		rate := int(b[2] >> 2 & 0x0f)
		if n < 7 || n > len(b) || rate >= len(rates) {
			return nil, ErrUnsupported
		}
		out = append(out, frame{start + int64(len(out))*1024*second/rates[rate], b[:n]})
		b = b[n:]
	}
	if len(out) == 0 {
		return nil, ErrUnsupported
	}
	return out, nil
}

// checksum is the CRC-32 of the tables of a transport stream.
func checksum(b []byte) uint32 {
	c := ^uint32(0)
	for _, x := range b {
		c ^= uint32(x) << 24
		for range 8 {
			if c&(1<<31) != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
	}
	return c
}
