package planner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/platform"
)

func vid(id string, w, h, fps int, codec string, br, size int64) platform.Stream {
	return platform.Stream{ID: id, Container: containerOf(codec), VideoCodec: codec, Width: w, Height: h, FPS: fps, Bitrate: br, Size: size}
}

func containerOf(codec string) string {
	if codec == "vp9" || codec == "opus" {
		return "webm"
	}
	return "mp4"
}

func aud(id, codec string, br, size int64, original bool) platform.Stream {
	return platform.Stream{ID: id, Container: containerOf(codec), AudioCodec: codec, Bitrate: br, Size: size, AudioOriginal: original}
}

func bunny() *platform.Media {
	return &platform.Media{
		Duration: 634566 * time.Millisecond,
		Streams: []platform.Stream{
			vid("315", 3840, 2160, 60, "vp9", 26_000_000, 1_468_852_876),
			vid("401", 3840, 2160, 60, "av01.0.13M.08", 14_000_000, 701_544_095),
			vid("400", 2560, 1440, 60, "av01.0.12M.08", 7_000_000, 326_069_088),
			vid("299", 1920, 1080, 60, "avc1.64002A", 6_700_000, 282_209_171),
			vid("399", 1920, 1080, 60, "av01.0.09M.08", 3_300_000, 135_906_768),
			vid("298", 1280, 720, 60, "avc1.4D4020", 3_400_000, 159_981_757),
			vid("135", 854, 480, 30, "avc1.4D401F", 1_100_000, 32_178_329),
			vid("134", 640, 360, 30, "avc1.4D401E", 650_000, 0), // unknown size
			aud("139", "mp4a.40.5", 50_000, 3_871_021, true),
			aud("140", "mp4a.40.2", 130_000, 10_271_496, true),
			aud("251", "opus", 144_000, 10_206_682, true),
			aud("250", "opus", 76_000, 5_188_673, true),
		},
	}
}

func TestOptionsBunny(t *testing.T) {
	opts := Options(bunny())
	ids := []string{}
	for _, o := range opts {
		ids = append(ids, o.ID)
	}
	want := []string{"v2160-av1", "v1440-av1", "v1080-h264", "v720-h264", "v480-h264", "v360-h264", "a-m4a", "a-opus", "a-mp3"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	o, _ := Find(opts, "v1080-h264")
	if len(o.Streams) != 2 || o.Streams[1].ID != "140" || o.Size != 282_209_171+10_271_496 || o.SizeEstimated {
		t.Errorf("1080 option = %+v", o)
	}
	o, _ = Find(opts, "v360-h264")
	if !o.SizeEstimated || o.Size <= 10_271_496 {
		t.Errorf("360 size should be estimated: %+v", o)
	}
	o, _ = Find(opts, "a-opus")
	if o.Streams[0].ID != "251" || o.Container.Ext() != ".webm" {
		t.Errorf("opus option = %+v", o)
	}
}

func TestNoAV1BelowH264(t *testing.T) {
	m := &platform.Media{Streams: []platform.Stream{
		vid("137", 1080, 1920, 30, "avc1.640028", 2, 7),
		vid("397", 608, 1080, 30, "av01.0.04M.08", 1, 3),
		aud("140", "mp4a.40.2", 1, 1, true),
	}}
	for _, o := range Options(m) {
		if o.VideoCodec != "" && o.Class == 608 {
			t.Fatalf("AV1 below the H.264 class offered: %+v", o)
		}
	}
}

func TestShortsVerticalClass(t *testing.T) {
	m := &platform.Media{Duration: 30 * time.Second, Streams: []platform.Stream{
		vid("137", 1080, 1920, 30, "avc1.640028", 2_000_000, 7_000_000),
		vid("136", 720, 1280, 30, "avc1.4d401f", 1_000_000, 3_000_000),
		aud("140", "mp4a.40.2", 130_000, 500_000, true),
	}}
	opts := Options(m)
	if opts[0].Class != 1080 || !opts[0].Vertical() || opts[0].ID != "v1080-h264" {
		t.Fatalf("vertical 1080 = %+v", opts[0])
	}
	got, err := Choose(opts, Up720)
	if err != nil || got.Class != 720 || got.Width != 720 || got.Height != 1280 {
		t.Fatalf("Choose 720 = %+v, %v", got, err)
	}
}

func TestChoose(t *testing.T) {
	opts := Options(bunny())
	for p, want := range map[Preference]string{
		Auto: "v2160-av1", Up1080: "v1080-h264", Up720: "v720-h264", Up480: "v480-h264", PrefM4A: "a-m4a", PrefOpus: "a-opus",
	} {
		got, err := Choose(opts, p)
		if err != nil || got.ID != want {
			t.Errorf("Choose(%s) = %s, %v; want %s", p, got.ID, err, want)
		}
	}
	// Only classes above the limit: ask, never exceed.
	high := Options(&platform.Media{Streams: []platform.Stream{
		vid("299", 1920, 1080, 30, "avc1.64002A", 1, 1), aud("140", "mp4a.40.2", 1, 1, true),
	}})
	if _, err := Choose(high, Up720); apperr.CodeOf(err) != apperr.NoFormat {
		t.Errorf("above limit: %v", err)
	}
	// Missing audio format is not replaced.
	if _, err := Choose(high, PrefOpus); apperr.CodeOf(err) != apperr.NoFormat {
		t.Errorf("missing opus: %v", err)
	}
}

func TestPrefersOriginalAudioAndMuxed(t *testing.T) {
	m := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		vid("18", 640, 360, 30, "avc1.42001E", 500_000, 4_000_000),
		vid("134", 640, 360, 30, "avc1.4D401E", 600_000, 4_500_000),
		aud("140", "mp4a.40.2", 140_000, 1_000_000, false),
		aud("140", "mp4a.40.2", 120_000, 900_000, true),
	}}
	m.Streams[0].AudioCodec = "mp4a.40.2"
	opts := Options(m)
	if !opts[0].Muxed || len(opts[0].Streams) != 1 {
		t.Errorf("single-file source should win at equal codec: %+v", opts[0])
	}
	a, _ := Find(opts, "a-m4a")
	if !a.Streams[0].AudioOriginal {
		t.Errorf("original audio track should be chosen: %+v", a)
	}
}

