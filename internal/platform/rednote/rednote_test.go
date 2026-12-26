package rednote

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
	id   = "679778c5000000001801a11c"
	long = "https://www.xiaohongshu.com/discovery/item/" + id + "?xsec_token=abc&xsec_source=pc&x=1"
	// The page's object is a script's, not JSON: it holds undefined, which
	// a text can hold too.
	body = `<html><script>window.__INITIAL_STATE__={"global":undefined,"list":[undefined,undefined],"noteData":{"data":{"noteData":{
"noteId":"679778c5000000001801a11c","type":"video","title":"","desc":"Kata \"undefined\" tetap, C:\\undefined\\","extra":undefined,
"user":{"nickName":"Penulis Contoh"},
"imageList":[{"url":"https://evil.example/c.jpg"},{"url":"http://sns-web-i10.rednotecdn.com/c.jpg","width":1080,"height":1440}],
"video":{"media":{"stream":{"h264":[{"masterUrl":"http://sns-v11.rednotecdn.com/s/a.mp4","backupUrls":[],"width":720,"height":1280,"avgBitrate":1500000},
{"masterUrl":"http://evil.example/b.mp4","backupUrls":["http://sns-v27.xhscdn.com/s/b.mp4"],"width":720,"height":1280,"avgBitrate":900000}],"av1":[]},
"video":{"duration":25}}}}}}}</script></html>`
)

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
	for _, raw := range []string{long, "https://xhslink.com/a/AbC123"} {
		c, s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("User-Agent") != webpage.IPhone {
				t.Errorf("asked as %q", r.Header.Get("User-Agent"))
			}
			if r.Host == "xhslink.com" {
				http.Redirect(w, r, long, http.StatusFound)
				return
			}
			// The site opens the post only with the token of its link.
			if q := r.URL.Query(); q.Get("xsec_token") != "abc" || q.Get("x") != "" {
				t.Errorf("asked %s?%s", r.URL.Path, r.URL.RawQuery)
			}
			fmt.Fprint(w, body)
		})
		m, err := fetch(t, c, raw)
		if err != nil {
			t.Fatal(raw, err)
		}
		if m.ID != id || m.Title != `Kata "undefined" tetap, C:\undefined\` || m.Author != "Penulis Contoh" || m.Duration != 25*time.Second || len(m.Streams) != 2 {
			t.Errorf("%s: %+v", raw, m)
		}
		if th, ok := m.BestThumbnail(); !ok || th.URL != "https://sns-web-i10.rednotecdn.com/c.jpg" {
			t.Errorf("thumbnail %q", th.URL)
		}
		if s.Hosts()["evil.example"] {
			t.Error("a foreign host was asked")
		}
	}
}

func TestDefined(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":undefined}`:                   `{"a":null}`,
		`[undefined,undefined]`:             `[null,null]`,
		`{"undefined":"undefined"}`:         `{"undefined":"undefined"}`,
		`{"a":"\"undefined","b":undefined}`: `{"a":"\"undefined","b":null}`,
		`{"a":"x\\","b":undefined}`:         `{"a":"x\\","b":null}`,
		`{"a":"x\\\"","b":"undefined"}`:     `{"a":"x\\\"","b":"undefined"}`,
		`{"a":"cut \`:                       `{"a":"cut \`,
		`{"a":undefine}`:                    `{"a":undefine}`,
	} {
		got := string(defined([]byte(in)))
		if got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
		if strings.HasSuffix(want, "}") && !strings.Contains(want, "undefine}") && !json.Valid([]byte(got)) {
			t.Errorf("%s: not JSON", got)
		}
	}
}

func TestFailures(t *testing.T) {
	const short = "https://xhslink.com/a/AbC123"
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/404") || strings.HasPrefix(r.URL.Path, "/login") {
				return
			}
			http.Redirect(w, r, where, http.StatusFound)
		}
	}
	change := func(old, new string) string { return strings.Replace(body, old, new, 1) }
	for name, c := range map[string]struct {
		link   string
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"not shown":     {long, to("https://www.xiaohongshu.com/404/sec_x?errorCode=300031"), apperr.Unavailable},
		"sign in":       {long, to("https://www.xiaohongshu.com/login?redirectPath=x"), apperr.Restricted},
		"led away":      {long, to("https://evil.example/explore/" + id), apperr.Unsupported},
		"short away":    {short, to("https://rednote.com.evil.example/explore/" + id), apperr.Unsupported},
		"no data":       {long, text(200, "<html>verify</html>"), apperr.SourceRefused},
		"another post":  {long, text(200, change(`"noteId":"`+id, `"noteId":"1`)), apperr.Unavailable},
		"empty":         {long, text(200, `<script>window.__INITIAL_STATE__={"noteData":undefined}</script>`), apperr.Unavailable},
		"pictures":      {long, text(200, change(`"type":"video"`, `"type":"normal"`)), apperr.NoVideo},
		"foreign files": {long, text(200, strings.NewReplacer("rednotecdn.com/s/", "evil.example/s/", "xhscdn.com/s/", "evil.example/s/").Replace(body)), apperr.NoFormat},
		"403":           {long, text(403, ""), apperr.SourceRefused},
		"461":           {long, text(461, ""), apperr.Unavailable},
		"429":           {long, text(429, ""), apperr.RateLimited},
		"502":           {long, text(502, ""), apperr.ServiceDown},
	} {
		t.Run(name, func(t *testing.T) {
			cl, s := serve(t, c.answer)
			if _, err := fetch(t, cl, c.link); apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
			for host := range s.Hosts() {
				if strings.Contains(host, "evil") {
					t.Errorf("asked %s", host)
				}
			}
		})
	}
}
