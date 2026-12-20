package ytdlp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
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
	c := &cdn{}
	c.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.cookies = append(c.cookies, r.Header.Get("Cookie"))
		c.mu.Unlock()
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
	for _, want := range []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "-J", "--no-playlist", "-- https://www.tiktok.com/"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if strings.Contains(args, "--js-runtimes") {
		t.Error("a JavaScript runtime for TikTok")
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
	// The VP9 and HE-AACv2 tracks are not offered as MP4 or M4A.
	opts := planner.Options(m)
	for _, o := range opts {
		if strings.HasPrefix(o.VideoCodec, "vp09") || o.AudioCodec == "mp4a.40.29" {
			t.Errorf("offered %+v", o)
		}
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
	// Video formats despite the warning: no Deno asked for.
	r.json[page] = strings.Replace(noVideo, `"vcodec":"none","acodec":"mp4a.40.2","filesize":100}`,
		`"vcodec":"none","acodec":"mp4a.40.2","filesize":100},{"format_id":"18","url":"https://rr.googlevideo.com/v","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":1000}`, 1)
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatalf("with a video format: %v", err)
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
		`-o C:\job\.keepin-1\src0.mp4`, "--no-playlist", "--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "--no-part", "-- https://www.tiktok.com/@a/video/1"} {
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
