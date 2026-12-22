// Package facebook reads a public Facebook video from its own page, signed
// out, for hosts that do not run yt-dlp (Android). It asks for the page
// once. A page that wants a sign-in, or an answer that refuses, ends the
// lookup: nothing here signs in, solves a check or tries another way in
// (PRD 6.1).
package facebook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// maxPage bounds a page; a video's is about 1 MB.
const maxPage = 12 << 20

// agent asks for the desktop page, the only one that carries the files.
const agent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

// Client reads pages. The zero value is not usable; see New.
type Client struct {
	HTTP *http.Client
	// MediaAllowed decides which file URLs are accepted: HTTPS files of
	// Facebook's own servers. Tests replace it.
	MediaAllowed func(*url.URL) bool
	// page gives the address asked for; tests replace it.
	page func(link.Link) string
}

// New returns a client that never leaves Facebook and keeps no cookies.
func New() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return apperr.New(apperr.Unavailable, "too many redirects")
			}
			return onFacebook(req.URL)
		}},
		MediaAllowed: func(u *url.URL) bool {
			return u.Scheme == "https" && u.Port() == "" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".fbcdn.net")
		},
		page: func(l link.Link) string { return l.URL },
	}
}

func onFacebook(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" || !(host == "facebook.com" || strings.HasSuffix(host, ".facebook.com") || host == "fb.watch") {
		return apperr.New(apperr.Unsupported, "the link led away from Facebook")
	}
	if strings.HasPrefix(u.Path, "/login") || strings.HasPrefix(u.Path, "/checkpoint") {
		return apperr.New(apperr.Restricted, "Facebook asks to sign in")
	}
	return nil
}

// Fetch reads the video of l.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.page(l), nil)
	if err != nil {
		return nil, apperr.Wrap(apperr.InvalidLink, err, "the page's address")
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-us,en;q=0.5")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	res, err := c.HTTP.Do(req)
	if err != nil {
		var ae *apperr.Error
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.As(err, &ae):
			return nil, ae
		}
		return nil, apperr.New(apperr.Offline, "Facebook's page did not answer")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Unauthorized, Detail: "Facebook's page answered 401"}
	case res.StatusCode == http.StatusForbidden:
		return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden, Detail: "Facebook's page answered 403"}
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, apperr.New(apperr.RateLimited, "Facebook's page answered 429")
	case res.StatusCode >= 500:
		return nil, apperr.New(apperr.ServiceDown, "Facebook's page answered %d", res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return nil, apperr.New(apperr.Unavailable, "Facebook's page answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.New(apperr.Offline, "Facebook's page ended early")
	}
	p, err := c.read(body, l.ID, res.Request.URL)
	if err != nil {
		return nil, err
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, p, "")
}

type video struct {
	ID       string  `json:"id"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Live     bool    `json:"is_live_streaming"`
	Millis   float64 `json:"playable_duration_in_ms"`
	Delivery *struct {
		SD string `json:"browser_native_sd_url"`
		HD string `json:"browser_native_hd_url"`
	} `json:"videoDeliveryLegacyFields"`
	// Older pages keep the files beside the video's own fields.
	SD        string `json:"browser_native_sd_url"`
	HD        string `json:"browser_native_hd_url"`
	Preferred struct {
		Image struct {
			URI string `json:"uri"`
		} `json:"image"`
	} `json:"preferred_thumbnail"`
}

func (v video) files() (sd, hd string) {
	if v.Delivery != nil {
		return v.Delivery.SD, v.Delivery.HD
	}
	return v.SD, v.HD
}

type tracks struct {
	VideoID string `json:"video_id"`
	List    []struct {
		ID        string `json:"representation_id"`
		Mime      string `json:"mime_type"`
		Codecs    string `json:"codecs"`
		URL       string `json:"base_url"`
		Bandwidth int64  `json:"bandwidth"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"representations"`
}

var (
	scripts = regexp.MustCompile(`(?s)<script type="application/json"[^>]*>(.*?)</script>`)
	titleRe = regexp.MustCompile(`(?s)<title[^>]*>(.*?)</title>`)
	imageRe = regexp.MustCompile(`<meta property="og:image" content="([^"]+)"`)
	pageID  = regexp.MustCompile(`/(?:reel|videos(?:/[^/]+)?)/(\d+)/?$`)
)

