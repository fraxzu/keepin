// Package mp4probe reads what a remote MP4 holds before it is downloaded:
// its tracks' codecs, the video's dimensions, the audio's presence and the
// duration. Platforms read through yt-dlp often leave these unstated for
// their plain MP4 files (Facebook's hd and sd, X's http formats,
// Instagram's versions); Keepin shows only what it knows (PRD 6.2), so it
// asks the file itself: a few small range requests walk the top-level
// boxes to the moov, which alone is read and decoded.
package mp4probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

// ReadRange returns n bytes of the file from off (fewer at its end) and
// the file's total size.
type ReadRange func(ctx context.Context, off, n int64) ([]byte, int64, error)

// Track is one track's description.
type Track struct {
	// Codec is the RFC 6381 codec string: "avc1.64001F", "mp4a.40.2",
	// "hvc1", "vp09", "av01", or the sample entry's type for others.
	Codec         string
	Width, Height int
	SampleRate    int
	Channels      int
	// Duration is when the track ends on the movie's timeline, as its
	// header and edit list state it; 0 when they do not.
	Duration time.Duration
}

// Info is what a probe read.
type Info struct {
	Video, Audio *Track
	Duration     time.Duration
	// Fragmented tells that media follows in fragments (moof).
	Fragmented bool
	Size       int64
}

// ErrNotMP4 marks a file that is not an MP4 Keepin can read.
var ErrNotMP4 = errors.New("mp4probe: not a readable MP4")

const (
	maxBoxes = 32
	maxMoov  = 32 << 20
)

// Probe reads the file's moov through read.
func Probe(ctx context.Context, read ReadRange) (*Info, error) {
	var off, total int64 = 0, -1
	for i := 0; i < maxBoxes; i++ {
		head, size, err := read(ctx, off, 16)
		if err != nil {
			return nil, err
		}
		total = size
		if len(head) < 8 {
			break
		}
		boxSize := int64(binary.BigEndian.Uint32(head[0:4]))
		typ := string(head[4:8])
		hdr := int64(8)
		switch boxSize {
		case 1:
			if len(head) < 16 {
				return nil, ErrNotMP4
			}
			boxSize, hdr = int64(binary.BigEndian.Uint64(head[8:16])), 16
		case 0:
			boxSize = total - off
		}
		if boxSize < hdr || (total > 0 && off+boxSize > total) {
			return nil, fmt.Errorf("%w: box %q of %d bytes", ErrNotMP4, typ, boxSize)
		}
		if i == 0 && typ != "ftyp" {
			return nil, fmt.Errorf("%w: starts with %q", ErrNotMP4, typ)
		}
		if typ == "moov" {
			if boxSize > maxMoov {
				return nil, fmt.Errorf("%w: moov of %d bytes", ErrNotMP4, boxSize)
			}
			raw, _, err := read(ctx, off, boxSize)
			if err != nil {
				return nil, err
			}
			if int64(len(raw)) != boxSize {
				return nil, fmt.Errorf("%w: short moov", ErrNotMP4)
			}
			info, err := describe(raw)
			if err != nil {
				return nil, err
			}
			info.Size = total
			// A fragmented file's moov describes no samples; its fragments
			// follow it.
			if next, _, err := read(ctx, off+boxSize, 8); err == nil && len(next) == 8 {
				info.Fragmented = string(next[4:8]) == "moof" || string(next[4:8]) == "sidx" || string(next[4:8]) == "styp"
			}
			return info, nil
		}
		off += boxSize
		if total > 0 && off >= total {
			break
		}
	}
	return nil, fmt.Errorf("%w: no moov", ErrNotMP4)
}

