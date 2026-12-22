package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"

	"keepin.my.id/desktop/internal/platform"
)

// pictureServer answers by the name asked for, and remembers the names.
func pictureServer(t *testing.T) (*Engine, string, func() string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		mu.Lock()
		asked = append(asked, name)
		mu.Unlock()
		switch {
		case strings.HasPrefix(name, "gone"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasPrefix(name, "huge"):
			w.Write(make([]byte, maxThumbnail+1))
		default:
			w.Write([]byte(name))
		}
	}))
	t.Cleanup(srv.Close)
	e := New(portableStorage{})
	e.HTTP = srv.Client()
	return e, srv.URL + "/", func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(asked, " ") }
}

func TestPictureTriesTheOthers(t *testing.T) {
	e, at, asked := pictureServer(t)
	m := &platform.Media{Platform: "x", Thumbnails: []platform.Thumbnail{
		{URL: at + "small", Width: 150, Height: 84}, {URL: "http://plain.invalid/x", Width: 800, Height: 450},
		{URL: at + "gone", Width: 680, Height: 383}, {URL: at + "avif", Width: 1200, Height: 675},
		{URL: at + "huge", Width: 1280, Height: 720}, {URL: at + "orig", Width: 4096, Height: 2304},
	}}
	b, err := e.Picture(context.Background(), m, func(b []byte) error {
		if string(b) == "avif" {
			return errors.New("no decoder")
		}
		return nil
	})
	if err != nil || string(b) != "orig" || asked() != "gone avif huge orig" {
		t.Fatalf("%q, %v; asked for %s", b, err, asked())
	}
	// Windows keeps asking for the largest first, now with the others behind.
	if b, err = e.Thumbnail(context.Background(), m); err != nil || string(b) != "orig" {
		t.Fatalf("%q, %v", b, err)
	}
	m.Thumbnails = []platform.Thumbnail{{URL: at + "gone1", Width: 4096, Height: 2304}, {URL: at + "one", Width: 640, Height: 360}}
	if b, err = e.Thumbnail(context.Background(), m); err != nil || string(b) != "one" {
		t.Fatalf("%q, %v", b, err)
	}
	m.Thumbnails = []platform.Thumbnail{{URL: at + "gone1", Width: 9, Height: 16}}
	if _, err = e.Picture(context.Background(), m, nil); err == nil {
		t.Fatal("a picture out of nothing")
	}
}

func TestPictureStopsWhenCanceled(t *testing.T) {
	e, at, asked := pictureServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	m := &platform.Media{Thumbnails: []platform.Thumbnail{{URL: at + "a", Width: 9, Height: 16}, {URL: at + "b", Width: 9, Height: 16}}}
	_, err := e.Picture(ctx, m, func([]byte) error { cancel(); return errors.New("unreadable") })
	if err == nil || asked() != "a" {
		t.Fatalf("%v; asked for %s", err, asked())
	}
}

func TestPictureOrder(t *testing.T) {
	names := func(m *platform.Media) string {
		var out []string
		for _, th := range pictures(m) {
			out = append(out, path.Base(th.URL))
		}
		return strings.Join(out, " ")
	}
	lying := []platform.Thumbnail{{URL: "s", Width: 336, Height: 188}, {URL: "l", Width: 1920, Height: 1080}, {URL: "m", Width: 1280, Height: 720}}
	for _, c := range []struct {
		what, want string
		m          platform.Media
	}{
		{"a video", "m l hqdefault.jpg s", platform.Media{Platform: "youtube", ID: "x", Thumbnails: lying, Streams: []platform.Stream{{Width: 1920, Height: 1080}}}},
		// A Short's own picture before those that lie on their side.
		{"a Short", "oardefault.jpg hqdefault.jpg l m s", platform.Media{Platform: "youtube", ID: "x", Thumbnails: lying, Streams: []platform.Stream{{Width: 608, Height: 1080}}}},
		{"no sizes", "cover origin", platform.Media{Platform: "tiktok", Thumbnails: []platform.Thumbnail{{URL: "cover", Width: 9, Height: 16}, {URL: "origin", Width: 9, Height: 16}}}},
	} {
		if got := names(&c.m); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
}
