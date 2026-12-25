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

func TestAV1DroppedOnlyWhenH264AtSameClass(t *testing.T) {
	// Same class: H.264 wins over AV1 at 1080p.
	// Distinct class without H.264: 720p AV1 is kept so Choose(Up720) picks
	// 720p AV1 instead of silently downgrading to 360p H.264.
	m := &platform.Media{Streams: []platform.Stream{
		vid("137", 1920, 1080, 30, "avc1.640028", 2_000_000, 7_000_000),
		vid("399", 1920, 1080, 30, "av01.0.09M.08", 3_000_000, 8_000_000),
		vid("398", 1280, 720, 30, "av01.0.05M.08", 1_000_000, 3_000_000),
		vid("134", 640, 360, 30, "avc1.4D401E", 500_000, 1_500_000),
		aud("140", "mp4a.40.2", 128_000, 500_000, true),
	}}
	opts := Options(m)
	v1080, ok := Find(opts, "v1080-h264")
	if !ok || v1080.Streams[0].ID != "137" {
		t.Fatalf("expected H.264 at 1080p, got opts=%+v", opts)
	}
	if _, ok := Find(opts, "v1080-av1"); ok {
		t.Fatalf("AV1 at same class as H.264 should not be offered: %+v", opts)
	}
	got720, err := Choose(opts, Up720)
	if err != nil || got720.ID != "v720-av1" || got720.Class != 720 {
		t.Fatalf("Choose(Up720) = %+v, %v; want v720-av1 (not 360p downgrade)", got720, err)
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

func TestPairsVideoOnlyHDWithMuxedAudioWhenNoStandaloneAAC(t *testing.T) {
	mux := platform.Stream{ID: "18", Container: "mp4", VideoCodec: "avc1.42001E", AudioCodec: "mp4a.40.2", Width: 640, Height: 360, Size: 2_000_000}
	m := &platform.Media{Duration: 60 * time.Second, Streams: []platform.Stream{
		vid("136", 1280, 720, 30, "avc1.4D401F", 1_500_000, 10_000_000),
		mux,
		aud("251", "opus", 144_000, 1_000_000, true),
	}}
	opts := Options(m)
	got, err := Choose(opts, Up720)
	if err != nil {
		t.Fatalf("Choose(Up720) failed: %v", err)
	}
	if got.ID != "v720-h264" || len(got.Streams) != 2 || got.Streams[0].ID != "136" || got.Streams[1].ID != "18" {
		t.Fatalf("got %+v, want v720-h264 paired with muxed itag 18", got)
	}
	if got.NoAudio || got.Muxed {
		t.Errorf("unexpected flags: NoAudio=%v Muxed=%v", got.NoAudio, got.Muxed)
	}
}

func TestBestAudioPriorityOrder(t *testing.T) {
	streams := []platform.Stream{
		{ID: "dub-hi", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 200_000, AudioChannels: 2, AudioDubbed: true, AudioLanguagePref: 20, IsDrc: true},
		{ID: "neutral", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, IsDrc: true},
		{ID: "orig-51", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 384_000, AudioChannels: 6, AudioOriginal: true, AudioLanguagePref: 10, IsDrc: true},
		{ID: "orig-48k-drc", Container: "mp4", AudioCodec: "mp4a.40.5", Bitrate: 48_000, AudioChannels: 2, AudioOriginal: true, AudioLanguagePref: 10, IsDrc: true},
		{ID: "orig-lowpref", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 180_000, AudioChannels: 2, AudioOriginal: true, AudioLanguagePref: 0, IsDrc: true},
		{ID: "orig-nodrc", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 130_000, AudioChannels: 2, AudioOriginal: true, AudioLanguagePref: 10, IsDrc: false},
		{ID: "orig-drc", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, AudioOriginal: true, AudioLanguagePref: 10, IsDrc: true},
	}
	if got := bestAudio(streams, isAAC); got == nil || got.ID != "orig-nodrc" {
		t.Fatalf("bestAudio = %+v, want orig-nodrc", got)
	}
	// DRC is the last fallback: the same track at a higher bitrate in DRC
	// still loses to the track as mixed.
	drcHigher := []platform.Stream{
		{ID: "140-7-drc", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 140_000, AudioChannels: 2, AudioOriginal: true, IsDrc: true},
		{ID: "140-7", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, AudioOriginal: true},
	}
	if got := bestAudio(drcHigher, isAAC); got == nil || got.ID != "140-7" {
		t.Fatalf("bestAudio(drcHigher) = %+v, want 140-7", got)
	}
	// Only DRC left: it is taken.
	drcOnly := []platform.Stream{
		{ID: "140-7-drc", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, AudioOriginal: true, IsDrc: true},
	}
	if got := bestAudio(drcOnly, isAAC); got == nil || got.ID != "140-7-drc" {
		t.Fatalf("bestAudio(drcOnly) = %+v, want 140-7-drc", got)
	}
	// 48k DRC (139) must NOT beat 128k non-DRC (140).
	lowVsNormal := []platform.Stream{
		{ID: "139-drc", Container: "mp4", AudioCodec: "mp4a.40.5", Bitrate: 48_000, AudioChannels: 2, AudioOriginal: true, IsDrc: true},
		{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, AudioOriginal: true, IsDrc: false},
	}
	if got := bestAudio(lowVsNormal, isAAC); got == nil || got.ID != "140" {
		t.Fatalf("bestAudio(lowVsNormal) = %+v, want 140", got)
	}
	// Stereo (140) must beat 5.1 surround (258) even at lower bitrate.
	stereoVsSurround := []platform.Stream{
		{ID: "258", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 384_000, AudioChannels: 6, AudioOriginal: true},
		{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, AudioChannels: 2, AudioOriginal: true},
	}
	if got := bestAudio(stereoVsSurround, isAAC); got == nil || got.ID != "140" {
		t.Fatalf("bestAudio(stereoVsSurround) = %+v, want 140", got)
	}
	// When only non-DRC exists, it is still chosen.
	noDrcOnly := []platform.Stream{
		{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, IsDrc: false},
	}
	if got := bestAudio(noDrcOnly, isAAC); got == nil || got.ID != "140" {
		t.Fatalf("bestAudio(noDrcOnly) = %+v, want 140", got)
	}
}

// At the same class a stream whose file was read beats one known only from
// the source's word (owner, 2026-12-20).
func TestVerifiedBeatsUnverifiedAtTheSameClass(t *testing.T) {
	m := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		{ID: "u", Container: "mp4", VideoCodec: "avc1.4D401F", Width: 1280, Height: 720, Bitrate: 3_000_000, Size: 9_000_000, Unverified: true},
		{ID: "v", Container: "mp4", VideoCodec: "avc1.4D401F", Width: 1280, Height: 720, Bitrate: 2_000_000, Size: 8_000_000},
		{ID: "a", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, Size: 1_000_000},
	}}
	for _, o := range Options(m) {
		if o.Class == 720 && o.Streams[0].ID != "v" {
			t.Fatalf("720p uses %s, want the verified stream", o.Streams[0].ID)
		}
	}
}