func TestNoAudioSource(t *testing.T) {
	m := &platform.Media{Streams: []platform.Stream{vid("137", 1920, 1080, 30, "avc1.640028", 1, 1)}}
	opts := Options(m)
	if len(opts) != 1 || !opts[0].NoAudio {
		t.Fatalf("silent source should be labeled: %+v", opts)
	}
}

// TestDynamicClasses is U22 at the core: the classes come from the formats
// a video really offers, largest first, one per class, none made up, and
// Auto and a limit take the largest that fits each video on its own.
func TestDynamicClasses(t *testing.T) {
	classes := func(opts []Option) []int {
		var out []int
		for _, o := range opts {
			if o.Kind == Video {
				out = append(out, o.Class)
			}
		}
		return out
	}
	uhd := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		vid("401", 3840, 2160, 60, "av01.0.13M.08", 14_000_000, 0),
		vid("299", 1920, 1080, 60, "avc1.64002A", 6_700_000, 0),
		vid("298", 1280, 720, 60, "avc1.4D4020", 3_400_000, 0),
		vid("399", 1920, 1080, 60, "av01.0.09M.08", 3_300_000, 0), // same class: one option
		aud("140", "mp4a.40.2", 130_000, 0, true),
	}}
	hd := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		vid("136", 1280, 720, 30, "avc1.4d401f", 1_000_000, 0),
		vid("135", 854, 480, 30, "avc1.4d401e", 500_000, 0),
		aud("140", "mp4a.40.2", 130_000, 0, true),
	}}
	short := &platform.Media{Duration: 30 * time.Second, Streams: []platform.Stream{
		vid("137", 1080, 1920, 30, "avc1.640028", 2_000_000, 0),
		aud("140", "mp4a.40.2", 130_000, 0, true),
	}}
	noMP4 := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		vid("248", 1920, 1080, 30, "vp9", 2_000_000, 0),
		aud("251", "opus", 144_000, 0, true),
	}}
	cases := []struct {
		name    string
		m       *platform.Media
		classes []int
		auto    int // class Auto takes; 0: none
		up1080  int
	}{
		{"3840 × 2160", uhd, []int{2160, 1080, 720}, 2160, 1080},
		{"1280 × 720", hd, []int{720, 480}, 720, 720},
		{"Short 1080 × 1920", short, []int{1080}, 1080, 1080},
		{"no MP4", noMP4, nil, 0, 0},
	}
	for _, c := range cases {
		opts := Options(c.m)
		if got := classes(opts); !slices.Equal(got, c.classes) {
			t.Errorf("%s: classes %v, want %v", c.name, got, c.classes)
		}
		for pref, want := range map[Preference]int{Auto: c.auto, Up1080: c.up1080} {
			o, err := Choose(opts, pref)
			if want == 0 {
				if apperr.CodeOf(err) != apperr.NoFormat {
					t.Errorf("%s %s: %+v, %v; want no_format", c.name, pref, o, err)
				}
				continue
			}
			if err != nil || o.Class != want {
				t.Errorf("%s %s: class %d, %v; want %d", c.name, pref, o.Class, err, want)
			}
		}
	}
	if o, _ := Choose(Options(short), Auto); o.Width != 1080 || o.Height != 1920 {
		t.Errorf("Short keeps its dimensions: %+v", o)
	}
}

