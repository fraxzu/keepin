package engine

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/youtube"
)

const (
	// maxThumbnail bounds a thumbnail download.
	maxThumbnail = 4 << 20
	// thumbnailTries is how many of a media's pictures are tried, and
	// thumbnailWait how long each may take.
	thumbnailTries = 6
	thumbnailWait  = 10 * time.Second
	// sharp is the longer side, in pixels, a preview looks sharp with.
	sharp = 640
)

// Thumbnail downloads the media's largest thumbnail, or the next one when
// it cannot be had.
func (e *Engine) Thumbnail(ctx context.Context, m *platform.Media) ([]byte, error) {
	list := slices.Clone(m.Thumbnails)
	slices.Reverse(list) // the last among equals comes first
	slices.SortStableFunc(list, func(a, b platform.Thumbnail) int { return b.Width*b.Height - a.Width*a.Height })
	return e.picture(ctx, list, nil)
}

// Picture downloads a thumbnail that accept, which decodes it, takes. The
// first tried has the video's own shape and is sharp without being the
// platform's full-size original; the others follow when a server refuses
// one, it is too large, or accept cannot read it.
func (e *Engine) Picture(ctx context.Context, m *platform.Media, accept func([]byte) error) ([]byte, error) {
	return e.picture(ctx, pictures(m), accept)
}

// pictures are the media's thumbnails in the order Picture tries them.
func pictures(m *platform.Media) []platform.Thumbnail {
	var w, h int
	for _, s := range m.Streams {
		if s.Width*s.Height > w*h {
			w, h = s.Width, s.Height
		}
	}
	list := slices.Clone(m.Thumbnails)
	if m.Platform == string(link.YouTube) && m.ID != "" {
		// Public names of every video's picture. A Short's other pictures
		// lie on their side.
		at := "https://i.ytimg.com/vi/" + url.PathEscape(m.ID) + "/"
		if h > w {
			list = append(list, platform.Thumbnail{URL: at + "oardefault.jpg", Width: 720, Height: 1280})
		}
		list = append(list, platform.Thumbnail{URL: at + "hqdefault.jpg", Width: 1, Height: 1})
	}
	// Sizes this small are a ratio, or stand for none stated.
	known := func(t platform.Thumbnail) bool { return t.Width > 16 && t.Height > 16 }
	other := func(t platform.Thumbnail) bool {
		return known(t) && w*h > 0 && w != h && (t.Height > t.Width) != (h > w)
	}
	rank := func(t platform.Thumbnail) int {
		switch long := max(t.Width, t.Height); {
		case other(t):
			return 3
		case !known(t):
			return 1
		case long < sharp:
			return 2
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b platform.Thumbnail) int {
		ra, rb := rank(a), rank(b)
		size := a.Width*a.Height - b.Width*b.Height
		switch {
		case ra != rb:
			return ra - rb
		case ra == 0:
			return size // sharp: the smaller loads sooner
		case ra == 1:
			return 0
		}
		return -size
	})
	return list
}

func (e *Engine) picture(ctx context.Context, list []platform.Thumbnail, accept func([]byte) error) ([]byte, error) {
	err := error(apperr.New(apperr.Unavailable, "no thumbnail"))
	seen := map[string]bool{}
	for _, t := range list {
		if seen[t.URL] {
			continue
		}
		if len(seen) == thumbnailTries {
			break
		}
		seen[t.URL] = true
		var b []byte
		if b, err = e.fetchPicture(ctx, t.URL); err == nil && accept != nil {
			err = accept(b)
		}
		if err == nil {
			return b, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, err
}

func (e *Engine) fetchPicture(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return nil, apperr.New(apperr.Unavailable, "thumbnail URL is not HTTPS")
	}
	ctx, cancel := context.WithTimeout(ctx, thumbnailWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	res, err := e.HTTP.Do(req)
	if err != nil {
		return nil, youtube.NetworkError(ctx, err, "fetching the thumbnail")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, apperr.New(apperr.Unavailable, "thumbnail answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxThumbnail+1))
	if err != nil {
		return nil, youtube.NetworkError(ctx, err, "reading the thumbnail")
	}
	if len(b) > maxThumbnail {
		return nil, apperr.New(apperr.Unavailable, "thumbnail too large")
	}
	return b, nil
}
