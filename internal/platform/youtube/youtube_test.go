package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/planner"
)

const id = "jNQXAC9IVRw"

func answer(status, reason, visitor string) map[string]any {
	ans := map[string]any{
		"responseContext":   map[string]any{"visitorData": visitor},
		"playabilityStatus": map[string]any{"status": status, "reason": reason},
	}
	if status == "OK" {
		ans["videoDetails"] = map[string]any{"videoId": id, "title": " Me at the zoo ", "lengthSeconds": "19", "author": "jawed"}
		ans["streamingData"] = map[string]any{
			"expiresInSeconds": "21540",
			"formats": []any{map[string]any{ // muxed, as itag 18
				"itag": 18, "url": "https://rr1.googlevideo.com/videoplayback?itag=18", "mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
				"width": 320, "height": 240, "bitrate": 300000, "approxDurationMs": "18900",
			}},
			"adaptiveFormats": []any{
				map[string]any{"itag": 133, "url": "https://rr1.googlevideo.com/videoplayback?itag=133", "mimeType": `video/mp4; codecs="avc1.4D400C"`,
					"width": 320, "height": 240, "fps": 15, "bitrate": 183848, "contentLength": "433081", "approxDurationMs": "18933",
					"indexRange": map[string]any{"start": "741", "end": "900"}, "lastModified": "1"},
				// A URL that needs a challenge solved: dropped.
				map[string]any{"itag": 134, "url": "https://rr1.googlevideo.com/videoplayback?itag=134&n=abc", "mimeType": `video/mp4; codecs="avc1.4D400C"`},
				// A host other than googlevideo.com: dropped.
				map[string]any{"itag": 135, "url": "https://evil.example/videoplayback", "mimeType": `video/mp4; codecs="avc1.4D400C"`},
				// Stable-volume audio: dropped.
				map[string]any{"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140&drc=1", "mimeType": `audio/mp4; codecs="mp4a.40.2"`, "isDrc": true},
				map[string]any{"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140", "mimeType": `audio/mp4; codecs="mp4a.40.2"`,
					"bitrate": 130171, "contentLength": "309288", "approxDurationMs": "19063", "audioChannels": 2, "audioSampleRate": "44100"},
			},
		}
	}
	return ans
}

func server(t *testing.T, answers ...map[string]any) (*Client, *atomic.Int32, *[]string) {
	t.Helper()
	var calls atomic.Int32
	var visitors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			fmt.Fprint(w, `{"responseContext":{"visitorData":"first"}}`)
			return
		}
		visitors = append(visitors, r.Header.Get("X-Goog-Visitor-Id"))
		n := int(calls.Add(1)) - 1
		json.NewEncoder(w).Encode(answers[min(n, len(answers)-1)])
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.BaseURL = srv.URL
	return c, &calls, &visitors
}

