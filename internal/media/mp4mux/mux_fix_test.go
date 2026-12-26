package mp4mux

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Eyevinn/mp4ff/mp4"

	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
)

func readMP4(t *testing.T, path string) *mp4.File {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mp4.DecodeFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMuxFtypBrandOrder(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{vp, ap}, out, Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	f := readMP4(t, out)
	want := []string{"isom", "iso2", "avc1", "mp41"}
	if !slices.Equal(f.Ftyp.CompatibleBrands(), want) {
		t.Fatalf("ftyp compatible brands = %v, want %v", f.Ftyp.CompatibleBrands(), want)
	}

	// Verify av01 and vp09 codec brand ordering as well.
	for _, codec := range []string{"av01", "vp09"} {
		stsd := mp4.NewStsdBox()
		stsd.AddChild(mp4.NewVisualSampleEntryBox(codec))
		trak := mp4.NewTrakBox()
		trak.Mdia = &mp4.MdiaBox{Minf: &mp4.MinfBox{Stbl: &mp4.StblBox{Stsd: stsd}}}
		p := &plan{tracks: []*planTrack{{t: &track{trak: trak, handler: "vide"}}}}
		ftyp := p.ftyp(false)
		wantCodec := []string{"isom", "iso2", codec, "mp41"}
		if !slices.Equal(ftyp.CompatibleBrands(), wantCodec) {
			t.Errorf("%s: ftyp compatible brands = %v, want %v", codec, ftyp.CompatibleBrands(), wantCodec)
		}
	}

	// Audio-only stays M4A-branded.
	aout := filepath.Join(t.TempDir(), "out.m4a")
	if _, err := Mux(context.Background(), []string{ap}, aout, Options{Audio: true, AudioOnly: true}); err != nil {
		t.Fatal(err)
	}
	af := readMP4(t, aout)
	wantM4A := []string{"M4A ", "isom", "iso2", "mp41"}
	if af.Ftyp.MajorBrand() != "M4A " || !slices.Equal(af.Ftyp.CompatibleBrands(), wantM4A) {
		t.Fatalf("audio-only ftyp = (%q, %v), want (%q, %v)", af.Ftyp.MajorBrand(), af.Ftyp.CompatibleBrands(), "M4A ", wantM4A)
	}
}

func TestMuxAudioEsdsAndAlternateGroup(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	ap := write(t, "a.m4a", func(p string) error { return mp4test.WriteFragmented(p, a) })

	// Force the exact #13 source defect on the audio input: ES_ID=1, bitrates=0.
	in, err := openInput(ap)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll([]*inputFile{in})
	srcTracks, err := in.tracks(0)
	if err != nil {
		t.Fatal(err)
	}
	srcEsds := srcTracks[0].trak.Mdia.Minf.Stbl.Stsd.Children[0].(*mp4.AudioSampleEntryBox).Esds
	srcEsds.EsID = 1
	srcEsds.DecConfigDescriptor.AvgBitrate = 0
	srcEsds.DecConfigDescriptor.MaxBitrate = 0
	cloned := cloneStsdForTrack(srcTracks[0].trak.Mdia.Minf.Stbl.Stsd, 2, srcTracks[0])
	// Source must not be mutated.
	if srcEsds.EsID != 1 || srcEsds.DecConfigDescriptor.AvgBitrate != 0 || srcEsds.DecConfigDescriptor.MaxBitrate != 0 {
		t.Fatalf("cloneStsdForTrack mutated source esds: %+v", srcEsds)
	}
	clonedEsds := cloned.Children[0].(*mp4.AudioSampleEntryBox).Esds
	wantAvg := uint32(math.Round(float64(173*300*8) * 44100 / float64(173*1024)))
	if clonedEsds.EsID != 2 || clonedEsds.DecConfigDescriptor.AvgBitrate != wantAvg || clonedEsds.DecConfigDescriptor.MaxBitrate != wantAvg {
		t.Fatalf("cloned esds = (EsID=%d, avg=%d, max=%d), want (2, %d, %d)",
			clonedEsds.EsID, clonedEsds.DecConfigDescriptor.AvgBitrate, clonedEsds.DecConfigDescriptor.MaxBitrate, wantAvg, wantAvg)
	}

	// End-to-end mux check on both synthetic and real fixtures.
	for name, ins := range map[string][]string{
		"synthetic": {vp, ap},
		"one-b2":    {filepath.Join("testdata", "one-b2.mp4"), filepath.Join("testdata", "one-b2.m4a")},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out.mp4")
			if _, err := Mux(context.Background(), ins, out, Options{Video: true, Audio: true}); err != nil {
				t.Fatal(err)
			}
			f := readMP4(t, out)
			if cb := f.Ftyp.CompatibleBrands(); cb[2] != "avc1" || cb[3] != "mp41" {
				t.Fatalf("ftyp brands = %v", cb)
			}
			vTrak, aTrak := f.Moov.Traks[0], f.Moov.Traks[1]
			if vTrak.Tkhd.Volume != 0 || vTrak.Tkhd.AlternateGroup != 0 {
				t.Errorf("video tkhd vol=%#x alt=%d", vTrak.Tkhd.Volume, vTrak.Tkhd.AlternateGroup)
			}
			if aTrak.Tkhd.Volume != 0x0100 || aTrak.Tkhd.AlternateGroup != 1 {
				t.Errorf("audio tkhd vol=%#x alt=%d, want vol=0x0100 alt=1", aTrak.Tkhd.Volume, aTrak.Tkhd.AlternateGroup)
			}
			esds := aTrak.Mdia.Minf.Stbl.Stsd.Mp4a.Esds
			if uint32(esds.EsID) != aTrak.Tkhd.TrackID {
				t.Errorf("esds EsID=%d, want trackID=%d", esds.EsID, aTrak.Tkhd.TrackID)
			}
			dec := esds.DecConfigDescriptor
			if dec.AvgBitrate == 0 || dec.MaxBitrate < dec.AvgBitrate {
				t.Errorf("esds bitrates avg=%d max=%d", dec.AvgBitrate, dec.MaxBitrate)
			}
		})
	}
}

