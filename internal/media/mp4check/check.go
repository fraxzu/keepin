// Package mp4check verifies that a file meets Keepin's MP4 contract (PRD
// 6.3) before it is published: progressive with faststart (ftyp, then
// moov, then mdat, no fragments), consistent sample tables whose data lies
// inside the mdat, every expected track present, and real, positive
// durations in mvhd, tkhd and mdhd that match the expected length.
package mp4check

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

// ErrInvalid marks a file that breaks the contract.
var ErrInvalid = errors.New("mp4check: invalid")

// Expect is what the caller knows the file must hold.
type Expect struct {
	Video, Audio bool
	// VideoDuration and AudioDuration are the reference lengths of the
	// tracks, as the source states them; 0 when unknown. Each track, and
	// the movie against the longer one, must match within Tolerance.
	VideoDuration, AudioDuration time.Duration
	// Tolerance defaults to 0.5 s, or one frame for clips under 2 s
	// (PRD 6.3 item 4).
	Tolerance time.Duration
}

// Track is what the check read of one track.
type Track struct {
	ID        uint32
	Handler   string
	Codec     string
	Width     int
	Height    int
	Timescale uint32
	Samples   int
	SyncCount int
	// MediaDuration is the sum of the sample durations (mdhd).
	MediaDuration time.Duration
	// Duration is the presentation duration (tkhd).
	Duration time.Duration
	// Start is when the track's first frame is presented on the movie
	// timeline: its empty edit, plus its earliest composition time, less
	// the media edit's start. Video and audio starts that match mean the
	// tracks begin together.
	Start time.Duration
}

// Report is the check's reading of a file.
type Report struct {
	Boxes     []string // top-level box types, in order
	FastStart bool
	Duration  time.Duration // mvhd
	Tracks    []Track
	Size      int64
}

// Video returns the first video track, or nil.
func (r *Report) Video() *Track { return r.first("vide") }

// Audio returns the first audio track, or nil.
func (r *Report) Audio() *Track { return r.first("soun") }

