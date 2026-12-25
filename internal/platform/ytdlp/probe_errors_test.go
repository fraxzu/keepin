package ytdlp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/media/mp4test"
)

// When the files could not be read for a reason that passes, that reason is
// told: a missing format is one the server answered about. A refusal stays a
// refusal beside it, so that nothing asks the source again by itself.
func TestUnreadFilesTellWhy(t *testing.T) {
	old := probeRetryWait
	probeRetryWait = time.Millisecond
	defer func() { probeRetryWait = old }()

	p := filepath.Join(t.TempDir(), "v.mp4")
	if err := mp4test.WriteProgressive(p, true, mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "ok":
			http.ServeFile(w, r, p)
		case "refused":
			w.WriteHeader(http.StatusForbidden)
		case "gone":
			w.WriteHeader(http.StatusNotFound)
		case "page":
			w.Write([]byte("<!DOCTYPE html><html>not a video</html>"))
		case "down":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "broken":
			w.WriteHeader(http.StatusInternalServerError)
		case "wait":
			w.WriteHeader(http.StatusTooManyRequests)
		case "timeout":
			w.WriteHeader(http.StatusRequestTimeout)
		case "reset":
			panic(http.ErrAbortHandler)
		case "cut": // ignores ranges, and the connection drops before the moov
			w.Header().Set("Content-Length", "1000000")
			w.Write(whole[:len(whole)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
	}))
	defer srv.Close()

	l := parse(t, "https://www.facebook.com/cnn/videos/1015/")
	fetch := func(ctx context.Context, files string) error {
		post := Post{ID: "1015"}
		for _, f := range strings.Fields(files) {
			post.Files = append(post.Files, File{ID: f, URL: srv.URL + "/" + f})
		}
		_, err := FromPost(ctx, srv.Client(), l, post, "")
		return err
	}
	for files, want := range map[string]apperr.Code{
		"reset":           apperr.Offline,
		"timeout":         apperr.Offline,
		"cut":             apperr.Offline,
		"down":            apperr.ServiceDown,
		"broken":          apperr.ServiceDown,
		"wait":            apperr.RateLimited,
		"gone reset":      apperr.Offline, // the other may be read later
		"down reset":      apperr.ServiceDown,
		"wait down reset": apperr.RateLimited,
		"gone":            apperr.NoFormat,
		"page":            apperr.NoFormat,
		"gone page":       apperr.NoFormat,
		"refused gone":    apperr.NoFormat,
		"refused":         apperr.SourceRefused,
		"refused reset":   apperr.SourceRefused,
		"refused down":    apperr.SourceRefused,
		"ok reset":        "",
	} {
		if err := fetch(context.Background(), files); apperr.CodeOf(err) != want {
			t.Errorf("%s: %v, want %q", files, err, want)
		}
	}

	// The user stopping the lookup is no failure.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fetch(ctx, "ok"); apperr.CodeOf(err) != apperr.Canceled {
		t.Errorf("canceled: %v", err)
	}

	// The media server cannot be reached at all.
	srv.Close()
	if err := fetch(context.Background(), "ok"); !apperr.Is(err, apperr.Offline) {
		t.Errorf("no server: %v", err)
	}
}
