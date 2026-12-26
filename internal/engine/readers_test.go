package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
)

// reader hands out a new signed URL at every lookup, as TikTok's posts do.
type reader struct {
	base  string
	hc    *http.Client
	route string
	n     atomic.Int32
}

func (r *reader) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	sig := "old"
	if r.n.Add(1) > 1 {
		sig = "new"
	}
	return ytdlp.FromPost(ctx, r.hc, l, ytdlp.Post{ID: l.ID, Title: "Klip", Files: []ytdlp.File{{ID: "hd", URL: r.base + "/av.mp4?sig=" + sig}}}, r.route)
}

// Where yt-dlp does not run, a platform's reader finds the media and renews
// a refused URL, once. A platform without one still asks for yt-dlp.
func TestReaderFindsAndRenews(t *testing.T) {
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "av.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}
	var expired atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if expired.Load() && strings.HasSuffix(r.URL.RawQuery, "old") {
			http.Error(w, "expired", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "av.mp4"))
	}))
	defer srv.Close()
	// The yt-dlp an Android app carries is a reader like the others.
	for route, page := range map[string]string{
		"test":      "https://www.tiktok.com/@a/video/7311111111111111111",
		ytdlp.Route: "https://www.instagram.com/reel/AbC12/",
	} {
		expired.Store(false)
		r := &reader{base: srv.URL, hc: srv.Client(), route: route}
		e := New(portableStorage{})
		e.Downloader.HTTP = srv.Client()
		e.Readers = map[link.Platform]Reader{link.TikTok: r, link.Instagram: r}

		lk, err := e.Lookup(context.Background(), page)
		if err != nil {
			t.Fatal(err)
		}
		expired.Store(true)
		res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: lk.Options[0], Dir: t.TempDir()}, func(Progress) {})
		if err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(res.Path); err != nil || st.Size() == 0 || r.n.Load() != 2 {
			t.Errorf("file %v %v, %d lookups", st, err, r.n.Load())
		}
		if _, err := e.Lookup(context.Background(), "https://x.com/a/status/1"); !apperr.Is(err, apperr.ToolRequired) {
			t.Errorf("X: %v", err)
		}
	}
}

// H.265 is offered on every device, and marked where it has no decoder.
func TestH265WithoutADecoder(t *testing.T) {
	stream := func(id, codec string, w, h int) platform.Stream {
		return platform.Stream{ID: id, Container: "mp4", VideoCodec: codec, AudioCodec: "mp4a.40.2", Width: w, Height: h, Size: 9}
	}
	e := New(portableStorage{})
	m := &platform.Media{Streams: []platform.Stream{stream("hd", "hvc1", 1080, 1920), stream("sd", "avc1", 576, 1024)}}
	for _, plays := range []func() bool{nil, func() bool { return true }, func() bool { return false }} {
		e.PlaysH265 = plays
		lacks := plays != nil && !plays()
		opts := e.options(m)
		if len(opts) < 3 || opts[0].NoDecoder != lacks || opts[1].NoDecoder || opts[2].NoDecoder {
			t.Errorf("decoder missing %v: %+v", lacks, opts)
		}
	}
	e.PlaysH265 = func() bool { t.Error("asked without H.265"); return true }
	e.options(&platform.Media{Streams: m.Streams[1:]})
}

// A video made for children is "not available" to the client Keepin asks
// as, so it goes to the fallback, once. Should that fail too, what YouTube
// said is told. A removed video (ERROR) ends there.
func TestNotAvailableGoesToTheFallbackOnce(t *testing.T) {
	const page = "https://www.youtube.com/watch?v=" + videoID
	out := `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","title":"Lagu anak","duration":4,"formats":[` +
		`{"format_id":"18","url":"https://rr1.googlevideo.com/18","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":100000}]}`
	f := newFake(t)
	f.status, f.reason = "UNPLAYABLE", "This video is not available"
	ft := &fakeTools{ytdlp: map[string]string{page: out}}
	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}

	lk, err := e.Lookup(context.Background(), page)
	if err != nil || lk.Media.Route != ytdlp.Route || ft.ytRuns != 1 {
		t.Fatalf("%+v %v, %d runs", lk, err, ft.ytRuns)
	}

	runs := &countingRunner{botRunner: botRunner{stderr: "ERROR: [youtube] x: Video unavailable\n", code: 1}}
	e.YtDlp.Runner = runs
	_, err = e.Lookup(context.Background(), page)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.Unavailable || !strings.Contains(ae.Detail, "not available") || runs.n != 1 {
		t.Errorf("%v after %d runs, want YouTube's reason after one", err, runs.n)
	}

	runs.stderr = "ERROR: [youtube] x: timed out\n"
	if _, err = e.Lookup(context.Background(), page); !apperr.Is(err, apperr.Offline) {
		t.Errorf("%v, want a failure that may pass told as one", err)
	}

	runs.n, f.status, f.reason = 0, "ERROR", "Video unavailable"
	if _, err := e.Lookup(context.Background(), page); !apperr.Is(err, apperr.Unavailable) || runs.n != 0 {
		t.Errorf("removed: %v after %d runs", err, runs.n)
	}
}

