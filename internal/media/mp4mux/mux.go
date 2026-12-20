// Package mp4mux joins video and audio tracks from one or more MP4 inputs,
// fragmented (DASH) or progressive, into one progressive MP4 with its moov
// before its mdat (faststart), without re-encoding (PRD K05, 6.3).
//
// Sample data is copied byte for byte in bounded chunks, never loaded whole
// into memory. Sample tables (stts, ctts, stsc, stsz, stss, stco or co64)
// are rebuilt from the inputs' fragments or tables, each track keeps its
// own timescale, and mvhd, tkhd and mdhd carry the real durations, so
// players and galleries read the length from the moov. Every track is
// rebased so that its first decode time is zero; the input's edit list
// and any start offset are carried as edit-list entries, which keeps audio
// and video aligned as they were in the source.
package mp4mux

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

var (
	// ErrInput marks an input that cannot be read as MP4.
	ErrInput = errors.New("mp4mux: unreadable input")
	// ErrUnsupported marks an input whose content cannot be carried, such
	// as encrypted media.
	ErrUnsupported = errors.New("mp4mux: unsupported input")
	// ErrProtected marks encrypted (DRM) media, which is never carried.
	ErrProtected = errors.New("mp4mux: protected media")
	// ErrTracks marks a missing video or audio track.
	ErrTracks = errors.New("mp4mux: missing track")
)

// MovieTimescale is the output mvhd timescale.
const MovieTimescale = 1000

// chunkSpan bounds one output chunk: about half a second of one track, so
// video and audio interleave closely for streaming and seeking.
const (
	chunkSpan     = 0.5
	chunkMaxBytes = 4 << 20
)

// offsetLimit is the largest offset stco holds; tests lower it to exercise
// co64.
var offsetLimit int64 = math.MaxUint32

// Options controls a mux.
type Options struct {
	// Video and Audio tell which kinds of track to keep; at least one.
	// A kind asked for that no input has fails with ErrTracks.
	Video, Audio bool
	// AudioOnly writes an M4A-branded file.
	AudioOnly bool
	// Progress is called with the bytes of media copied and the total.
	Progress func(done, total int64)
	// Now stamps creation times; tests pin it.
	Now func() time.Time
}

// TrackInfo describes an output track.
type TrackInfo struct {
	Handler   string // "vide" or "soun"
	Codec     string // sample entry type, such as "avc1" or "mp4a"
	Timescale uint32
	Samples   int
	Duration  time.Duration // presentation duration
	Delay     time.Duration // start offset from the movie start (empty edit)
}

// Result describes the written file.
type Result struct {
	Size     int64
	Duration time.Duration
	Tracks   []TrackInfo
}

