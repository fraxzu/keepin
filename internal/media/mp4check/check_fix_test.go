package mp4check_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Eyevinn/mp4ff/mp4"

	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mp4test"
)

func TestRejectsAudioZeroVolume(t *testing.T) {
	raw, err := os.ReadFile(muxed(t))
	if err != nil {
		t.Fatal(err)
	}
	// Second tkhd is audio; Volume is at i+40 (i points at "tkhd": 4 vf, 4 ct, 4 mt, 4 id, 4 res, 4 dur, 8 res, 2 layer, 2 alt, 2 vol).
	first := indexOf(raw, "tkhd")
	secondRel := indexOf(raw[first+4:], "tkhd")
	if first < 0 || secondRel < 0 {
		t.Fatal("missing tkhd boxes")
	}
	i := first + 4 + secondRel
	binary.BigEndian.PutUint16(raw[i+40:], 0)
	p := filepath.Join(t.TempDir(), "silent.mp4")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = mp4check.File(p, mp4check.Expect{Video: true, Audio: true})
	if !errors.Is(err, mp4check.ErrInvalid) || !strings.Contains(err.Error(), "volume 0") {
		t.Fatalf("err = %v, want ErrInvalid mentioning volume 0", err)
	}
}

func TestRejectsVideoZeroTkhdDimensions(t *testing.T) {
	raw, err := os.ReadFile(muxed(t))
	if err != nil {
		t.Fatal(err)
	}
	i := indexOf(raw, "tkhd")
	if i < 0 {
		t.Fatal("no tkhd")
	}
	// Width is at i+80, Height at i+84 (v0 tkhd is 92 bytes including 8-byte header; i points at "tkhd").
	binary.BigEndian.PutUint32(raw[i+80:], 0)
	p := filepath.Join(t.TempDir(), "zerow.mp4")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = mp4check.File(p, mp4check.Expect{Video: true, Audio: true})
	if !errors.Is(err, mp4check.ErrInvalid) || !strings.Contains(err.Error(), "zero tkhd dimensions") {
		t.Fatalf("err = %v, want ErrInvalid mentioning zero tkhd dimensions", err)
	}
}

func TestAudioEsdsIDCheck(t *testing.T) {
	writePatched := func(esID uint16) string {
		t.Helper()
		raw, err := os.ReadFile(muxed(t))
		if err != nil {
			t.Fatal(err)
		}
		f, err := mp4.DecodeFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		f.Moov.Traks[1].Mdia.Minf.Stbl.Stsd.Mp4a.Esds.EsID = esID
		p := filepath.Join(t.TempDir(), "esds.mp4")
		out, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Encode(out); err != nil {
			out.Close()
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Mismatched non-zero ES_ID (1 on track 2) must fail.
	_, err := mp4check.File(writePatched(1), mp4check.Expect{Video: true, Audio: true})
	if !errors.Is(err, mp4check.ErrInvalid) || !strings.Contains(err.Error(), "ES_ID") {
		t.Fatalf("mismatched ES_ID: err = %v, want ErrInvalid mentioning ES_ID", err)
	}

	// ES_ID == 0 stays accepted (ISO allows omitted/zero).
	if _, err := mp4check.File(writePatched(0), mp4check.Expect{Video: true, Audio: true}); err != nil {
		t.Fatalf("ES_ID=0 should pass: %v", err)
	}
}

func TestRejectsSingleSyncLongVideo(t *testing.T) {
	dir := t.TempDir()
	// 40 s with one key frame: lost sync flags.
	longV := mp4test.Track{
		Video: true, Timescale: 30000, Samples: 1200, Dur: 1001, GOP: 1300, SampleSize: 100, PerFragment: 30,
	}
	in := filepath.Join(dir, "in.mp4")
	if err := mp4test.WriteFragmented(in, longV); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{in}, out, mp4mux.Options{Video: true}); err != nil {
		t.Fatal(err)
	}
	_, err := mp4check.File(out, mp4check.Expect{Video: true})
	if !errors.Is(err, mp4check.ErrInvalid) || !strings.Contains(err.Error(), "sync sample") {
		t.Fatalf("single sync on 40s video: err = %v, want ErrInvalid mentioning sync sample", err)
	}

	// A 6 s clip with one key frame (a long GOP) is valid and taken.
	shortV := longV
	shortV.Samples, shortV.GOP = 180, 300
	inShort := filepath.Join(dir, "short.mp4")
	if err := mp4test.WriteFragmented(inShort, shortV); err != nil {
		t.Fatal(err)
	}
	outShort := filepath.Join(dir, "short_out.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{inShort}, outShort, mp4mux.Options{Video: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := mp4check.File(outShort, mp4check.Expect{Video: true}); err != nil {
		t.Fatalf("short clip with 1 sync should pass: %v", err)
	}
}
