package threads

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage/webpagetest"
)

const (
	code = "DW_t_00kWIf"
	// A post as the page holds it, cut down to what is read. The same file
	// is named twice, as the site does.
	video = `"video_versions":[{"type":101,"url":"https://scontent.cdninstagram.com/v/a.mp4?k=1"},{"type":102,"url":"https://scontent.cdninstagram.com/v/a.mp4?k=2"}],
"image_versions2":{"candidates":[{"url":"https://evil.example/c.jpg","width":900,"height":900},{"url":"https://scontent.fbcdn.net/c.jpg","width":640,"height":640}]},
"original_width":720,"original_height":1280`
	noVideo = `"video_versions":null`
)

func item(code, caption, user, media string) string {
	return fmt.Sprintf(`{"code":%q,"caption":{"text":%q},"user":{"username":%q},%s}`, code, caption, user, media)
}

// page is the site's: its data lies in several script blocks.
func page(posts ...string) string {
	out := `<html><script type="application/json" data-sjs>{"other":1}</script>`
	for _, p := range posts {
		out += `<script type="application/json" data-content-len="9" data-sjs>{"require":[["x",null,{"data":{"items":[{"post":` + p + `}]}}]]}</script>`
	}
	return out + `</html>`
}

func serve(t *testing.T, handler http.HandlerFunc) (*Client, *webpagetest.Server) {
	t.Helper()
	files := webpagetest.MP4(t)
	c := New()
	s := webpagetest.Serve(t, c.HTTP, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".mp4") {
			webpagetest.Send(w, r, files.AV)
			return
		}
		handler(w, r)
	})
	return c, s
}

func text(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }
}

func fetch(t *testing.T, c *Client) (*platform.Media, error) {
	t.Helper()
	l, err := link.Parse("https://www.threads.net/@akun/post/" + code + "?xmt=abc")
	if err != nil {
		t.Fatal(err)
	}
	return c.Fetch(context.Background(), l)
}

// The page also holds the post answered, the post quoted and related ones.
func TestFetch(t *testing.T) {
	quoted := item("QUOTED", "dikutip", "orang_lain", strings.ReplaceAll(video, "/v/a.mp4", "/v/quoted.mp4"))
	asked := item(code, "Peluncuran\nroket", "akun_contoh", video+`,"text_post_app_info":{"share_info":{"quoted_post":`+quoted+`}}`)
	related := item("RELATED", "lain", "orang_lain", strings.ReplaceAll(video, "/v/a.mp4", "/v/related.mp4"))
	c, s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/t/"+code || r.Host != "www.threads.com" || r.Header.Get("Sec-Fetch-Mode") != "navigate" {
			t.Errorf("asked %s%s", r.Host, r.URL.Path)
		}
		fmt.Fprint(w, page(related, asked, related))
	})
	m, err := fetch(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != code || m.Title != "Peluncuran roket" || m.Author != "akun_contoh" || m.Duration.Round(time.Second) != 3*time.Second || len(m.Streams) != 1 {
		t.Errorf("media %+v", m)
	}
	if !strings.HasSuffix(m.Streams[0].URL, "/v/a.mp4?k=1") {
		t.Errorf("stream %s", m.Streams[0].URL)
	}
	if th, ok := m.BestThumbnail(); !ok || th.URL != "https://scontent.fbcdn.net/c.jpg" {
		t.Errorf("thumbnail %q", th.URL)
	}
	for _, r := range s.Asked() {
		if strings.Contains(r.URL.Path, "quoted") || strings.Contains(r.URL.Path, "related") || r.Host == "evil.example" {
			t.Errorf("fetched %s%s", r.Host, r.URL.Path)
		}
	}
}

func TestCarouselOfOneVideo(t *testing.T) {
	several := noVideo + `,"carousel_media":[{"video_versions":null},{` + video + `}]`
	c, _ := serve(t, text(page(item(code, "", "akun_contoh", several))))
	m, err := fetch(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Threads "+code || len(m.Streams) != 1 {
		t.Errorf("media %+v", m)
	}
}

func TestFailures(t *testing.T) {
	// A post of words or pictures has no video of its own, whatever it
	// quotes or stands beside.
	other := item("RELATED", "lain", "orang_lain", video)
	foreign := item(code, "x", "y", strings.ReplaceAll(video, "scontent.cdninstagram.com", "cdninstagram.com.evil.example"))
	two := noVideo + `,"carousel_media":[{` + video + `},{` + video + `}]`
	status := func(n int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(n) }
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"text only":     {text(page(other, item(code, "halo", "a", noVideo))), apperr.NoVideo},
		"quoting video": {text(page(item(code, "halo", "a", noVideo+`,"quoted_post":`+other))), apperr.NoVideo},
		"pictures":      {text(page(item(code, "halo", "a", noVideo+`,"carousel_media":[{"video_versions":null},{"video_versions":null}]`))), apperr.NoVideo},
		"two videos":    {text(page(item(code, "halo", "a", two))), apperr.Unsupported},
		"not in page":   {text(page(other)), apperr.Unavailable},
		"no data":       {text("<html>log in</html>"), apperr.SourceRefused},
		"unknown post": {func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				return
			}
			http.Redirect(w, r, "/?error=invalid_post", http.StatusFound)
		}, apperr.Unavailable},
		"foreign files": {text(page(foreign)), apperr.NoFormat},
		"led away": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/", http.StatusFound)
		}, apperr.Unsupported},
		"sign in": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://www.instagram.com/accounts/login/", http.StatusFound)
		}, apperr.Restricted},
		"403": {status(403), apperr.SourceRefused},
		"412": {status(412), apperr.SourceRefused},
		"429": {status(429), apperr.RateLimited},
		"500": {status(500), apperr.ServiceDown},
	} {
		t.Run(name, func(t *testing.T) {
			cl, s := serve(t, c.answer)
			if _, err := fetch(t, cl); apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
			for host := range s.Hosts() {
				if host != "www.threads.com" {
					t.Errorf("asked %s", host)
				}
			}
		})
	}
}
