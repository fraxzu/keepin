package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/tool"
)

// fakeTools leases installed components by name.
type fakeTools struct{ installed map[components.Name]bool }

func (f fakeTools) Acquire(n components.Name) (*components.Lease, error) {
	if !f.installed[n] {
		return nil, apperr.NeedTool(string(n), "%s is not installed", n)
	}
	return &components.Lease{Exe: `C:\Keepin\bin\` + string(n) + `\` + string(n) + ".exe"}, nil
}

// fakeRunner answers yt-dlp runs with a JSON and stderr per page URL.
type fakeRunner struct {
	mu    sync.Mutex
	calls []tool.Command
	json  map[string]string
	err   map[string]string
	exit  map[string]int
	// seen, when set, sees each run's arguments as it runs.
	seen func(args []string)
}

func (r *fakeRunner) Run(ctx context.Context, c tool.Command) error {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
	page := c.Args[len(c.Args)-1]
	if r.seen != nil {
		r.seen(c.Args)
	}
	fmt.Fprint(c.Stdout, r.json[page])
	fmt.Fprint(c.Stderr, r.err[page])
	if code := r.exit[page]; code != 0 {
		return &tool.ExitError{Code: code}
	}
	return nil
}

// cdn serves generated MP4s for the probes, recording request headers.
type cdn struct {
	srv     *httptest.Server
	mu      sync.Mutex
	cookies []string
	// probes counts the requests per file.
	probes map[string]int
}

func newCDN(t *testing.T) *cdn {
	t.Helper()
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "av.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "v.mp4"), false, v); err != nil {
		t.Fatal(err)
	}
	fv := mp4test.Track{Video: true, Timescale: 12800, Samples: 50, Dur: 512, GOP: 25, PerFragment: 25, SampleSize: 300}
	if err := mp4test.WriteFragmented(filepath.Join(dir, "frag.mp4"), fv); err != nil {
		t.Fatal(err)
	}
	c := &cdn{probes: map[string]int{}}
	c.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.cookies = append(c.cookies, r.Header.Get("Cookie"))
		c.probes[filepath.Base(r.URL.Path)]++
		c.mu.Unlock()
		switch filepath.Base(r.URL.Path) {
		case "refused.mp4": // TikTok's media servers refuse other clients
			http.Error(w, "refused", http.StatusForbidden)
			return
		case "busy.mp4": // a passing failure: the server is busy
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, filepath.Base(r.URL.Path)))
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func client(r *fakeRunner, c *cdn, installed ...components.Name) *Client {
	in := map[components.Name]bool{}
	for _, n := range installed {
		in[n] = true
	}
	cl := &Client{Runner: r, Tools: fakeTools{in}}
	if c != nil {
		cl.HTTP = c.srv.Client()
	}
	return cl
}

func parse(t *testing.T, raw string) link.Link {
	t.Helper()
	l, err := link.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const tiktokJSON = `{"_type":"video","id":"7059698374567611694","extractor_key":"TikTok","title":"A clip",
"webpage_url":"https://www.tiktok.com/@someone/video/7059698374567611694","duration":6,
"thumbnails":[{"url":"https://p16.tiktokcdn.com/t.jpeg","width":720,"height":1280},{"url":"http://insecure/t.jpeg"}],
"formats":[
 {"format_id":"audio","url":"https://sf16-ies-music.tiktokcdn.com/song.mp3","protocol":"https","ext":"mp3","vcodec":"none","acodec":"mp3"},
 {"format_id":"music","url":"https://sf16-ies-music.tiktokcdn.com/song.m4a","protocol":"https","ext":"m4a","vcodec":"none","acodec":"aac"},
 {"format_id":"download","url":"https://v16-webapp-prime.tiktok.com/wm.mp4","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac","format_note":"watermarked","cookies":"ttwid=abc; Domain=.tiktok.com; Path=/; Secure"},
 {"format_id":"h264_540p_875617-0","url":"https://v16-webapp-prime.tiktok.com/a.mp4","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac","width":576,"height":1024,"filesize":658136,"tbr":875,
  "http_headers":{"User-Agent":"UA","Referer":"https://www.tiktok.com/"},
  "cookies":"ttwid=abc; Domain=.tiktok.com; Path=/; Secure; Expires=1; tt_csrf_token=xyz; Domain=.tiktok.com; Path=/; Secure; other=1; Domain=.example.com; Path=/"}
]}`

func TestTikTokKeepsTheVideosOwnSound(t *testing.T) {
	r := &fakeRunner{json: map[string]string{"https://www.tiktok.com/@someone/video/7059698374567611694": tiktokJSON}}
	m, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, "https://www.tiktok.com/@someone/video/7059698374567611694"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Streams) != 1 || m.Streams[0].ID != "h264_540p_875617-0" {
		var ids []string
		for _, s := range m.Streams {
			ids = append(ids, s.ID)
		}
		t.Fatalf("streams %v: the catalog song and the watermarked copy must go", ids)
	}
	s := m.Streams[0]
	if s.VideoCodec != "avc1" || s.AudioCodec != "mp4a.40.2" || s.Size != 658136 || s.Width != 576 {
		t.Errorf("stream = %+v", s)
	}
	if got := s.Header.Get("Cookie"); got != "ttwid=abc; tt_csrf_token=xyz" {
		t.Errorf("Cookie = %q", got)
	}
	if s.Header.Get("Referer") == "" || m.Route != Route || m.Platform != "tiktok" || len(m.Thumbnails) != 1 {
		t.Errorf("media = %+v", m)
	}
	// The planner offers the video and its own sound as M4A, extracted
	// from the video natively.
	opts := planner.Options(m)
	if len(opts) < 2 || opts[0].Class != 576 || !opts[0].Muxed {
		t.Fatalf("options = %+v", opts)
	}
	if a, ok := planner.Find(opts, "a-m4a"); !ok || a.Streams[0].ID != s.ID {
		t.Errorf("M4A from the video: %+v %v", a, ok)
	}
	// yt-dlp ran without configuration, plugins or a JavaScript runtime.
	args := strings.Join(r.calls[0].Args, " ")
	for _, want := range []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "--use-extractors (vm\\.)?tiktok.*", "-J", "--no-playlist", "-- https://www.tiktok.com/"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if strings.Contains(args, "--js-runtimes") {
		t.Error("a JavaScript runtime for TikTok")
	}
}

// The formats yt-dlp 2026.12.12 lists for a TikTok video whose HD is in
// H.265 only (26 December 2026).
func TestTikTokHDInH265(t *testing.T) {
	page := "https://www.tiktok.com/@someone/video/7059698374567611694"
	f := func(id, codec string, w, h, size int) string {
		return fmt.Sprintf(`{"format_id":"%s","url":"https://v16-webapp-prime.tiktok.com/%[1]s.mp4","protocol":"https","ext":"mp4","vcodec":"%s","acodec":"aac","width":%d,"height":%d,"filesize":%d}`, id, codec, w, h, size)
	}
	js := `{"_type":"video","id":"7059698374567611694","webpage_url":"` + page + `","duration":10,"formats":[` + strings.Join([]string{
		f("h264_540p_2240963-0", "h264", 576, 1024, 2953029), f("bytevc1_540p_916841-0", "h265", 576, 1024, 1202896),
		f("bytevc1_720p_1175403-0", "h265", 720, 1280, 1542130), f("bytevc2_1080p_900000-0", "h266", 1080, 1920, 1100000)}, ",") + `]}`
	m, err := client(&fakeRunner{json: map[string]string{page: js}}, nil, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	opts := planner.Options(m)
	if opts[0].ID != "v720-h265-muxed" || opts[1].ID != "v576-h264-muxed" || opts[2].Kind != planner.Audio {
		t.Fatalf("options %+v", opts)
	}
	if s := opts[0].Streams[0]; s.ID != "bytevc1_720p_1175403-0" || s.Fetcher != Route || s.Unverified || s.Size != 1542130 {
		t.Errorf("stream %+v", s)
	}
}

func TestProbesUnstatedFormats(t *testing.T) {
	c := newCDN(t)
	fb := fmt.Sprintf(`{"_type":"video","id":"1015","extractor_key":"Facebook","title":"News","duration":44.181,
"webpage_url":"https://www.facebook.com/cnn/videos/1015/",
"formats":[
 {"format_id":"1406a","url":"https://video.fbcdn.net/a.m4a","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.29","tbr":49},
 {"format_id":"sd","url":"%[1]s/av.mp4","protocol":"https","ext":"mp4","vcodec":null,"acodec":null},
 {"format_id":"hd","url":"%[1]s/v.mp4","protocol":"https","ext":"mp4"},
 {"format_id":"1740v","url":"https://video.fbcdn.net/v.mp4","protocol":"https","ext":"mp4","vcodec":"vp09.00.40.08","acodec":"none","width":1080,"height":1080},
 {"format_id":"hls-1","url":"https://video.fbcdn.net/x.m3u8","protocol":"m3u8_native","ext":"mp4","vcodec":"avc1.4d0020","acodec":"mp4a.40.2"}
]}`, c.srv.URL)
	page := "https://www.facebook.com/cnn/videos/1015/"
	r := &fakeRunner{json: map[string]string{page: fb}}
	m, err := client(r, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]int{}
	for i, s := range m.Streams {
		byID[s.ID] = i
	}
	if _, ok := byID["hls-1"]; ok {
		t.Error("an HLS manifest was offered")
	}
	sd, hd := m.Streams[byID["sd"]], m.Streams[byID["hd"]]
	if !strings.HasPrefix(sd.VideoCodec, "avc1.64") || sd.AudioCodec != "mp4a.40.2" || sd.Width == 0 || sd.Size == 0 || sd.Duration == 0 {
		t.Errorf("sd after probe = %+v", sd)
	}
	if !strings.HasPrefix(hd.VideoCodec, "avc1.") || hd.AudioCodec != "" {
		t.Errorf("hd after probe (silent file) = %+v", hd)
	}
	// VP9 is not offered in MP4; HE-AACv2 (mp4a.40.29, Facebook audio) is
	// supported by planner and kept when a size-only probe fails.
	opts := planner.Options(m)
	for _, o := range opts {
		if strings.HasPrefix(o.VideoCodec, "vp09") {
			t.Errorf("offered VP9 in MP4: %+v", o)
		}
	}
	if a, ok := planner.Find(opts, "a-m4a"); !ok || a.AudioCodec != "mp4a.40.29" {
		t.Errorf("expected HE-AACv2 a-m4a option to survive size-only probe failure, got %+v %v", a, ok)
	}
}

func TestPostOfSeveralVideos(t *testing.T) {
	page := "https://www.instagram.com/p/BQ0eAlwhDrw/"
	carousel := `{"_type":"playlist","id":"BQ0eAlwhDrw","webpage_url":"` + page + `","entries":[
 {"id":"1","formats":[{"format_id":"0","url":"https://x/1.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4d","acodec":"mp4a.40.2","width":640,"height":640,"filesize":10}]},
 {"id":"2","formats":[{"format_id":"0","url":"https://x/2.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4d","acodec":"mp4a.40.2","width":640,"height":640,"filesize":10}]}]}`
	r := &fakeRunner{json: map[string]string{page: carousel}}
	_, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if !apperr.Is(err, apperr.Unsupported) {
		t.Fatalf("carousel = %v", err)
	}
	// One video among photos is that video.
	single := strings.Replace(carousel, `"formats":[{"format_id":"0","url":"https://x/2.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4d","acodec":"mp4a.40.2","width":640,"height":640,"filesize":10}]`, `"formats":[]`, 1)
	r.json[page] = single
	if m, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); err != nil || m.ID != "1" {
		t.Fatalf("single video post = %+v %v", m, err)
	}
}

func TestRedirectMustStayOnThePlatform(t *testing.T) {
	page := "https://vm.tiktok.com/ZTR45GpSF/"
	away := strings.Replace(tiktokJSON, "https://www.tiktok.com/@someone/video/7059698374567611694", "https://evil.example/video", 1)
	r := &fakeRunner{json: map[string]string{page: away}}
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); !apperr.Is(err, apperr.Unsupported) {
		t.Fatalf("redirect away = %v", err)
	}
}

type answers map[string]*http.Response

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	resp := a[r.URL.String()]
	if resp == nil {
		return nil, errors.New("no answer")
	}
	resp.Request, resp.Body = r, http.NoBody
	return resp, nil
}

// yt-dlp gets the post an Instagram share link leads to, never the link
// itself, and nothing outside Instagram.
func TestInstagramShareLink(t *testing.T) {
	const share, post = "https://www.instagram.com/share/AbC12_-x", "https://www.instagram.com/reel/Chunk8-jurw/"
	to := func(code int, loc string) *http.Response {
		return &http.Response{StatusCode: code, Header: http.Header{"Location": {loc}}}
	}
	for name, c := range map[string]struct {
		answer *http.Response
		want   apperr.Code
	}{
		"post":     {to(302, post+"?igsh=abc"), ""},
		"relative": {to(302, "/reel/Chunk8-jurw/"), ""},
		"sign in":  {to(302, "/accounts/login/?next=x"), apperr.Restricted},
		"away":     {to(302, "https://evil.example/reel/Chunk8-jurw/"), apperr.Unsupported},
		"circle":   {to(302, share), apperr.Unavailable},
		"page":     {&http.Response{StatusCode: 200, Header: http.Header{}}, apperr.Unavailable},
		"refused":  {&http.Response{StatusCode: 403, Header: http.Header{}}, apperr.SourceRefused},
		"wait":     {&http.Response{StatusCode: 429, Header: http.Header{}}, apperr.RateLimited},
		"no net":   {nil, apperr.Offline},
	} {
		r := &fakeRunner{json: map[string]string{post: `{"_type":"video","id":"Chunk8-jurw","title":"Klip","webpage_url":"` + post + `","duration":6,
"formats":[{"format_id":"1","url":"https://x.fbcdn.net/a.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.64001f","acodec":"mp4a.40.2","width":720,"height":1280,"filesize":9}]}`}}
		cl := client(r, nil, components.YtDlp)
		cl.HTTP = &http.Client{Transport: answers{share: c.answer}}
		m, err := cl.Fetch(context.Background(), parse(t, share))
		if c.want != "" {
			if apperr.CodeOf(err) != c.want || len(r.calls) != 0 {
				t.Errorf("%s: %v, %d runs", name, err, len(r.calls))
			}
			continue
		}
		if err != nil || m.ID != "Chunk8-jurw" || m.PageURL != post || len(r.calls) != 1 {
			t.Errorf("%s: %+v %v", name, m, err)
		}
	}
}

func TestNeedsYtDlp(t *testing.T) {
	r := &fakeRunner{}
	_, err := client(r, nil).Fetch(context.Background(), parse(t, "https://x.com/a/status/1"))
	if apperr.ToolOf(err) != "yt-dlp" || len(r.calls) != 0 {
		t.Fatalf("err = %v, runs = %d", err, len(r.calls))
	}
}

// Deno is asked for only when the YouTube fallback reports that it needs a
// JavaScript runtime and nothing usable came back (PRD U09).
func TestDenoOnlyWhenTheFallbackNeedsIt(t *testing.T) {
	page := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	noVideo := `{"_type":"video","id":"dQw4w9WgXcQ","webpage_url":"` + page + `","duration":10,"formats":[
 {"format_id":"140","url":"https://rr.googlevideo.com/a","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","filesize":100}]}`
	warn := "WARNING: [youtube] No supported JavaScript runtime could be found. Only deno is enabled by default\n"
	r := &fakeRunner{json: map[string]string{page: noVideo}, err: map[string]string{page: warn}}
	_, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if apperr.ToolOf(err) != "deno" {
		t.Fatalf("want deno, got %v", err)
	}
	// 360p-only despite the JS warning: Deno must be requested.
	r.json[page] = strings.Replace(noVideo, `"vcodec":"none","acodec":"mp4a.40.2","filesize":100}`,
		`"vcodec":"none","acodec":"mp4a.40.2","filesize":100},{"format_id":"18","url":"https://rr.googlevideo.com/v","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":1000}`, 1)
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); apperr.ToolOf(err) != "deno" {
		t.Fatalf("with 360p-only and JS warning: want deno, got %v", err)
	}
	// HD only in a format Keepin does not save in MP4 (VP9 WebM), H.264
	// at 360p: Deno is still asked for (review of the owner's fixes).
	r.json[page] = strings.Replace(noVideo, `"vcodec":"none","acodec":"mp4a.40.2","filesize":100}`,
		`"vcodec":"none","acodec":"mp4a.40.2","filesize":100},{"format_id":"18","url":"https://rr.googlevideo.com/v","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":1000},{"format_id":"247","url":"https://rr.googlevideo.com/v247","protocol":"https","ext":"webm","vcodec":"vp9","acodec":"none","width":1280,"height":720,"filesize":5000}`, 1)
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); apperr.ToolOf(err) != "deno" {
		t.Fatalf("with VP9 720p and H.264 360p and JS warning: want deno, got %v", err)
	}
	// HD video (720p) despite the warning: no Deno asked for.
	r.json[page] = strings.Replace(noVideo, `"vcodec":"none","acodec":"mp4a.40.2","filesize":100}`,
		`"vcodec":"none","acodec":"mp4a.40.2","filesize":100},{"format_id":"136","url":"https://rr.googlevideo.com/v720","protocol":"https","ext":"mp4","vcodec":"avc1.4D401F","acodec":"none","width":1280,"height":720,"filesize":5000}`, 1)
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatalf("with a 720p video format: %v", err)
	}
	// With Deno installed, yt-dlp gets it as its only runtime.
	r.calls = nil
	r.json[page] = noVideo
	client(r, nil, components.YtDlp, components.Deno).Fetch(context.Background(), parse(t, page))
	args := strings.Join(r.calls[0].Args, " ")
	if !strings.Contains(args, `--no-js-runtimes --js-runtimes deno:C:\Keepin\bin\deno\deno.exe`) {
		t.Errorf("args = %s", args)
	}
	// Deno's cache is in the run's own temporary folder, not Keepin's data.
	if !slices.ContainsFunc(r.calls[0].Env, func(e string) bool {
		return strings.HasPrefix(e, "DENO_DIR="+filepath.Join(os.TempDir(), "keepin-ytdlp-"))
	}) {
		t.Errorf("env = %v", r.calls[0].Env)
	}
	// Other platforms never use Deno, installed or not.
	r.calls = nil
	tt := "https://www.tiktok.com/@someone/video/7059698374567611694"
	r.json[tt] = tiktokJSON
	client(r, nil, components.YtDlp, components.Deno).Fetch(context.Background(), parse(t, tt))
	if strings.Contains(strings.Join(r.calls[0].Args, " "), "deno") {
		t.Error("Deno used for TikTok")
	}
}

func TestErrorsMapToCodes(t *testing.T) {
	for line, want := range map[string]apperr.Code{
		"ERROR: [TikTok] 6748451240264420610: Your IP address is blocked from accessing this post":                                     apperr.SourceRefused,
		"ERROR: [facebook] 3676516585958356: No video found. Check if this post is accessible in your browser without being logged-in": apperr.Restricted,
		"ERROR: Unsupported URL: https://www.tiktok.com/?_r=1":                                                                         apperr.Unsupported,
		"ERROR: No suitable extractor found for URL https://example.com/login":                                                         apperr.NoVideo,
		"ERROR: [twitter] 643211948184596480: No video could be found in this tweet":                                                   apperr.Unavailable,
		"ERROR: [Instagram] Chunk8: Requested content is not available, rate-limit reached or login required":                          apperr.RateLimited,
		"ERROR: [youtube] x: Sign in to confirm you're not a bot":                                                                      apperr.SourceRefused,
		"ERROR: [twitter] 1: Unable to download webpage: HTTP Error 404: Not Found":                                                    apperr.Unavailable,
		"ERROR: [generic] Unable to download webpage: <urlopen error [Errno 11001] getaddrinfo failed>":                                apperr.Offline,
		"ERROR: [youtube] x: This video is private":                                                                                    apperr.Restricted,
		"ERROR: [youtube] x: something new":                                                                                            apperr.Internal,
	} {
		err := classify([]byte("WARNING: noise\n" + line + "\n"))
		if apperr.CodeOf(err) != want {
			t.Errorf("%q → %v, want %s", line, err, want)
		}
		if strings.Contains(err.Error(), "6748451240264420610") || strings.Contains(err.Error(), "https://") {
			t.Errorf("the diagnostic kept yt-dlp's raw line: %v", err)
		}
	}
	r := &fakeRunner{err: map[string]string{"https://x.com/a/status/1": "ERROR: [twitter] 1: Private video\n"}, exit: map[string]int{"https://x.com/a/status/1": 1}}
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, "https://x.com/a/status/1")); !apperr.Is(err, apperr.Restricted) {
		t.Errorf("run error = %v", err)
	}
}

func TestCookieHeader(t *testing.T) {
	s := "a=1; Domain=.tiktok.com; Path=/; Secure; Expires=9; b=2; Domain=www.tiktok.com; Path=/; c=3; Path=/; d=4; Domain=.evil.com"
	for host, want := range map[string]string{
		"v16-webapp.tiktok.com": "a=1",
		"www.tiktok.com":        "a=1; b=2",
		"tiktok.com":            "a=1",
		"nottiktok.com":         "",
		"tiktok.com.evil.com":   "d=4",
	} {
		if got := cookieHeader(s, host); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
}

// TestDownloadOneFormatAlone: yt-dlp transfers TikTok's chosen format by
// itself, never merging, fixing up or running FFmpeg (PRD 7.2).
func TestDownloadOneFormatAlone(t *testing.T) {
	r := &dlRunner{}
	c := client(&fakeRunner{}, nil, components.YtDlp)
	c.Runner = r
	var got [][2]int64
	err := c.Download(context.Background(), "https://www.tiktok.com/@a/video/1", "h264_540p-0", `C:\job\.keepin-1\src0.mp4`,
		func(done, total int64) { got = append(got, [2]int64{done, total}) })
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(r.args, " ")
	for _, want := range []string{"--fixup never", `--ffmpeg-location C:\job\.keepin-1\src0.mp4.no-ffmpeg`, "-f h264_540p-0",
		`-o C:\job\.keepin-1\src0.mp4`, "--no-playlist", "--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "--no-part", "--use-extractors (vm\\.)?tiktok.*", "-- https://www.tiktok.com/@a/video/1"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	for _, bad := range []string{"--merge-output-format", "--remux-video", "--recode-video", "-x", "--extract-audio", "--embed"} {
		if slices.Contains(r.args, bad) {
			t.Errorf("args hold %s", bad)
		}
	}
	if len(got) != 2 || got[1] != [2]int64{1000, 1000} || got[0] != [2]int64{400, 0} {
		t.Errorf("progress = %v", got)
	}
	r.stderr, r.code = "ERROR: [TikTok] 1: Requested format is not available. Use --list-formats\n", 1
	if err := c.Download(context.Background(), "https://www.tiktok.com/@a/video/1", "x", `C:\d\x.mp4`, nil); !apperr.Is(err, apperr.RestartNeeded) {
		t.Errorf("format gone: %v", err)
	}
	// The TikTok stream is marked for yt-dlp's transfer.
	tt := &fakeRunner{json: map[string]string{"https://www.tiktok.com/@someone/video/7059698374567611694": tiktokJSON}}
	m, _ := client(tt, nil, components.YtDlp).Fetch(context.Background(), parse(t, "https://www.tiktok.com/@someone/video/7059698374567611694"))
	if m.Streams[0].Fetcher != Route {
		t.Errorf("TikTok fetcher = %q", m.Streams[0].Fetcher)
	}
}

type dlRunner struct {
	args   []string
	stderr string
	code   int
}

func (r *dlRunner) Run(ctx context.Context, c tool.Command) error {
	r.args = c.Args
	fmt.Fprint(c.Stdout, "KEEPIN 400 NA 1000\r\nnoise\nKEEPIN 1000 1000 NA\n")
	fmt.Fprint(c.Stderr, r.stderr)
	if r.code != 0 {
		return &tool.ExitError{Code: r.code}
	}
	return nil
}

// Each run's caches live in a private folder outside Keepin's data, gone
// once the run ends; nothing of yt-dlp or Deno stays in the profile
// (Codex review RC2-02).
func TestRunCachesAreTemporary(t *testing.T) {
	root := t.TempDir()
	page := "https://www.tiktok.com/@a/video/7059698374567611694"
	var cacheArg string
	r := &fakeRunner{json: map[string]string{page: `{"_type":"video","id":"7059698374567611694","webpage_url":"` + page + `","duration":6,"formats":[]}`}}
	r.seen = func(args []string) {
		if i := slices.Index(args, "--cache-dir"); i >= 0 {
			cacheArg = args[i+1]
			os.MkdirAll(cacheArg, 0o755)
			os.WriteFile(filepath.Join(cacheArg, "player.json"), []byte("{}"), 0o644)
		}
	}
	cl := client(r, nil, components.YtDlp)
	cl.TempRoot = root
	cl.Fetch(context.Background(), parse(t, page))
	if cacheArg == "" || !strings.HasPrefix(cacheArg, root) {
		t.Fatalf("cache dir %q not under the temporary root", cacheArg)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("the run's folder stayed: %v", entries)
	}
}

// Without a private folder for the run there is no run: Deno would
// otherwise keep its cache in a folder of its own choosing.
func TestNoRunWithoutItsTemporaryFolder(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "file")
	os.WriteFile(notAFolder, []byte("x"), 0o644)
	page := "https://www.tiktok.com/@a/video/7059698374567611694"
	ran := false
	r := &fakeRunner{json: map[string]string{page: `{"_type":"video","id":"7059698374567611694","webpage_url":"` + page + `","duration":6,"formats":[]}`}}
	r.seen = func([]string) { ran = true }
	cl := client(r, nil, components.YtDlp)
	cl.TempRoot = notAFolder
	if _, err := cl.Fetch(context.Background(), parse(t, page)); err == nil || ran {
		t.Fatalf("ran without its temporary folder: ran=%v err=%v", ran, err)
	}
}

func TestKeepsFragmentedMP4FromProbe(t *testing.T) {
	c := newCDN(t)
	page := "https://www.youtube.com/watch?v=V3BwDnShUCk"
	js := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":2,
"formats":[
 {"format_id":"136","url":"%s/frag.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4D401F","acodec":"none","width":1280,"height":720},
 {"format_id":"140","url":"https://rr1.googlevideo.com/a","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","abr":128,"filesize":32000}
]}`, page, c.srv.URL)
	r := &fakeRunner{json: map[string]string{page: js}}
	m, err := client(r, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	var got136 bool
	for _, s := range m.Streams {
		if s.ID == "136" {
			got136 = true
			if !s.Fragmented || s.Size == 0 || !strings.HasPrefix(s.VideoCodec, "avc1.") {
				t.Errorf("fragmented 136 = %+v", s)
			}
		}
	}
	if !got136 {
		t.Fatalf("fragmented MP4 136 was dropped; streams = %+v", m.Streams)
	}
}

