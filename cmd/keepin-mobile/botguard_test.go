package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
)

// encodeCreateBlob scrambles a challenge as Google sends it.
func encodeCreateBlob(challenge any) string {
	b, _ := json.Marshal(challenge)
	for i := range b {
		b[i] = byte((int(b[i]) - 97 + 256) & 0xff)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// The answer comes in base64's standard alphabet: read as the URL one only,
// no token was ever made, and yt-dlp ran without.
func TestCreateBlobAlphabets(t *testing.T) {
	want := `["ÿþ???>>>"]`
	raw := []byte(want)
	for i := range raw {
		raw[i] -= 97
	}
	raw = append(raw, 0xff-97+1, 0xfb, 0xff, 0xbf) // "+" and "/" for certain
	std := base64.StdEncoding.EncodeToString(raw)
	if !strings.Contains(std, "+") || !strings.Contains(std, "/") {
		t.Fatalf("%q has neither + nor /", std)
	}
	for _, enc := range []string{std, strings.TrimRight(std, "="), base64.URLEncoding.EncodeToString(raw)} {
		if got, err := decodeCreateBlob(enc); err != nil || !strings.HasPrefix(string(got), want) {
			t.Errorf("%q: %q, %v", enc, got, err)
		}
	}
}

func TestExtractVisitorID(t *testing.T) {
	// Protobuf field 1 (0x0a, len 11 = 0x0b) + 11-char visitor ID.
	raw := append([]byte{0x0a, 0x0b}, []byte("AbCdEfGhIjK")...)
	vd := base64.RawURLEncoding.EncodeToString(raw) + "%3D%3D"
	if got := extractVisitorID(vd); got != "AbCdEfGhIjK" {
		t.Fatalf("extractVisitorID(%q) = %q, want AbCdEfGhIjK", vd, got)
	}
	if got := extractVisitorID("short"); got != "short" {
		t.Fatalf("extractVisitorID fallback = %q", got)
	}
}

func TestBotGuardMintsAndCachesIntegrityToken(t *testing.T) {
	var visitors, creates, genITs, snapshots, mints atomic.Int32
	rawVD := base64.RawURLEncoding.EncodeToString(append([]byte{0x0a, 0x0b}, []byte("Vis12345678")...))
	blob := encodeCreateBlob([]any{
		"msg-1",
		[]any{[]any{nil, "var W=function(){};"}},
		nil,
		"hash-1",
		"prog-1",
		"bgGlobal",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != bgUserAgent || r.Header.Get("Cookie") != "" ||
			strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("x-goog-api-key") != bgAPIKey {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/youtubei/v1/visitor_id":
			visitors.Add(1)
			var body struct {
				Context struct {
					Client struct{ ClientName, ClientVersion string }
				}
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if c := body.Context.Client; c.ClientName != "WEB" || c.ClientVersion != bgWebVersion {
				t.Errorf("visitor asked as %+v", c)
			}
			h := r.Header
			if r.Method != http.MethodPost || r.URL.RawQuery != "prettyPrint=false" || h.Get("X-YouTube-Client-Name") != "1" ||
				h.Get("X-YouTube-Client-Version") != bgWebVersion || h.Get("Origin") != bgBaseURL || h.Get("x-goog-api-key") != "" {
				t.Errorf("visitor asked with %s %s %v", r.Method, r.URL, h)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"responseContext": map[string]any{"visitorData": rawVD}})
		case "/api/jnn/v1/Create":
			creates.Add(1)
			_ = json.NewEncoder(w).Encode([]any{nil, blob})
		case "/api/jnn/v1/GenerateIT":
			genITs.Add(1)
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "snap-resp") {
				t.Fatalf("GenerateIT body = %s", body)
			}
			_ = json.NewEncoder(w).Encode([]any{"it-token-1", 3600, 300, "fallback"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	bg := &botGuard{
		http:    srv.Client(),
		baseURL: srv.URL,
		snapshot: func(_ context.Context, interp, prog, global string) (string, error) {
			snapshots.Add(1)
			if interp != "var W=function(){};" || prog != "prog-1" || global != "bgGlobal" {
				t.Fatalf("unexpected snapshot args: %q %q %q", interp, prog, global)
			}
			return "snap-resp", nil
		},
		mint: func(_ context.Context, it, binding string) (string, error) {
			mints.Add(1)
			if it != "it-token-1" {
				t.Errorf("minted with %q", it)
			}
			return "pot-" + binding, nil
		},
		now: time.Now,
	}

	res1, err := bg.pot(context.Background(), "aaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if res1.VisitorData != rawVD || res1.StreamingPOT != "pot-Vis12345678" || res1.PlayerPOT != "pot-aaaaaaaaaaa" {
		t.Fatalf("res1 = %+v", res1)
	}
	res2, err := bg.pot(context.Background(), "bbbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	if res2.StreamingPOT != "pot-Vis12345678" || res2.PlayerPOT != "pot-bbbbbbbbbbb" {
		t.Fatalf("res2 = %+v", res2)
	}
	if visitors.Load() != 1 || res2.VisitorData != rawVD {
		t.Fatalf("%d visitors, second %+v", visitors.Load(), res2)
	}
	if creates.Load() != 1 || genITs.Load() != 1 || snapshots.Load() != 1 || mints.Load() != 4 {
		t.Fatalf("counts creates=%d genITs=%d snapshots=%d mints=%d", creates.Load(), genITs.Load(), snapshots.Load(), mints.Load())
	}
}

func TestBotGuardRefreshesOnMintError(t *testing.T) {
	var snapshots, mintCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/visitor_id":
			io.WriteString(w, `{"responseContext":{"visitorData":"raw-vd"}}`)
		case "/api/jnn/v1/Create":
			_ = json.NewEncoder(w).Encode([]any{[]any{"m", []any{"js"}, nil, "h", "p", "g"}})
		case "/api/jnn/v1/GenerateIT":
			_ = json.NewEncoder(w).Encode([]any{"it-fresh", 3600})
		}
	}))
	defer srv.Close()

	bg := &botGuard{
		http:    srv.Client(),
		baseURL: srv.URL,
		snapshot: func(context.Context, string, string, string) (string, error) {
			snapshots.Add(1)
			return "snap", nil
		},
		mint: func(_ context.Context, it, binding string) (string, error) {
			if mintCalls.Add(1) == 1 {
				return "", errors.New("webview evicted")
			}
			return it + ":" + binding, nil
		},
		cached: bgSession{token: "it-stale", visitor: "stale-vd", until: time.Now().Add(time.Hour)},
		now:    time.Now,
	}

	res, err := bg.pot(context.Background(), "ccccccccccc")
	if err != nil {
		t.Fatal(err)
	}
	if snapshots.Load() != 1 || res.StreamingPOT != "it-fresh:raw-vd" || res.PlayerPOT != "it-fresh:ccccccccccc" {
		t.Fatalf("unexpected refresh result: %+v snapshots=%d", res, snapshots.Load())
	}
}

// numberedGuard numbers each visitor and integrity token it is served.
func numberedGuard(t *testing.T) (*botGuard, *atomic.Int32) {
	t.Helper()
	var visitors, tokens atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/visitor_id":
			fmt.Fprintf(w, `{"responseContext":{"visitorData":"vd-%d"}}`, visitors.Add(1))
		case "/api/jnn/v1/Create":
			_ = json.NewEncoder(w).Encode([]any{[]any{"m", []any{"js"}, nil, "h", "p", "g"}})
		case "/api/jnn/v1/GenerateIT":
			_ = json.NewEncoder(w).Encode([]any{fmt.Sprintf("it-%d", tokens.Add(1)), 3600})
		}
	}))
	t.Cleanup(srv.Close)
	return &botGuard{
		http:     srv.Client(),
		baseURL:  srv.URL,
		snapshot: func(context.Context, string, string, string) (string, error) { return "snap", nil },
		mint:     func(_ context.Context, it, binding string) (string, error) { return it + ":" + binding, nil },
	}, &visitors
}