func TestFetchParses(t *testing.T) {
	c, _, _ := server(t, answer("OK", "", "first"))
	m, err := c.Fetch(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Me at the zoo" || m.Duration != 18933*time.Millisecond || m.Author != "jawed" {
		t.Errorf("media = %+v", m)
	}
	var ids []string
	for _, s := range m.Streams {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "18,133,140,140" {
		t.Fatalf("streams = %v", ids)
	}
	if s := m.Streams[0]; !s.HasVideo() || !s.HasAudio() || s.Fragmented {
		t.Errorf("muxed stream = %+v", s)
	}
	if s := m.Streams[1]; !s.Fragmented || s.Size != 433081 || s.Header.Get("User-Agent") == "" {
		t.Errorf("adaptive stream = %+v", s)
	}
	if !m.Streams[2].IsDrc || m.Streams[3].IsDrc {
		t.Errorf("DRC flags = [%v, %v], want [true, false]", m.Streams[2].IsDrc, m.Streams[3].IsDrc)
	}
}

// TestRefusalsStopWithoutRetry: a verification such as YouTube's bot check,
// a sign-in, or any refusal stops at once: the request is not repeated and
// no fallback is offered (PRD 6.1, review of Phase 1).
func TestRefusalsStopWithoutRetry(t *testing.T) {
	cases := []struct {
		status, reason string
		code           apperr.Code
	}{
		{"LOGIN_REQUIRED", "Sign in to confirm you're not a bot", apperr.SourceRefused},
		{"LOGIN_REQUIRED", "Sign in to confirm your age", apperr.Restricted},
		{"AGE_CHECK_REQUIRED", "", apperr.Restricted},
		{"UNPLAYABLE", "Video unavailable for this app", apperr.Unavailable},
		{"UNPLAYABLE", "This video is private", apperr.Restricted},
		{"ERROR", "Video unavailable", apperr.Unavailable},
	}
	for _, c := range cases {
		cl, calls, _ := server(t, answer(c.status, c.reason, "fresh"), answer("OK", "", "fresh"))
		_, err := cl.Fetch(context.Background(), id)
		if c.code == apperr.SourceRefused && apperr.RefusalOf(err) != apperr.VerifyHuman {
			t.Errorf("missing verification reason: %v", err)
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != c.code || ae.Fallback {
			t.Errorf("%s %q: %v (fallback %v), want %s without fallback", c.status, c.reason, err, ae != nil && ae.Fallback, c.code)
		}
		if calls.Load() != 1 {
			t.Errorf("%s %q: player asked %d times, want once", c.status, c.reason, calls.Load())
		}
	}
	// A status the client cannot interpret is a technical mismatch.
	cl, _, _ := server(t, answer("SOMETHING_NEW", "", "v"))
	var ae *apperr.Error
	if _, err := cl.Fetch(context.Background(), id); !errors.As(err, &ae) || !ae.Fallback {
		t.Errorf("unknown status: %v, want a fallback", err)
	}
}

func TestPlayerHTTPRefusal(t *testing.T) {
	for status, want := range map[int]struct {
		code     apperr.Code
		fallback bool
	}{
		403: {apperr.SourceRefused, false},
		401: {apperr.SourceRefused, false},
		429: {apperr.RateLimited, false},
		503: {apperr.Offline, false},
		400: {apperr.Internal, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/visitor_id") {
				fmt.Fprint(w, `{"responseContext":{"visitorData":"v"}}`)
				return
			}
			w.WriteHeader(status)
		}))
		c := New()
		c.BaseURL = srv.URL
		_, err := c.Fetch(context.Background(), id)
		expected := map[int]apperr.Refusal{401: apperr.Unauthorized, 403: apperr.Forbidden}
		if got := apperr.RefusalOf(err); got != expected[status] {
			t.Errorf("HTTP %d: refusal %d, want %d", status, got, expected[status])
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != want.code || ae.Fallback != want.fallback {
			t.Errorf("HTTP %d: %v, want %s fallback=%v", status, err, want.code, want.fallback)
		}
		srv.Close()
	}
}

// TestNetworkFailureRetried: a dropped connection is retried twice, after
// 2 and 8 seconds (PRD 8.2); a third failure is offline.
func TestNetworkFailureRetried(t *testing.T) {
	var drops atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if drops.Add(-1) >= 0 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			fmt.Fprint(w, `{"responseContext":{"visitorData":"v"}}`)
			return
		}
		json.NewEncoder(w).Encode(answer("OK", "", "v"))
	}))
	defer srv.Close()
	var waits []time.Duration
	newClient := func() *Client {
		c := New()
		c.BaseURL = srv.URL
		c.Sleep = func(ctx context.Context, d time.Duration) error { waits = append(waits, d); return nil }
		return c
	}
	drops.Store(2)
	if _, err := newClient().Fetch(context.Background(), id); err != nil {
		t.Fatalf("after two drops: %v", err)
	}
	if len(waits) != 2 || waits[0] != 2*time.Second || waits[1] != 8*time.Second {
		t.Fatalf("waits = %v", waits)
	}
	drops.Store(3)
	if _, err := newClient().Fetch(context.Background(), id); apperr.CodeOf(err) != apperr.Offline {
		t.Fatalf("after three drops: %v", err)
	}
}

