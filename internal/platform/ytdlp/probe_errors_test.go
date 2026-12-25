package ytdlp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	sound := filepath.Join(t.TempDir(), "a.mp4")
	if err := mp4test.WriteProgressive(sound, true, mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200}); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32 // the files whose redirect the client refuses
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "ok":
			http.ServeFile(w, r, p)
		case "sound":
			http.ServeFile(w, r, sound)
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
		case "login", "elsewhere":
			asked.Add(1)
			http.Redirect(w, r, "/to-"+r.URL.Path[1:], http.StatusFound)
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
	// The readers of TikTok and Facebook refuse redirects in this way.
	hc := srv.Client()
	hc.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if r.URL.Path == "/to-login" {
			return apperr.New(apperr.Restricted, "asks to sign in")
		}
		return apperr.New(apperr.Unavailable, "led to an unknown server")
	}

	l := parse(t, "https://www.facebook.com/cnn/videos/1015/")
	// A file named "+x" is sound whose codec the post states, "=x" a picture
	// with all of its description.
	fetch := func(ctx context.Context, files string) error {
		post := Post{ID: "1015"}
		for _, f := range strings.Fields(files) {
			file := File{ID: f, URL: srv.URL + "/" + strings.TrimLeft(f, "+=")}
			switch f[0] {
			case '+':
				file.VideoCodec, file.AudioCodec = "none", "mp4a.40.2"
			case '=':
				file.VideoCodec, file.AudioCodec, file.Width, file.Height = "avc1.64001F", "none", 1280, 720
			}
			post.Files = append(post.Files, file)
		}
		_, err := FromPost(ctx, hc, l, post, "")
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
		// The sound that is left does not make it a post of sound only.
		"reset reset +reset":   apperr.Offline,
		"down down +down":      apperr.ServiceDown,
		"wait +wait":           apperr.RateLimited,
		"gone reset +reset":    apperr.Offline,
		"refused reset +sound": apperr.SourceRefused,
		"reset +sound":         apperr.Offline,
		"gone +reset":          "",
		"refused +sound":       "",
		"ok reset +reset":      "",
		"reset =reset":         "",
		"+reset":               "",
		// A redirect the client refuses is an answer, and a sign-in page
		// is a refusal.
		"login":            apperr.Restricted,
		"login gone":       apperr.Restricted,
		"login reset":      apperr.Restricted,
		"login refused":    apperr.Restricted,
		"=login":           apperr.Restricted,
		"elsewhere":        apperr.NoFormat,
		"elsewhere gone":   apperr.NoFormat,
		"elsewhere reset":  apperr.Offline,
		"elsewhere +reset": "",
		"=elsewhere":       "", // may still be saved, as the post describes it
	} {
		if err := fetch(context.Background(), files); apperr.CodeOf(err) != want {
			t.Errorf("%s: %v, want %q", files, err, want)
		}
	}

	// Nor is it asked for again.
	asked.Store(0)
	fetch(context.Background(), "login elsewhere")
	if n := asked.Load(); n != 2 {
		t.Errorf("two redirects were asked for %d times", n)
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
