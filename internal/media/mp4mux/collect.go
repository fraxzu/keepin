package mp4mux

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"

	"github.com/Eyevinn/mp4ff/mp4"
)

// sample is one media sample as found in an input file.
type sample struct {
	off  int64 // absolute offset of its data in the input file
	size uint32
	dur  uint32
	cto  int32 // composition time offset
	sync bool
}

// track is one kept track of an input file and all its samples.
type track struct {
	input     int
	file      *os.File
	trak      *mp4.TrakBox
	handler   string // "vide" or "soun"
	timescale uint32
	// movieTimescale is the input's mvhd timescale, the unit of its edit
	// list's segment durations.
	movieTimescale uint32
	samples        []sample
	// origin is the decode time of the first sample on the input's
	// timeline (the first tfdt), in the track's timescale.
	origin uint64
	// mediaDur is the sum of the sample durations.
	mediaDur uint64
	edits    []mp4.ElstEntry
	// fragNoFlags is true when fragment samples were collected for a video
	// track and every sample had Flags == 0 (no trun/tfhd/trex flags at all).
	fragNoFlags bool
}

// inputFile is one opened, parsed input.
type inputFile struct {
	path string
	file *os.File
	size int64
	mp4  *mp4.File
}

// openInput parses an input's boxes without reading its media data into
// memory: mdat payloads are skipped (lazy decoding).
func openInput(path string) (*inputFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	parsed, err := mp4.DecodeFile(f, mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%w: %s: %w", ErrInput, path, err)
	}
	if parsed.Moov == nil || parsed.Moov.Mvhd == nil {
		f.Close()
		return nil, fmt.Errorf("%w: %s has no moov", ErrInput, path)
	}
	return &inputFile{path: path, file: f, size: st.Size(), mp4: parsed}, nil
}

// tracks collects the video and audio tracks of an input.
func (in *inputFile) tracks(index int) ([]*track, error) {
	moov := in.mp4.Moov
	var out []*track
	byID := map[uint32]*track{}
	for _, trak := range moov.Traks {
		if trak.Tkhd == nil || trak.Mdia == nil || trak.Mdia.Mdhd == nil || trak.Mdia.Hdlr == nil ||
			trak.Mdia.Minf == nil || trak.Mdia.Minf.Stbl == nil || trak.Mdia.Minf.Stbl.Stsd == nil {
			return nil, fmt.Errorf("%w: incomplete trak", ErrInput)
		}
		h := trak.Mdia.Hdlr.HandlerType
		if h != "vide" && h != "soun" {
			continue // subtitles, metadata and hint tracks are not carried
		}
		if trak.Mdia.Mdhd.Timescale == 0 {
			return nil, fmt.Errorf("%w: track %d has timescale 0", ErrInput, trak.Tkhd.TrackID)
		}
		if err := checkSampleEntry(trak.Mdia.Minf.Stbl.Stsd); err != nil {
			return nil, err
		}
		t := &track{
			input: index, file: in.file, trak: trak, handler: h,
			timescale:      trak.Mdia.Mdhd.Timescale,
			movieTimescale: moov.Mvhd.Timescale,
		}
		if trak.Edts != nil && len(trak.Edts.Elst) > 0 {
			t.edits = trak.Edts.Elst[0].Entries
		}
		if err := t.collectProgressive(in.size); err != nil {
			return nil, err
		}
		out = append(out, t)
		byID[trak.Tkhd.TrackID] = t
	}
	if in.mp4.IsFragmented() {
		if err := in.collectFragments(byID); err != nil {
			return nil, err
		}
	}
	for _, t := range out {
		if len(t.samples) == 0 {
			return nil, fmt.Errorf("%w: track %d has no samples", ErrInput, t.trak.Tkhd.TrackID)
		}
		for _, s := range t.samples {
			if s.off < 0 || s.off+int64(s.size) > in.size {
				return nil, fmt.Errorf("%w: sample data lies outside the file (truncated download?)", ErrInput)
			}
		}
		if t.fragNoFlags && t.handler == "vide" {
			t.detectSyncFromNALUs()
		}
	}
	return out, nil
}

