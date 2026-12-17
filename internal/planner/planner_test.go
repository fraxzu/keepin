package planner

import (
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
	want := []string{"v2160-av1", "v1440-av1", "v1080-h264", "v720-h264", "v480-h264", "v360-h264", "a-m4a", "a-opus"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	if !opts[0].Highest || opts[1].Highest {
		t.Errorf("Highest marks wrong")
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
		Highest: "v2160-av1", Up1080: "v1080-h264", Up720: "v720-h264", Up480: "v480-h264", PrefM4A: "a-m4a", PrefOpus: "a-opus",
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