// A size known only from the source's word is an estimate.
func TestUnverifiedSizeIsAnEstimate(t *testing.T) {
	m := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		{ID: "u", Container: "mp4", VideoCodec: "avc1.4D401F", Width: 1280, Height: 720, Size: 9_000_000, Unverified: true},
		{ID: "a", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 1_000_000},
	}}
	for _, o := range Options(m) {
		if o.Class == 720 && !o.SizeEstimated {
			t.Fatalf("720p from an unverified stream is not an estimate: %+v", o)
		}
	}
}

// YouTube gives some clients a file of 360p and the rest as playlists.
func TestPlaylistsFillWhatFilesLack(t *testing.T) {
	list := func(id string, w, h int, aac string, size int64) platform.Stream {
		return platform.Stream{ID: id, Container: "mp4", VideoCodec: "avc1.640020", AudioCodec: aac, Width: w, Height: h, FPS: 60,
			Playlist: &platform.Playlist{Size: size, Video: time.Minute, Audio: time.Minute}}
	}
	file := platform.Stream{ID: "18", Container: "mp4", VideoCodec: "avc1.42001E", AudioCodec: "mp4a.40.2", Width: 640, Height: 360, FPS: 30, Size: 9000}
	m := &platform.Media{Duration: time.Minute, Streams: []platform.Stream{
		list("91", 256, 144, "mp4a.40.5", 1000), list("93", 640, 360, "mp4a.40.2", 5000), file,
		list("300", 1280, 720, "mp4a.40.2", 20000), list("301", 1920, 1080, "mp4a.40.2", 40000)}}
	want := map[int]string{144: "91", 360: "18", 720: "300", 1080: "301"}
	opts := Options(m)
	for _, o := range opts {
		if o.Kind == Video {
			if o.Streams[0].ID != want[o.Class] {
				t.Errorf("%dp from %s, want %s", o.Class, o.Streams[0].ID, want[o.Class])
			}
			delete(want, o.Class)
		} else if o.Streams[0].ID != "18" {
			t.Errorf("%s from %s", o.ID, o.Streams[0].ID)
		}
	}
	if len(want) > 0 {
		t.Errorf("not offered: %v", want)
	}
	if o, _ := Find(opts, "v720-h264-muxed"); o.Size != 20000 || !o.SizeEstimated {
		t.Errorf("720p size %d, estimated %v", o.Size, o.SizeEstimated)
	}
	m.Streams = append(m.Streams[:2:2], m.Streams[3:]...)
	if a, ok := Find(Options(m), "a-m4a"); !ok || a.Streams[0].ID != "93" {
		t.Errorf("without a file, the sound comes from %+v", a.Streams)
	}
}

