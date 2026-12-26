package mpegts_test

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/media/mpegts"
	"keepin.my.id/desktop/internal/media/mpegts/tstest"
)

func join(t *testing.T, v tstest.Video) string {
	t.Helper()
	var (
		st   mpegts.State
		file []byte
	)
	length := time.Duration(v.Segments*v.PerSegment) * time.Second / 30
	for i := range v.Segments {
		b, next, err := st.Append(v.Segment(i), mpegts.Lengths{Video: length, Audio: length})
		if err != nil {
			t.Fatalf("segment %d: %v", i, err)
		}
		if next.Parts != i+1 {
			t.Fatalf("state after segment %d: %+v", i, next)
		}
		file, st = append(file, b...), next
	}
	src := filepath.Join(t.TempDir(), "src.mp4")
	if err := os.WriteFile(src, file, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{src}, out, mp4mux.Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := mp4check.File(out, mp4check.Expect{Video: true, Audio: true, VideoDuration: length, AudioDuration: length}); err != nil {
		t.Fatal(err)
	}
	return out
}

// Every picture and sound frame comes through unchanged, in order and at
// its time, whatever the clock says at the start, also where it wraps.
func TestSegmentsBecomeOneVideo(t *testing.T) {
	for name, start := range map[string]int64{"zero": 0, "ten seconds": 900000, "wraps": 1<<33 - 200000} {
		t.Run(name, func(t *testing.T) {
			v := tstest.Video{Segments: 4, PerSegment: 60, Start: start}
			tracks, err := mp4test.ReadTracks(join(t, v))
			if err != nil {
				t.Fatal(err)
			}
			pictures, sounds := tracks[0].Samples, tracks[1].Samples
			if len(pictures) != 240 || len(sounds) != v.Sounds(4) {
				t.Fatalf("%d pictures, %d sound frames", len(pictures), len(sounds))
			}
			for i, s := range pictures {
				if !bytes.HasSuffix(s.Data, v.Picture(i)) {
					t.Fatalf("picture %d differs", i)
				}
				if s.Dur != tstest.Frame || s.DTS != uint64(i*tstest.Frame) || s.Sync != (i%60 == 0) || s.Cto != tstest.Frame*[]int32{1, 3, 1, 1}[i%4] {
					t.Fatalf("picture %d: %+v", i, s)
				}
			}
			for i, s := range sounds {
				if !bytes.Equal(s.Data, v.Sound(i)) || s.Dur != 1024 {
					t.Fatalf("sound frame %d: %d long, differs %v", i, s.Dur, !bytes.Equal(s.Data, v.Sound(i)))
				}
			}
		})
	}
}

func TestDamagedSegments(t *testing.T) {
	v := tstest.Video{Segments: 2, PerSegment: 30}
	good := v.Segment(0)
	change := func(fn func(b []byte) []byte) []byte { return fn(bytes.Clone(good)) }
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"empty":       {nil, mpegts.ErrInput},
		"cut":         {good[:len(good)-100], mpegts.ErrInput},
		"packet gone": {append(bytes.Clone(good[:188*4]), good[188*5:]...), mpegts.ErrInput},
		"no sync": {change(func(b []byte) []byte {
			b[188*6] = 0
			return b
		}), mpegts.ErrInput},
		"scrambled": {change(func(b []byte) []byte {
			b[188*2+3] |= 0x80
			return b
		}), mpegts.ErrUnsupported},
		"HEVC only": {change(func(b []byte) []byte {
			b[188+17], b[188+22] = 0x24, 0x24
			return b
		}), mpegts.ErrUnsupported},
	} {
		if _, st, err := (mpegts.State{}).Append(c.data, mpegts.Lengths{}); !errors.Is(err, c.want) || st != (mpegts.State{}) {
			t.Errorf("%s: %v, state %+v", name, err, st)
		}
	}
}

// The last segment of a video can hold sound only.
func TestSegmentOfSoundOnly(t *testing.T) {
	v := tstest.Video{Segments: 2, PerSegment: 30}
	_, st, err := (mpegts.State{}).Append(v.Segment(0), mpegts.Lengths{})
	if err != nil {
		t.Fatal(err)
	}
	b := v.Segment(1)
	sound := bytes.Clone(b[:376])
	for ; len(b) > 0; b = b[188:] {
		if b[1]&0x1f == 1 && b[2] == 1 {
			sound = append(sound, b[:188]...)
		}
	}
	_, next, err := st.Append(sound, mpegts.Lengths{})
	if err != nil || next.Video != st.Video || next.Audio <= st.Audio {
		t.Fatalf("%+v after %+v: %v", next, st, err)
	}
}

// Damaged bytes, wherever they are, give an error at most.
func TestRandomDamage(t *testing.T) {
	good := tstest.Video{Segments: 1, PerSegment: 4}.Segment(0)
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		b := bytes.Clone(good)
		for range 1 + r.IntN(4) {
			b[r.IntN(len(b))] = byte(r.IntN(256))
		}
		if r.IntN(2) == 0 { // a packet's own header, or its frame's
			b[188*r.IntN(len(b)/188)+r.IntN(40)] = byte(r.IntN(256))
		}
		began := time.Now()
		if _, st, err := (mpegts.State{}).Append(b, mpegts.Lengths{}); err == nil {
			st.Append(b, mpegts.Lengths{})
		}
		if d := time.Since(began); d > 5*time.Second {
			t.Fatalf("took %v", d)
		}
	}
}

func FuzzAppend(f *testing.F) {
	v := tstest.Video{Segments: 1, PerSegment: 4}
	f.Add(v.Segment(0))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, st, err := (mpegts.State{}).Append(b, mpegts.Lengths{})
		if err == nil {
			st.Append(b, mpegts.Lengths{})
		}
	})
}