func (r *Report) first(h string) *Track {
	for i := range r.Tracks {
		if r.Tracks[i].Handler == h {
			return &r.Tracks[i]
		}
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// File checks the file at path.
func File(path string, want Expect) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Reader(f, want)
}

// Reader checks a file read from r.
func Reader(r io.ReadSeeker, want Expect) (*Report, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	rep := &Report{Size: size}
	mdatStart, mdatEnd, err := topLevel(r, size, rep)
	if err != nil {
		return rep, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return rep, err
	}
	parsed, err := mp4.DecodeFile(r, mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		return rep, fmt.Errorf("%w: does not parse: %w", ErrInvalid, err)
	}
	moov := parsed.Moov
	if moov == nil || moov.Mvhd == nil {
		return rep, invalid("no moov or mvhd")
	}
	if moov.Mvex != nil {
		return rep, invalid("moov has mvex: the file is fragmented")
	}
	mvhd := moov.Mvhd
	if mvhd.Timescale == 0 {
		return rep, invalid("mvhd timescale is 0")
	}
	rep.Duration = dur(mvhd.Duration, mvhd.Timescale)
	if mvhd.Duration == 0 {
		return rep, invalid("mvhd duration is 0")
	}
	var longest uint64
	for _, trak := range moov.Traks {
		t, tkhdDur, err := checkTrak(trak, mvhd.Timescale, mdatStart, mdatEnd)
		if err != nil {
			return rep, err
		}
		if t.Handler != "vide" && t.Handler != "soun" {
			continue
		}
		rep.Tracks = append(rep.Tracks, t)
		longest = max(longest, tkhdDur)
	}
	if mvhd.Duration+1 < longest || mvhd.Duration > longest+1 {
		return rep, invalid("mvhd duration %d differs from the longest track %d", mvhd.Duration, longest)
	}
	return rep, expect(rep, want)
}

// topLevel walks the top-level boxes: ftyp first, moov before the single
// mdat, and no fragment boxes. It returns the mdat payload's bounds.
func topLevel(r io.ReadSeeker, size int64, rep *Report) (int64, int64, error) {
	var pos int64
	mdatStart, mdatEnd := int64(-1), int64(-1)
	seenMoov := false
	for pos < size {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, 0, err
		}
		var hdr [16]byte
		if _, err := io.ReadFull(r, hdr[:8]); err != nil {
			return 0, 0, invalid("box header at %d cut short", pos)
		}
		boxSize := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		headerLen := int64(8)
		switch boxSize {
		case 1:
			if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
				return 0, 0, invalid("large box header at %d cut short", pos)
			}
			boxSize = int64(binary.BigEndian.Uint64(hdr[8:16]))
			headerLen = 16
		case 0:
			boxSize = size - pos // to the end of the file
		}
		if boxSize < headerLen || pos+boxSize > size {
			return 0, 0, invalid("box %q at %d has size %d past the file's end", typ, pos, boxSize)
		}
		rep.Boxes = append(rep.Boxes, typ)
		switch typ {
		case "ftyp":
			if len(rep.Boxes) != 1 {
				return 0, 0, invalid("ftyp is not the first box")
			}
		case "moov":
			if seenMoov {
				return 0, 0, invalid("two moov boxes")
			}
			seenMoov = true
		case "mdat":
			if mdatStart >= 0 {
				return 0, 0, invalid("more than one mdat")
			}
			if !seenMoov {
				return 0, 0, invalid("mdat before moov: not faststart")
			}
			mdatStart, mdatEnd = pos+headerLen, pos+boxSize
		case "moof", "mvex", "sidx", "styp", "mfra", "ssix":
			return 0, 0, invalid("fragment box %q in output", typ)
		}
		pos += boxSize
	}
	if len(rep.Boxes) == 0 || rep.Boxes[0] != "ftyp" {
		return 0, 0, invalid("no ftyp")
	}
	if !seenMoov || mdatStart < 0 {
		return 0, 0, invalid("moov or mdat missing")
	}
	rep.FastStart = true
	return mdatStart, mdatEnd, nil
}

func dur(v uint64, ts uint32) time.Duration {
	return time.Duration(float64(v) / float64(ts) * float64(time.Second))
}

