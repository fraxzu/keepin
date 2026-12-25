package transfer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// partServer serves a playlist of n segments; misbehave may answer instead.
func partServer(t *testing.T, n int, misbehave func(w http.ResponseWriter, r *http.Request) bool) (*httptest.Server, Source) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if misbehave != nil && misbehave(w, r) {
			return
		}
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			fmt.Fprint(w, playlistOf(n))
			return
		}
		fmt.Fprintf(w, "data of %s", strings.TrimPrefix(r.URL.Path, "/v/"))
	}))
	t.Cleanup(srv.Close)
	return srv, Source{URL: srv.URL + "/v/index.m3u8", Identity: "a"}
}

func playlistOf(n int) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-PLAYLIST-TYPE:VOD\n")
	for i := range n {
		fmt.Fprintf(&b, "#EXTINF:%d.5,\n%d.ts\n", 1+i%3, i)
	}
	return b.String() + "#EXT-X-ENDLIST\n"
}

// collect gets everything from part start on.
func collect(d *Downloader, src Source, start int, refresh Refresh) ([]string, error) {
	parts, err := d.Parts(context.Background(), src)
	if err != nil {
		return nil, err
	}
	var got []string
	err = d.FetchParts(context.Background(), src, parts, start, func(i int, b []byte) error {
		if i != start+len(got) {
			return fmt.Errorf("part %d after %d", i, len(got))
		}
		got = append(got, string(b))
		return nil
	}, refresh)
	return got, err
}

func checkParts(t *testing.T, got []string, from, to int) {
	t.Helper()
	if len(got) != to-from {
		t.Fatalf("%d parts, want %d", len(got), to-from)
	}
	for i, g := range got {
		if g != fmt.Sprintf("data of %d.ts", from+i) {
			t.Fatalf("part %d is %q", from+i, g)
		}
	}
}

func TestPartsComeInOrder(t *testing.T) {
	var asked, most atomic.Int32
	srv, src := partServer(t, 20, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, ".ts") {
			n := asked.Add(1)
			defer asked.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			var i int
			fmt.Sscanf(r.URL.Path, "/v/%d.ts", &i)
			time.Sleep(time.Duration(5*(4-i%4)) * time.Millisecond) // later ones first
		}
		return false
	})
	got, err := collect(newDL(srv), src, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, got, 3, 20)
	if m := most.Load(); m > partsAhead || m < 2 {
		t.Errorf("%d segments asked for at once", m)
	}
}

func TestPartIsTriedAgain(t *testing.T) {
	var fails sync.Map
	srv, src := partServer(t, 6, func(w http.ResponseWriter, r *http.Request) bool {
		if n, _ := fails.LoadOrStore(r.URL.Path, new(atomic.Int32)); n.(*atomic.Int32).Add(1) > 1 {
			return false
		}
		switch r.URL.Path {
		case "/v/2.ts":
			w.WriteHeader(http.StatusBadGateway)
			return true
		case "/v/3.ts": // cut short
			w.Header().Set("Content-Length", "50")
			fmt.Fprint(w, "data of")
			return true
		}
		return false
	})
	got, err := collect(newDL(srv), src, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, got, 0, 6)
}

func TestRefusedPartsAreRenewedOnce(t *testing.T) {
	var refuse atomic.Bool
	srv, src := partServer(t, 12, func(w http.ResponseWriter, r *http.Request) bool {
		if refuse.Load() && r.URL.Path == "/v/7.ts" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	refuse.Store(true)
	asked := 0
	renew := func(id string, helps bool) Refresh {
		asked = 0
		return func(context.Context) (Source, error) {
			asked++
			refuse.Store(!helps)
			next := src
			next.Identity = id
			return next, nil
		}
	}
	got, err := collect(newDL(srv), src, 0, renew("a", true))
	if err != nil || asked != 1 {
		t.Fatalf("%d renewals: %v", asked, err)
	}
	checkParts(t, got, 0, 12)

	refuse.Store(true)
	got, err = collect(newDL(srv), src, 0, renew("a", false))
	if !apperr.Is(err, apperr.SourceRefused) || asked != 1 {
		t.Errorf("refused again: %v after %d renewals", err, asked)
	}
	checkParts(t, got, 0, 7) // what came before stays
	refuse.Store(true)
	if _, err = collect(newDL(srv), src, 0, renew("b", true)); !apperr.Is(err, apperr.RestartNeeded) {
		t.Errorf("another version: %v", err)
	}
}

func TestPartsCheckTheEnd(t *testing.T) {
	srv, src := partServer(t, 5, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v/4.ts" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	if _, err := newDL(srv).Parts(context.Background(), src); !errors.Is(err, ErrRefused) {
		t.Fatalf("%v", err)
	}
}

func TestStoppedParts(t *testing.T) {
	srv, src := partServer(t, 30, nil)
	d := newDL(srv)
	parts, err := d.Parts(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stored := 0
	err = d.FetchParts(ctx, src, parts, 0, func(int, []byte) error {
		if stored++; stored == 5 {
			cancel()
		}
		return nil
	}, nil)
	if !errors.Is(err, context.Canceled) || stored > 5+partsAhead {
		t.Fatalf("%d parts, %v", stored, err)
	}
}

func TestPlaylistsNotRead(t *testing.T) {
	seg := "#EXTINF:4,\n1.ts\n"
	for name, c := range map[string]struct {
		body string
		want apperr.Code
	}{
		"page":      {"<html>", apperr.NoFormat},
		"empty":     {"#EXTM3U\n#EXT-X-ENDLIST\n", apperr.NoFormat},
		"live":      {"#EXTM3U\n" + seg, apperr.NoFormat},
		"master":    {"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n#EXT-X-ENDLIST\n", apperr.NoFormat},
		"fmp4":      {"#EXTM3U\n#EXT-X-MAP:URI=\"i.mp4\"\n" + seg + "#EXT-X-ENDLIST\n", apperr.NoFormat},
		"encrypted": {"#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n" + seg + "#EXT-X-ENDLIST\n", apperr.Restricted},
		"file":      {"#EXTM3U\n#EXTINF:4,\nfile:///etc/passwd\n#EXT-X-ENDLIST\n", apperr.NoFormat},
		"length":    {"#EXTM3U\n#EXTINF:NaN,\n1.ts\n#EXT-X-ENDLIST\n", apperr.NoFormat},
	} {
		srv, src := partServer(t, 1, func(w http.ResponseWriter, r *http.Request) bool {
			fmt.Fprint(w, c.body)
			return true
		})
		if _, err := newDL(srv).Parts(context.Background(), src); !apperr.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
