package engine

import (
	"context"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// hdCiphered makes the native route lose its HD: 1080p needs a signature
// only the fallback solves, and a muxed 360p stays.
func hdCiphered(f *fakeYouTube) {
	f.edit = func(ans map[string]any) {
		sd := ans["streamingData"].(map[string]any)
		ad := sd["adaptiveFormats"].([]any)
		hd := ad[0].(map[string]any)
		delete(hd, "url")
		hd["signatureCipher"] = "s=abc&sp=sig&url=https%3A%2F%2Frr1.googlevideo.com%2Fvideoplayback"
		sd["formats"] = []any{map[string]any{
			"itag": 18, "url": f.srv.URL + "/videoplayback/18?expire=1", "mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
			"width": 640, "height": 360, "fps": 30, "bitrate": 400000, "contentLength": "100000",
			"approxDurationMs": "4000", "lastModified": "170000000018", "audioChannels": 2, "audioSampleRate": "44100",
		}}
	}
}

func top(opts []planner.Option) int { return topClass(opts) }

// When the native route lost HD it asks the fallback, but keeps its own
// formats should yt-dlp fail or offer less; a component still missing is
// asked for (review of the owner's fixes).
func TestNativeFormatsStayWhenTheFallbackFails(t *testing.T) {
	f := newFake(t)
	hdCiphered(f)
	ft := &fakeTools{ytdlp: map[string]string{}} // yt-dlp answers nothing: it fails
	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true, components.Deno: true, components.FFmpeg: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatalf("yt-dlp failing lost the native formats: %v", err)
	}
	if ft.ytRuns != 1 || lk.Media.Route == ytdlp.Route || top(lk.Options) != 360 {
		t.Fatalf("yt-dlp runs %d, route %q, top %dp; want the fallback tried and native 360p kept", ft.ytRuns, lk.Media.Route, top(lk.Options))
	}

	// The fallback offering less than the native route keeps the native.
	page := "https://www.youtube.com/watch?v=" + videoID
	ft.ytdlp[page] = `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","duration":4,"formats":[]}`
	if lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); err != nil || lk.Media.Route == ytdlp.Route {
		t.Fatalf("an empty fallback: %v, %+v", err, lk)
	}

	// Without yt-dlp, the owner's fixes ask for it.
	e.YtDlp.Tools = tools{}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.ToolOf(err) != "yt-dlp" {
		t.Fatalf("without yt-dlp: %v, want it asked for", err)
	}
}

// A stream of a native job is still found for a new URL after the native
// route started asking for the fallback for the same video.
func TestRefreshFindsTheStreamWhenTheFallbackIsAsked(t *testing.T) {
	f := newFake(t)
	hdCiphered(f)
	e := newEngine(f)
	m, err := e.YouTube.Fetch(context.Background(), videoID)
	if m == nil || err == nil {
		t.Fatalf("Fetch = %v, %v; want the media and a fallback request", m, err)
	}
	var muxed = -1
	for i, s := range m.Streams {
		if s.ID == "18" {
			muxed = i
		}
	}
	if muxed < 0 {
		t.Fatalf("no muxed 360p in %+v", m.Streams)
	}
	src, err := e.refresher(m, m.Streams[muxed])(context.Background())
	if err != nil || src.URL == "" {
		t.Fatalf("refresh = %+v, %v", src, err)
	}
}
