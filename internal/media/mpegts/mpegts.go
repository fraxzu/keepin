// Package mpegts turns the MPEG-TS segments of an HLS playlist into the
// fragments of one fragmented MP4, without re-encoding: H.264 and AAC are
// copied as they are. Each segment gives bytes to append, and a small State
// to go on from, so that a download can stop after any segment.
package mpegts

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Eyevinn/mp4ff/aac"
	"github.com/Eyevinn/mp4ff/avc"
	"github.com/Eyevinn/mp4ff/mp4"
)

var (
	// ErrInput is a segment that is damaged or incomplete.
	ErrInput = errors.New("mpegts: damaged segment")
	// ErrUnsupported is a segment of another kind than H.264 with AAC.
	ErrUnsupported = errors.New("mpegts: unsupported segment")
)

// PacketSize is the size of a transport stream packet; a segment is a whole
// number of them.
const PacketSize = 188

const (
	clock   = 90000 // of all times in a transport stream, and the video track's
	wrap    = 1 << 33
	frame   = 1024 // samples in an AAC frame
	videoID = 1
	audioID = 2
)

// State is where the file stands after a number of segments.
type State struct {
	// Parts counts the segments the file holds.
	Parts int `json:"parts"`
	// Base is the segments' time at the file's time 0, in 1/90000 s.
	Base int64 `json:"base"`
	// Video and Audio are the tracks' next decode times, in their own
	// timescales, and Rate is the audio's.
	Video uint64 `json:"video"`
	Audio uint64 `json:"audio"`
	Rate  int    `json:"rate"`
}

// Lengths are the tracks' lengths as the source states them, written into
// the file's header for the result to be held to; 0 when unknown.
type Lengths struct{ Video, Audio time.Duration }

type sample struct {
	at   int64 // decode time in the source's clock (audio: of the frame)
	cto  int32
	sync bool
	data []byte
}

// Append reads the next segment and returns the bytes to append to the
// file, with the state after them. s itself is not changed: the segment
// counts once its bytes are stored.
func (s State) Append(segment []byte, want Lengths) ([]byte, State, error) {
	d, err := demux(segment)
	if err != nil {
		return nil, s, err
	}
	var out bytes.Buffer
	if s.Parts == 0 {
		if len(d.video) == 0 || len(d.audio) == 0 {
			return nil, s, fmt.Errorf("%w: the first segment has no picture or no sound", ErrUnsupported)
		}
		s.Base = min(d.video[0].at, unwrap(d.audio[0].at, d.video[0].at))
		s.Rate = d.rate
		if err := d.header(&out, want); err != nil {
			return nil, s, err
		}
	}
	if len(d.video)+len(d.audio) == 0 {
		return nil, s, fmt.Errorf("%w: no picture and no sound", ErrInput)
	}
	if len(d.audio) > 0 && d.rate != s.Rate {
		return nil, s, fmt.Errorf("%w: the sound's sample rate changes", ErrUnsupported)
	}
	frag, err := mp4.CreateMultiTrackFragment(uint32(s.Parts+1), d.ids())
	if err != nil {
		return nil, s, err
	}
	if s.Video, err = addVideo(frag, d.video, s); err != nil {
		return nil, s, err
	}
	if s.Audio, err = addAudio(frag, d.audio, s); err != nil {
		return nil, s, err
	}
	if err := frag.Encode(&out); err != nil {
		return nil, s, err
	}
	s.Parts++
	return out.Bytes(), s, nil
}

// unwrap returns the time t of a 33-bit clock nearest to near.
func unwrap(t, near int64) int64 {
	return t + int64(math.Round(float64(near-t)/wrap))*wrap
}