func TestBotGuardVisitorLastsAsLongAsTheToken(t *testing.T) {
	bg, _ := numberedGuard(t)
	now := time.Now()
	bg.now = func() time.Time { return now }
	for _, step := range []struct {
		later time.Duration
		want  string
	}{{0, "it-1:vd-1"}, {49 * time.Minute, "it-1:vd-1"}, {2 * time.Minute, "it-2:vd-2"}} {
		now = now.Add(step.later)
		res, err := bg.pot(context.Background(), "")
		if err != nil || res.StreamingPOT != step.want {
			t.Fatalf("%q, %v; want %q", res.StreamingPOT, err, step.want)
		}
	}
}

func TestBotGuardRefusesBadVisitorAnswers(t *testing.T) {
	for name, answer := range map[string]string{
		"empty":     `{"responseContext":{}}`,
		"too large": `{"responseContext":{"visitorData":"` + strings.Repeat("v", bgMaxVisitor) + `"}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, answer) }))
		bg := &botGuard{http: srv.Client(), baseURL: srv.URL}
		if v, err := bg.newVisitor(context.Background()); err == nil || v != "" {
			t.Errorf("%s: %d bytes taken", name, len(v))
		}
		srv.Close()
	}
}

// The network changes on the UI thread, while a token is being made.
func TestNetworkChangedDropsBotGuardSession(t *testing.T) {
	bg, visitors := numberedGuard(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	bg.snapshot = func(context.Context, string, string, string) (string, error) {
		once.Do(func() { close(entered); <-release })
		return "snap", nil
	}
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	var eng any = nativeEngine{Engine: engine.New(hostfs.Local{}), guard: bg}
	moved := eng.(interface{ NetworkChanged() }).NetworkChanged

	type result struct {
		pot string
		err error
	}
	first := make(chan result, 1)
	go func() {
		res, err := bg.pot(context.Background(), "")
		first <- result{res.StreamingPOT, err}
	}()
	<-entered
	done := make(chan struct{})
	go func() { moved(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("waited for the snapshot")
	}
	free()
	if r := <-first; r.err != nil || r.pot != "it-1:vd-1" {
		t.Fatalf("call under way: %+v", r)
	}
	// The late session was not kept, the next one is, until the next change.
	for _, want := range []string{"it-2:vd-2", "it-2:vd-2"} {
		if res, err := bg.pot(context.Background(), ""); err != nil || res.StreamingPOT != want {
			t.Fatalf("%q, %v; want %q", res.StreamingPOT, err, want)
		}
	}
	moved()
	if res, err := bg.pot(context.Background(), ""); err != nil || res.StreamingPOT != "it-3:vd-3" || visitors.Load() != 3 {
		t.Fatalf("after a change: %q, %v", res.StreamingPOT, err)
	}
	nativeEngine{Engine: engine.New(hostfs.Local{})}.NetworkChanged() // no BotGuard
}

// Google's VM runs in the WebView and its answers are sent from Go: both
// must name the same browser.
func TestBotGuardUserAgentsMatch(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("phone", "android", "KeepinBotGuard.kt"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`BG_USER_AGENT\s*=\s*"([^"]+)"`).FindSubmatch(src)
	if m == nil || string(m[1]) != bgUserAgent {
		t.Fatalf("Kotlin has %q, Go %q", m, bgUserAgent)
	}
	if !strings.HasSuffix(bgUserAgent, " Safari/537.36") {
		t.Fatalf("cut off: %q", bgUserAgent)
	}
}

