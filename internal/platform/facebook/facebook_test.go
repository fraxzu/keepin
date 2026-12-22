package facebook

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
)

const (
	reel = "https://www.facebook.com/reel/1122334455667788"
	// The shape of a real public page, cut down to what is read.
	body = `<html><head><title>Banjir &amp; hujan | Berita Warga | Facebook</title>
<meta property="og:image" content="%s/og.jpg?a=1&amp;b=2" /></head>
<script type="application/json" data-sjs>{"require":[{"data":{"video":{"id":"1122334455667788","width":1080,"height":1920,
"is_live_streaming":false,"playable_duration_in_ms":3000,"preferred_thumbnail":{"image":{"uri":"%s/t.jpg"}},
"videoDeliveryLegacyFields":{"browser_native_sd_url":"%s/av.mp4","browser_native_hd_url":"%s/hd/av.mp4"}}}},
{"suggested":{"id":"999","is_live_streaming":false,"browser_native_sd_url":"%s/other.mp4","browser_native_hd_url":null}},
{"prefetch":{"video_id":"1122334455667788","representations":[
{"representation_id":"1v","mime_type":"video/mp4","codecs":"vp09.00.40.08","base_url":"%s/vp9.mp4","bandwidth":100,"width":1080,"height":1920}]}}]}</script></html>`
)

func serve(t *testing.T, answer http.HandlerFunc) *Client {
	t.Helper()
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "av.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".mp4") {
			http.ServeFile(w, r, filepath.Join(dir, filepath.Base(r.URL.Path)))
			return
		}
		if r.Header.Get("Cookie") != "" {
			t.Error("a cookie was sent")
		}
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.HTTP.Transport = srv.Client().Transport
	c.MediaAllowed = func(u *url.URL) bool { return "https://"+u.Host == srv.URL }
	c.page = func(l link.Link) string { return strings.Replace(l.URL, "https://www.facebook.com", srv.URL, 1) }
	return c
}

func parse(t *testing.T, raw string) link.Link {
	t.Helper()
	l, err := link.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func write(w http.ResponseWriter, r *http.Request, s string) {
	fmt.Fprint(w, strings.ReplaceAll(s, "%s", "https://"+r.Host))
}

func TestFetch(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { write(w, r, body) })
	m, err := c.Fetch(context.Background(), parse(t, reel))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "1122334455667788" || m.Title != "Banjir & hujan" || m.Author != "Berita Warga" || m.PageURL != reel || m.Duration != 3*time.Second {
		t.Errorf("media %+v", m)
	}
	// The link's own video, not the suggested one, and no VP9.
	if len(m.Streams) != 2 || m.Streams[0].ID != "hd" || m.Streams[1].ID != "sd" || !m.Streams[0].HasAudio() {
		t.Errorf("streams %+v", m.Streams)
	}
	if o := planner.Options(m); len(o) < 2 || o[0].Kind != planner.Video || o[1].ID != "a-m4a" {
		t.Errorf("options %+v", o)
	}
	if th, ok := m.BestThumbnail(); !ok || !strings.HasSuffix(th.URL, "/t.jpg") {
		t.Errorf("thumbnail %q", th.URL)
	}
}

func TestFailures(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
	}
	text := func(s string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { write(w, r, s) }
	}
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, where, http.StatusFound) }
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"401":          {status(401), apperr.SourceRefused},
		"403":          {status(403), apperr.SourceRefused},
		"404":          {status(404), apperr.Unavailable},
		"429":          {status(429), apperr.RateLimited},
		"500":          {status(500), apperr.ServiceDown},
		"sign-in form": {text(`<form id="login_form"></form>`), apperr.Restricted},
		"no video":     {text("<html></html>"), apperr.Unavailable},
		"live":         {text(strings.Replace(body, `"is_live_streaming":false`, `"is_live_streaming":true`, 1)), apperr.Unsupported},
		"to sign in":   {to("https://www.facebook.com/login/?next=x"), apperr.Restricted},
		"checkpoint":   {to("https://www.facebook.com/checkpoint/1"), apperr.Restricted},
		"elsewhere":    {to("https://evil.example/"), apperr.Unsupported},
		"look-alike":   {to("https://www.facebook.com.evil.example/"), apperr.Unsupported},
		"foreign file": {text(strings.NewReplacer("%s/av.mp4", "https://evil.example/a.mp4", "%s/hd/av.mp4", "https://evil.example/b.mp4").Replace(body)), apperr.NoFormat},
	} {
		t.Run(name, func(t *testing.T) {
			n := 0
			cl := serve(t, func(w http.ResponseWriter, r *http.Request) { n++; c.answer(w, r) })
			_, err := cl.Fetch(context.Background(), parse(t, reel))
			if apperr.CodeOf(err) != c.code || n != 1 {
				t.Errorf("%v after %d requests, want %s after 1", err, n, c.code)
			}
		})
	}
}

// A short link names no video: a page with several does not say which.
func TestSeveralVideos(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { write(w, r, body) })
	_, err := c.Fetch(context.Background(), parse(t, "https://www.facebook.com/share/v/abcDEF/"))
	if !apperr.Is(err, apperr.Unsupported) {
		t.Errorf("%v", err)
	}
}
