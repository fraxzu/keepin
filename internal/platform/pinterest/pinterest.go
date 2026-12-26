// Package pinterest reads the video of a public pin from what Pinterest's
// own page asks, signed out.
package pinterest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads pins. The zero value is not usable; see New.
type Client struct{ HTTP *http.Client }

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{HTTP: webpage.Client(func(u *url.URL) error {
		if webpage.OnHost(u, "pinterest.com", "pin.it", "pinimg.com") {
			return nil
		}
		return apperr.New(apperr.Unsupported, "the link led away from Pinterest")
	})}
}

type picture struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// video is the files of one video, by the site's names for them.
type video struct {
	List map[string]struct {
		picture
		Duration float64 `json:"duration"` // milliseconds
	} `json:"video_list"`
}

type pin struct {
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Images      map[string]picture `json:"images"`
	Video       *video             `json:"videos"`
	Story       *struct {
		Pages []struct {
			Blocks []struct {
				Video *video `json:"video"`
			} `json:"blocks"`
		} `json:"pages"`
	} `json:"story_pin_data"`
	By struct {
		Name string `json:"full_name"`
	} `json:"closeup_attribution"`
}

// Fetch reads the pin of l.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	at := l
	if l.ID == "" {
		var err error
		if at, err = webpage.Resolve(ctx, c.HTTP, l, map[string]string{"User-Agent": webpage.Desktop}); err != nil {
			return nil, err
		}
	}
	options, _ := json.Marshal(map[string]any{"options": map[string]string{"field_set_key": "unauth_react_main_pin", "id": at.ID}})
	body, _, err := webpage.Get(ctx, c.HTTP, "Pinterest", "https://www.pinterest.com/resource/PinResource/get/?"+url.Values{"data": {string(options)}}.Encode(),
		map[string]string{"User-Agent": webpage.Desktop, "Accept": "application/json", "X-Pinterest-PWS-Handler": "www/[username].js"})
	if err != nil {
		return nil, err
	}
	var a struct {
		Resource *struct {
			Data *pin `json:"data"`
		} `json:"resource_response"`
	}
	if json.Unmarshal(body, &a) != nil || a.Resource == nil {
		return nil, apperr.New(apperr.ServiceDown, "Pinterest's answer is not readable")
	}
	p := a.Resource.Data
	if p == nil || p.ID == "" {
		return nil, apperr.New(apperr.Unavailable, "Pinterest names no such pin")
	}
	var videos []*video
	if p.Video != nil && len(p.Video.List) > 0 {
		videos = append(videos, p.Video)
	}
	if p.Story != nil && len(videos) == 0 {
		for _, page := range p.Story.Pages {
			for _, b := range page.Blocks {
				if b.Video != nil && len(b.Video.List) > 0 {
					videos = append(videos, b.Video)
				}
			}
		}
	}
	switch {
	case len(videos) == 0:
		return nil, apperr.New(apperr.NoVideo, "the pin holds no video")
	case len(videos) > 1:
		return nil, apperr.New(apperr.Unsupported, "the pin holds %d videos", len(videos))
	}
	caption := p.Title
	if strings.TrimSpace(caption) == "" {
		caption = p.Description
	}
	out := ytdlp.Post{ID: p.ID, Title: webpage.Title(caption, "Pinterest "+p.ID), Author: p.By.Name}
	for _, i := range p.Images {
		if webpage.Allowed([]string{i.URL}, "pinimg.com") != "" && i.Width >= 236 {
			out.Thumbnails = append(out.Thumbnails, platform.Thumbnail{URL: i.URL, Width: i.Width, Height: i.Height})
		}
	}
	slices.SortFunc(out.Thumbnails, func(a, b platform.Thumbnail) int { return b.Width - a.Width })
	seen := map[string]bool{}
	for name, f := range videos[0].List {
		u, err := url.Parse(f.URL)
		// The other entries are playlists of the same picture.
		if err != nil || !webpage.OnHost(u, "pinimg.com") || !strings.HasSuffix(u.Path, ".mp4") || seen[f.URL] {
			continue
		}
		seen[f.URL] = true
		out.Duration = max(out.Duration, time.Duration(f.Duration)*time.Millisecond)
		// The size stated is the upload's, not the file's: the file is read.
		out.Files = append(out.Files, ytdlp.File{ID: strings.ToLower(name), URL: f.URL})
	}
	slices.SortFunc(out.Files, func(a, b ytdlp.File) int { return strings.Compare(a.ID, b.ID) })
	return ytdlp.FromPost(ctx, c.HTTP, l, out, "")
}