func TestYtDlpToolFindsQuickJS(t *testing.T) {
	dir := t.TempDir()
	yt := &ytdlpTool{libs: dir}
	if got := yt.jsRuntimes(); got != nil {
		t.Fatalf("without libqjs.so = %v", got)
	}
	qjs := filepath.Join(dir, "libqjs.so")
	if err := os.WriteFile(qjs, []byte("elf"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := yt.jsRuntimes()
	if len(got) != 1 || got[0] != "quickjs:"+qjs {
		t.Fatalf("jsRuntimes = %v", got)
	}
}

type stubTools struct{ exe string }

func (s stubTools) Acquire(name components.Name) (*components.Lease, error) {
	if name != components.YtDlp {
		return nil, apperr.NeedTool(string(name), "missing")
	}
	return &components.Lease{Exe: s.exe}, nil
}

type stubRunner struct{ fn func(tool.Command) error }

func (r stubRunner) Run(_ context.Context, c tool.Command) error { return r.fn(c) }

func TestMobileEngineFallsBackToYtDlpOnVerifyHuman(t *testing.T) {
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 50, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 100, Dur: 1024, SampleSize: 200, Mark: 1}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "av.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}

	var mediaSrv *httptest.Server
	mediaSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/visitor_id":
			io.WriteString(w, `{"responseContext":{"visitorData":"vd-1"}}`)
		case "/youtubei/v1/player":
			io.WriteString(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in to confirm you're not a bot"}}`)
		default:
			http.ServeFile(w, r, filepath.Join(dir, "av.mp4"))
		}
	}))
	defer mediaSrv.Close()

	e := engine.New(hostfs.Local{})
	e.YouTube.BaseURL = mediaSrv.URL
	e.YouTube.HTTP = mediaSrv.Client()
	var gotArgs []string
	e.YtDlp = &ytdlp.Client{
		Tools:          stubTools{exe: filepath.Join(dir, "libkeepinpy.so")},
		HTTP:           mediaSrv.Client(),
		JSRuntimes:     []string{"quickjs:" + filepath.Join(dir, "libqjs.so")},
		YouTubeClients: "mweb,web_safari,web_embedded,tv_simply,android_vr,visionos",
		POTProvider: func(context.Context, string) (ytdlp.POTResult, error) {
			return ytdlp.POTResult{VisitorData: "vd-1", StreamingPOT: "spot", PlayerPOT: "ppot"}, nil
		},
		Runner: stubRunner{fn: func(c tool.Command) error {
			gotArgs = append([]string(nil), c.Args...)
			return json.NewEncoder(c.Stdout).Encode(map[string]any{
				"id":          "aaaaaaaaaaa",
				"title":       "Fallback video",
				"uploader":    "Channel",
				"duration":    5,
				"webpage_url": "https://www.youtube.com/watch?v=aaaaaaaaaaa",
				"formats": []any{
					map[string]any{
						"format_id": "18",
						"url":       mediaSrv.URL + "/av.mp4",
						"protocol":  "https",
						"ext":       "mp4",
						"vcodec":    "avc1.42001E",
						"acodec":    "mp4a.40.2",
						"width":     640,
						"height":    360,
					},
				},
			})
		}},
	}
	eng := nativeEngine{Engine: e}
	if !eng.Reads(link.YouTube) {
		t.Fatal("Reads(YouTube) = false")
	}
	lk, err := eng.Lookup(context.Background(), "https://www.youtube.com/watch?v=aaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if lk.Media.Title != "Fallback video" || len(lk.Options) == 0 {
		t.Fatalf("unexpected lookup: %+v", lk)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "--js-runtimes quickjs:") || !strings.Contains(joined, "mweb.gvs+spot") {
		t.Fatalf("missing quickjs/po_token args: %v", gotArgs)
	}
}

// A paused job does not wait for another lookup's token.
func TestBotGuardWaitEndsWithTheCaller(t *testing.T) {
	bg, _ := numberedGuard(t)
	entered, release := make(chan struct{}), make(chan struct{})
	bg.snapshot = func(context.Context, string, string, string) (string, error) {
		close(entered)
		<-release
		return "snap", nil
	}
	first := make(chan error, 1)
	go func() { _, err := bg.pot(context.Background(), ""); first <- err }()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan error, 1)
	go func() { _, err := bg.pot(ctx, ""); second <- err }()
	cancel()
	select {
	case err := <-second:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a canceled caller waited for the other one")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}