func TestDoesNotDropOverflowFormatsWithSufficientMeta(t *testing.T) {
	c := newCDN(t)
	page := "https://www.youtube.com/watch?v=V3BwDnShUCk"
	var formats []string
	// 12 formats all missing filesize (so all enter probeAll, exceeding maxProbes=8),
	// with known codecs and dimensions. The 4 lowest-res overflow formats must NOT
	// be dropped even though they are not probed.
	for i := 0; i < 10; i++ {
		h := 144 + i*100
		w := h * 16 / 9
		formats = append(formats, fmt.Sprintf(
			`{"format_id":"v%d","url":"%s/frag.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4D401F","acodec":"none","width":%d,"height":%d,"tbr":%d}`,
			i, c.srv.URL, w, h, 300+i*100,
		))
	}
	formats = append(formats,
		fmt.Sprintf(`{"format_id":"140-0","url":"%s/frag.mp4","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"German, auto-dubbed","abr":130,"language_preference":-10}`, c.srv.URL),
		fmt.Sprintf(`{"format_id":"140-7","url":"%s/frag.mp4","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"English (original)","abr":128,"language_preference":10}`, c.srv.URL),
	)
	js := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":87,"formats":[%s]}`, page, strings.Join(formats, ","))
	m, err := client(&fakeRunner{json: map[string]string{page: js}}, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Streams) != 12 {
		t.Fatalf("got %d streams, want all 12 kept", len(m.Streams))
	}
	// Verify the 2 audio tracks + 6 highest-res videos (v4..v9) were prioritized and probed,
	// while the 4 lowest-res videos (v0..v3) stayed unprobed (Size==0) yet kept.
	byID := map[string]int{}
	for i, s := range m.Streams {
		byID[s.ID] = i
	}
	for _, id := range []string{"140-7", "140-0", "v9", "v8", "v7", "v6", "v5", "v4"} {
		if m.Streams[byID[id]].Size == 0 {
			t.Errorf("expected prioritized format %s to be probed (Size>0), got Size=0", id)
		}
	}
	for _, id := range []string{"v0", "v1", "v2", "v3"} {
		if m.Streams[byID[id]].Size != 0 {
			t.Errorf("expected overflow format %s to skip probe (Size==0), got Size=%d", id, m.Streams[byID[id]].Size)
		}
	}
}