func TestAudioBitratesVBRAndShort(t *testing.T) {
	// 3 seconds at 48000 Hz (48 frames/sec of 1000 ticks), middle second is 3x larger.
	samples := make([]sample, 144)
	for i := range samples {
		sz := uint32(200)
		if i >= 48 && i < 96 {
			sz = 600
		}
		samples[i] = sample{size: sz, dur: 1000}
	}
	avg, peak := audioBitrates(samples, 48000)
	if peak <= avg {
		t.Fatalf("VBR expected peak > avg, got avg=%d peak=%d", avg, peak)
	}
	wantPeak := uint32(48 * 600 * 8) // 230400 bps
	if peak != wantPeak {
		t.Fatalf("peak = %d, want %d", peak, wantPeak)
	}

	// Short clip (< 1 second): maxRate equals avg.
	short := []sample{{size: 200, dur: 1024}, {size: 400, dur: 1024}}
	sAvg, sPeak := audioBitrates(short, 48000)
	if sAvg == 0 || sPeak != sAvg {
		t.Fatalf("short clip bitrates avg=%d peak=%d", sAvg, sPeak)
	}
}

func TestMuxVideoTkhdDimensionsFallback(t *testing.T) {
	v := videoTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	raw, err := os.ReadFile(vp)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mp4.DecodeFile(bytes.NewReader(raw), mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		t.Fatal(err)
	}
	vse := f.Moov.Traks[0].Mdia.Minf.Stbl.Stsd.Children[0].(*mp4.VisualSampleEntryBox)
	wantW, wantH := mp4.Fixed32(uint32(vse.Width)<<16), mp4.Fixed32(uint32(vse.Height)<<16)
	if wantW == 0 || wantH == 0 {
		t.Fatalf("fixture visual sample entry has zero dims %dx%d", vse.Width, vse.Height)
	}

	// Zero tkhd Width & Height in the input bytes (v0 tkhd: 84..92).
	i := bytes.Index(raw, []byte("tkhd"))
	if i < 0 {
		t.Fatal("no tkhd")
	}
	binary.BigEndian.PutUint32(raw[i+80:84+i], 0)
	binary.BigEndian.PutUint32(raw[i+84:88+i], 0)
	zeroPath := filepath.Join(t.TempDir(), "zero-tkhd.mp4")
	if err := os.WriteFile(zeroPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{zeroPath}, out, Options{Video: true}); err != nil {
		t.Fatal(err)
	}
	got := readMP4(t, out)
	if got.Moov.Traks[0].Tkhd.Width != wantW || got.Moov.Traks[0].Tkhd.Height != wantH {
		t.Fatalf("tkhd dims = %#x x %#x, want %#x x %#x",
			got.Moov.Traks[0].Tkhd.Width, got.Moov.Traks[0].Tkhd.Height, wantW, wantH)
	}
}