func describe(raw []byte) (*Info, error) {
	box, err := mp4.DecodeBox(0, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotMP4, err)
	}
	moov, ok := box.(*mp4.MoovBox)
	if !ok {
		return nil, ErrNotMP4
	}
	info := &Info{}
	if moov.Mvhd != nil && moov.Mvhd.Timescale > 0 {
		info.Duration = ticks(moov.Mvhd.Duration, moov.Mvhd.Timescale)
	}
	for _, trak := range moov.Traks {
		if trak.Mdia == nil || trak.Mdia.Hdlr == nil || trak.Mdia.Minf == nil || trak.Mdia.Minf.Stbl == nil || trak.Mdia.Minf.Stbl.Stsd == nil {
			continue
		}
		stsd := trak.Mdia.Minf.Stbl.Stsd
		if len(stsd.Children) == 0 {
			continue
		}
		t := &Track{Codec: stsd.Children[0].Type()}
		if md := trak.Mdia.Mdhd; md != nil && md.Timescale > 0 {
			t.Duration = ticks(md.Duration, md.Timescale)
			if moov.Mvhd != nil && moov.Mvhd.Timescale > 0 {
				t.Duration = edited(trak, t.Duration, moov.Mvhd.Timescale)
			}
		}
		switch trak.Mdia.Hdlr.HandlerType {
		case "vide":
			if info.Video != nil {
				continue
			}
			if v, ok := stsd.Children[0].(*mp4.VisualSampleEntryBox); ok {
				t.Width, t.Height = int(v.Width), int(v.Height)
				if v.AvcC != nil {
					t.Codec = fmt.Sprintf("%s.%02X%02X%02X", t.Codec, v.AvcC.AVCProfileIndication, v.AvcC.ProfileCompatibility, v.AvcC.AVCLevelIndication)
				}
			}
			// The presentation size (tkhd) wins over the coded size: it
			// is what a player shows.
			if th := trak.Tkhd; th != nil && th.Width>>16 > 0 && th.Height>>16 > 0 {
				t.Width, t.Height = int(th.Width>>16), int(th.Height>>16)
			}
			info.Video = t
		case "soun":
			if info.Audio != nil {
				continue
			}
			if a, ok := stsd.Children[0].(*mp4.AudioSampleEntryBox); ok {
				t.SampleRate, t.Channels = int(a.SampleRate), int(a.ChannelCount)
				t.Codec = audioCodec(t.Codec, a)
			}
			info.Audio = t
		}
	}
	if info.Video == nil && info.Audio == nil {
		return nil, fmt.Errorf("%w: no audio or video track", ErrNotMP4)
	}
	return info, nil
}

// edited is when a track of that much media ends, as mp4mux carries it over:
// with its last presented frame, which B-frames move past the media's own
// length, and where its edit list has it start late or play only a part.
// The edits of a fragmented file refer to its fragments, which are not read.
func edited(trak *mp4.TrakBox, media time.Duration, movieTS uint32) time.Duration {
	stsz := trak.Mdia.Minf.Stbl.Stsz
	if stsz == nil || stsz.SampleNumber == 0 {
		return media
	}
	media = max(media, ticks(lastFrame(trak.Mdia.Minf.Stbl), trak.Mdia.Mdhd.Timescale))
	if trak.Edts == nil || len(trak.Edts.Elst) == 0 {
		return media
	}
	var delay time.Duration
	for _, e := range trak.Edts.Elst[0].Entries {
		if e.MediaTime < 0 {
			delay += ticks(e.SegmentDuration, movieTS)
			continue
		}
		media = max(0, media-ticks(uint64(e.MediaTime), trak.Mdia.Mdhd.Timescale))
		if e.SegmentDuration > 0 {
			media = min(media, ticks(e.SegmentDuration, movieTS))
		}
		break
	}
	return delay + media
}

// lastFrame is the end of the last presented frame: the largest decode time
// + composition offset + duration. The tables are walked by their entries,
// so a count no file could hold costs nothing.
func lastFrame(stbl *mp4.StblBox) uint64 {
	if stbl.Stts == nil {
		return 0
	}
	var end, dts int64
	var nr uint32 // samples passed
	c := 0        // the ctts entry of the next one
	for i, n := range stbl.Stts.SampleCount {
		for n > 0 {
			run, cto := n, int64(0)
			if ctts := stbl.Ctts; ctts != nil {
				for c < ctts.NrSampleCount() && ctts.EndSampleNr[c+1] <= nr {
					c++
				}
				if c < ctts.NrSampleCount() {
					run, cto = min(n, ctts.EndSampleNr[c+1]-nr), int64(ctts.SampleOffset[c])
				}
			}
			dts += int64(run) * int64(stbl.Stts.SampleTimeDelta[i])
			end = max(end, dts+cto)
			nr, n = nr+run, n-run
		}
	}
	return uint64(end)
}

// audioCodec names an mp4a entry by its object and audio object type
// ("mp4a.40.2" for AAC-LC, "mp4a.40.5" HE-AAC, "mp4a.40.29" HE-AACv2).
func audioCodec(typ string, a *mp4.AudioSampleEntryBox) string {
	if typ != "mp4a" || a.Esds == nil || a.Esds.DecConfigDescriptor == nil {
		return typ
	}
	dc := a.Esds.DecConfigDescriptor
	s := fmt.Sprintf("mp4a.%X", dc.ObjectType)
	if dc.ObjectType == 0x40 && dc.DecSpecificInfo != nil && len(dc.DecSpecificInfo.DecConfig) > 0 {
		cfg := dc.DecSpecificInfo.DecConfig
		aot := int(cfg[0] >> 3)
		if aot == 31 && len(cfg) > 1 {
			aot = 32 + int((cfg[0]&7)<<3|cfg[1]>>5)
		}
		s = fmt.Sprintf("mp4a.40.%d", aot)
	}
	return s
}

func ticks(v uint64, ts uint32) time.Duration {
	return time.Duration(float64(v) / float64(ts) * float64(time.Second))
}