func TestClassLabel(t *testing.T) {
	for class, want := range map[int]string{4320: "4320p (8K)", 2160: "2160p (4K)", 1440: "1440p", 1080: "1080p", 720: "720p", 360: "360p"} {
		if got := ClassLabel(class); got != want {
			t.Errorf("ClassLabel(%d) = %q, want %q", class, got, want)
		}
	}
}

// TestPhase3Audio: a muxed file with HE-AAC (Facebook) is offered; M4A
// comes from the video's own sound when no separate AAC track exists
// (TikTok); MP3 takes the best audio and needs FFmpeg.
func TestPhase3Audio(t *testing.T) {
	m := &platform.Media{Duration: 10 * time.Second, Streams: []platform.Stream{
		{ID: "hd", Container: "mp4", VideoCodec: "avc1.64001F", AudioCodec: "mp4a.40.5", Width: 720, Height: 1280, Size: 5000},
		{ID: "sd", Container: "mp4", VideoCodec: "avc1.42C01E", AudioCodec: "mp4a.40.5", Width: 224, Height: 400, Size: 1000},
		{ID: "vp9", Container: "mp4", VideoCodec: "vp09.00.31.08", Width: 1080, Height: 1920, Size: 9000},
	}}
	opts := Options(m)
	var ids []string
	for _, o := range opts {
		ids = append(ids, o.ID)
	}
	if strings.Join(ids, ",") != "v720-h264-muxed,v224-h264-muxed,a-m4a,a-mp3" {
		t.Fatalf("ids = %v", ids)
	}
	m4a, _ := Find(opts, "a-m4a")
	mp3, _ := Find(opts, "a-mp3")
	if m4a.Streams[0].ID != "sd" || m4a.AudioCodec != "mp4a.40.5" || mp3.Streams[0].ID != "sd" || mp3.Tool != "ffmpeg" || mp3.Container != MP3 {
		t.Errorf("m4a %+v, mp3 %+v", m4a, mp3)
	}
	if CodecName("mp4a.40.29") != "HE-AACv2" {
		t.Error("HE-AACv2 unnamed")
	}
	// A separate AAC track is preferred to taking the sound out of a video.
	m.Streams = append(m.Streams, platform.Stream{ID: "aud", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 300})
	if m4a, _ := Find(Options(m), "a-m4a"); m4a.Streams[0].ID != "aud" {
		t.Errorf("m4a from %s", m4a.Streams[0].ID)
	}
	// MP3 from Opus when there is no AAC at all.
	opus := &platform.Media{Streams: []platform.Stream{{ID: "251", Container: "webm", AudioCodec: "opus", Size: 100}}}
	if o, ok := Find(Options(opus), "a-mp3"); !ok || o.Streams[0].ID != "251" {
		t.Errorf("mp3 from opus: %+v %v", o, ok)
	}
	if p, _ := ParsePreference("mp3"); p != PrefMP3 {
		t.Error("mp3 preference")
	}
	if o, err := Choose(Options(opus), PrefMP3); err != nil || o.ID != "a-mp3" {
		t.Errorf("Choose mp3 = %+v %v", o, err)
	}
	if _, err := Choose([]Option{{ID: "a-m4a", Kind: Audio, Container: M4A}}, PrefMP3); err == nil {
		t.Error("MP3 replaced silently")
	}
}
