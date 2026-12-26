// Package shopee reads a video shared from Shopee Video, from the page its
// share links open. The site gives one file, with Shopee's mark and end card
// in the picture; Keepin saves it as it is given.
package shopee

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads share pages. The zero value is not usable; see New.
type Client struct{ HTTP *http.Client }

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{HTTP: webpage.Client(func(u *url.URL) error {
		if l, err := link.Parse(u.String()); err == nil && u.Scheme == "https" && l.Platform == link.Shopee || webpage.OnHost(u, "susercontent.com") {
			return nil
		}
		return apperr.New(apperr.Unsupported, "the link led away from Shopee Video")
	})}
}

var data = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__"[^>]*>(.*?)</script>`)

// Fetch reads the video of l. A short link can also lead to a product or a
// shop, which is not a video.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	header := map[string]string{"User-Agent": webpage.Phone}
	at := l
	if l.ID == "" {
		var err error
		if at, err = webpage.Resolve(ctx, c.HTTP, l, header); err != nil {
			return nil, err
		}
	}
	body, _, err := webpage.Get(ctx, c.HTTP, "Shopee", at.URL, header)
	if err != nil {
		return nil, err
	}
	var page struct {
		Props struct {
			Page struct {
				Media struct {
					Video struct {
						URL      string  `json:"watermarkVideoUrl"`
						Caption  string  `json:"caption"`
						Cover    string  `json:"watermarkCoverUrl"`
						Duration float64 `json:"duration"` // milliseconds, without the end card
					} `json:"video"`
					User struct {
						Name string `json:"videoUserName"`
					} `json:"userInfo"`
				} `json:"mediaInfo"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	m := data.FindSubmatch(body)
	if m == nil || json.Unmarshal(m[1], &page) != nil {
		return nil, apperr.New(apperr.SourceRefused, "Shopee's page holds no data")
	}
	v := page.Props.Page.Media.Video
	file := webpage.Allowed([]string{v.URL}, "susercontent.com")
	if file == "" {
		return nil, apperr.New(apperr.Unavailable, "Shopee's page holds no video")
	}
	name := page.Props.Page.Media.User.Name
	out := ytdlp.Post{ID: at.ID, Title: webpage.Title(v.Caption, "Shopee Video "+name), Author: name,
		Duration: time.Duration(v.Duration) * time.Millisecond, Files: []ytdlp.File{{ID: "mp4", URL: file}}}
	if u := webpage.Allowed([]string{v.Cover}, "susercontent.com"); u != "" {
		out.Thumbnails = []platform.Thumbnail{{URL: u, Width: 1, Height: 1}}
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, out, "")
}