// checkTrak verifies one track's tables and returns its reading and its
// tkhd duration in movie ticks.
func checkTrak(trak *mp4.TrakBox, movieTS uint32, mdatStart, mdatEnd int64) (Track, uint64, error) {
	var t Track
	if trak.Tkhd == nil || trak.Mdia == nil || trak.Mdia.Mdhd == nil || trak.Mdia.Hdlr == nil ||
		trak.Mdia.Minf == nil || trak.Mdia.Minf.Stbl == nil {
		return t, 0, invalid("incomplete trak")
	}
	t.ID = trak.Tkhd.TrackID
	t.Handler = trak.Mdia.Hdlr.HandlerType
	mdhd := trak.Mdia.Mdhd
	stbl := trak.Mdia.Minf.Stbl
	if t.Handler != "vide" && t.Handler != "soun" {
		return t, 0, nil
	}
	if stbl.Stsd == nil || len(stbl.Stsd.Children) == 0 {
		return t, 0, invalid("track %d has no sample description", t.ID)
	}
	t.Codec = stbl.Stsd.Children[0].Type()
	if vse, ok := stbl.Stsd.Children[0].(*mp4.VisualSampleEntryBox); ok {
		t.Width, t.Height = int(vse.Width), int(vse.Height)
	}
	if t.Handler == "soun" && trak.Tkhd.Volume == 0 {
		return t, 0, invalid("audio track %d has volume 0", t.ID)
	}
	if t.Handler == "vide" && (trak.Tkhd.Width == 0 || trak.Tkhd.Height == 0) {
		return t, 0, invalid("video track %d has zero tkhd dimensions", t.ID)
	}
	if t.Handler == "soun" {
		if ase, ok := stbl.Stsd.Children[0].(*mp4.AudioSampleEntryBox); ok && ase.Esds != nil {
			if ase.Esds.EsID != 0 && uint32(ase.Esds.EsID) != t.ID {
				return t, 0, invalid("audio track %d esds ES_ID %d does not match track ID", t.ID, ase.Esds.EsID)
			}
		}
	}
	t.Timescale = mdhd.Timescale
	if mdhd.Timescale == 0 {
		return t, 0, invalid("track %d mdhd timescale is 0", t.ID)
	}
	if stbl.Stsz == nil || stbl.Stts == nil || stbl.Stsc == nil || (stbl.Stco == nil && stbl.Co64 == nil) {
		return t, 0, invalid("track %d lacks sample tables", t.ID)
	}
	n := stbl.Stsz.SampleNumber
	if n == 0 {
		return t, 0, invalid("track %d has no samples", t.ID)
	}
	t.Samples = int(n)
	durs, err := stbl.Stts.SampleDurations(n)
	if err != nil {
		return t, 0, invalid("track %d stts: %v", t.ID, err)
	}
	var sum uint64
	for _, d := range durs {
		sum += uint64(d)
	}
	if sum == 0 || sum != mdhd.Duration {
		return t, 0, invalid("track %d mdhd duration %d, samples sum to %d", t.ID, mdhd.Duration, sum)
	}
	t.MediaDuration = dur(sum, mdhd.Timescale)
	// The earliest composition time, which the first presented frame has.
	var firstPT int64
	if stbl.Ctts != nil {
		ctos, err := stbl.Ctts.CompositionTimeOffsets(n)
		if err != nil {
			return t, 0, invalid("track %d ctts: %v", t.ID, err)
		}
		var dts int64
		firstPT = math.MaxInt64
		for i, c := range ctos {
			firstPT = min(firstPT, dts+int64(c))
			dts += int64(durs[i])
		}
	}
	t.SyncCount = int(n)
	if stbl.Stss != nil {
		sync, err := stbl.Stss.SampleIsSync(n)
		if err != nil {
			return t, 0, invalid("track %d stss: %v", t.ID, err)
		}
		t.SyncCount = 0
		for _, s := range sync {
			if s {
				t.SyncCount++
			}
		}
		if len(sync) > 0 && !sync[0] {
			return t, 0, invalid("track %d does not start with a sync sample", t.ID)
		}
	}
	if err := checkOffsets(stbl, n, mdatStart, mdatEnd); err != nil {
		return t, 0, fmt.Errorf("track %d: %w", t.ID, err)
	}
	// Edit list: presentation duration and start.
	tkhdDur := trak.Tkhd.Duration
	if tkhdDur == 0 {
		return t, 0, invalid("track %d tkhd duration is 0", t.ID)
	}
	var editSum uint64
	var start time.Duration
	if trak.Edts != nil && len(trak.Edts.Elst) > 0 {
		media := false
		for _, e := range trak.Edts.Elst[0].Entries {
			editSum += e.SegmentDuration
			switch {
			case e.MediaTime == -1 && !media:
				start += dur(e.SegmentDuration, movieTS)
			case e.MediaTime >= 0 && !media:
				media = true
				start += time.Duration(float64(firstPT-e.MediaTime) / float64(mdhd.Timescale) * float64(time.Second))
				if uint64(e.MediaTime) >= sum {
					return t, 0, invalid("track %d edit starts after its media", t.ID)
				}
			}
		}
		if editSum != tkhdDur {
			return t, 0, invalid("track %d tkhd duration %d, edits sum to %d", t.ID, tkhdDur, editSum)
		}
	} else {
		want := uint64(math.Round(float64(sum) / float64(mdhd.Timescale) * float64(movieTS)))
		if tkhdDur+1 < want || tkhdDur > want+1 {
			return t, 0, invalid("track %d tkhd duration %d, media lasts %d", t.ID, tkhdDur, want)
		}
	}
	if trak.Edts == nil || len(trak.Edts.Elst) == 0 {
		start = time.Duration(float64(firstPT) / float64(mdhd.Timescale) * float64(time.Second))
	}
	t.Duration = dur(tkhdDur, movieTS)
	t.Start = start
	// One sync sample over a long video is the sign of lost sync flags,
	// which players such as WhatsApp's cannot seek. A single key frame is
	// valid in a short clip (x264's default GOP is 250 frames, 10 s at
	// 25 fps), so only a video far longer than any GOP is refused.
	if t.Handler == "vide" && t.SyncCount <= 1 && t.Duration > maxSingleSync && t.Samples > 30 {
		return t, 0, invalid("video track %d has only %d sync sample(s) over %v", t.ID, t.SyncCount, t.Duration.Round(time.Millisecond))
	}
	return t, tkhdDur, nil
}