// TikTok gives a video above 540p in H.265 only. That class is offered and
// taken; H.264, and AV1, keep every class they reach, and the sound comes
// from an H.264 file.
func TestH265FillsWhatH264Lacks(t *testing.T) {
	file := func(id string, w, h int, codec string, size int64) platform.Stream {
		s := vid(id, w, h, 30, codec, size, size)
		s.AudioCodec = "mp4a.40.2"
		return s
	}
	streams := []platform.Stream{
		file("h264_540p", 576, 1024, "avc1", 2_900_000),
		file("bytevc1_540p", 576, 1024, "hvc1", 1_200_000),
		file("bytevc1_1080p", 1080, 1920, "hev1.1.6.L120.90", 2_400_000),
	}
	opts := Options(&platform.Media{Duration: 10 * time.Second, Streams: streams})
	var ids []string
	for _, o := range opts {
		ids = append(ids, o.ID+"="+o.Streams[0].ID)
	}
	if got, want := strings.Join(ids, " "), "v1080-h265-muxed=bytevc1_1080p v576-h264-muxed=h264_540p a-m4a=h264_540p a-mp3=h264_540p"; got != want {
		t.Fatalf("options %s, want %s", got, want)
	}
	if l := opts[0].Label(); l != "1080 × 1920 · MP4 · H.265" {
		t.Errorf("label %q", l)
	}
	for p, want := range map[Preference]string{Auto: "v1080-h265-muxed", Up1080: "v1080-h265-muxed", Up720: "v576-h264-muxed"} {
		if o, err := Choose(opts, p); err != nil || o.ID != want {
			t.Errorf("%s: %s, %v, want %s", p, o.ID, err, want)
		}
	}
	// AV1 keeps its class, and an only file in H.265 is no longer refused.
	both := Options(&platform.Media{Streams: []platform.Stream{file("a", 1280, 720, "hvc1", 9), file("b", 1280, 720, "av01.0.05M.08", 9)}})
	if both[0].ID != "v720-av1-muxed" {
		t.Errorf("chose %s over AV1", both[0].ID)
	}
	only := Options(&platform.Media{Streams: streams[2:]})
	if len(only) != 3 || only[0].Class != 1080 || only[1].ID != "a-m4a" {
		t.Errorf("H.265 alone: %+v", only)
	}
}

// A video this device cannot play is chosen by itself only when nothing
// else fits the limit.
func TestChooseWhatTheDevicePlays(t *testing.T) {
	hd := Option{ID: "hd", Kind: Video, Class: 1080, NoDecoder: true}
	sd := Option{ID: "sd", Kind: Video, Class: 576}
	for _, c := range []struct {
		opts []Option
		p    Preference
		want string
	}{
		{[]Option{hd, sd}, Up1080, "sd"},
		{[]Option{hd, sd}, Up480, ""},
		{[]Option{hd}, Auto, "hd"},
	} {
		if o, _ := Choose(c.opts, c.p); o.ID != c.want {
			t.Errorf("%s of %v: %q, want %q", c.p, c.opts, o.ID, c.want)
		}
	}
}