func TestMediaAllowed(t *testing.T) {
	c := New()
	for raw, want := range map[string]bool{
		"https://rr3---sn-abc.googlevideo.com/videoplayback": true,
		"http://rr3---sn-abc.googlevideo.com/videoplayback":  false,
		"https://googlevideo.com.evil.example/x":             false,
		"https://rr3.googlevideo.com:8443/x":                 false,
	} {
		u, _ := url.Parse(raw)
		if got := c.mediaAllowed(u); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestRejectsMalformedID(t *testing.T) {
	if _, err := New().Fetch(context.Background(), "../../etc"); apperr.CodeOf(err) != apperr.InvalidLink {
		t.Fatal(err)
	}
}

func TestFallbackWhenAdaptiveHDDroppedLeaving360p(t *testing.T) {
	cases := []struct {
		name string
		hd   map[string]any
	}{
		{"n-param", map[string]any{
			"itag": 136, "url": "https://rr1.googlevideo.com/videoplayback?itag=136&n=challenge",
			"mimeType": `video/mp4; codecs="avc1.4D401F"`, "width": 1280, "height": 720,
		}},
		{"ciphered", map[string]any{
			"itag": 137, "signatureCipher": "s=abc&url=https://rr1.googlevideo.com/x",
			"mimeType": `video/mp4; codecs="avc1.640028"`, "width": 1920, "height": 1080,
		}},
		{"otf", map[string]any{
			"itag": 298, "url": "https://rr1.googlevideo.com/videoplayback?itag=298",
			"mimeType": `video/mp4; codecs="avc1.4D4020"`, "width": 1280, "height": 720,
			"type": "FORMAT_STREAM_TYPE_OTF",
		}},
		{"target-duration", map[string]any{
			"itag": 299, "url": "https://rr1.googlevideo.com/videoplayback?itag=299",
			"mimeType": `video/mp4; codecs="avc1.64002A"`, "width": 1920, "height": 1080,
			"targetDurationSec": 5,
		}},
		{"portrait-short-1080", map[string]any{
			"itag": 137, "url": "https://rr1.googlevideo.com/videoplayback?itag=137&n=xyz",
			"mimeType": `video/mp4; codecs="avc1.640028"`, "width": 1080, "height": 1920,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ans := map[string]any{
				"responseContext":   map[string]any{"visitorData": "v"},
				"playabilityStatus": map[string]any{"status": "OK"},
				"videoDetails":      map[string]any{"videoId": id, "title": "t", "lengthSeconds": "60"},
				"streamingData": map[string]any{
					"formats": []any{map[string]any{
						"itag": 18, "url": "https://rr1.googlevideo.com/videoplayback?itag=18",
						"mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
						"width":    640, "height": 360, "bitrate": 500000,
					}},
					"adaptiveFormats": []any{
						tc.hd,
						map[string]any{
							"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140",
							"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 128000,
						},
					},
				},
			}
			c, _, _ := server(t, ans)
			_, err := c.Fetch(context.Background(), id)
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Code != apperr.NoFormat || !ae.Fallback {
				t.Fatalf("%s: got %v, want NoFormat with Fallback=true", tc.name, err)
			}
		})
	}
}

func TestFallbackWhenAllStandaloneAACDroppedWithAdaptiveHD(t *testing.T) {
	ans := map[string]any{
		"responseContext":   map[string]any{"visitorData": "v"},
		"playabilityStatus": map[string]any{"status": "OK"},
		"videoDetails":      map[string]any{"videoId": id, "title": "t", "lengthSeconds": "60"},
		"streamingData": map[string]any{
			"formats": []any{map[string]any{
				"itag": 18, "url": "https://rr1.googlevideo.com/videoplayback?itag=18",
				"mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
				"width":    640, "height": 360, "bitrate": 500000,
			}},
			"adaptiveFormats": []any{
				map[string]any{
					"itag": 136, "url": "https://rr1.googlevideo.com/videoplayback?itag=136",
					"mimeType": `video/mp4; codecs="avc1.4D401F"`, "width": 1280, "height": 720, "bitrate": 1500000,
				},
				map[string]any{
					"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140&n=abc",
					"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 128000,
				},
			},
		},
	}
	c, _, _ := server(t, ans)
	_, err := c.Fetch(context.Background(), id)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.NoFormat || !ae.Fallback {
		t.Fatalf("got %v, want NoFormat with Fallback=true", err)
	}
}

func TestAudioOriginalStrictlyBeatsDefaultAndLoudnessParsed(t *testing.T) {
	ans := map[string]any{
		"responseContext":   map[string]any{"visitorData": "v"},
		"playabilityStatus": map[string]any{"status": "OK"},
		"videoDetails":      map[string]any{"videoId": id, "title": "t", "lengthSeconds": "60"},
		"playerConfig": map[string]any{
			"audioConfig": map[string]any{"loudnessDb": -2.5},
		},
		"streamingData": map[string]any{
			"adaptiveFormats": []any{
				map[string]any{
					"itag": 136, "url": "https://rr1.googlevideo.com/videoplayback?itag=136",
					"mimeType": `video/mp4; codecs="avc1.4D401F"`, "width": 1280, "height": 720, "bitrate": 1500000,
				},
				// Auto-dub marked default with higher bitrate.
				map[string]any{
					"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140&track=dub",
					"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 131000,
					"audioTrack": map[string]any{"id": "de-DE.0", "displayName": "German", "audioIsDefault": true},
				},
				// Explicit original track, NOT marked default, lower bitrate.
				map[string]any{
					"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140&track=orig",
					"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 128000, "loudnessDb": -1.2,
					"audioTrack": map[string]any{"id": "en-US.7", "displayName": "English original", "audioIsDefault": false},
				},
				// DRC copy of original track.
				map[string]any{
					"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140&track=orig-drc",
					"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 129000, "isDrc": true,
					"audioTrack": map[string]any{"id": "en-US.7", "displayName": "English original", "audioIsDefault": false},
				},
			},
		},
	}
	c, _, _ := server(t, ans)
	m, err := c.Fetch(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	// Verify flags on parsed streams.
	dub, orig, origDrc := m.Streams[1], m.Streams[2], m.Streams[3]
	if dub.AudioOriginal {
		t.Errorf("default track must not be AudioOriginal when explicit original exists: %+v", dub)
	}
	if !orig.AudioOriginal || orig.IsDrc || orig.LoudnessDB != -1.2 {
		t.Errorf("orig track = %+v", orig)
	}
	if dub.LoudnessDB != -2.5 {
		t.Errorf("playerConfig loudnessDb fallback = %v, want -2.5", dub.LoudnessDB)
	}
	if !origDrc.AudioOriginal || !origDrc.IsDrc {
		t.Errorf("orig DRC track = %+v", origDrc)
	}
	// The planner chooses the original track as mixed, not its DRC copy.
	a, ok := planner.Find(planner.Options(m), "a-m4a")
	if !ok || a.Streams[0].AudioTrack != "en-US.7" || a.Streams[0].IsDrc {
		t.Fatalf("planner picked %+v, want en-US.7 without DRC", a)
	}
}

func TestFallbackWhenOnlyVP9HDKeptAndH264HDDropped(t *testing.T) {
	ans := map[string]any{
		"responseContext":   map[string]any{"visitorData": "v"},
		"playabilityStatus": map[string]any{"status": "OK"},
		"videoDetails":      map[string]any{"videoId": id, "title": "t", "lengthSeconds": "60"},
		"streamingData": map[string]any{
			"formats": []any{map[string]any{
				"itag": 18, "url": "https://rr1.googlevideo.com/videoplayback?itag=18",
				"mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
				"width":    640, "height": 360, "bitrate": 500000,
			}},
			"adaptiveFormats": []any{
				// H.264 720p dropped by n-param challenge.
				map[string]any{
					"itag": 136, "url": "https://rr1.googlevideo.com/videoplayback?itag=136&n=challenge",
					"mimeType": `video/mp4; codecs="avc1.4D401F"`, "width": 1280, "height": 720, "bitrate": 1500000,
				},
				// VP9 720p is kept by youtube.go, but planner drops VP9 (videoRank == 0):
				// must NOT trick hasKeptAdaptiveHD into suppressing yt-dlp fallback!
				map[string]any{
					"itag": 247, "url": "https://rr1.googlevideo.com/videoplayback?itag=247",
					"mimeType": `video/webm; codecs="vp9"`, "width": 1280, "height": 720, "bitrate": 1400000,
				},
				map[string]any{
					"itag": 140, "url": "https://rr1.googlevideo.com/videoplayback?itag=140",
					"mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 128000,
				},
			},
		},
	}
	c, _, _ := server(t, ans)
	_, err := c.Fetch(context.Background(), id)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.NoFormat || !ae.Fallback {
		t.Fatalf("got %v, want NoFormat with Fallback=true when only VP9 HD survives", err)
	}
}

func TestTraceOutputHasNoURLs(t *testing.T) {
	t.Setenv("KEEPIN_TRACE", "1")
	origStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = origStderr }()

	c, _, _ := server(t, answer("OK", "", "first"))
	_, _ = c.Fetch(context.Background(), id)
	w.Close()
	var buf bytes.Buffer
	io.Copy(&buf, r)
	r.Close()
	out := buf.String()
	if !strings.Contains(out, "keepin-trace platform=youtube") {
		t.Fatalf("missing trace line: %q", out)
	}
	if strings.Contains(out, "http") || strings.Contains(out, "googlevideo") || strings.Contains(out, "first") || strings.Contains(out, id) {
		t.Fatalf("trace leaked URL, visitor token or video ID: %q", out)
	}
}

func TestResetVisitorAndLoginRequired(t *testing.T) {
	var visitorCalls atomic.Int32
	var status atomic.Value
	status.Store("LOGIN_REQUIRED")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			n := visitorCalls.Add(1)
			fmt.Fprintf(w, `{"responseContext":{"visitorData":"v-%d"}}`, n)
			return
		}
		st := status.Load().(string)
		ans := answer(st, "Sign in to confirm you're not a bot", "")
		json.NewEncoder(w).Encode(ans)
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL

	v1, err := c.VisitorData(context.Background())
	if err != nil || v1 != "v-1" {
		t.Fatalf("first VisitorData = %q, %v", v1, err)
	}
	// Cached visitorData is reused while valid.
	v1b, err := c.VisitorData(context.Background())
	if err != nil || v1b != "v-1" || visitorCalls.Load() != 1 {
		t.Fatalf("cached VisitorData = %q (%d calls), %v", v1b, visitorCalls.Load(), err)
	}
	// LOGIN_REQUIRED resets the cached visitorData for subsequent lookups.
	_, err = c.Fetch(context.Background(), id)
	if apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Fatalf("Fetch = %v, want VerifyHuman", err)
	}
	status.Store("OK")
	v2, err := c.VisitorData(context.Background())
	if err != nil || v2 != "v-2" || visitorCalls.Load() != 2 {
		t.Fatalf("after LOGIN_REQUIRED VisitorData = %q (%d calls), %v", v2, visitorCalls.Load(), err)
	}
	c.ResetVisitor()
	v3, err := c.VisitorData(context.Background())
	if err != nil || v3 != "v-3" || visitorCalls.Load() != 3 {
		t.Fatalf("after ResetVisitor VisitorData = %q (%d calls), %v", v3, visitorCalls.Load(), err)
	}
}

func TestNewTransportDialNetwork(t *testing.T) {
	for _, netName := range []string{"", "tcp4", "tcp6"} {
		tr := NewTransport(netName)
		if tr == nil {
			t.Fatalf("NewTransport(%q) returned nil", netName)
		}
		if (netName == "tcp4" || netName == "tcp6") && tr.DialContext == nil {
			t.Fatalf("NewTransport(%q) did not set DialContext", netName)
		}
	}
}

// TestNotAvailableAsksForTheFallback: videos made for children are "not
// available" to the client Keepin asks as, not to others.
func TestNotAvailableAsksForTheFallback(t *testing.T) {
	c, calls, _ := server(t, answer("UNPLAYABLE", "This video is not available", "v"))
	_, err := c.Fetch(context.Background(), id)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.Unavailable || !ae.Fallback || calls.Load() != 1 {
		t.Errorf("%v after %d requests", err, calls.Load())
	}
}
