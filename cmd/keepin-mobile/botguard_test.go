package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func encodeCreateBlob(challenge any) string {
	b, _ := json.Marshal(challenge)
	for i := range b {
		b[i] = byte((int(b[i]) - 97 + 256) & 0xff)
	}
	return base64.RawURLEncoding.EncodeToString(b)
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
	var creates, genITs, snapshots, mints atomic.Int32
	blob := encodeCreateBlob([]any{
		"msg-1",
		[]any{[]any{nil, "var W=function(){};"}},
		nil,
		"hash-1",
		"prog-1",
		"bgGlobal",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != bgAPIKey || r.Header.Get("User-Agent") != bgUserAgent {
			http.Error(w, "bad headers", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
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

	rawVD := base64.RawURLEncoding.EncodeToString(append([]byte{0x0a, 0x0b}, []byte("Vis12345678")...))
	var minted []string
	bg := &botGuard{
		http:    srv.Client(),
		baseURL: srv.URL,
		visitor: func(context.Context) (string, error) { return rawVD, nil },
		snapshot: func(_ context.Context, interp, prog, global string) (string, error) {
			snapshots.Add(1)
			if interp != "var W=function(){};" || prog != "prog-1" || global != "bgGlobal" {
				t.Fatalf("unexpected snapshot args: %q %q %q", interp, prog, global)
			}
			return "snap-resp", nil
		},
		mint: func(_ context.Context, it, binding string) (string, error) {
			mints.Add(1)
			minted = append(minted, it+":"+binding)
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
	if creates.Load() != 1 || genITs.Load() != 1 || snapshots.Load() != 1 || mints.Load() != 4 {
		t.Fatalf("counts creates=%d genITs=%d snapshots=%d mints=%d", creates.Load(), genITs.Load(), snapshots.Load(), mints.Load())
	}
	_ = minted
}

func TestBotGuardRefreshesOnMintError(t *testing.T) {
	var snapshots, mintCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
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
		visitor: func(context.Context) (string, error) { return "raw-vd", nil },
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
		token: "it-stale",
		until: time.Now().Add(time.Hour),
		now:   time.Now,
	}

	res, err := bg.pot(context.Background(), "ccccccccccc")
	if err != nil {
		t.Fatal(err)
	}
	if snapshots.Load() != 1 || res.StreamingPOT != "it-fresh:raw-vd" || res.PlayerPOT != "it-fresh:ccccccccccc" {
		t.Fatalf("unexpected refresh result: %+v snapshots=%d", res, snapshots.Load())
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