func addVideo(frag *mp4.Fragment, in []sample, s State) (uint64, error) {
	next := int64(s.Video)
	at := make([]int64, len(in))
	for i, v := range in {
		near := next
		if i > 0 {
			near = at[i-1]
		}
		at[i] = unwrap(v.at-s.Base, near)
	}
	// How long the last frame lasts is known once the next segment comes: it
	// gets the shortest length here, and a gap after it lengthens it.
	last := int64(0)
	for i := 1; i < len(at); i++ {
		if i == 1 && at[0] < next {
			at[0] = next // the last frame before was a little shorter
		}
		d := at[i] - at[i-1]
		if d <= 0 || d > math.MaxInt32 {
			return 0, fmt.Errorf("%w: frames out of order", ErrInput)
		}
		if last == 0 || d < last {
			last = d
		}
	}
	for i, v := range in {
		t := max(at[i], next)
		d := max(last, 1)
		if i+1 < len(at) {
			d = at[i+1] - t
		}
		flags := mp4.NonSyncSampleFlags
		if v.sync {
			flags = mp4.SyncSampleFlags
		}
		err := frag.AddFullSampleToTrack(mp4.FullSample{
			Sample:     mp4.NewSample(flags, uint32(d), uint32(len(v.data)), v.cto),
			DecodeTime: uint64(t), Data: v.data,
		}, videoID)
		if err != nil {
			return 0, err
		}
		next = t + d
	}
	return uint64(next), nil
}

func addAudio(frag *mp4.Fragment, in []sample, s State) (uint64, error) {
	next := int64(s.Audio)
	rate := int64(s.Rate)
	times := make([]int64, len(in))
	for i, a := range in {
		t := unwrap(a.at-s.Base, next*clock/max(rate, 1)) * rate / clock
		// Frames follow each other without a break: a stated time is rounded,
		// and only one further off tells of missing sound.
		if t < next+frame/2 {
			t = next
		}
		times[i], next = t, t+frame
	}
	for i, a := range in {
		d := int64(frame)
		if i+1 < len(times) {
			d = times[i+1] - times[i]
		}
		if d > math.MaxInt32 {
			return 0, fmt.Errorf("%w: sound far apart", ErrInput)
		}
		err := frag.AddFullSampleToTrack(mp4.FullSample{
			Sample:     mp4.NewSample(mp4.SyncSampleFlags, uint32(d), uint32(len(a.data)), 0),
			DecodeTime: uint64(times[i]), Data: a.data,
		}, audioID)
		if err != nil {
			return 0, err
		}
	}
	return uint64(next), nil
}

// demuxed is what one segment holds.
type demuxed struct {
	video, audio  []sample
	sps, pps      []byte
	rate          int
	object, chans byte
}

func (d *demuxed) ids() []uint32 {
	var ids []uint32
	if len(d.video) > 0 {
		ids = append(ids, videoID)
	}
	if len(d.audio) > 0 {
		ids = append(ids, audioID)
	}
	return ids
}

func (d *demuxed) header(out *bytes.Buffer, want Lengths) error {
	if d.sps == nil || d.pps == nil {
		return fmt.Errorf("%w: H.264 without its parameters", ErrUnsupported)
	}
	init := mp4.CreateEmptyInit()
	init.Moov.Mvhd.Timescale = 1000
	v := init.AddEmptyTrack(clock, "video", "und")
	if err := v.SetAVCDescriptor("avc1", [][]byte{d.sps}, [][]byte{d.pps}, true); err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	a := init.AddEmptyTrack(uint32(d.rate), "audio", "und")
	if err := a.SetAACDescriptorWithChannelConfig(d.object, d.chans, d.rate); err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	setLength(v.Mdia.Mdhd, want.Video)
	setLength(a.Mdia.Mdhd, want.Audio)
	return init.Encode(out)
}

func setLength(h *mp4.MdhdBox, d time.Duration) {
	h.Duration = uint64(math.Round(d.Seconds() * float64(h.Timescale)))
	if h.Duration > math.MaxUint32 {
		h.Version = 1
	}
}

// Stream types of a program map (ISO/IEC 13818-1 table 2-34).
const (
	typeAAC  = 0x0f
	typeH264 = 0x1b
)

// pid collects one elementary stream's packets.
type pid struct {
	kind    byte
	counter int // the last continuity counter, -1 before the first packet
	pes     []byte
	open    bool
}

type demuxer struct {
	demuxed
	pmt     int
	mapped  bool
	streams map[int]*pid
	rest    []byte // the start of an AAC frame that goes on in the next PES
	restAt  int64
}

