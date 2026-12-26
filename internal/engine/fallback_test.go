package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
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

func TestNativeOnlyHostKeepsAvailableQuality(t *testing.T) {
	f := newFake(t)
	hdCiphered(f)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	if top(lk.Options) != 360 || lk.Needs != "" {
		t.Fatalf("got %dp, needs %q, want native 360p without tools", top(lk.Options), lk.Needs)
	}
}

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
	src, err := e.renewer(m, nil)(context.Background(), m.Streams[muxed], "")
	if err != nil || src.URL == "" {
		t.Fatalf("refresh = %+v, %v", src, err)
	}
}

// At the same top class the fallback wins only with a wider-playing codec,
// the video's own AAC track or sound at all; otherwise the native route
// stays (owner, 2026-12-20).
func TestFallbackBetterAtTheSameClass(t *testing.T) {
	v := func(h int, codec string) platform.Stream {
		return platform.Stream{ID: fmt.Sprintf("v%d%s", h, codec), Container: "mp4", VideoCodec: codec, Width: h * 16 / 9, Height: h, Size: 1000}
	}
	aac := platform.Stream{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Bitrate: 128_000, Size: 100}
	muxed := platform.Stream{ID: "18", Container: "mp4", VideoCodec: "avc1.42001E", AudioCodec: "mp4a.40.2", Width: 640, Height: 360, Size: 500}
	opts := func(s ...platform.Stream) []planner.Option {
		return planner.Options(&platform.Media{Duration: time.Minute, Streams: s})
	}
	for _, c := range []struct {
		name       string
		native, fb []planner.Option
		want       bool
	}{
		{"higher class", opts(v(480, "avc1.4D401F"), aac), opts(v(720, "av01.0.08M.08"), aac), true},
		{"lower class", opts(v(720, "avc1.4D401F"), aac), opts(v(480, "avc1.4D401F"), aac), false},
		{"same class, H.264 native vs AV1", opts(v(720, "avc1.4D401F"), aac), opts(v(720, "av01.0.08M.08"), aac), false},
		{"same class, AV1 native vs H.264", opts(v(720, "av01.0.08M.08"), aac), opts(v(720, "avc1.4D401F"), aac), true},
		{"same class, borrowed sound vs own AAC", opts(v(720, "avc1.4D401F"), muxed), opts(v(720, "avc1.4D401F"), aac), true},
		{"same everything", opts(v(720, "avc1.4D401F"), aac), opts(v(720, "avc1.4D401F"), aac), false},
		{"fallback has no video", opts(v(360, "avc1.4D401F"), aac), opts(aac), false},
		{"higher class but silent", opts(v(480, "avc1.4D401F"), aac), opts(v(720, "avc1.4D401F")), false},
	} {
		if got := fallbackBetter(c.native, c.fb); got != c.want {
			t.Errorf("%s: fallbackBetter = %v, want %v", c.name, got, c.want)
		}
	}
}

// An option built on an unverified stream is checked against the saved
// file: the same codec family and class, or the job fails (owner,
// 2026-12-20: never claim what is not confirmed).
func TestConfirmOffered(t *testing.T) {
	opt := planner.Option{Kind: planner.Video, Class: 1080, VideoCodec: "avc1.640028",
		Streams: []platform.Stream{{ID: "137", Unverified: true}}}
	rep := func(codec string, w, h int) *mp4check.Report {
		return &mp4check.Report{Tracks: []mp4check.Track{{Handler: "vide", Codec: codec, Width: w, Height: h}}}
	}
	if err := confirmOffered(opt, rep("avc1", 1920, 1080)); err != nil {
		t.Fatalf("matching file refused: %v", err)
	}
	for name, r := range map[string]*mp4check.Report{
		"another codec": rep("av01", 1920, 1080),
		"another class": rep("avc1", 1280, 720),
	} {
		if err := confirmOffered(opt, r); apperr.CodeOf(err) != apperr.MediaInvalid {
			t.Errorf("%s: %v, want media_invalid", name, err)
		}
	}
	h265 := opt
	h265.VideoCodec = "hvc1"
	if err := confirmOffered(h265, rep("hev1", 1080, 1920)); err != nil {
		t.Errorf("H.265 under its other name refused: %v", err)
	}
	for _, codec := range []string{"avc1", "vp09"} {
		if err := confirmOffered(h265, rep(codec, 1080, 1920)); apperr.CodeOf(err) != apperr.MediaInvalid {
			t.Errorf("%s for H.265: %v", codec, err)
		}
	}
	opt.Streams[0].Unverified = false
	if err := confirmOffered(opt, rep("av01", 1280, 720)); err != nil {
		t.Errorf("a verified option is checked again: %v", err)
	}
}