// checkSampleEntry rejects protected media, which cannot be carried.
func checkSampleEntry(stsd *mp4.StsdBox) error {
	if len(stsd.Children) != 1 {
		return fmt.Errorf("%w: %d sample descriptions (1 supported)", ErrUnsupported, len(stsd.Children))
	}
	switch stsd.Children[0].Type() {
	case "encv", "enca", "drmi", "drms":
		return fmt.Errorf("%w: encrypted sample entry", ErrProtected)
	}
	return nil
}

// collectProgressive reads the samples a moov's sample tables describe.
// A fragmented file's moov describes none.
func (t *track) collectProgressive(fileSize int64) error {
	stbl := t.trak.Mdia.Minf.Stbl
	if stbl.Stsz == nil || stbl.Stsz.SampleNumber == 0 {
		return nil
	}
	n := stbl.Stsz.SampleNumber
	if stbl.Stts == nil || stbl.Stsc == nil || (stbl.Stco == nil && stbl.Co64 == nil) {
		return fmt.Errorf("%w: sample tables incomplete", ErrInput)
	}
	if len(stbl.Stsz.SampleSize) == 0 && uint64(n)*uint64(stbl.Stsz.SampleUniformSize) > uint64(fileSize) {
		return fmt.Errorf("%w: stsz declares more data than the file holds", ErrInput)
	}
	durs, err := stbl.Stts.SampleDurations(n)
	if err != nil {
		return fmt.Errorf("%w: stts: %v", ErrInput, err)
	}
	ctos := make([]int32, n)
	if stbl.Ctts != nil {
		if ctos, err = stbl.Ctts.CompositionTimeOffsets(n); err != nil {
			return fmt.Errorf("%w: ctts: %v", ErrInput, err)
		}
	}
	sync := make([]bool, n)
	if stbl.Stss == nil {
		for i := range sync {
			sync[i] = true
		}
	} else if sync, err = stbl.Stss.SampleIsSync(n); err != nil {
		return fmt.Errorf("%w: stss: %v", ErrInput, err)
	}
	var offsets []uint64
	if stbl.Stco != nil {
		for _, o := range stbl.Stco.ChunkOffset {
			offsets = append(offsets, uint64(o))
		}
	} else {
		offsets = stbl.Co64.ChunkOffset
	}
	t.samples = make([]sample, 0, n)
	entries := stbl.Stsc.Entries
	nr := uint32(0)
	e := 0
	for chunk := 1; chunk <= len(offsets) && nr < n; chunk++ {
		for e+1 < len(entries) && entries[e+1].FirstChunk <= uint32(chunk) {
			e++
		}
		if len(entries) == 0 {
			return fmt.Errorf("%w: empty stsc", ErrInput)
		}
		pos := offsets[chunk-1]
		for k := uint32(0); k < entries[e].SamplesPerChunk && nr < n; k++ {
			size := stbl.Stsz.GetSampleSize(int(nr + 1))
			t.samples = append(t.samples, sample{off: int64(pos), size: size, dur: durs[nr], cto: ctos[nr], sync: sync[nr]})
			pos += uint64(size)
			nr++
		}
	}
	if nr != n {
		return fmt.Errorf("%w: chunks hold %d of %d samples", ErrInput, nr, n)
	}
	for _, s := range t.samples {
		t.mediaDur += uint64(s.dur)
	}
	return nil
}

