// Package mp4test writes synthetic MP4 files for tests: fragmented (as
// YouTube's DASH streams are) and progressive (with moov first or last),
// with H.264 or H.265 and AAC sample descriptions. The media payloads are not
// decodable pictures or sound: each sample holds a unique marker of its
// track and number, so a test can prove that a mux copied every sample's
// bytes and kept its timing.
package mp4test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/Eyevinn/mp4ff/aac"
	"github.com/Eyevinn/mp4ff/mp4"
)

// A valid H.264 High profile SPS and PPS (from mp4ff's tests).
var (
	sps, _ = hex.DecodeString("6764001eacd940a02ff9610000030001000003003c8f162d96")
	pps, _ = hex.DecodeString("68ebecb22c")
)

// The parameter sets of a 720x1280 H.265 file as TikTok encodes it.
var (
	vps265, _ = hex.DecodeString("40010c02ffff0160000003000003000003000003005d000095ca4812")
	sps265, _ = hex.DecodeString("4201030160000003000003000003000003005d0000a005a200501fe595ca4c92642c91124989997d9f5e6ce5fd78ce204320")
	pps265, _ = hex.DecodeString("4401c1253c1890")
)

// Track describes one synthetic track.
type Track struct {
	Video bool
	// H265 is the sample entry of an H.265 video, "hvc1" or "hev1"; "" is
	// H.264.
	H265      string
	Timescale uint32
	Samples   int
	// Dur is each sample's duration; Durs, when set, overrides it.
	Dur  uint32
	Durs []uint32
	// CtoPattern repeats over the samples (B-frame reordering); nil for none.
	CtoPattern []int32
	// GOP is the distance between sync samples (video); 0 means all sync.
	GOP int
	// Origin is the decode time of the first sample (the first tfdt).
	Origin uint64
	// Edits is the track's edit list in the init segment, nil for none.
	Edits []mp4.ElstEntry
	// SampleSize is the payload size of each sample (at least 8).
	SampleSize int
	// PerFragment is the number of samples per fragment.
	PerFragment int
	// Mark distinguishes the payloads of different tracks of a test.
	Mark int
	// UnknownDependsOn writes sample flags as YouTube does: sync samples
	// with all flags 0, so sample_depends_on is 0 (unknown).
	UnknownDependsOn bool
}

// Sample is the expected identity and timing of one sample.
type Sample struct {
	DTS  uint64 // decode time on the input's timeline
	Cto  int32
	Dur  uint32
	Sync bool
	Data []byte
}

// SamplesOf returns the samples of the track, on the input's timeline.
func (t Track) SamplesOf() []Sample {
	out := make([]Sample, t.Samples)
	dts := t.Origin
	for i := range out {
		d := t.Dur
		if t.Durs != nil {
			d = t.Durs[i%len(t.Durs)]
		}
		var cto int32
		if len(t.CtoPattern) > 0 {
			cto = t.CtoPattern[i%len(t.CtoPattern)]
		}
		sync := !t.Video || t.GOP == 0 || i%t.GOP == 0
		out[i] = Sample{DTS: dts, Cto: cto, Dur: d, Sync: sync, Data: Payload(t.Mark, i, t.SampleSize)}
		dts += uint64(d)
	}
	return out
}

// Payload is the marker data of sample i of track ti.
func Payload(ti, i, size int) []byte {
	size = max(size, 8)
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b[0:4], uint32(ti)+0xA0)
	binary.BigEndian.PutUint32(b[4:8], uint32(i))
	for k := 8; k < size; k++ {
		b[k] = byte(ti*31 + i*7 + k)
	}
	return b
}

func addTrack(init *mp4.InitSegment, t Track) (*mp4.TrakBox, error) {
	if t.Video {
		trak := init.AddEmptyTrack(t.Timescale, "video", "und")
		if t.H265 != "" {
			return trak, trak.SetHEVCDescriptor(t.H265, [][]byte{vps265}, [][]byte{sps265}, [][]byte{pps265}, nil, true)
		}
		if err := trak.SetAVCDescriptor("avc1", [][]byte{sps}, [][]byte{pps}, true); err != nil {
			return nil, err
		}
		return trak, nil
	}
	trak := init.AddEmptyTrack(t.Timescale, "audio", "und")
	if err := trak.SetAACDescriptor(aac.AAClc, int(t.Timescale)); err != nil {
		return nil, err
	}
	return trak, nil
}