// read finds the video the page is about. A page also names videos it
// suggests: only the one the link or the page's address names is taken, or
// the only one there is.
func (c *Client) read(body []byte, id string, page *url.URL) (ytdlp.Post, error) {
	if m := pageID.FindStringSubmatch(page.Path); m != nil {
		id = m[1]
	} else if v := page.Query().Get("v"); v != "" {
		id = v
	}
	videos, dash := map[string]video{}, map[string]tracks{}
	for _, m := range scripts.FindAllSubmatch(body, -1) {
		if !bytes.Contains(m[1], []byte("browser_native_")) {
			continue
		}
		var tree any
		if json.Unmarshal(m[1], &tree) == nil {
			walk(tree, 0, videos, dash)
		}
	}
	v, ok := videos[id]
	if !ok {
		if len(videos) > 1 {
			return ytdlp.Post{}, apperr.New(apperr.Unsupported, "the page holds %d videos; paste the link of one", len(videos))
		}
		for _, only := range videos {
			v, ok = only, true
		}
	}
	if !ok {
		if bytes.Contains(body, []byte("login_form")) {
			return ytdlp.Post{}, apperr.New(apperr.Restricted, "Facebook shows this post only signed in")
		}
		return ytdlp.Post{}, apperr.New(apperr.Unavailable, "the page holds no public video")
	}
	if v.Live {
		return ytdlp.Post{}, apperr.New(apperr.Unsupported, "live streams are outside v1")
	}
	p := ytdlp.Post{ID: v.ID, PageURL: "https://www.facebook.com/watch/?v=" + v.ID,
		Duration: time.Duration(v.Millis) * time.Millisecond}
	p.Title, p.Author = titleOf(body)
	if p.Title == "" {
		p.Title = "Facebook " + v.ID
	}
	// The page's own picture may be the reel's or a crop of it, of a size
	// not stated: it comes second.
	picture := func(raw string, w, h int) {
		if u, err := url.Parse(raw); err == nil && raw != "" && c.MediaAllowed(u) {
			p.Thumbnails = append(p.Thumbnails, platform.Thumbnail{URL: raw, Width: max(w, 1), Height: max(h, 1)})
		}
	}
	if m := imageRe.FindSubmatch(body); m != nil {
		if raw := html.UnescapeString(string(m[1])); raw != v.Preferred.Image.URI {
			picture(raw, 1, 1)
		}
	}
	picture(v.Preferred.Image.URI, v.Width, v.Height)
	add := func(f ytdlp.File) {
		if u, err := url.Parse(f.URL); err == nil && f.URL != "" && c.MediaAllowed(u) {
			p.Files = append(p.Files, f)
		}
	}
	// These hold picture and sound together.
	sd, hd := v.files()
	add(ytdlp.File{ID: "hd", URL: hd})
	add(ytdlp.File{ID: "sd", URL: sd})
	for _, r := range dash[v.ID].List {
		f := ytdlp.File{ID: r.ID, URL: r.URL, Bitrate: r.Bandwidth, Width: r.Width, Height: r.Height}
		switch {
		case r.Mime == "video/mp4" && (strings.HasPrefix(r.Codecs, "avc1") || strings.HasPrefix(r.Codecs, "av01")):
			f.VideoCodec, f.AudioCodec = r.Codecs, "none"
		case r.Mime == "audio/mp4" && strings.HasPrefix(r.Codecs, "mp4a"):
			f.VideoCodec, f.AudioCodec = "none", r.Codecs
		default:
			continue // VP9, which Keepin does not save in MP4
		}
		add(f)
	}
	return p, nil
}

// maxDepth bounds the walk; a page's data is about 40 deep.
const maxDepth = 200

func walk(n any, depth int, videos map[string]video, dash map[string]tracks) {
	if depth > maxDepth {
		return
	}
	switch n := n.(type) {
	case []any:
		for _, v := range n {
			walk(v, depth+1, videos, dash)
		}
	case map[string]any:
		_, nested := n["videoDeliveryLegacyFields"]
		_, flat := n["browser_native_sd_url"]
		if _, own := n["is_live_streaming"]; nested || flat && own {
			var v video
			if remarshal(n, &v) {
				if sd, hd := v.files(); v.ID != "" && (sd != "" || hd != "" || v.Live) {
					videos[v.ID] = v
				}
			}
		}
		if _, ok := n["representations"]; ok {
			var t tracks
			if remarshal(n, &t) && t.VideoID != "" {
				dash[t.VideoID] = t
			}
		}
		for _, v := range n {
			walk(v, depth+1, videos, dash)
		}
	}
}

func remarshal(from map[string]any, to any) bool {
	b, err := json.Marshal(from)
	return err == nil && json.Unmarshal(b, to) == nil
}

// titleOf reads "caption | page name".
func titleOf(body []byte) (title, author string) {
	m := titleRe.FindSubmatch(body)
	if m == nil {
		return "", ""
	}
	t := strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " ")
	t = strings.TrimSuffix(t, " | Facebook")
	if i := strings.LastIndex(t, " | "); i > 0 {
		t, author = t[:i], t[i+3:]
	}
	if t == "Facebook" {
		return "", author
	}
	if r := []rune(t); len(r) > 120 {
		t = strings.TrimSpace(string(r[:119])) + "…"
	}
	return t, author
}
