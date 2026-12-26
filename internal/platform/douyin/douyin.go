// Package douyin reads a public Douyin video from the page its share links
// open, signed out. Neither yt-dlp, which asks for a browser's cookies, nor
// tikwm.com reads Douyin. A page without the video, such as one with a check
// that a person is there, ends the lookup: nothing here signs in or solves a
// check (PRD 6.1).
package douyin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads share pages. The zero value is not usable; see New.
type Client struct {
	HTTP *http.Client
	// Share and Files are where the pages and the files are asked; tests
	// replace them.
	Share, Files string
	// PictureAllowed decides which picture addresses are accepted.
	PictureAllowed func(*url.URL) bool
	page           func(string) string
}

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{
		HTTP:  webpage.Client(onDouyin),
		Share: "https://www.iesdouyin.com/share/video/",
		Files: "https://aweme.snssdk.com/aweme/v1/play/",
		PictureAllowed: func(u *url.URL) bool {
			return webpage.OnHost(u, "douyinpic.com", "byteimg.com", "zjcdn.com")
		},
		page: func(address string) string { return address },
	}
}

// onDouyin accepts the site, its share pages, and the servers its files are
// passed on to.
func onDouyin(u *url.URL) error {
	if webpage.OnHost(u, "douyin.com", "iesdouyin.com", "snssdk.com", "douyinvod.com", "zjcdn.com", "douyincdn.com", "bytecdn.cn", "bytetos.com") {
		return nil
	}
	return apperr.New(apperr.Unsupported, "the link led away from Douyin")
}

var (
	data    = regexp.MustCompile(`(?s)window\._ROUTER_DATA\s*=\s*(\{.*?\})\s*</script>`)
	shared  = regexp.MustCompile(`/(?:share/)?(video|note|slides)/(\d+)`)
	videoID = regexp.MustCompile(`^[0-9a-z]{16,64}$`)
)

type answer struct {
	Loader map[string]json.RawMessage `json:"loaderData"`
}

type loaded struct {
	Info struct {
		Items []item `json:"item_list"`
	} `json:"videoInfoRes"`
}

type item struct {
	ID     string            `json:"aweme_id"`
	Text   string            `json:"desc"`
	Images []json.RawMessage `json:"images"`
	Author struct {
		Name string `json:"nickname"`
	} `json:"author"`
	Video struct {
		Play struct {
			URI string `json:"uri"`
		} `json:"play_addr"`
		Cover struct {
			URLs []string `json:"url_list"`
		} `json:"cover"`
		Width    int     `json:"width"`
		Height   int     `json:"height"`
		Duration float64 `json:"duration"` // milliseconds
	} `json:"video"`
}

// Fetch reads the video of l. A short link is followed once, to learn which
// video it names.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	address := l.URL
	if l.ID != "" {
		address = c.Share + l.ID + "/"
	}
	body, end, err := webpage.Get(ctx, c.HTTP, "Douyin", c.page(address), map[string]string{
		"User-Agent": webpage.Phone, "Accept": "text/html,*/*;q=0.8", "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.5"})
	if err != nil {
		return nil, err
	}
	id := l.ID
	if m := shared.FindStringSubmatch(end.Path); m != nil {
		if m[1] != "video" {
			return nil, apperr.New(apperr.NoVideo, "the post holds pictures")
		}
		id = m[2]
	}
	if id == "" {
		return nil, apperr.New(apperr.Unsupported, "the short link names no video")
	}
	post, err := find(body, id)
	if err != nil {
		return nil, err
	}
	out := ytdlp.Post{ID: id, Title: webpage.Title(post.Text, "Douyin "+id), Author: post.Author.Name,
		Duration: time.Duration(post.Video.Duration) * time.Millisecond}
	for _, raw := range post.Video.Cover.URLs {
		if u, err := url.Parse(raw); err == nil && c.PictureAllowed(u) {
			out.Thumbnails = append(out.Thumbnails, platform.Thumbnail{URL: raw, Width: max(post.Video.Width, 1), Height: max(post.Video.Height, 1)})
			break
		}
	}
	// The page names no sizes. A size the video lacks is answered with
	// another one, so each file is read for what it is.
	for _, ratio := range []string{"1080p", "720p"} {
		q := url.Values{"video_id": {post.Video.Play.URI}, "ratio": {ratio}, "line": {"0"}}
		out.Files = append(out.Files, ytdlp.File{ID: ratio, URL: c.Files + "?" + q.Encode(), Header: map[string]string{"User-Agent": webpage.Phone}})
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, out, "")
}

// find takes the post id out of the page's data.
func find(body []byte, id string) (*item, error) {
	m := data.FindSubmatch(body)
	var a answer
	if m == nil || json.Unmarshal(m[1], &a) != nil {
		return nil, apperr.New(apperr.SourceRefused, "Douyin's page holds no data")
	}
	for name, raw := range a.Loader {
		var in loaded
		if !strings.Contains(name, "page") || json.Unmarshal(raw, &in) != nil {
			continue
		}
		for i := range in.Info.Items {
			it := &in.Info.Items[i]
			switch {
			case it.ID != id:
				continue
			case len(it.Images) > 0:
				return nil, apperr.New(apperr.NoVideo, "the post holds pictures")
			case !videoID.MatchString(it.Video.Play.URI):
				return nil, apperr.New(apperr.NoVideo, "the post names no video file")
			}
			return it, nil
		}
	}
	return nil, apperr.New(apperr.Unavailable, "Douyin's page holds no public video")
}