// Regression test for Bug 2: prefer the original stereo track over
// auto-dubbed, 5.1 surround (258), and its DRC copy.
func TestAudioSelectionPrefersOriginalStereoNotDrc(t *testing.T) {
	page := "https://www.youtube.com/watch?v=V3BwDnShUCk"
	js := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":87.58,
"formats":[
 {"format_id":"298","url":"https://rr1.googlevideo.com/298","protocol":"https","ext":"mp4","vcodec":"avc1.4D4020","acodec":"none","width":1280,"height":720,"fps":60,"filesize":10000000},
 {"format_id":"140-0","url":"https://rr1.googlevideo.com/140-0","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"German, auto-dubbed","abr":129.8,"tbr":135,"audio_channels":2,"language_preference":-10,"filesize":1420886},
 {"format_id":"258","url":"https://rr1.googlevideo.com/258","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"English (original)","abr":384,"audio_channels":6,"language_preference":10,"filesize":4200000},
 {"format_id":"140-7-drc","url":"https://rr1.googlevideo.com/140-7-drc","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"English (original), DRC","abr":129.7,"audio_channels":2,"language_preference":10,"filesize":1419900},
 {"format_id":"140-7","url":"https://rr1.googlevideo.com/140-7","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"English (original)","abr":129.6,"tbr":110,"audio_channels":2,"language_preference":10,"filesize":1419384}
]}`, page)
	r := &fakeRunner{json: map[string]string{page: js}}
	m, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]int{}
	for i, s := range m.Streams {
		byID[s.ID] = i
	}
	dub := m.Streams[byID["140-0"]]
	surround := m.Streams[byID["258"]]
	drc := m.Streams[byID["140-7-drc"]]
	orig := m.Streams[byID["140-7"]]
	if dub.AudioOriginal || !dub.AudioDubbed {
		t.Errorf("140-0 dub flags = %+v", dub)
	}
	if surround.AudioChannels != 6 {
		t.Errorf("258 AudioChannels = %d, want 6", surround.AudioChannels)
	}
	if !drc.AudioOriginal || !drc.IsDrc || drc.AudioChannels != 2 {
		t.Errorf("140-7-drc flags = %+v", drc)
	}
	if !orig.AudioOriginal || orig.AudioDubbed || orig.IsDrc || orig.Bitrate != 129600 || orig.AudioLanguagePref != 10 {
		t.Errorf("140-7 orig = %+v (want abr=129600, orig=true, drc=false, langPref=10)", orig)
	}
	a, ok := planner.Find(planner.Options(m), "a-m4a")
	if !ok || a.Streams[0].ID != "140-7" {
		t.Fatalf("planner chose %+v, want 140-7 (original stereo over 5.1/dub/DRC)", a)
	}

	// When no track is labeled "original", neutral must still beat auto-dubbed
	// even when auto-dubbed has a higher bitrate.
	noOrig := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":87.58,
"formats":[
 {"format_id":"140-0","url":"https://rr1.googlevideo.com/140-0","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"auto-dubbed","abr":130,"filesize":1420886},
 {"format_id":"140-7","url":"https://rr1.googlevideo.com/140-7","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","format_note":"medium","abr":128,"filesize":1419384}
]}`, page)
	r.json[page] = noOrig
	m2, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	a2, ok := planner.Find(planner.Options(m2), "a-m4a")
	if !ok || a2.Streams[0].ID != "140-7" {
		t.Fatalf("no-original case: planner chose %+v, want neutral 140-7", a2)
	}
}

func TestFailedSizeProbeKeepsStreamWithSufficientMeta(t *testing.T) {
	c := newCDN(t)
	page := "https://www.youtube.com/watch?v=V3BwDnShUCk"
	// 136 has complete codec + dimensions + filesize_approx, but missing exact filesize.
	// Its probe URL answers 503, a passing failure, twice (tried once more):
	// it MUST be kept, marked unverified (not dropped to 360p), while a format
	// with missing codec MUST be dropped.
	js := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":80,
"formats":[
 {"format_id":"136","url":"%s/busy.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4D401F","acodec":"none","width":1280,"height":720,"filesize_approx":10000000},
 {"format_id":"bad","url":"%s/missing.mp4","protocol":"https","ext":"mp4","vcodec":"","acodec":"","width":1280,"height":720},
 {"format_id":"18","url":"https://rr1.googlevideo.com/18","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":3000000},
 {"format_id":"140","url":"https://rr1.googlevideo.com/140","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","abr":128,"filesize":1280000}
]}`, page, c.srv.URL, c.srv.URL)
	m, err := client(&fakeRunner{json: map[string]string{page: js}}, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	var got136, gotBad bool
	for _, s := range m.Streams {
		if s.ID == "136" {
			got136 = true
			if s.Size != 0 || s.Bitrate != 1_000_000 || !s.Unverified {
				t.Errorf("136 after failed size probe = %+v (want Size=0, Bitrate=1000000 from filesize_approx)", s)
			}
		}
		if s.ID == "bad" {
			gotBad = true
		}
	}
	if !got136 {
		t.Fatalf("720p stream 136 was dropped when size-only probe failed; streams = %+v", m.Streams)
	}
	if gotBad {
		t.Fatalf("stream with unknown codecs should be dropped when probe fails")
	}
	got, err := planner.Choose(planner.Options(m), planner.Up720)
	if err != nil || got.ID != "v720-h264" {
		t.Fatalf("Choose(Up720) = %+v, %v; want v720-h264", got, err)
	}
}

// A probe failing for good (the file is gone, 404) is not tried again and
// its stream goes, so a valid alternative is chosen; a passing failure
// (503) is tried once more (owner, 2026-12-20).
func TestProbeFailuresDefiniteOrPassing(t *testing.T) {
	old := probeRetryWait
	probeRetryWait = 10 * time.Millisecond
	defer func() { probeRetryWait = old }()
	c := newCDN(t)
	page := "https://www.youtube.com/watch?v=V3BwDnShUCk"
	js := fmt.Sprintf(`{"_type":"video","id":"V3BwDnShUCk","webpage_url":"%s","duration":80,
"formats":[
 {"format_id":"137","url":"%s/missing.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.640028","acodec":"none","width":1920,"height":1080,"filesize_approx":20000000},
 {"format_id":"136","url":"%s/busy.mp4","protocol":"https","ext":"mp4","vcodec":"avc1.4D401F","acodec":"none","width":1280,"height":720,"filesize_approx":10000000},
 {"format_id":"140","url":"https://rr1.googlevideo.com/140","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","abr":128,"filesize":1280000}
]}`, page, c.srv.URL, c.srv.URL)
	m, err := client(&fakeRunner{json: map[string]string{page: js}}, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]platform.Stream{}
	for _, s := range m.Streams {
		ids[s.ID] = s
	}
	if _, ok := ids["137"]; ok {
		t.Error("a stream whose file is gone (404) was kept")
	}
	if s, ok := ids["136"]; !ok || !s.Unverified {
		t.Errorf("136 after a passing failure = %+v, %v; want kept, unverified", s, ok)
	}
	c.mu.Lock()
	missing, busy := c.probes["missing.mp4"], c.probes["busy.mp4"]
	c.mu.Unlock()
	if busy < 2 {
		t.Errorf("busy.mp4 probed %d times, want a second try", busy)
	}
	if missing != 1 {
		t.Errorf("missing.mp4 probed %d times, want once", missing)
	}
	// The planner offers it with an estimated size, never as read.
	for _, o := range planner.Options(m) {
		if o.Class == 720 && !o.SizeEstimated {
			t.Errorf("720p from an unverified stream is not marked estimated: %+v", o)
		}
	}
}

// A stream only yt-dlp's own client may fetch (TikTok) is refused to
// Keepin's probe by design: kept on yt-dlp's metadata, unverified; and when
// every probe of other streams is refused (403), the source refused
// Keepin, which is not a missing format (review of the owner's fixes).
func TestProbeRefusalsFetcherAndSource(t *testing.T) {
	old := probeRetryWait
	probeRetryWait = time.Millisecond
	defer func() { probeRetryWait = old }()
	c := newCDN(t)
	tt := "https://www.tiktok.com/@a/video/7059698374567611694"
	js := fmt.Sprintf(`{"_type":"video","id":"7059698374567611694","webpage_url":"%s","duration":6,
"formats":[{"format_id":"play","url":"%s/refused.mp4","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac","width":576,"height":1024}]}`, tt, c.srv.URL)
	m, err := client(&fakeRunner{json: map[string]string{tt: js}}, c, components.YtDlp).Fetch(context.Background(), parse(t, tt))
	if err != nil {
		t.Fatalf("TikTok play format: %v", err)
	}
	if len(m.Streams) != 1 || !m.Streams[0].Unverified {
		t.Fatalf("streams = %+v, want the play format kept, unverified", m.Streams)
	}
	page := "https://www.instagram.com/reel/Cabcdefghij/"
	js2 := fmt.Sprintf(`{"_type":"video","id":"Cabcdefghij","webpage_url":"%s","duration":6,
"formats":[{"format_id":"v","url":"%s/refused.mp4","protocol":"https","ext":"mp4","vcodec":"","acodec":""}]}`, page, c.srv.URL)
	if _, err := client(&fakeRunner{json: map[string]string{page: js2}}, c, components.YtDlp).Fetch(context.Background(), parse(t, page)); apperr.CodeOf(err) != apperr.SourceRefused {
		t.Fatalf("every probe refused: %v, want source_refused", err)
	}
}

func TestJSRuntimesPOTCookiesAndIPFamilies(t *testing.T) {
	page := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	goodJSON := `{"_type":"video","id":"dQw4w9WgXcQ","webpage_url":"` + page + `","duration":10,"formats":[` +
		`{"format_id":"18","url":"https://rr.googlevideo.com/v","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":1000}]}`

	// Explicit JSRuntimes overrides Deno auto-acquire and skips NeedTool("deno").
	r := &fakeRunner{
		json: map[string]string{page: goodJSON},
		err:  map[string]string{page: "WARNING: [youtube] No supported JavaScript runtime could be found\n"},
	}
	cl := client(r, nil, components.YtDlp)
	cl.JSRuntimes = []string{"quickjs:/data/libqjs.so"}
	cl.YouTubeClients = "mweb,web_safari,web_embedded,visionos"
	cl.CookiesFile = "/data/cookies.txt"
	cl.POTProvider = func(ctx context.Context, videoID string) (string, error) {
		if videoID != "dQw4w9WgXcQ" {
			t.Errorf("videoID = %q", videoID)
		}
		return "video_token-12", nil // as the WebView gives it, without padding
	}
	if _, err := cl.Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatalf("Fetch with JSRuntimes/POT/Cookies: %v", err)
	}
	args := r.calls[0].Args
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--no-js-runtimes --js-runtimes quickjs:/data/libqjs.so") {
		t.Errorf("missing quickjs runtime in args: %v", args)
	}
	if !strings.Contains(joined, "--cookies /data/cookies.txt") {
		t.Errorf("missing cookies flag in args: %v", args)
	}
	eaIdx := slices.Index(args, "--extractor-args")
	if eaIdx < 0 || eaIdx+1 >= len(args) {
		t.Fatalf("missing --extractor-args in %v", args)
	}
	wantEA := "youtube:player_client=mweb,web_safari,web_embedded,visionos;" +
		"po_token=mweb.gvs+T,web.gvs+T,web_safari.gvs+T,web_embedded.gvs+T," +
		"mweb.player+T,web.player+T,web_safari.player+T,web_embedded.player+T"
	wantEA = strings.ReplaceAll(wantEA, "+T", "+video_token-12==")
	if args[eaIdx+1] != wantEA {
		t.Errorf("--extractor-args = %q, want %q", args[eaIdx+1], wantEA)
	}

	// POTProvider errors degrade gracefully (yt-dlp still runs without po_token).
	r.calls = nil
	cl.POTProvider = func(context.Context, string) (string, error) {
		return "", errors.New("dns blocked")
	}
	if _, err := cl.Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatalf("POTProvider failure should degrade gracefully: %v", err)
	}
	eaIdx = slices.Index(r.calls[0].Args, "--extractor-args")
	if eaIdx < 0 || r.calls[0].Args[eaIdx+1] != "youtube:player_client=mweb,web_safari,web_embedded,visionos" {
		t.Errorf("unexpected --extractor-args on POT error: %v", r.calls[0].Args)
	}

	// RetryIPFamilies tries default -> -4 -> -6 and tags winning streams with DialNetwork.
	var attempts [][]string
	ipRun := &seqRunner{fn: func(c tool.Command) error {
		attempts = append(attempts, c.Args)
		switch len(attempts) {
		case 1:
			fmt.Fprint(c.Stderr, "ERROR: [youtube] dQw4w9WgXcQ: Sign in to confirm you're not a bot\n")
			return &tool.ExitError{Code: 1}
		case 2:
			fmt.Fprint(c.Stderr, "ERROR: [youtube] Unable to download webpage: timed out\n")
			return &tool.ExitError{Code: 1}
		default:
			fmt.Fprint(c.Stdout, goodJSON)
			return nil
		}
	}}
	cl2 := client(&fakeRunner{}, nil, components.YtDlp)
	cl2.Runner = ipRun
	cl2.RetryIPFamilies = true
	m, err := cl2.Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatalf("RetryIPFamilies failed: %v", err)
	}
	if len(attempts) != 3 || slices.Contains(attempts[0], "-4") || slices.Contains(attempts[0], "-6") ||
		!slices.Contains(attempts[1], "-4") || !slices.Contains(attempts[2], "-6") {
		t.Fatalf("unexpected IP family attempts: %v", attempts)
	}
	if len(m.Streams) == 0 || m.Streams[0].DialNetwork != "tcp6" {
		t.Fatalf("DialNetwork = %q, want tcp6", m.Streams[0].DialNetwork)
	}

	// VerifyHuman refusal is preserved by classify().
	botErr := classify([]byte("ERROR: [youtube] x: Sign in to confirm you're not a bot\n"))
	if apperr.RefusalOf(botErr) != apperr.VerifyHuman {
		t.Fatalf("classify bot error Refusal = %v, want VerifyHuman", apperr.RefusalOf(botErr))
	}
}

// Without a JavaScript runtime only a client that YouTube asks to verify is
// left: Deno, with which another may answer, is asked for then.
func TestVerificationAsksForDeno(t *testing.T) {
	page := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	refused := "ERROR: [youtube] dQw4w9WgXcQ: Sign in to confirm you're not a bot\n"
	noJS := "WARNING: [youtube] No supported JavaScript runtime could be found. Only deno is enabled by default\n"
	r := &fakeRunner{err: map[string]string{page: noJS + refused}, exit: map[string]int{page: 1}}
	clients := func() string {
		args := r.calls[len(r.calls)-1].Args
		if i := slices.Index(args, "--extractor-args"); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	cl := client(r, nil, components.YtDlp)
	cl.RetryIPFamilies = true
	if _, err := cl.Fetch(context.Background(), parse(t, page)); apperr.ToolOf(err) != string(components.Deno) {
		t.Errorf("without Deno: %v", err)
	}
	if len(r.calls) != 1 || clients() != "" {
		t.Errorf("without Deno: %d runs, clients %q", len(r.calls), clients())
	}
	cl = client(r, nil, components.YtDlp, components.Deno)
	r.err[page] = refused
	if _, err := cl.Fetch(context.Background(), parse(t, page)); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Errorf("with Deno: %v", err)
	}
	if clients() != "youtube:player_client=default,web_embedded" {
		t.Errorf("with Deno: clients %q", clients())
	}
}

type seqRunner struct {
	fn func(tool.Command) error
}

func (s *seqRunner) Run(_ context.Context, c tool.Command) error { return s.fn(c) }