func demux(b []byte) (*demuxed, error) {
	if len(b) == 0 || len(b)%PacketSize != 0 {
		return nil, fmt.Errorf("%w: %d bytes are no whole packets", ErrInput, len(b))
	}
	d := &demuxer{pmt: -1, streams: map[int]*pid{}}
	for ; len(b) > 0; b = b[PacketSize:] {
		if err := d.packet(b[:PacketSize]); err != nil {
			return nil, err
		}
	}
	for _, p := range d.streams {
		if err := d.end(p); err != nil {
			return nil, err
		}
	}
	if !d.mapped {
		return nil, fmt.Errorf("%w: no program map", ErrInput)
	}
	if len(d.rest) > 0 {
		return nil, fmt.Errorf("%w: the last sound frame is cut", ErrInput)
	}
	return &d.demuxed, nil
}

func (d *demuxer) packet(p []byte) error {
	if p[0] != 0x47 || p[1]&0x80 != 0 {
		return fmt.Errorf("%w: a packet without its sync byte", ErrInput)
	}
	start, id := p[1]&0x40 != 0, int(p[1]&0x1f)<<8|int(p[2])
	if p[3]&0x10 == 0 {
		return nil // no payload
	}
	body := p[4:]
	if p[3]&0x20 != 0 {
		n := int(body[0]) + 1
		if n > len(body) {
			return fmt.Errorf("%w: adaptation field", ErrInput)
		}
		body = body[n:]
	}
	switch {
	case id == 0 && start:
		return d.table(body, func(t []byte) error {
			for ; len(t) >= 4; t = t[4:] {
				if t[0]|t[1] != 0 { // program 0 is the network's
					d.pmt = int(t[2]&0x1f)<<8 | int(t[3])
					return nil
				}
			}
			return nil
		}, 0x00)
	case id == d.pmt && start:
		return d.table(body, d.programMap, 0x02)
	}
	s := d.streams[id]
	if s == nil {
		return nil
	}
	if p[3]&0xc0 != 0 {
		return fmt.Errorf("%w: scrambled", ErrUnsupported)
	}
	c := int(p[3] & 0x0f)
	if s.counter == c {
		return nil // a packet sent twice
	}
	if s.counter >= 0 && c != (s.counter+1)&0x0f {
		return fmt.Errorf("%w: packets are missing", ErrInput)
	}
	s.counter = c
	if start {
		if err := d.end(s); err != nil {
			return err
		}
		s.open = true
	}
	if s.open {
		s.pes = append(s.pes, body...)
	}
	return nil
}

// table hands the content of a PSI section that fits one packet to read.
func (d *demuxer) table(b []byte, read func([]byte) error, id byte) error {
	if len(b) < 1 || len(b) < int(b[0])+9 {
		return fmt.Errorf("%w: a table is cut", ErrInput)
	}
	b = b[int(b[0])+1:]
	if b[0] != id {
		return nil
	}
	n := int(b[1]&0x0f)<<8 | int(b[2]) // after the length, with the CRC
	if n < 9 || 3+n > len(b) {
		return fmt.Errorf("%w: a table is cut", ErrInput)
	}
	return read(b[8 : 3+n-4])
}

func (d *demuxer) programMap(b []byte) error {
	if len(b) < 4 {
		return fmt.Errorf("%w: a program map is cut", ErrInput)
	}
	skip := 4 + int(b[2]&0x0f)<<8 + int(b[3])
	if skip > len(b) {
		return fmt.Errorf("%w: a program map is cut", ErrInput)
	}
	video, audio := false, false
	for b = b[skip:]; len(b) >= 5; {
		kind, id := b[0], int(b[1]&0x1f)<<8|int(b[2])
		first := kind == typeH264 && !video || kind == typeAAC && !audio
		video, audio = video || kind == typeH264, audio || kind == typeAAC
		if first && d.streams[id] == nil {
			d.streams[id] = &pid{kind: kind, counter: -1}
		}
		n := 5 + int(b[3]&0x0f)<<8 + int(b[4])
		if n > len(b) {
			return fmt.Errorf("%w: a program map is cut", ErrInput)
		}
		b = b[n:]
	}
	if !video && !audio {
		return fmt.Errorf("%w: neither H.264 nor AAC", ErrUnsupported)
	}
	d.mapped = true
	return nil
}