type countingRunner struct {
	botRunner
	n int
}

func (r *countingRunner) Run(ctx context.Context, c tool.Command) error {
	r.n++
	return r.botRunner.Run(ctx, c)
}

// An AV1 video the device cannot decode does not come first, and can still
// be chosen.
func TestAV1WithoutADecoder(t *testing.T) {
	stream := func(id, codec string, w, h int) platform.Stream {
		return platform.Stream{ID: id, Container: "mp4", VideoCodec: codec, AudioCodec: "mp4a.40.2", Width: w, Height: h, Size: 9}
	}
	m := &platform.Media{Streams: []platform.Stream{stream("hd", "av01.0.08M.08", 1920, 1080), stream("sd", "avc1.64001F", 1280, 720)}}
	e := New(portableStorage{})
	for plays, want := range map[bool]int{true: 1080, false: 720} {
		e.PlaysAV1 = func() bool { return plays }
		opts := e.options(m)
		got, err := planner.Choose(opts, planner.Auto)
		if err != nil || got.Class != want {
			t.Errorf("decoder %v: chose %dp, %v", plays, got.Class, err)
		}
		if av1, ok := planner.Find(opts, "v1080-av1-muxed"); !ok || av1.NoDecoder == plays {
			t.Errorf("decoder %v: %+v", plays, opts)
		}
	}
}

type failingReader struct{ err error }

func (r failingReader) Fetch(context.Context, link.Link) (*platform.Media, error) { return nil, r.err }

// The service that finds TikTok's videos on Android blocks some networks:
// TikTok itself is asked then, once. What the service says of the post ends it.
func TestTikTokWithoutItsService(t *testing.T) {
	const page = "https://www.tiktok.com/@a/video/7311111111111111111"
	out := `{"_type":"video","id":"7311111111111111111","webpage_url":"` + page + `","title":"Klip","duration":4,"formats":[` +
		`{"format_id":"h264_540p","url":"https://v16-webapp-prime.tiktok.com/v","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac","width":576,"height":1024,"filesize":100000}]}`
	ft := &fakeTools{ytdlp: map[string]string{page: out}}
	e := New(portableStorage{})
	e.Runner, e.Tools = ft, tools{components.YtDlp: true}
	yt := &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}
	forbidden := &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden, Detail: "tikwm answered 403"}

	for _, err := range []error{forbidden, apperr.New(apperr.RateLimited, "x"), apperr.New(apperr.ServiceDown, "x")} {
		ft.ytRuns, e.YtDlp = 0, yt
		e.Readers = map[link.Platform]Reader{link.TikTok: failingReader{err}}
		lk, got := e.Lookup(context.Background(), page)
		if got != nil || lk.Media.Route != ytdlp.Route || ft.ytRuns != 1 {
			t.Fatalf("%v: %+v %v, %d runs", err, lk, got, ft.ytRuns)
		}
		e.YtDlp = nil
		if _, got := e.Lookup(context.Background(), page); !errors.Is(got, err) {
			t.Errorf("without yt-dlp: %v, want %v", got, err)
		}
	}

	ft.ytRuns, e.YtDlp = 0, yt
	e.Readers[link.TikTok] = failingReader{apperr.New(apperr.NotGiven, "x")}
	if _, err := e.Lookup(context.Background(), page); !apperr.Is(err, apperr.NotGiven) || ft.ytRuns != 0 {
		t.Errorf("not given: %v after %d runs", err, ft.ytRuns)
	}
	// Other platforms' readers have no such service.
	e.Readers[link.Facebook] = failingReader{forbidden}
	if _, err := e.Lookup(context.Background(), "https://www.facebook.com/watch/?v=1234567890"); !errors.Is(err, forbidden) || ft.ytRuns != 0 {
		t.Errorf("Facebook: %v after %d runs", err, ft.ytRuns)
	}
}
