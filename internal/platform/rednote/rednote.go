// Package rednote reads the video of a public RedNote (Xiaohongshu) post
// from the page the site gives a phone, signed out. The site opens many
// posts only in its app, or for as long as the share link's token lasts;
// those end the lookup. The file is the one its page plays, with the site's
// mark in the picture.
package rednote

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads posts. The zero value is not usable; see New.
type Client struct{ HTTP *http.Client }

var media = []string{"rednotecdn.com", "xhscdn.com"}

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{HTTP: webpage.Client(func(u *url.URL) error {
		if webpage.OnHost(u, append([]string{"xiaohongshu.com", "rednote.com", "xhslink.com", "xhslink.cn"}, media...)...) {
			return nil
		}
		return apperr.New(apperr.Unsupported, "the link led away from RedNote")
	})}
}

type stream struct {
	URL     string   `json:"masterUrl"`
	Backup  []string `json:"backupUrls"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	Bitrate int64    `json:"avgBitrate"`
}

type note struct {
	ID    string `json:"noteId"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Text  string `json:"desc"`
	User  struct {
		Name string `json:"nickName"`
	} `json:"user"`
	Images []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"imageList"`
	Video struct {
		Media struct {
			Stream struct {
				H264 []stream `json:"h264"`
			} `json:"stream"`
			Video struct {
				Duration float64 `json:"duration"` // seconds
			} `json:"video"`
		} `json:"media"`
	} `json:"video"`
}

// Fetch reads the post of l.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	header := map[string]string{"User-Agent": webpage.IPhone, "Accept": "text/html,*/*;q=0.8", "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.5"}
	at := l
	if l.ID == "" {
		var err error
		if at, err = webpage.Resolve(ctx, c.HTTP, l, header); err != nil {
			return nil, err
		}
	}
	body, end, err := webpage.Get(ctx, c.HTTP, "RedNote", at.URL, header)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(end.Path, "/404"):
		return nil, apperr.New(apperr.Unavailable, "RedNote does not show the post")
	case strings.HasPrefix(end.Path, "/login"):
		return nil, apperr.New(apperr.Restricted, "RedNote asks to sign in")
	}
	var page struct {
		Note struct {
			Data struct {
				Note note `json:"noteData"`
			} `json:"data"`
		} `json:"noteData"`
	}
	_, after, ok := bytes.Cut(body, []byte("window.__INITIAL_STATE__="))
	if !ok || json.NewDecoder(bytes.NewReader(defined(after))).Decode(&page) != nil {
		return nil, apperr.New(apperr.SourceRefused, "RedNote's page holds no data")
	}
	n := page.Note.Data.Note
	switch {
	case n.ID != at.ID:
		return nil, apperr.New(apperr.Unavailable, "RedNote's page does not hold the post")
	case n.Type != "video":
		return nil, apperr.New(apperr.NoVideo, "the post holds pictures")
	}
	caption := n.Title
	if caption == "" {
		caption = n.Text
	}
	out := ytdlp.Post{ID: n.ID, Title: webpage.Title(caption, "RedNote "+n.ID), Author: n.User.Name,
		Duration: time.Duration(n.Video.Media.Video.Duration) * time.Second}
	for _, i := range n.Images {
		if u := webpage.Allowed([]string{i.URL}, media...); u != "" {
			out.Thumbnails = append(out.Thumbnails, platform.Thumbnail{URL: u, Width: i.Width, Height: i.Height})
			break
		}
	}
	for i, s := range n.Video.Media.Stream.H264 {
		if u := webpage.Allowed(append([]string{s.URL}, s.Backup...), media...); u != "" {
			out.Files = append(out.Files, ytdlp.File{ID: "h264-" + strconv.Itoa(i), URL: u, Width: s.Width, Height: s.Height, Bitrate: s.Bitrate})
		}
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, out, "")
}

// defined makes JSON of the page's script object: undefined becomes null,
// but not inside a text.
func defined(b []byte) []byte {
	out := make([]byte, 0, len(b))
	text := false
	for i := 0; i < len(b); i++ {
		switch {
		case text && b[i] == '\\' && i+1 < len(b):
			out = append(out, b[i])
			i++
		case b[i] == '"':
			text = !text
		case !text && bytes.HasPrefix(b[i:], []byte("undefined")):
			out = append(out, "null"...)
			i += len("undefined") - 1
			continue
		}
		out = append(out, b[i])
	}
	return out
}