// collectFragments appends the samples of every fragment to their tracks.
func (in *inputFile) collectFragments(byID map[uint32]*track) error {
	moov := in.mp4.Moov
	trex := map[uint32]*mp4.TrexBox{}
	if moov.Mvex != nil {
		for _, x := range moov.Mvex.Trexs {
			trex[x.TrackID] = x
		}
	}
	// next is each track's decode time after its last sample.
	next := map[uint32]uint64{}
	started := map[uint32]bool{}
	fragSamples := map[uint32]int{}
	hasFlags := map[uint32]bool{}
	for id, t := range byID {
		if len(t.samples) > 0 {
			next[id], started[id] = t.mediaDur, true
		}
	}
	for _, seg := range in.mp4.Segments {
		for _, frag := range seg.Fragments {
			moof := frag.Moof
			if moof == nil {
				continue
			}
			moofEnd := int64(moof.StartPos + moof.Size())
			var prevEnd int64 = -1
			for ti, traf := range moof.Trafs {
				tfhd := traf.Tfhd
				if tfhd == nil {
					return fmt.Errorf("%w: traf without tfhd", ErrInput)
				}
				if traf.Senc != nil || traf.Saiz != nil || traf.Saio != nil {
					return fmt.Errorf("%w: encrypted fragments", ErrProtected)
				}
				t := byID[tfhd.TrackID]
				// The data of a traf without an explicit base starts at the
				// moof, or, without default-base-is-moof, after the data of
				// the previous traf (ISO/IEC 14496-12 8.8.7.1).
				base := int64(moof.StartPos)
				switch {
				case tfhd.HasBaseDataOffset():
					base = int64(tfhd.BaseDataOffset)
				case !tfhd.DefaultBaseIfMoof() && prevEnd >= 0:
					base = prevEnd
				}
				pos := base
				dts := next[tfhd.TrackID]
				if traf.Tfdt != nil {
					d := traf.Tfdt.BaseMediaDecodeTime()
					switch {
					case !started[tfhd.TrackID]:
						if t != nil {
							t.origin = d
						}
						dts = d
					case d > dts && t != nil && len(t.samples) > 0:
						// A gap: the previous sample lasts until this one.
						gap := d - dts
						last := &t.samples[len(t.samples)-1]
						if uint64(last.dur)+gap > math.MaxUint32 {
							return fmt.Errorf("%w: decode time gap too large", ErrInput)
						}
						last.dur += uint32(gap)
						t.mediaDur += gap
						dts = d
					case d < dts:
						return fmt.Errorf("%w: overlapping fragments in track %d", ErrInput, tfhd.TrackID)
					}
				}
				started[tfhd.TrackID] = true
				for _, trun := range traf.Truns {
					trun.AddSampleDefaultValues(tfhd, trex[tfhd.TrackID])
					if trun.HasDataOffset() {
						pos = base + int64(trun.DataOffset)
					} else if ti == 0 && !tfhd.HasBaseDataOffset() && len(trun.Samples) > 0 && pos < moofEnd {
						return fmt.Errorf("%w: fragment sample data lacks offset and starts inside moof", ErrInput)
					}
					for _, s := range trun.Samples {
						if t != nil {
							fragSamples[tfhd.TrackID]++
							if s.Flags != 0 {
								hasFlags[tfhd.TrackID] = true
							}
							t.samples = append(t.samples, sample{
								off: pos, size: s.Size, dur: s.Dur, cto: s.CompositionTimeOffset,
								// A sync sample must have sample_is_non_sync_sample clear
								// and must not declare sample_depends_on == 1 (depends on
								// another picture). YouTube leaves sample_depends_on == 0
								// (unknown) on keyframes, which stays accepted.
								sync: (s.Flags&mp4.NonSyncSampleFlags == 0 && (s.Flags>>24)&0x3 != 1) || t.handler == "soun",
							})
							t.mediaDur += uint64(s.Dur)
						}
						pos += int64(s.Size)
						dts += uint64(s.Dur)
					}
				}
				prevEnd = pos
				next[tfhd.TrackID] = dts
			}
		}
	}
	for id, t := range byID {
		if t.handler == "vide" && fragSamples[id] > 0 && !hasFlags[id] {
			t.fragNoFlags = true
		}
	}
	return nil
}

