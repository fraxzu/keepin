package douyin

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
	id = "6961737553342991651"
	// The shape of a real share page, cut down to what is read.
	body = `<html><script nonce="">window._ROUTER_DATA = {"loaderData":{"video_layout":null,"video_(id)/page":{"videoInfoRes":{"status_code":0,
"item_list":[{"aweme_id":"6961737553342991651","desc":"小小水手\n带你去远航","images":null,"author":{"nickname":"某人"},
"video":{"play_addr":{"uri":"v0300fg10000c2egtqtovkemgno0u7o0","url_list":["https://elsewhere.example/playwm/"]},
"cover":{"url_list":["https://evil.example/c.jpg","%s/c.jpeg"]},"width":720,"height":1280,"duration":19782}}]}}},"errors":null}</script></html>`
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
		if r.Header.Get("Cookie") != "" {
			t.Error("a cookie was sent")
		}
		if r.URL.Path == "/play/" {
			if q := r.URL.Query(); q.Get("video_id") != "v0300fg10000c2egtqtovkemgno0u7o0" || q.Get("ratio") == "" {
				t.Errorf("asked for %s", r.URL.RawQuery)
			}
			http.ServeFile(w, r, filepath.Join(dir, "av.mp4"))
			return
		}
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.HTTP.Transport = srv.Client().Transport
	check := c.HTTP.CheckRedirect
	c.HTTP.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if "https://"+req.URL.Host == srv.URL {
			return nil
		}
		return check(req, via)
	}
	c.Share, c.Files = srv.URL+"/share/video/", srv.URL+"/play/"
	c.PictureAllowed = func(u *url.URL) bool { return "https://"+u.Host == srv.URL }
	c.page = func(address string) string { return strings.Replace(address, "https://v.douyin.com", srv.URL, 1) }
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

func TestFetch(t *testing.T) {
	for _, raw := range []string{"https://www.douyin.com/video/" + id, "https://v.douyin.com/Ab_c-12/"} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/Ab_c-12/" {
				http.Redirect(w, r, "/share/video/"+id+"/?region=CN", http.StatusFound)
				return
			}
			if r.URL.Path != "/share/video/"+id+"/" {
				t.Errorf("asked for %s", r.URL.Path)
			}
			fmt.Fprint(w, strings.ReplaceAll(body, "%s", "https://"+r.Host))
		})
		m, err := c.Fetch(context.Background(), parse(t, raw))
		if err != nil {
			t.Fatal(raw, err)
		}
		if m.ID != id || m.Title != "小小水手 带你去远航" || m.Author != "某人" || m.PageURL != raw || m.Duration != 19782*time.Millisecond || m.Route != "" {
			t.Errorf("media %+v", m)
		}
		if th, ok := m.BestThumbnail(); !ok || !strings.HasSuffix(th.URL, "/c.jpeg") {
			t.Errorf("thumbnail %q", th.URL)
		}
		if o := planner.Options(m); len(o) < 2 || o[0].Kind != planner.Video || !o[0].Muxed || o[1].ID != "a-m4a" {
			t.Errorf("options %+v", o)
		}
	}
}

func TestFailures(t *testing.T) {
	text := func(s string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, s) }
	}
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/x") {
				w.WriteHeader(http.StatusOK)
				return
			}
			http.Redirect(w, r, where, http.StatusFound)
		}
	}
	const short, long = "https://v.douyin.com/x1/", "https://www.douyin.com/video/" + id
	for name, c := range map[string]struct {
		link   string
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"403":           {long, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }, apperr.SourceRefused},
		"429":           {long, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }, apperr.RateLimited},
		"a check":       {long, text("<html>captcha</html>"), apperr.SourceRefused},
		"gone":          {long, text(`<script>window._ROUTER_DATA = {"loaderData":{"video_(id)/page":{"videoInfoRes":{"item_list":[]}}}}</script>`), apperr.Unavailable},
		"another video": {long, text(strings.Replace(body, id, "1", 1)), apperr.Unavailable},
		"pictures":      {long, text(strings.Replace(body, `"images":null`, `"images":[{}]`, 1)), apperr.NoVideo},
		"only music":    {long, text(strings.Replace(body, "v0300fg10000c2egtqtovkemgno0u7o0", "https://x/a.mp3", 1)), apperr.NoVideo},
		"a note":        {short, to("/share/note/" + id + "/"), apperr.NoVideo},
		"a profile":     {short, to("/share/user/MS4w"), apperr.Unsupported},
		"elsewhere":     {short, to("https://evil.example/share/video/" + id), apperr.Unsupported},
		"look-alike":    {short, to("https://douyin.com.evil.example/video/" + id), apperr.Unsupported},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := serve(t, c.answer).Fetch(context.Background(), parse(t, c.link))
			if apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
}