// Mux writes the kept tracks of inputs to out. On failure, out is removed.
// The context is checked between chunks: a canceled mux stops promptly.
func Mux(ctx context.Context, inputs []string, out string, opt Options) (res *Result, err error) {
	if !opt.Video && !opt.Audio {
		return nil, fmt.Errorf("%w: no track kind requested", ErrTracks)
	}
	var ins []*inputFile
	defer func() { closeAll(ins) }()
	var all []*track
	for i, p := range inputs {
		in, err := openInput(p)
		if err != nil {
			return nil, err
		}
		ins = append(ins, in)
		ts, err := in.tracks(i)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		all = append(all, ts...)
	}
	tracks, err := pick(all, opt)
	if err != nil {
		return nil, err
	}
	plan, err := makePlan(tracks)
	if err != nil {
		return nil, err
	}
	now := time.Now
	if opt.Now != nil {
		now = opt.Now
	}
	f, err := os.OpenFile(out, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	defer func() {
		cerr := f.Close()
		if err == nil && cerr != nil {
			err = cerr
		}
		if err != nil {
			os.Remove(out)
		}
	}()
	if err = plan.write(ctx, f, opt, now()); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	res = &Result{Size: st.Size(), Duration: plan.movieDuration()}
	for _, pt := range plan.tracks {
		res.Tracks = append(res.Tracks, TrackInfo{
			Handler:   pt.t.handler,
			Codec:     pt.t.trak.Mdia.Minf.Stbl.Stsd.Children[0].Type(),
			Timescale: pt.t.timescale,
			Samples:   len(pt.t.samples),
			Duration:  ticks(pt.tkhdDuration(), MovieTimescale),
			Delay:     ticks(pt.delay, MovieTimescale),
		})
	}
	return res, nil
}

// pick keeps the first video and the first audio track asked for.
func pick(all []*track, opt Options) ([]*track, error) {
	var video, audio *track
	for _, t := range all {
		switch {
		case t.handler == "vide" && video == nil && opt.Video:
			video = t
		case t.handler == "soun" && audio == nil && opt.Audio:
			audio = t
		}
	}
	if opt.Video && video == nil {
		return nil, fmt.Errorf("%w: no video track", ErrTracks)
	}
	if opt.Audio && audio == nil {
		return nil, fmt.Errorf("%w: no audio track", ErrTracks)
	}
	var out []*track
	for _, t := range []*track{video, audio} {
		if t != nil {
			out = append(out, t)
		}
	}
	return out, nil
}

func ticks(v uint64, timescale uint32) time.Duration {
	return time.Duration(float64(v) / float64(timescale) * float64(time.Second))
}

// planTrack is a track with its output timeline.
type planTrack struct {
	t *track
	// delay is the empty edit before the track, in movie ticks.
	delay uint64
	// mediaTime is the media time of the first presented sample, after
	// rebasing to decode time zero, in the track's timescale.
	mediaTime int64
	// edited tells that the track needs an edit list.
	edited bool
	// segDur is the media edit's duration in movie ticks.
	segDur uint64
	chunks []*chunk
}

func (p *planTrack) tkhdDuration() uint64 {
	if p.edited {
		return p.delay + p.segDur
	}
	return p.segDur
}

// chunk is a run of samples of one track written together.
type chunk struct {
	pt     *planTrack
	first  int // index of the first sample
	n      int
	size   int64
	start  float64 // presentation start, in seconds, for interleaving
	offset int64   // output offset, assigned in layout
}

type plan struct {
	tracks  []*planTrack
	chunks  []*chunk // output order
	payload int64
}

func (p *plan) movieDuration() time.Duration {
	var d uint64
	for _, t := range p.tracks {
		d = max(d, t.tkhdDuration())
	}
	return ticks(d, MovieTimescale)
}

// makePlan computes each track's timeline and the interleaved chunk order.
func makePlan(tracks []*track) (*plan, error) {
	p := &plan{}
	for _, t := range tracks {
		pt, err := timeline(t)
		if err != nil {
			return nil, err
		}
		p.tracks = append(p.tracks, pt)
	}
	for _, pt := range p.tracks {
		t := pt.t
		var c *chunk
		var span uint64
		var dts uint64
		for i, s := range t.samples {
			if c == nil || float64(span)/float64(t.timescale) >= chunkSpan || c.size+int64(s.size) > chunkMaxBytes {
				c = &chunk{pt: pt, first: i, start: float64(pt.delay)/MovieTimescale + float64(dts)/float64(t.timescale)}
				pt.chunks = append(pt.chunks, c)
				p.chunks = append(p.chunks, c)
				span = 0
			}
			c.n++
			c.size += int64(s.size)
			span += uint64(s.dur)
			dts += uint64(s.dur)
			p.payload += int64(s.size)
		}
	}
	// Interleave by time; at equal times keep track order (video first).
	slices.SortStableFunc(p.chunks, func(a, b *chunk) int {
		switch {
		case a.start < b.start:
			return -1
		case a.start > b.start:
			return 1
		}
		return 0
	})
	return p, nil
}

// timeline maps a track's input timeline to the output. In the input, a
// sample of decode time d is presented at d + cto - mediaStart + delay,
// where the edit list gives mediaStart and the delay of its leading empty
// edits. The output rebases decode times by -origin, so the media edit's
// media time becomes mediaStart - origin; when that is negative, the track
// starts later than the movie and the difference becomes an empty edit.
func timeline(t *track) (*planTrack, error) {
	pt := &planTrack{t: t}
	var emptyTicks uint64 // in the input movie timescale
	mediaStart := int64(0)
	var srcSegDur uint64
	media := 0
	for _, e := range t.edits {
		if e.MediaTime == -1 {
			if media > 0 {
				return nil, fmt.Errorf("%w: edit list with a gap after media", ErrUnsupported)
			}
			emptyTicks += e.SegmentDuration
			continue
		}
		if e.MediaRateInteger != 1 || e.MediaRateFraction != 0 {
			return nil, fmt.Errorf("%w: edit list with a rate other than 1", ErrUnsupported)
		}
		media++
		if media > 1 {
			return nil, fmt.Errorf("%w: edit list with several media edits", ErrUnsupported)
		}
		mediaStart = e.MediaTime
		srcSegDur = e.SegmentDuration
	}
	pt.edited = len(t.edits) > 0
	delaySec := float64(emptyTicks) / float64(max(t.movieTimescale, 1))
	mt := mediaStart - int64(t.origin)
	if mt < 0 {
		delaySec += float64(-mt) / float64(t.timescale)
		mt = 0
	}
	pt.mediaTime = mt
	if delaySec > 0 || mt > 0 {
		pt.edited = true
	}
	pt.delay = uint64(math.Round(delaySec * MovieTimescale))
	// The media edit lasts from its media time to the end of the last
	// presented frame, or less when the input's edit said so (an explicit
	// trim; a segment duration of 0 in a fragmented file means "to the
	// end"). With B-frames, frames are presented after they are decoded:
	// the presentation ends at the largest decode time + composition
	// offset + duration, past the end of the decode timeline by the
	// reorder delay. Measuring from the decode end would cut the last
	// frames (review of Phase 1, R2-01).
	end := presentationEnd(t)
	if end > t.mediaDur && !pt.edited {
		// No edit list: an identity edit, from media time 0, makes the
		// track's duration cover every frame without moving any.
		pt.edited = true
	}
	avail := int64(end) - mt
	if avail <= 0 {
		return nil, fmt.Errorf("%w: edit list starts after the media ends", ErrInput)
	}
	segDur := uint64(math.Round(float64(avail) / float64(t.timescale) * MovieTimescale))
	if srcSegDur > 0 && t.movieTimescale > 0 {
		src := uint64(math.Round(float64(srcSegDur) / float64(t.movieTimescale) * MovieTimescale))
		if src < segDur {
			segDur = src
		}
	}
	if segDur == 0 {
		return nil, fmt.Errorf("%w: track %d has zero duration", ErrInput, t.trak.Tkhd.TrackID)
	}
	pt.segDur = segDur
	return pt, nil
}

// presentationEnd returns the end of the track's last presented frame on
// its rebased media timeline (decode times from 0): the largest decode
// time + composition offset + duration of its samples, and at least the
// end of the decode timeline.
func presentationEnd(t *track) uint64 {
	end := int64(t.mediaDur)
	var dts int64
	for _, s := range t.samples {
		end = max(end, dts+int64(s.cto)+int64(s.dur))
		dts += int64(s.dur)
	}
	return uint64(end)
}

// write lays out and writes the whole file.
func (p *plan) write(ctx context.Context, f *os.File, opt Options, now time.Time) error {
	ftyp := p.ftyp(opt.AudioOnly)
	// Lay out with 32-bit offsets first; switch to co64 when the file does
	// not fit in 4 GiB.
	co64 := false
	var moov *mp4.MoovBox
	var mdatHeader int64
	for range 2 {
		mdatHeader = 8
		if p.payload+8 > offsetLimit {
			mdatHeader = 16
		}
		var err error
		moov, err = p.moov(now, co64)
		if err != nil {
			return err
		}
		start := int64(ftyp.Size()) + int64(moov.Size()) + mdatHeader
		p.layout(start)
		if start+p.payload <= offsetLimit || co64 {
			break
		}
		co64 = true
	}
	// The offsets are fixed-width, so the final moov has the size used for
	// the layout.
	size := moov.Size()
	moov, err := p.moov(now, co64)
	if err != nil {
		return err
	}
	if moov.Size() != size {
		return fmt.Errorf("mp4mux: moov size changed during layout")
	}
	w := bufio.NewWriterSize(f, 1<<20)
	if err := ftyp.Encode(w); err != nil {
		return err
	}
	if err := moov.Encode(w); err != nil {
		return err
	}
	if err := writeMdatHeader(w, p.payload, mdatHeader); err != nil {
		return err
	}
	if err := p.copyData(ctx, w, opt.Progress); err != nil {
		return err
	}
	return w.Flush()
}

func (p *plan) layout(start int64) {
	pos := start
	for _, c := range p.chunks {
		c.offset = pos
		pos += c.size
	}
}

func writeMdatHeader(w io.Writer, payload, headerSize int64) error {
	var b [16]byte
	if headerSize == 8 {
		binary.BigEndian.PutUint32(b[0:4], uint32(payload+8))
		copy(b[4:8], "mdat")
		_, err := w.Write(b[:8])
		return err
	}
	binary.BigEndian.PutUint32(b[0:4], 1)
	copy(b[4:8], "mdat")
	binary.BigEndian.PutUint64(b[8:16], uint64(payload+16))
	_, err := w.Write(b[:16])
	return err
}

// copyData copies every chunk's samples from the inputs, coalescing
// contiguous samples into one read.
func (p *plan) copyData(ctx context.Context, w io.Writer, progress func(int64, int64)) error {
	buf := make([]byte, 1<<20)
	var done int64
	for _, c := range p.chunks {
		if err := ctx.Err(); err != nil {
			return err
		}
		t := c.pt.t
		samples := t.samples[c.first : c.first+c.n]
		for i := 0; i < len(samples); {
			start := samples[i].off
			end := start + int64(samples[i].size)
			j := i + 1
			for j < len(samples) && samples[j].off == end {
				end += int64(samples[j].size)
				j++
			}
			n, err := io.CopyBuffer(w, io.NewSectionReader(t.file, start, end-start), buf)
			if err != nil {
				return err
			}
			if n != end-start {
				return fmt.Errorf("%w: sample data cut short", ErrInput)
			}
			done += n
			i = j
		}
		if progress != nil {
			progress(done, p.payload)
		}
	}
	return nil
}

func (p *plan) ftyp(audioOnly bool) *mp4.FtypBox {
	if audioOnly {
		return mp4.NewFtyp("M4A ", 0x200, []string{"M4A ", "isom", "iso2", "mp41"})
	}
	brands := []string{"isom", "iso2"}
	for _, pt := range p.tracks {
		var b string
		switch pt.t.trak.Mdia.Minf.Stbl.Stsd.Children[0].Type() {
		case "avc1", "avc3":
			b = "avc1"
		case "av01":
			b = "av01"
		case "vp09":
			b = "vp09"
		}
		if b != "" && !slices.Contains(brands, b) {
			brands = append(brands, b)
		}
	}
	brands = append(brands, "mp41")
	return mp4.NewFtyp("isom", 0x200, brands)
}

// mp4Time converts a time to seconds since 1904, the MP4 epoch.
func mp4Time(t time.Time) uint64 {
	return uint64(t.Unix() + 2082844800)
}

// moov builds the movie box with the current chunk offsets.
func (p *plan) moov(now time.Time, co64 bool) (*mp4.MoovBox, error) {
	moov := mp4.NewMoovBox()
	mvhd := mp4.CreateMvhd()
	mvhd.Timescale = MovieTimescale
	var dur uint64
	for _, pt := range p.tracks {
		dur = max(dur, pt.tkhdDuration())
	}
	mvhd.Duration = dur
	mvhd.CreationTime = mp4Time(now)
	mvhd.ModificationTime = mvhd.CreationTime
	mvhd.NextTrackID = uint32(len(p.tracks) + 1)
	if dur > math.MaxUint32 {
		mvhd.Version = 1
	}
	moov.AddChild(mvhd)
	for i, pt := range p.tracks {
		trak, err := pt.trak(uint32(i+1), now, co64)
		if err != nil {
			return nil, err
		}
		moov.AddChild(trak)
	}
	return moov, nil
}

func (pt *planTrack) trak(id uint32, now time.Time, co64 bool) (*mp4.TrakBox, error) {
	src := pt.t.trak
	trak := mp4.NewTrakBox()

	tkhd := *src.Tkhd
	tkhd.TrackID = id
	tkhd.Flags = 0x3 // enabled, in movie
	tkhd.Duration = pt.tkhdDuration()
	tkhd.CreationTime, tkhd.ModificationTime = mp4Time(now), mp4Time(now)
	tkhd.Version = 0
	if tkhd.Duration > math.MaxUint32 {
		tkhd.Version = 1
	}
	if pt.t.handler == "soun" {
		tkhd.Volume = 0x0100
		tkhd.AlternateGroup = 1
		tkhd.Width, tkhd.Height = 0, 0
	} else {
		tkhd.Volume = 0
		if pt.t.handler == "vide" && tkhd.Width == 0 && tkhd.Height == 0 {
			if vse, ok := src.Mdia.Minf.Stbl.Stsd.Children[0].(*mp4.VisualSampleEntryBox); ok {
				tkhd.Width = mp4.Fixed32(uint32(vse.Width) << 16)
				tkhd.Height = mp4.Fixed32(uint32(vse.Height) << 16)
			}
		}
	}
	trak.AddChild(&tkhd)

	if pt.edited {
		elst := &mp4.ElstBox{}
		if pt.delay > 0 {
			elst.Entries = append(elst.Entries, mp4.ElstEntry{SegmentDuration: pt.delay, MediaTime: -1, MediaRateInteger: 1})
		}
		elst.Entries = append(elst.Entries, mp4.ElstEntry{SegmentDuration: pt.segDur, MediaTime: pt.mediaTime, MediaRateInteger: 1})
		for _, e := range elst.Entries {
			if e.SegmentDuration > math.MaxUint32 || e.MediaTime > math.MaxInt32 {
				elst.Version = 1
			}
		}
		edts := &mp4.EdtsBox{}
		edts.AddChild(elst)
		trak.AddChild(edts)
	}

	mdia := mp4.NewMdiaBox()
	mdhd := *src.Mdia.Mdhd
	mdhd.Duration = pt.t.mediaDur
	mdhd.CreationTime, mdhd.ModificationTime = mp4Time(now), mp4Time(now)
	mdhd.Version = 0
	if mdhd.Duration > math.MaxUint32 {
		mdhd.Version = 1
	}
	mdia.AddChild(&mdhd)
	mdia.AddChild(src.Mdia.Hdlr)

	minf := mp4.NewMinfBox()
	if pt.t.handler == "vide" {
		minf.AddChild(mp4.CreateVmhd())
	} else {
		minf.AddChild(mp4.CreateSmhd())
	}
	dinf := &mp4.DinfBox{}
	dinf.AddChild(mp4.CreateDref())
	minf.AddChild(dinf)
	stbl, err := pt.stbl(id, co64)
	if err != nil {
		return nil, err
	}
	minf.AddChild(stbl)
	mdia.AddChild(minf)
	trak.AddChild(mdia)
	return trak, nil
}

// cloneStsdForTrack returns a cloned stsd for audio tracks with an esds box
// so ES_ID matches the output track ID and zero bitrate fields are filled
// without mutating the source box.
func cloneStsdForTrack(src *mp4.StsdBox, id uint32, t *track) *mp4.StsdBox {
	if t.handler != "soun" {
		return src
	}
	ase, ok := src.Children[0].(*mp4.AudioSampleEntryBox)
	if !ok || ase.Esds == nil {
		return src
	}
	esdsCopy := *ase.Esds
	esdsCopy.ESDescriptor.EsID = uint16(id)
	if esdsCopy.ESDescriptor.DecConfigDescriptor != nil {
		decCopy := *esdsCopy.ESDescriptor.DecConfigDescriptor
		if decCopy.AvgBitrate == 0 || decCopy.MaxBitrate == 0 {
			avg, maxRate := audioBitrates(t.samples, t.timescale)
			if decCopy.AvgBitrate == 0 {
				decCopy.AvgBitrate = avg
			}
			if decCopy.MaxBitrate == 0 {
				decCopy.MaxBitrate = maxRate
			}
			if decCopy.MaxBitrate < decCopy.AvgBitrate {
				decCopy.MaxBitrate = decCopy.AvgBitrate
			}
		}
		esdsCopy.ESDescriptor.DecConfigDescriptor = &decCopy
	}
	aseCopy := *ase
	aseCopy.Esds = &esdsCopy
	aseCopy.Children = make([]mp4.Box, len(ase.Children))
	for i, c := range ase.Children {
		if c == ase.Esds {
			aseCopy.Children[i] = &esdsCopy
		} else {
			aseCopy.Children[i] = c
		}
	}
	stsdCopy := *src
	stsdCopy.Children = make([]mp4.Box, len(src.Children))
	copy(stsdCopy.Children, src.Children)
	stsdCopy.Children[0] = &aseCopy
	if src.Mp4a == ase {
		stsdCopy.Mp4a = &aseCopy
	}
	return &stsdCopy
}

func bitrateFrom(bytes, dur uint64, timescale uint32) uint32 {
	if dur == 0 || timescale == 0 {
		return 0
	}
	bps := math.Round(float64(bytes) * 8 * float64(timescale) / float64(dur))
	if bps >= math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(bps)
}

// audioBitrates computes rounded average bitrate and peak 1-second rolling
// window bitrate in bits per second.
func audioBitrates(samples []sample, timescale uint32) (avg, maxRate uint32) {
	if len(samples) == 0 || timescale == 0 {
		return 0, 0
	}
	var totalBytes, totalDur uint64
	var winBytes, winDur uint64
	l := 0
	ts := uint64(timescale)
	for r, s := range samples {
		totalBytes += uint64(s.size)
		totalDur += uint64(s.dur)
		winBytes += uint64(s.size)
		winDur += uint64(s.dur)
		for l < r && winDur-uint64(samples[l].dur) >= ts {
			winBytes -= uint64(samples[l].size)
			winDur -= uint64(samples[l].dur)
			l++
		}
		if winDur >= ts {
			if rate := bitrateFrom(winBytes, winDur, timescale); rate > maxRate {
				maxRate = rate
			}
		}
	}
	avg = bitrateFrom(totalBytes, totalDur, timescale)
	if maxRate < avg {
		maxRate = avg
	}
	return avg, maxRate
}

// stbl rebuilds the sample tables.
func (pt *planTrack) stbl(id uint32, co64 bool) (*mp4.StblBox, error) {
	t := pt.t
	stbl := mp4.NewStblBox()
	stbl.AddChild(cloneStsdForTrack(t.trak.Mdia.Minf.Stbl.Stsd, id, t))

	stts := &mp4.SttsBox{}
	for i, s := range t.samples {
		if n := len(stts.SampleTimeDelta); i > 0 && stts.SampleTimeDelta[n-1] == s.dur {
			stts.SampleCount[n-1]++
			continue
		}
		stts.SampleCount = append(stts.SampleCount, 1)
		stts.SampleTimeDelta = append(stts.SampleTimeDelta, s.dur)
	}
	stbl.AddChild(stts)

	hasCto, negative := false, false
	for _, s := range t.samples {
		hasCto = hasCto || s.cto != 0
		negative = negative || s.cto < 0
	}
	if hasCto {
		var counts []uint32
		var offsets []int32
		for i, s := range t.samples {
			if n := len(offsets); i > 0 && offsets[n-1] == s.cto {
				counts[n-1]++
				continue
			}
			counts = append(counts, 1)
			offsets = append(offsets, s.cto)
		}
		ctts := &mp4.CttsBox{}
		if negative {
			ctts.Version = 1
		}
		if err := ctts.AddSampleCountsAndOffset(counts, offsets); err != nil {
			return nil, err
		}
		stbl.AddChild(ctts)
	}

	stsc := &mp4.StscBox{}
	prev := -1
	for i, c := range pt.chunks {
		if c.n != prev {
			if err := stsc.AddEntry(uint32(i+1), uint32(c.n), 1); err != nil {
				return nil, err
			}
			prev = c.n
		}
	}
	stbl.AddChild(stsc)

	stsz := &mp4.StszBox{SampleNumber: uint32(len(t.samples))}
	uniform := true
	for _, s := range t.samples {
		uniform = uniform && s.size == t.samples[0].size
	}
	if uniform {
		stsz.SampleUniformSize = t.samples[0].size
	} else {
		stsz.SampleSize = make([]uint32, len(t.samples))
		for i, s := range t.samples {
			stsz.SampleSize[i] = s.size
		}
	}
	stbl.AddChild(stsz)

	if t.handler == "vide" {
		allSync := true
		var syncs []uint32
		for i, s := range t.samples {
			if s.sync {
				syncs = append(syncs, uint32(i+1))
			} else {
				allSync = false
			}
		}
		if !allSync {
			if len(syncs) == 0 {
				return nil, fmt.Errorf("%w: video track has no sync sample", ErrInput)
			}
			stbl.AddChild(&mp4.StssBox{SampleNumber: syncs})
		}
	}

	if co64 {
		box := &mp4.Co64Box{ChunkOffset: make([]uint64, len(pt.chunks))}
		for i, c := range pt.chunks {
			box.ChunkOffset[i] = uint64(c.offset)
		}
		stbl.AddChild(box)
	} else {
		box := &mp4.StcoBox{ChunkOffset: make([]uint32, len(pt.chunks))}
		for i, c := range pt.chunks {
			if c.offset > offsetLimit {
				return nil, fmt.Errorf("mp4mux: chunk offset needs co64")
			}
			box.ChunkOffset[i] = uint32(c.offset)
		}
		stbl.AddChild(box)
	}
	return stbl, nil
}
