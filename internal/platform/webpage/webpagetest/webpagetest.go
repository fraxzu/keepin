// Package webpagetest stands one local server in for the sites a reader
// asks, so that a test runs the reader unchanged, with the real host names.
package webpagetest

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/media/mp4test"
)

// Server records what was asked of it.
type Server struct {
	mu    sync.Mutex
	asked []*http.Request
}

// Serve makes hc reach handler whatever host it asks for; handler tells the
// sites apart by r.Host and the path. A test that sends a cookie fails.
func Serve(t testing.TB, hc *http.Client, handler http.HandlerFunc) *Server {
	t.Helper()
	s := &Server{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Errorf("a cookie was sent to %s", r.Host)
		}
		s.mu.Lock()
		s.asked = append(s.asked, r.Clone(context.Background()))
		s.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	at := srv.Listener.Addr().String()
	hc.Transport = &http.Transport{
		// The certificate names no real site.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, at)
		},
	}
	return s
}

// Asked returns the requests so far, in order.
func (s *Server) Asked() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.asked...)
}

// Hosts returns the hosts asked so far.
func (s *Server) Hosts() map[string]bool {
	out := map[string]bool{}
	for _, r := range s.Asked() {
		out[r.Host] = true
	}
	return out
}

// Files are small MP4s of three seconds: one with picture and sound, and
// one of each alone, as DASH serves them.
type Files struct{ AV, Video, Audio []byte }

// MP4 writes the files.
func MP4(t testing.TB) Files {
	t.Helper()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300, PerFragment: 25}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1, PerFragment: 40}
	dir := t.TempDir()
	read := func(name string, write func(path string) error) []byte {
		path := filepath.Join(dir, name)
		if err := write(path); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return Files{
		AV:    read("av.mp4", func(p string) error { return mp4test.WriteProgressive(p, true, v, a) }),
		Video: read("v.mp4", func(p string) error { return mp4test.WriteFragmented(p, v) }),
		Audio: read("a.mp4", func(p string) error { return mp4test.WriteFragmented(p, a) }),
	}
}

// Send answers a media request, ranges included.
func Send(w http.ResponseWriter, r *http.Request, file []byte) {
	http.ServeContent(w, r, "file.mp4", time.Time{}, bytes.NewReader(file))
}
