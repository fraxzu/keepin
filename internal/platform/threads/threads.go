// Package threads reads the video of a public Threads post from its page,
// signed out. yt-dlp does not read Threads.
package threads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads posts. The zero value is not usable; see New.
type Client struct{ HTTP *http.Client }

var media = []string{"fbcdn.net", "cdninstagram.com"}

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{HTTP: webpage.Client(func(u *url.URL) error {
		if webpage.OnHost(u, append([]string{"threads.com", "threads.net"}, media...)...) {
			return nil
		}
		if webpage.OnHost(u, "instagram.com") {
			return apperr.New(apperr.Restricted, "Threads asks to sign in")
		}
		return apperr.New(apperr.Unsupported, "the link led away from Threads")
	})}
}

type post struct {
	Code    string `json:"code"`
	Width   int    `json:"original_width"`
	Height  int    `json:"original_height"`
	Caption struct {
		Text string `json:"text"`
	} `json:"caption"`
	User struct {
		Name string `json:"username"`
	} `json:"user"`
	Versions []struct {
		URL string `json:"url"`
	} `json:"video_versions"`
	Pictures struct {
		Candidates []platform.Thumbnail `json:"candidates"`
	} `json:"image_versions2"`
	Several []post `json:"carousel_media"`
}

var blocks = regexp.MustCompile(`(?s)<script type="application/json"[^>]*\bdata-sjs\b[^>]*>(.*?)</script>`)

// Fetch reads the post of l.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	// The site gives the post's data only to what looks like a page load.
	body, end, err := webpage.Get(ctx, c.HTTP, "Threads", "https://www.threads.com/t/"+l.ID, map[string]string{
		"User-Agent": webpage.Desktop, "Accept": "text/html,application/xhtml+xml,*/*;q=0.8", "Accept-Language": "en-US,en;q=0.9", "Sec-Fetch-Mode": "navigate"})
	if err != nil {
		return nil, err
	}
	if end.Query().Get("error") != "" {
		return nil, apperr.New(apperr.Unavailable, "Threads knows no such post")
	}
	p, data := find(body, l.ID)
	switch {
	case p == nil && !data:
		return nil, apperr.New(apperr.SourceRefused, "Threads' page holds no data")
	case p == nil:
		return nil, apperr.New(apperr.Unavailable, "Threads' page does not hold the post")
	}
	videos := []post{}
	for _, one := range append([]post{*p}, p.Several...) {
		if len(one.Versions) > 0 {
			videos = append(videos, one)
		}
	}
	switch {
	case len(videos) == 0:
		return nil, apperr.New(apperr.NoVideo, "the post holds no video")
	case len(videos) > 1:
		return nil, apperr.New(apperr.Unsupported, "the post holds %d videos; paste the link of one", len(videos))
	}
	v := videos[0]
	out := ytdlp.Post{ID: l.ID, Title: webpage.Title(p.Caption.Text, "Threads "+l.ID), Author: p.User.Name}
	for _, t := range v.Pictures.Candidates {
		if webpage.Allowed([]string{t.URL}, media...) != "" {
			out.Thumbnails = append(out.Thumbnails, t)
		}
	}
	// The versions are mostly one file under several names.
	seen := map[string]bool{}
	for i, f := range v.Versions {
		u, err := url.Parse(f.URL)
		if err != nil || !webpage.OnHost(u, media...) || seen[u.Path] {
			continue
		}
		seen[u.Path] = true
		out.Files = append(out.Files, ytdlp.File{ID: "mp4-" + strconv.Itoa(i), URL: f.URL})
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, out, "")
}

// find looks for the post with code in the page's data. The page also holds
// the posts it answers or quotes and related ones: only the one asked for
// counts. data tells whether there was any.
func find(body []byte, code string) (p *post, data bool) {
	for _, m := range blocks.FindAllSubmatch(body, -1) {
		var v any
		if json.Unmarshal(m[1], &v) != nil {
			continue
		}
		if raw := walk(v, code, &data); raw != nil {
			b, _ := json.Marshal(raw)
			p = new(post)
			if json.Unmarshal(b, p) == nil {
				return p, true
			}
		}
	}
	return nil, data
}

func walk(v any, code string, data *bool) map[string]any {
	switch v := v.(type) {
	case map[string]any:
		if _, is := v["video_versions"]; is {
			*data = true
			if v["code"] == code {
				return v
			}
		}
		for _, in := range v {
			if found := walk(in, code, data); found != nil {
				return found
			}
		}
	case []any:
		for _, in := range v {
			if found := walk(in, code, data); found != nil {
				return found
			}
		}
	}
	return nil
}