// When the fallback would need Deno and it is missing, the native formats
// stay offered, with Deno named as what may find better (owner,
// 2026-12-20: keep valid native choices).
func TestDenoMissingKeepsTheNativeFormats(t *testing.T) {
	f := newFake(t)
	hdCiphered(f)
	page := "https://www.youtube.com/watch?v=" + videoID
	ft := &fakeTools{ytdlp: map[string]string{page: `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","duration":4,"formats":[` +
		`{"format_id":"18","url":"https://rr1.googlevideo.com/18","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":100000}]}`},
		ytWarn: "WARNING: [youtube] No supported JavaScript runtime could be found.\n"}
	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatalf("the native formats were lost: %v", err)
	}
	if lk.Needs != "deno" || top(lk.Options) != 360 || lk.Media.Route == ytdlp.Route {
		t.Fatalf("needs %q, top %dp, route %q; want deno named and native 360p", lk.Needs, top(lk.Options), lk.Media.Route)
	}
}

type botRunner struct {
	stderr string
	code   int
}

func (r *botRunner) Run(_ context.Context, c tool.Command) error {
	if c.Stderr != nil && r.stderr != "" {
		fmt.Fprint(c.Stderr, r.stderr)
	}
	return &tool.ExitError{Code: r.code}
}

func TestVerifyHumanFallsBackToYtDlp(t *testing.T) {
	f := newFake(t)
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
	page := "https://www.youtube.com/watch?v=" + videoID
	ytOut := `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","title":"Fallback OK","duration":4,"formats":[` +
		`{"format_id":"18","url":"https://rr1.googlevideo.com/18","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":100000}]}`
	ft := &fakeTools{ytdlp: map[string]string{page: ytOut}}

	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}

	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatalf("VerifyHuman fallback failed: %v", err)
	}
	if ft.ytRuns != 1 || lk.Media.Route != ytdlp.Route || top(lk.Options) != 360 {
		t.Fatalf("runs=%d route=%q top=%dp, want yt-dlp 360p fallback", ft.ytRuns, lk.Media.Route, top(lk.Options))
	}

	// ToolRequired or non-refusal from fallback preserves VerifyHuman.
	e.YtDlp.Tools = tools{}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Fatalf("missing tool after VerifyHuman: %v, want VerifyHuman", err)
	}
	e.YtDlp.Tools = tools{components.YtDlp: true}
	e.YtDlp.Runner = &botRunner{stderr: "ERROR: [youtube] x: timed out\n", code: 1}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Fatalf("offline fallback after VerifyHuman: %v, want VerifyHuman", err)
	}
	// VerifyHuman from fallback propagates cleanly.
	e.YtDlp.Runner = &botRunner{stderr: "ERROR: [youtube] x: Sign in to confirm you're not a bot\n", code: 1}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Fatalf("fallback VerifyHuman: %v, want VerifyHuman", err)
	}
}

func TestNetworkChangedResetsVisitor(t *testing.T) {
	var visitors atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			fmt.Fprintf(w, `{"responseContext":{"visitorData":"v-%d"}}`, visitors.Add(1))
			return
		}
		fmt.Fprint(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in to confirm you're not a bot"}}`)
	}))
	defer srv.Close()

	e := New(portableStorage{})
	e.YouTube.BaseURL = srv.URL
	_, _ = e.YouTube.VisitorData(context.Background())
	_, _ = e.YouTube.VisitorData(context.Background())
	if visitors.Load() != 1 {
		t.Fatalf("expected cached visitor, got %d requests", visitors.Load())
	}
	e.NetworkChanged()
	_, _ = e.YouTube.VisitorData(context.Background())
	if visitors.Load() != 2 {
		t.Fatalf("NetworkChanged did not reset visitorData: %d requests", visitors.Load())
	}
}