func TestMuxExtractAudioFromMuxedMP4(t *testing.T) {
	v, a := videoTrack(), audioTrack()
	v.Edits, a.Edits = nil, nil
	for _, fragmented := range []bool{false, true} {
		name := "progressive"
		if fragmented {
			name = "fragmented"
		}
		t.Run(name, func(t *testing.T) {
			in := write(t, "muxed.mp4", func(p string) error {
				if fragmented {
					return mp4test.WriteFragmented(p, v, a)
				}
				return mp4test.WriteProgressive(p, false, v, a)
			})
			// Audio-only extraction (itag 18 fallback -> M4A).
			aout := filepath.Join(t.TempDir(), "audio.m4a")
			if _, err := Mux(context.Background(), []string{in}, aout, Options{Audio: true, AudioOnly: true}); err != nil {
				t.Fatal(err)
			}
			rep := verify(t, aout, []mp4test.Track{a}, mp4check.Expect{Audio: true})
			if rep.Video() != nil || rep.Audio() == nil {
				t.Fatalf("unexpected tracks: %+v", rep.Tracks)
			}
			af := readMP4(t, aout)
			if esds := af.Moov.Traks[0].Mdia.Minf.Stbl.Stsd.Mp4a.Esds; esds.EsID != 1 {
				t.Fatalf("extracted audio esds EsID=%d, want 1", esds.EsID)
			}

			// Pairing video-only DASH + muxed MP4 for its audio track.
			vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
			paired := filepath.Join(t.TempDir(), "paired.mp4")
			if _, err := Mux(context.Background(), []string{vp, in}, paired, Options{Video: true, Audio: true}); err != nil {
				t.Fatal(err)
			}
			verify(t, paired, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
			pf := readMP4(t, paired)
			if esds := pf.Moov.Traks[1].Mdia.Minf.Stbl.Stsd.Mp4a.Esds; esds.EsID != 2 {
				t.Fatalf("paired audio esds EsID=%d, want 2", esds.EsID)
			}
		})
	}
}

func TestCollectFragmentMissingOffsetInsideMoof(t *testing.T) {
	v := videoTrack()
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	in, err := openInput(vp)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll([]*inputFile{in})

	// Strip data_offset flag and base_data_offset flag from the first fragment's traf[0].
	traf := in.mp4.Segments[0].Fragments[0].Moof.Trafs[0]
	traf.Tfhd.Flags &^= 0x000001     // base-data-offset-present
	traf.Truns[0].Flags &^= 0x000001 // data-offset-present
	_, err = in.tracks(0)
	if !errors.Is(err, ErrInput) {
		t.Fatalf("expected ErrInput when traf[0] lacks offset and pos < moofEnd, got %v", err)
	}
}

func TestCollectFragmentSampleDependsOn1IsNonSync(t *testing.T) {
	v := videoTrack()
	v.PerFragment = 30
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	raw, err := os.ReadFile(vp)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mp4.DecodeFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	// Rewrite non-sync sample flags so is_non_sync_sample is 0 while sample_depends_on is 1.
	for _, seg := range f.Segments {
		for _, frag := range seg.Fragments {
			for _, trun := range frag.Moof.Trafs[0].Truns {
				for i := range trun.Samples {
					if i%v.GOP != 0 {
						trun.Samples[i].Flags = 0x01000000
					}
				}
			}
		}
	}
	patched := filepath.Join(t.TempDir(), "patched.mp4")
	outF, err := os.Create(patched)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Encode(outF); err != nil {
		outF.Close()
		t.Fatal(err)
	}
	if err := outF.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{patched}, out, Options{Video: true}); err != nil {
		t.Fatal(err)
	}
	rep, err := mp4check.File(out, mp4check.Expect{Video: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Video().SyncCount != 4 {
		t.Fatalf("SyncCount = %d, want 4 (sample_depends_on==1 must be treated as non-sync)", rep.Video().SyncCount)
	}
}

func makeLengthPrefixedSample(nalus ...[]byte) []byte {
	var out []byte
	var lenBuf [4]byte
	for _, n := range nalus {
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(n)))
		out = append(out, lenBuf[:]...)
		out = append(out, n...)
	}
	return out
}

