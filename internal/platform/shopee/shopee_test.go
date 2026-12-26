package shopee

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/webpage/webpagetest"
)

const (
	id   = "v4DgeCSICQCyUNVcAAAAAA"
	long = "https://sv.shopee.co.id/share-video/" + id + "=="
	// The shape of a real share page, cut down to what is read.
	body = `<html><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"mediaInfo":{
"video":{"watermarkVideoUrl":"https://down-tx-id.vod.susercontent.com/api/v4/a.mp4","caption":"","watermarkCoverUrl":"https://mms.img.susercontent.com/cover","duration":15045},
"userInfo":{"videoUserName":"toko_contoh"}}}}}</script></html>`
)

func serve(t *testing.T, handler http.HandlerFunc) (*Client, *webpagetest.Server) {
	t.Helper()
	files := webpagetest.MP4(t)
	c := New()
	s := webpagetest.Serve(t, c.HTTP, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.Host, ".susercontent.com") {
			webpagetest.Send(w, r, files.AV)
			return
		}
		handler(w, r)
	})
	return c, s
}

func text(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}
}

func fetch(t *testing.T, c *Client, raw string) (*platform.Media, error) {
	t.Helper()
	l, err := link.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Fetch(context.Background(), l)
}

func TestFetch(t *testing.T) {
	// The short link goes through the shop's site, which names the video
	// page in its redir parameter and is not asked itself.
	for _, raw := range []string{long + "?c=share", "https://id.shp.ee/AbC123"} {
		c, s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("User-Agent") != webpage.Phone {
				t.Errorf("asked as %q", r.Header.Get("User-Agent"))
			}
			switch r.Host {
			case "id.shp.ee":
				http.Redirect(w, r, "https://shopee.co.id/universal-link?deep_and_web=1&redir="+url.QueryEscape(long+"?c=share_web")+"&x=1", http.StatusMovedPermanently)
			case "sv.shopee.co.id":
				fmt.Fprint(w, body)
			default:
				t.Errorf("asked %s%s", r.Host, r.URL.Path)
			}
		})
		m, err := fetch(t, c, raw)
		if err != nil {
			t.Fatal(raw, err)
		}
		if m.ID != id || m.Title != "Shopee Video toko_contoh" || m.Author != "toko_contoh" || m.Duration != 15045*time.Millisecond || len(m.Streams) != 1 {
			t.Errorf("%s: %+v", raw, m)
		}
		if th, ok := m.BestThumbnail(); !ok || th.URL != "https://mms.img.susercontent.com/cover" {
			t.Errorf("thumbnail %q", th.URL)
		}
		if s.Hosts()["shopee.co.id"] {
			t.Error("the shop was asked")
		}
	}
}

func TestFailures(t *testing.T) {
	const short = "https://id.shp.ee/AbC123"
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, where, http.StatusFound) }
	}
	change := func(old, new string) string { return strings.Replace(body, old, new, 1) }
	for name, c := range map[string]struct {
		link   string
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"gone":          {long, text(200, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"mediaInfo":{},"userDetail":{"videoUserName":null}}}}</script>`), apperr.Unavailable},
		"no data":       {long, text(200, "<html>verify</html>"), apperr.SourceRefused},
		"404":           {long, text(404, ""), apperr.Unavailable},
		"403":           {long, text(403, ""), apperr.SourceRefused},
		"429":           {long, text(429, ""), apperr.RateLimited},
		"503":           {long, text(503, ""), apperr.ServiceDown},
		"foreign file":  {long, text(200, change("down-tx-id.vod.susercontent.com", "susercontent.com.evil.example")), apperr.Unavailable},
		"a product":     {short, to("https://shopee.co.id/product/1/2"), apperr.Unsupported},
		"redir product": {short, to("https://shopee.co.id/universal-link?redir=" + url.QueryEscape("https://shopee.co.id/product/1/2")), apperr.Unsupported},
		"elsewhere":     {short, to("https://sv.shopee.co.id.evil.example/share-video/" + id), apperr.Unsupported},
		"page led away": {long, to("https://evil.example/"), apperr.Unsupported},
	} {
		t.Run(name, func(t *testing.T) {
			cl, s := serve(t, c.answer)
			if _, err := fetch(t, cl, c.link); apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
			for host := range s.Hosts() {
				if strings.Contains(host, "evil") || host == "shopee.co.id" {
					t.Errorf("asked %s", host)
				}
			}
		})
	}
}