func setEdits(trak *mp4.TrakBox, edits []mp4.ElstEntry) {
	if edits == nil {
		return
	}
	edts := &mp4.EdtsBox{}
	edts.AddChild(&mp4.ElstBox{Entries: edits})
	// The edts box goes right after tkhd.
	trak.Edts = edts
	children := []mp4.Box{trak.Tkhd, edts}
	for _, c := range trak.Children {
		if c != trak.Tkhd {
			children = append(children, c)
		}
	}
	trak.Children = children
}

// WriteFragmented writes the tracks as one fragmented MP4 to path, each
// track's fragments in their own moofs, interleaved in time.
func WriteFragmented(path string, tracks ...Track) error {
	init := mp4.CreateEmptyInit()
	init.Moov.Mvhd.Timescale = 1000
	for _, t := range tracks {
		trak, err := addTrack(init, t)
		if err != nil {
			return err
		}
		setEdits(trak, t.Edits)
	}
	var buf bytes.Buffer
	if err := init.Encode(&buf); err != nil {
		return err
	}
	type pending struct {
		ti      int
		samples []Sample
	}
	queues := make([]pending, len(tracks))
	for ti, t := range tracks {
		queues[ti] = pending{ti, t.SamplesOf()}
	}
	seq := uint32(1)
	for {
		// Next fragment: the track whose next sample is earliest in seconds.
		best := -1
		var bestT float64
		for ti, q := range queues {
			if len(q.samples) == 0 {
				continue
			}
			at := float64(q.samples[0].DTS) / float64(tracks[ti].Timescale)
			if best < 0 || at < bestT {
				best, bestT = ti, at
			}
		}
		if best < 0 {
			break
		}
		t := tracks[best]
		n := min(max(t.PerFragment, 1), len(queues[best].samples))
		frag, err := mp4.CreateFragment(seq, uint32(best+1))
		if err != nil {
			return err
		}
		seq++
		for _, s := range queues[best].samples[:n] {
			flags := mp4.NonSyncSampleFlags
			if s.Sync {
				flags = mp4.SyncSampleFlags
			}
			if t.UnknownDependsOn {
				flags = 0
				if !s.Sync {
					flags = mp4.NonSyncSampleFlags | 0x01000000
				}
			}
			frag.AddFullSample(mp4.FullSample{
				Sample:     mp4.NewSample(flags, s.Dur, uint32(len(s.Data)), s.Cto),
				DecodeTime: s.DTS,
				Data:       s.Data,
			})
		}
		queues[best].samples = queues[best].samples[n:]
		if err := frag.Encode(&buf); err != nil {
			return err
		}
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// WriteProgressive writes the tracks as one progressive MP4, one chunk
// per sample, with the moov before the mdat or, when moovLast, after it.
// The progressive timeline starts at decode time 0: Origin is ignored.
func WriteProgressive(path string, moovLast bool, tracks ...Track) error {
	init := mp4.CreateEmptyInit()
	init.Moov.Mvhd.Timescale = 1000
	var all [][]Sample
	for _, t := range tracks {
		trak, err := addTrack(init, t)
		if err != nil {
			return err
		}
		setEdits(trak, t.Edits)
		t.Origin = 0
		all = append(all, t.SamplesOf())
	}
	// A progressive file has no mvex.
	var children []mp4.Box
	for _, c := range init.Moov.Children {
		if c.Type() != "mvex" {
			children = append(children, c)
		}
	}
	init.Moov.Children, init.Moov.Mvex = children, nil

	var payload bytes.Buffer
	type place struct{ ti, i int }
	var order []place
	idx := make([]int, len(tracks))
	for {
		best := -1
		var bestT float64
		for ti := range tracks {
			if idx[ti] >= len(all[ti]) {
				continue
			}
			at := float64(all[ti][idx[ti]].DTS) / float64(tracks[ti].Timescale)
			if best < 0 || at < bestT {
				best, bestT = ti, at
			}
		}
		if best < 0 {
			break
		}
		order = append(order, place{best, idx[best]})
		idx[best]++
	}
	rel := make([][]uint64, len(tracks))
	for ti := range tracks {
		rel[ti] = make([]uint64, len(all[ti]))
	}
	for _, p := range order {
		rel[p.ti][p.i] = uint64(payload.Len())
		payload.Write(all[p.ti][p.i].Data)
	}
	fill := func(base uint64) {
		for ti, trak := range init.Moov.Traks {
			ss := all[ti]
			stbl := trak.Mdia.Minf.Stbl
			stbl.Stts, stbl.Stsc, stbl.Stsz, stbl.Stco, stbl.Ctts, stbl.Stss = nil, nil, nil, nil, nil, nil
			kept := []mp4.Box{stbl.Stsd}
			stbl.Children = kept
			stts := &mp4.SttsBox{}
			ctts := &mp4.CttsBox{}
			hasCto := false
			var counts []uint32
			var offs []int32
			var total uint64
			stsz := &mp4.StszBox{SampleNumber: uint32(len(ss))}
			stco := &mp4.StcoBox{}
			stss := &mp4.StssBox{}
			allSync := true
			for i, s := range ss {
				stts.SampleCount = append(stts.SampleCount, 1)
				stts.SampleTimeDelta = append(stts.SampleTimeDelta, s.Dur)
				counts = append(counts, 1)
				offs = append(offs, s.Cto)
				hasCto = hasCto || s.Cto != 0
				stsz.SampleSize = append(stsz.SampleSize, uint32(len(s.Data)))
				stco.ChunkOffset = append(stco.ChunkOffset, uint32(base+rel[ti][i]))
				if s.Sync {
					stss.SampleNumber = append(stss.SampleNumber, uint32(i+1))
				} else {
					allSync = false
				}
				total += uint64(s.Dur)
			}
			stsc := &mp4.StscBox{}
			_ = stsc.AddEntry(1, 1, 1)
			stbl.AddChild(stts)
			if hasCto {
				_ = ctts.AddSampleCountsAndOffset(counts, offs)
				stbl.AddChild(ctts)
			}
			stbl.AddChild(stsc)
			stbl.AddChild(stsz)
			if !allSync {
				stbl.AddChild(stss)
			}
			stbl.AddChild(stco)
			trak.Mdia.Mdhd.Duration = total
			trak.Tkhd.Duration = total * 1000 / uint64(trak.Mdia.Mdhd.Timescale)
			init.Moov.Mvhd.Duration = max(init.Moov.Mvhd.Duration, trak.Tkhd.Duration)
		}
	}
	var out bytes.Buffer
	mdatHdr := make([]byte, 8)
	binary.BigEndian.PutUint32(mdatHdr, uint32(payload.Len()+8))
	copy(mdatHdr[4:], "mdat")
	fill(0)
	ftypSize := init.Ftyp.Size()
	if moovLast {
		fill(ftypSize + 8)
		if err := init.Ftyp.Encode(&out); err != nil {
			return err
		}
		out.Write(mdatHdr)
		out.Write(payload.Bytes())
		if err := init.Moov.Encode(&out); err != nil {
			return err
		}
	} else {
		fill(ftypSize + init.Moov.Size() + 8)
		if err := init.Ftyp.Encode(&out); err != nil {
			return err
		}
		if err := init.Moov.Encode(&out); err != nil {
			return err
		}
		out.Write(mdatHdr)
		out.Write(payload.Bytes())
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

// Presented returns, for each sample of a track in a progressive or
// fragmented file read by ReadTrack, its presentation time in seconds on
// the movie timeline.
type Read struct {
	Handler   string
	Timescale uint32
	Samples   []Sample
	// Times are the presentation times in seconds.
	Times []float64
}

// ReadTracks reads every track of a progressive MP4 with sample data and
// presentation times (edit lists applied). For tests of small files only.
func ReadTracks(path string) ([]Read, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := mp4.DecodeFile(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if f.IsFragmented() {
		return nil, fmt.Errorf("mp4test: %s is fragmented", path)
	}
	var out []Read
	movieTS := float64(f.Moov.Mvhd.Timescale)
	for _, trak := range f.Moov.Traks {
		stbl := trak.Mdia.Minf.Stbl
		ts := float64(trak.Mdia.Mdhd.Timescale)
		n := stbl.Stsz.SampleNumber
		durs, err := stbl.Stts.SampleDurations(n)
		if err != nil {
			return nil, err
		}
		ctos := make([]int32, n)
		if stbl.Ctts != nil {
			if ctos, err = stbl.Ctts.CompositionTimeOffsets(n); err != nil {
				return nil, err
			}
		}
		sync := make([]bool, n)
		for i := range sync {
			sync[i] = true
		}
		if stbl.Stss != nil {
			if sync, err = stbl.Stss.SampleIsSync(n); err != nil {
				return nil, err
			}
		}
		delay, mediaTime := 0.0, 0.0
		if trak.Edts != nil && len(trak.Edts.Elst) > 0 {
			for _, e := range trak.Edts.Elst[0].Entries {
				if e.MediaTime == -1 {
					delay += float64(e.SegmentDuration) / movieTS
				} else {
					mediaTime = float64(e.MediaTime) / ts
					break
				}
			}
		}
		var offsets []uint64
		if stbl.Stco != nil {
			for _, o := range stbl.Stco.ChunkOffset {
				offsets = append(offsets, uint64(o))
			}
		} else {
			offsets = stbl.Co64.ChunkOffset
		}
		r := Read{Handler: trak.Mdia.Hdlr.HandlerType, Timescale: trak.Mdia.Mdhd.Timescale}
		nr := uint32(0)
		e := 0
		var dts uint64
		for chunk := 1; chunk <= len(offsets); chunk++ {
			for e+1 < len(stbl.Stsc.Entries) && stbl.Stsc.Entries[e+1].FirstChunk <= uint32(chunk) {
				e++
			}
			pos := offsets[chunk-1]
			for k := uint32(0); k < stbl.Stsc.Entries[e].SamplesPerChunk && nr < n; k++ {
				size := uint64(stbl.Stsz.GetSampleSize(int(nr + 1)))
				r.Samples = append(r.Samples, Sample{DTS: dts, Cto: ctos[nr], Dur: durs[nr], Sync: sync[nr], Data: raw[pos : pos+size]})
				r.Times = append(r.Times, delay+(float64(dts)+float64(ctos[nr]))/ts-mediaTime)
				dts += uint64(durs[nr])
				pos += size
				nr++
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// PresentationEnd returns, in seconds on the movie timeline, when the
// presentation of a synthetic input track ends, as the input file plays
// it: its leading empty edits, plus the media edit's segment duration when
// the input states one (an explicit trim), else the end of its last
// presented frame (the largest decode time + composition offset +
// duration) less the media edit's start.
func PresentationEnd(t Track, movieTS uint32) float64 {
	delay, mediaTime, seg := 0.0, 0.0, 0.0
	for _, e := range t.Edits {
		if e.MediaTime == -1 {
			delay += float64(e.SegmentDuration) / float64(movieTS)
			continue
		}
		mediaTime = float64(e.MediaTime) / float64(t.Timescale)
		seg = float64(e.SegmentDuration) / float64(movieTS)
		break
	}
	last := 0.0
	for _, s := range t.SamplesOf() {
		last = max(last, (float64(s.DTS)+float64(s.Cto)+float64(s.Dur))/float64(t.Timescale))
	}
	end := last - mediaTime
	if seg > 0 {
		end = min(end, seg)
	}
	return delay + end
}

// PresentationTimes returns the presentation times in seconds of the
// samples of a synthetic input track, as an input file plays them.
func PresentationTimes(t Track, movieTS uint32) []float64 {
	delay, mediaTime := 0.0, 0.0
	for _, e := range t.Edits {
		if e.MediaTime == -1 {
			delay += float64(e.SegmentDuration) / float64(movieTS)
		} else {
			mediaTime = float64(e.MediaTime) / float64(t.Timescale)
			break
		}
	}
	var out []float64
	for _, s := range t.SamplesOf() {
		out = append(out, delay+(float64(s.DTS)+float64(s.Cto))/float64(t.Timescale)-mediaTime)
	}
	return out
}