func TestCollectFragmentZeroFlagsFallsBackToNALUKeyframes(t *testing.T) {
	// Build a fragmented H.264 file, zero out ALL sample flags (trex, tfhd, trun),
	// and write valid length-prefixed AVC NALUs into mdat (IDR type 5 every 10th
	// frame, non-IDR slice type 1 on all others). Without NALU fallback, stss
	// would be omitted completely.
	v := videoTrack()
	v.Samples = 30
	v.GOP = 10
	v.PerFragment = 15
	v.SampleSize = 32
	vp := write(t, "v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) })
	raw, err := os.ReadFile(vp)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mp4.DecodeFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if f.Moov.Mvex != nil {
		for _, tx := range f.Moov.Mvex.Trexs {
			tx.DefaultSampleFlags = 0
		}
	}
	// Each sample is 32 bytes: 4-byte len (28) + 1-byte NALU header + 27 payload bytes.
	idrPayload := make([]byte, 28)
	idrPayload[0] = 0x65 // nal_ref_idc=3, nal_unit_type=5 (IDR)
	nonIdrPayload := make([]byte, 28)
	nonIdrPayload[0] = 0x41 // nal_ref_idc=2, nal_unit_type=1 (non-IDR slice)
	idrSample := makeLengthPrefixedSample(idrPayload)
	nonIdrSample := makeLengthPrefixedSample(nonIdrPayload)

	sampleIdx := 0
	for _, seg := range f.Segments {
		for _, frag := range seg.Fragments {
			traf := frag.Moof.Trafs[0]
			traf.Tfhd.DefaultSampleFlags = 0
			traf.Tfhd.Flags &^= 0x000020 // default-sample-flags-present
			var mdatData []byte
			for _, trun := range traf.Truns {
				trun.Flags &^= 0x000004 | 0x000400 // first-sample-flags & sample-flags
				for i := range trun.Samples {
					trun.Samples[i].Flags = 0
					if sampleIdx%v.GOP == 0 {
						mdatData = append(mdatData, idrSample...)
					} else {
						mdatData = append(mdatData, nonIdrSample...)
					}
					sampleIdx++
				}
			}
			frag.Mdat.Data = mdatData
		}
	}
	patched := filepath.Join(t.TempDir(), "zero-flags-avc.mp4")
	outF, err := os.Create(patched)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Encode(outF); err != nil {
		outF.Close()
		t.Fatal(err)
	}
	if err := outF.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := Mux(context.Background(), []string{patched}, out, Options{Video: true}); err != nil {
		t.Fatal(err)
	}
	got := readMP4(t, out)
	stss := got.Moov.Traks[0].Mdia.Minf.Stbl.Stss
	if stss == nil {
		t.Fatalf("stss box was omitted on zero-flags fragmented H.264 input")
	}
	wantSync := []uint32{1, 11, 21}
	if !slices.Equal(stss.SampleNumber, wantSync) {
		t.Fatalf("stss.SampleNumber = %v, want %v", stss.SampleNumber, wantSync)
	}
	rep, err := mp4check.File(out, mp4check.Expect{Video: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Video().SyncCount != 3 {
		t.Fatalf("mp4check SyncCount = %d, want 3", rep.Video().SyncCount)
	}

	// Direct unit check for HEVC IDR/CRA NALU types (19, 20, 21) vs non-IDR (1).
	tmp := filepath.Join(t.TempDir(), "hevc.bin")
	hevcIDR := makeLengthPrefixedSample([]byte{(19 << 1), 0x01, 0xaa, 0xbb})
	hevcCRA := makeLengthPrefixedSample([]byte{(21 << 1), 0x01, 0xcc, 0xdd})
	hevcTrail := makeLengthPrefixedSample([]byte{(1 << 1), 0x01, 0xee, 0xff})
	blob := append(append([]byte(nil), hevcIDR...), hevcTrail...)
	blob = append(blob, hevcCRA...)
	if err := os.WriteFile(tmp, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	hf, err := os.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer hf.Close()
	if sync, ok := sampleIsSyncNALU(hf, 0, uint32(len(hevcIDR)), 4, true); !ok || !sync {
		t.Fatalf("HEVC IDR = (%v, %v), want (true, true)", sync, ok)
	}
	if sync, ok := sampleIsSyncNALU(hf, int64(len(hevcIDR)), uint32(len(hevcTrail)), 4, true); !ok || sync {
		t.Fatalf("HEVC TRAIL = (%v, %v), want (false, true)", sync, ok)
	}
	if sync, ok := sampleIsSyncNALU(hf, int64(len(hevcIDR)+len(hevcTrail)), uint32(len(hevcCRA)), 4, true); !ok || !sync {
		t.Fatalf("HEVC CRA = (%v, %v), want (true, true)", sync, ok)
	}
}

// An H.265 file (TikTok's HD) is copied as it is: samples, key frames and
// the sample entry with its parameter sets, under the name the source gave.
func TestMuxH265(t *testing.T) {
	entry := func(path string) []byte {
		var b bytes.Buffer
		if err := readMP4(t, path).Moov.Trak.Mdia.Minf.Stbl.Stsd.Children[0].Encode(&b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, codec := range []string{"hvc1", "hev1"} {
		v, a := videoTrack(), audioTrack()
		v.H265 = codec
		in := write(t, "in.mp4", func(p string) error { return mp4test.WriteProgressive(p, true, v, a) })
		out := filepath.Join(t.TempDir(), "out.mp4")
		if _, err := Mux(context.Background(), []string{in}, out, Options{Video: true, Audio: true}); err != nil {
			t.Fatal(err)
		}
		rep := verify(t, out, []mp4test.Track{v, a}, mp4check.Expect{Video: true, Audio: true})
		if got := rep.Video(); got.Codec != codec || got.Width != 720 || got.Height != 1280 || got.SyncCount != 4 {
			t.Errorf("%s: %+v", codec, got)
		}
		if !bytes.Equal(entry(in), entry(out)) {
			t.Errorf("%s: the sample entry changed", codec)
		}
	}
}