// detectSyncFromNALUs inspects length-prefixed AVC/HEVC NAL unit headers
// when a fragmented video track had Flags == 0 on every sample. Without
// this guard, every sample would look like a sync sample and mux.go would
// omit stss, breaking seeking and WhatsApp trimming.
func (t *track) detectSyncFromNALUs() {
	stsd := t.trak.Mdia.Minf.Stbl.Stsd
	if len(stsd.Children) == 0 {
		return
	}
	vse, ok := stsd.Children[0].(*mp4.VisualSampleEntryBox)
	if !ok {
		return
	}
	var isHEVC bool
	nalLenSize := 4
	switch {
	case vse.AvcC != nil || vse.Type() == "avc1" || vse.Type() == "avc3":
		isHEVC = false
	case vse.HvcC != nil || vse.Type() == "hvc1" || vse.Type() == "hev1":
		isHEVC = true
		if vse.HvcC != nil {
			if n := int(vse.HvcC.LengthSizeMinusOne) + 1; n == 1 || n == 2 || n == 4 {
				nalLenSize = n
			}
		}
	default:
		return
	}
	detected := make([]bool, len(t.samples))
	syncCount := 0
	for i, s := range t.samples {
		isSync, parsed := sampleIsSyncNALU(t.file, s.off, s.size, nalLenSize, isHEVC)
		if !parsed {
			return
		}
		detected[i] = isSync
		if isSync {
			syncCount++
		}
	}
	if syncCount == 0 {
		return
	}
	for i := range t.samples {
		t.samples[i].sync = detected[i]
	}
}

// sampleIsSyncNALU walks length-prefixed AVC or HEVC NAL units in one
// sample without loading the payload into memory. It returns (isIDR, true)
// when the sample is validly framed and contains at least one VCL NAL unit.
func sampleIsSyncNALU(f *os.File, off int64, size uint32, nalLenSize int, isHEVC bool) (bool, bool) {
	if f == nil || size == 0 {
		return false, false
	}
	var buf [6]byte
	hdrBytes := 1
	if isHEVC {
		hdrBytes = 2
	}
	pos := int64(0)
	end := int64(size)
	sawVCL := false
	isSync := false
	for pos < end {
		if pos+int64(nalLenSize) > end {
			return false, false
		}
		if _, err := f.ReadAt(buf[:nalLenSize], off+pos); err != nil {
			return false, false
		}
		var nalLen int64
		switch nalLenSize {
		case 1:
			nalLen = int64(buf[0])
		case 2:
			nalLen = int64(binary.BigEndian.Uint16(buf[:2]))
		case 4:
			nalLen = int64(binary.BigEndian.Uint32(buf[:4]))
		default:
			return false, false
		}
		pos += int64(nalLenSize)
		if nalLen < int64(hdrBytes) || pos+nalLen > end {
			return false, false
		}
		if _, err := f.ReadAt(buf[:hdrBytes], off+pos); err != nil {
			return false, false
		}
		if buf[0]&0x80 != 0 {
			// forbidden_zero_bit must be 0 in valid AVC/HEVC NAL units.
			return false, false
		}
		if isHEVC {
			nalType := (buf[0] >> 1) & 0x3f
			if nalType >= 19 && nalType <= 21 {
				isSync = true
			}
			if nalType <= 31 {
				sawVCL = true
			}
		} else {
			nalType := buf[0] & 0x1f
			if nalType == 5 {
				isSync = true
			}
			if nalType >= 1 && nalType <= 5 {
				sawVCL = true
			}
		}
		pos += nalLen
	}
	if !sawVCL {
		return false, false
	}
	return isSync, true
}

// closeAll closes the inputs.
func closeAll(ins []*inputFile) {
	for _, in := range ins {
		if in != nil && in.file != nil {
			in.file.Close()
		}
	}
}