// maxSingleSync is the longest video taken with a single sync sample.
const maxSingleSync = 30 * time.Second

// checkOffsets verifies that the chunks hold exactly the samples and that
// every sample's data lies inside the mdat.
func checkOffsets(stbl *mp4.StblBox, n uint32, mdatStart, mdatEnd int64) error {
	var offsets []uint64
	if stbl.Stco != nil {
		for _, o := range stbl.Stco.ChunkOffset {
			offsets = append(offsets, uint64(o))
		}
	} else {
		offsets = stbl.Co64.ChunkOffset
	}
	entries := stbl.Stsc.Entries
	if len(entries) == 0 || entries[0].FirstChunk != 1 {
		return invalid("stsc must start at chunk 1")
	}
	nr := uint32(0)
	e := 0
	for chunk := 1; chunk <= len(offsets); chunk++ {
		for e+1 < len(entries) && entries[e+1].FirstChunk <= uint32(chunk) {
			e++
		}
		pos := int64(offsets[chunk-1])
		for k := uint32(0); k < entries[e].SamplesPerChunk; k++ {
			if nr >= n {
				return invalid("chunks declare more samples than stsz")
			}
			size := int64(stbl.Stsz.GetSampleSize(int(nr + 1)))
			if pos < mdatStart || pos+size > mdatEnd {
				return invalid("sample %d lies outside the mdat", nr+1)
			}
			pos += size
			nr++
		}
	}
	if nr != n {
		return invalid("chunks hold %d of %d samples", nr, n)
	}
	return nil
}

// expect checks the tracks and durations the caller asked for.
func expect(rep *Report, want Expect) error {
	if want.Video && rep.Video() == nil {
		return invalid("no video track")
	}
	if want.Audio && rep.Audio() == nil {
		return invalid("no audio track")
	}
	tolerance := func(ref time.Duration) time.Duration {
		if want.Tolerance > 0 {
			return want.Tolerance
		}
		if ref >= 2*time.Second {
			return 500 * time.Millisecond
		}
		// One frame for short clips.
		if v := rep.Video(); v != nil && v.Samples > 0 {
			return v.MediaDuration / time.Duration(v.Samples)
		}
		return time.Second / 30
	}
	check := func(what string, d, ref time.Duration) error {
		if ref <= 0 {
			return nil
		}
		if tol := tolerance(ref); (d - ref).Abs() > tol {
			return invalid("%s lasts %v, expected %v (±%v)", what, d.Round(time.Millisecond), ref.Round(time.Millisecond), tol)
		}
		return nil
	}
	// Every expected track is checked: a track whose source states no
	// length is held to the other track's reference, so a track cut short
	// never passes for want of a reference.
	if want.Video && want.Audio {
		if want.VideoDuration == 0 {
			want.VideoDuration = want.AudioDuration
		}
		if want.AudioDuration == 0 {
			want.AudioDuration = want.VideoDuration
		}
	}
	var longest time.Duration
	if want.Video {
		if err := check("video track", rep.Video().Duration, want.VideoDuration); err != nil {
			return err
		}
		longest = max(longest, want.VideoDuration)
	}
	if want.Audio {
		if err := check("audio track", rep.Audio().Duration, want.AudioDuration); err != nil {
			return err
		}
		longest = max(longest, want.AudioDuration)
	}
	return check("movie", rep.Duration, longest)
}
