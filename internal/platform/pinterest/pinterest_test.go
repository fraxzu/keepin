package pinterest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage/webpagetest"
)

const (
	id   = "664281013778109217"
	list = `{"video_list":{"V_720P":{"url":"https://v1.pinimg.com/videos/mc/720p/a.mp4","width":1080,"height":1920,"duration":3000},
"V_HLSV4":{"url":"https://v1.pinimg.com/videos/mc/hls/a.m3u8","width":1080,"height":1920,"duration":3000},
"V_AGAIN":{"url":"https://v1.pinimg.com/videos/mc/720p/a.mp4","duration":3000},
"V_ELSE":{"url":"https://evil.example/a.mp4","duration":3000}}}`
	images = `"images":{"60x60":{"width":60,"height":60,"url":"https://i.pinimg.com/60x60/p.jpg"},
"236x":{"width":236,"height":419,"url":"https://i.pinimg.com/236x/p.jpg"},
"orig":{"width":1080,"height":1920,"url":"https://i.pinimg.com/originals/p.jpg"},
"else":{"width":2000,"height":2000,"url":"https://evil.example/p.jpg"}}`
)

// answer is what the site's own page is given, cut down to what is read.
func answer(extra string) string {
	return `{"resource_response":{"status":"success","data":{"id":"` + id + `",` + images + `,` + extra + `}}}`
}

func story(videos ...string) string {
	var pages []string
	for _, v := range videos {
		pages = append(pages, `{"blocks":[{"block_type":1},{"block_type":3,"video":`+v+`}]}`)
	}
	return `"videos":null,"story_pin_data":{"pages":[` + strings.Join(pages, ",") + `]}`
}

var good = answer(`"title":" ","description":"Melipat\nkertas","closeup_attribution":{"full_name":"Pembuat Contoh"},"videos":` + list)

func serve(t *testing.T, handler http.HandlerFunc) (*Client, *webpagetest.Server) {
	t.Helper()
	files := webpagetest.MP4(t)
	c := New()
	s := webpagetest.Serve(t, c.HTTP, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "v1.pinimg.com" {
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
	for _, raw := range []string{"https://id.pinterest.com/pin/judul--" + id + "/", "https://pin.it/1aBcD"} {
		c, s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Host == "pin.it":
				http.Redirect(w, r, "https://api.pinterest.com/url_shortener/1aBcD/redirect/", http.StatusFound)
			case r.Host == "api.pinterest.com":
				http.Redirect(w, r, "https://www.pinterest.com/pin/"+id+"/sent/?invite_code=x", http.StatusFound)
			case r.Host == "www.pinterest.com" && r.URL.Path == "/resource/PinResource/get/":
				var q struct {
					Options struct {
						ID string `json:"id"`
					} `json:"options"`
				}
				json.Unmarshal([]byte(r.URL.Query().Get("data")), &q)
				if q.Options.ID != id || r.Header.Get("X-Pinterest-PWS-Handler") == "" {
					t.Errorf("asked %s", r.URL.RawQuery)
				}
				fmt.Fprint(w, good)
			default:
				t.Errorf("asked %s%s", r.Host, r.URL.Path)
			}
		})
		m, err := fetch(t, c, raw)
		if err != nil {
			t.Fatal(raw, err)
		}
		// The playlist, the second name of one file and the foreign one go.
		if m.ID != id || m.Title != "Melipat kertas" || m.Author != "Pembuat Contoh" || len(m.Streams) != 1 || m.Duration.Seconds() != 3 {
			t.Errorf("%s: %+v", raw, m)
		}
		if len(m.Thumbnails) != 2 {
			t.Errorf("thumbnails %+v", m.Thumbnails)
		}
		if th, _ := m.BestThumbnail(); th.URL != "https://i.pinimg.com/originals/p.jpg" {
			t.Errorf("thumbnail %q", th.URL)
		}
		if s.Hosts()["evil.example"] {
			t.Error("a foreign host was asked")
		}
	}
}

func TestStoryPin(t *testing.T) {
	c, _ := serve(t, text(200, answer(`"title":"Cerita",`+story(list))))
	m, err := fetch(t, c, "https://www.pinterest.com/pin/"+id+"/")
	if err != nil || len(m.Streams) != 1 || m.Title != "Cerita" {
		t.Errorf("%+v %v", m, err)
	}
}

func TestFailures(t *testing.T) {
	const long, short = "https://www.pinterest.com/pin/" + id + "/", "https://pin.it/1aBcD"
	gone := `{"resource_response":{"error":{"http_status":404},"data":null}}`
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, where, http.StatusFound) }
	}
	for name, c := range map[string]struct {
		link   string
		answer http.HandlerFunc
		code   apperr.Code
	}{
		"missing":       {long, text(404, gone), apperr.Unavailable},
		"missing, 200":  {long, text(200, gone), apperr.Unavailable},
		"unreadable":    {long, text(200, "<html>"), apperr.ServiceDown},
		"picture only":  {long, text(200, answer(`"videos":null,"story_pin_data":null`)), apperr.NoVideo},
		"story of none": {long, text(200, answer(`"videos":null,"story_pin_data":{"pages":[{"blocks":[{"block_type":1}]}]}`)), apperr.NoVideo},
		"two videos":    {long, text(200, answer(story(list, list))), apperr.Unsupported},
		"foreign files": {long, text(200, answer(`"videos":{"video_list":{"V_720P":{"url":"https://pinimg.com.evil.example/a.mp4"}}}`)), apperr.NoFormat},
		"403":           {long, text(403, ""), apperr.SourceRefused},
		"429":           {long, text(429, ""), apperr.RateLimited},
		"503":           {long, text(503, ""), apperr.ServiceDown},
		"led away":      {long, to("https://evil.example/pin/" + id + "/"), apperr.Unsupported},
		"short away":    {short, to("https://evil.example/pin/" + id + "/"), apperr.Unsupported},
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
