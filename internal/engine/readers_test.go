package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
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