// end reads the PES packet p has collected.
func (d *demuxer) end(p *pid) error {
	if !p.open {
		return nil
	}
	b := p.pes
	p.pes, p.open = nil, false
	if len(b) < 9 || b[0] != 0 || b[1] != 0 || b[2] != 1 || len(b) < 9+int(b[8]) {
		return fmt.Errorf("%w: a PES header", ErrInput)
	}
	if n := int(b[4])<<8 | int(b[5]); n > 0 {
		if n < 3+int(b[8]) || len(b) < 6+n {
			return fmt.Errorf("%w: a PES packet is cut", ErrInput)
		}
		b = b[:6+n]
	}
	head, flags := b[9:9+int(b[8])], b[7]>>6
	b = b[9+int(b[8]):]
	if flags&2 == 0 || len(head) < 5 || flags == 3 && len(head) < 10 {
		return fmt.Errorf("%w: a frame without its time", ErrUnsupported)
	}
	pts := stamp(head)
	if p.kind == typeAAC {
		return d.aac(b, pts)
	}
	dts := pts
	if flags == 3 {
		dts = stamp(head[5:])
	}
	return d.h264(b, pts, dts)
}

func stamp(b []byte) int64 {
	return int64(b[0]>>1&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
}

func (d *demuxer) h264(b []byte, pts, dts int64) error {
	s := sample{at: dts, cto: int32(unwrap(pts, dts) - dts)}
	pictures := 0
	for _, n := range avc.ExtractNalusFromByteStream(b) {
		if len(n) == 0 {
			continue
		}
		switch t := avc.GetNaluType(n[0]); t {
		case avc.NALU_AUD:
			if pictures > 0 {
				return fmt.Errorf("%w: several pictures in one packet", ErrUnsupported)
			}
			continue // MP4 marks the pictures itself
		case avc.NALU_SPS:
			if d.sps == nil {
				d.sps = bytes.Clone(n)
			}
		case avc.NALU_PPS:
			if d.pps == nil {
				d.pps = bytes.Clone(n)
			}
		case avc.NALU_IDR:
			s.sync = true
			pictures++
		case avc.NALU_NON_IDR:
			pictures++
		}
		s.data = append(s.data, byte(len(n)>>24), byte(len(n)>>16), byte(len(n)>>8), byte(len(n)))
		s.data = append(s.data, n...)
	}
	if pictures == 0 {
		return fmt.Errorf("%w: a packet without a picture", ErrUnsupported)
	}
	d.video = append(d.video, s)
	return nil
}

// aac takes the ADTS frames of one PES packet apart. pts is the time of the
// first frame that starts in it.
func (d *demuxer) aac(b []byte, pts int64) error {
	at, carried := pts, len(d.rest) > 0
	if carried {
		b, at = append(d.rest, b...), d.restAt
		d.rest = nil
	}
	for len(b) > 0 {
		size := 0
		if len(b) >= 7 {
			if b[0] != 0xff || b[1]&0xf6 != 0xf0 {
				return fmt.Errorf("%w: no sound frame where one starts", ErrInput)
			}
			size = int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5)
		}
		if size == 0 && len(b) >= 7 || size > 0 && size < 9 {
			return fmt.Errorf("%w: a sound frame's size", ErrInput)
		}
		if size == 0 || size > len(b) {
			d.rest, d.restAt = bytes.Clone(b), at
			return nil
		}
		head := 7
		if b[1]&1 == 0 {
			head = 9 // with a checksum
		}
		rate, chans := aac.FrequencyTable[b[2]>>2&0x0f], b[2]&1<<2|b[3]>>6
		if rate == 0 || chans == 0 || b[6]&3 != 0 {
			return fmt.Errorf("%w: AAC of an unusual layout", ErrUnsupported)
		}
		if d.rate != 0 && d.rate != rate {
			return fmt.Errorf("%w: the sound's sample rate changes", ErrUnsupported)
		}
		d.rate, d.object, d.chans = rate, b[2]>>6+1, chans
		d.audio = append(d.audio, sample{at: at, sync: true, data: b[head:size]})
		b = b[size:]
		if at += frame * clock / int64(rate); carried {
			at, carried = pts, false
		}
	}
	return nil
}
