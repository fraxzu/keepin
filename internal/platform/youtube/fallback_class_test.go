package youtube

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

// answerWith lists AAC audio and the given adaptive video formats; a
// height in dropped has its URL carry the n challenge (left out).
func answerWith(kept, dropped []int, codec, container string) map[string]any {
	var ad []any
	add := func(h int, n bool) {
		u := fmt.Sprintf("https://rr1.googlevideo.com/videoplayback?itag=%d", 100+h)
		if n {
			u += "&n=challenge"
		}
		ad = append(ad, map[string]any{"itag": 100 + h, "url": u, "mimeType": container + `; codecs="` + codec + `"`,
			"width": h * 16 / 9, "height": h, "bitrate": h * 3000})
	}
	for _, h := range kept {
		add(h, false)
	}
	for _, h := range dropped {
		add(h, true)
	}
	ad = append(ad, map[string]any{"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140",
		"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 128000})
	return map[string]any{
		"responseContext":   map[string]any{"visitorData": "v"},
		"playabilityStatus": map[string]any{"status": "OK"},
		"videoDetails":      map[string]any{"videoId": id, "title": "t", "lengthSeconds": "60"},
		"streamingData":     map[string]any{"adaptiveFormats": ad},
	}
}

// The fallback is asked for only when the native route keeps 480p or less
// while a higher class Keepin can save was left out for a technical reason
// (owner, 2026-12-20); a source of 480p or less keeps its own classes.
func TestFallbackForHigherClassesLeftOut(t *testing.T) {
	for _, c := range []struct {
		name          string
		kept, dropped []int
		codec, mime   string
		wantFallback  bool
	}{
		{"480p kept, 720p and 1080p left out", []int{480}, []int{720, 1080}, "avc1.4D401F", "video/mp4", true},
		{"360p kept, 720p left out", []int{360}, []int{720}, "avc1.4D401F", "video/mp4", true},
		{"the source has 480p at most", []int{480, 360}, nil, "avc1.4D401F", "video/mp4", false},
		{"720p kept, 1080p left out", []int{720}, []int{1080}, "avc1.4D401F", "video/mp4", false},
		{"only VP9 WebM left out", []int{480}, []int{720}, "vp9", "video/webm", false},
		{"AV1 left out above 480p", []int{480}, []int{1080}, "av01.0.08M.08", "video/mp4", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ans := answerWith(c.kept, c.dropped, c.codec, c.mime)
			if c.mime == "video/webm" {
				// The kept classes stay H.264 MP4; only the left-out ones are WebM.
				ad := ans["streamingData"].(map[string]any)["adaptiveFormats"].([]any)
				for _, f := range ad[:len(c.kept)] {
					f.(map[string]any)["mimeType"] = `video/mp4; codecs="avc1.4D401F"`
				}
			}
			cl, _, _ := server(t, ans)
			m, err := cl.Fetch(context.Background(), id)
			var ae *apperr.Error
			fallback := errors.As(err, &ae) && ae.Fallback
			if fallback != c.wantFallback {
				t.Fatalf("fallback = %v (%v), want %v", fallback, err, c.wantFallback)
			}
			if m == nil {
				t.Fatal("the native media was not kept")
			}
		})
	}
}

// Kept muxed formats count, and the fallback is asked only when a class
// above 360p was left out: an old video with muxed 360p kept and adaptive
// 360p/240p left out keeps its own formats; a muxed 720p kept is enough
// (review of the owner's fixes).
func TestFallbackCountsMuxedAndNeedsHD(t *testing.T) {
	muxed := func(h int) map[string]any {
		return map[string]any{"itag": 18, "url": "https://rr1.googlevideo.com/videoplayback?itag=18",
			"mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`, "width": h * 16 / 9, "height": h, "bitrate": 500000}
	}
	for _, c := range []struct {
		name    string
		muxedH  int
		dropped []int
		want    bool
	}{
		{"muxed 360p, adaptive 360p/240p left out", 360, []int{360, 240}, false},
		{"muxed 720p, 1080p left out", 720, []int{1080}, false},
		{"muxed 360p, 720p left out", 360, []int{720}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ans := answerWith(nil, c.dropped, "avc1.4D401F", "video/mp4")
			ans["streamingData"].(map[string]any)["formats"] = []any{muxed(c.muxedH)}
			cl, _, _ := server(t, ans)
			_, err := cl.Fetch(context.Background(), id)
			var ae *apperr.Error
			if got := errors.As(err, &ae) && ae.Fallback; got != c.want {
				t.Fatalf("fallback = %v (%v), want %v", got, err, c.want)
			}
		})
	}
}
