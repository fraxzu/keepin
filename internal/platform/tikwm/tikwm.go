// Package tikwm finds a public TikTok video through tikwm.com, a third
// party the owner chose (2026-12-22) and Keepin's web app uses too, for
// hosts that do not run yt-dlp (Android). The post's link is sent to that
// service. The files come from TikTok's own media servers, without the
// watermark.
package tikwm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Route marks media found through tikwm.com (platform.Media.Route).
const Route = "tikwm"

// maxAnswer bounds an answer; a usual one is about 5 KB.
const maxAnswer = 4 << 20

// Client asks tikwm.com. The zero value is not usable; see New.
type Client struct {
	HTTP     *http.Client
	Endpoint string
	// MediaAllowed decides which file and picture URLs are accepted. Tests
	// replace it.
	MediaAllowed func(*url.URL) bool
	// Every is the pause the service asks between two requests of one
	// address: free use is one a second.
	Every time.Duration

	mu   sync.Mutex
	last time.Time
}

// New returns a client that keeps no cookies.
func New() *Client {
	c := &Client{Endpoint: "https://www.tikwm.com/api/", MediaAllowed: allowed, Every: 1200 * time.Millisecond}
	c.HTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !c.MediaAllowed(req.URL) {
			return apperr.New(apperr.Unavailable, "the answer led to an unknown server")
		}
		return nil
	}}
	return c
}

// hosts serve TikTok's files. tikwm.com itself passes some of them on.
var hosts = []string{"tiktokcdn.com", "tiktokcdn-us.com", "tiktokcdn-eu.com", "tiktokv.com", "tiktokv.us", "tiktokv.eu", "tiktok.com", "tikwm.com"}

func allowed(u *url.URL) bool {
	if u.Scheme != "https" || u.Port() != "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

type answer struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"` // an object, or an empty list on failure
}

type post struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Duration float64           `json:"duration"`
	Cover    string            `json:"cover"`
	Origin   string            `json:"origin_cover"`
	Play     string            `json:"play"`
	HDPlay   string            `json:"hdplay"`
	Size     int64             `json:"size"`
	HDSize   int64             `json:"hd_size"`
	Images   []json.RawMessage `json:"images"`
	Author   struct {
		Name string `json:"nickname"`
		User string `json:"unique_id"`
	} `json:"author"`
}

// Fetch finds the video of l. A service that asks to slow down is asked
// once more after its pause. Any other failure is final.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	a, err := c.ask(ctx, l.URL)
	if apperr.Is(err, apperr.RateLimited) {
		a, err = c.ask(ctx, l.URL)
	}
	if err != nil {
		return nil, err
	}
	var p post
	if err := json.Unmarshal(a.Data, &p); err != nil || p.ID == "" {
		return nil, apperr.New(apperr.Unavailable, "tikwm named no video")
	}
	if l.ID != "" && p.ID != l.ID {
		return nil, apperr.New(apperr.Unavailable, "tikwm answered with another post")
	}
	// A slideshow's "play" is only its music.
	if len(p.Images) > 0 {
		return nil, apperr.New(apperr.NoVideo, "the post is a slideshow")
	}
	out := ytdlp.Post{ID: p.ID, Title: title(p), Author: p.Author.Name, Duration: time.Duration(p.Duration * float64(time.Second))}
	if out.Author == "" {
		out.Author = p.Author.User
	}
	// The whole frame, a WebP, before the smaller JPEG cut out of its middle.
	for _, raw := range []string{p.Origin, p.Cover} {
		if u := c.media(raw); u != "" {
			// The service states no size; pictures are upright.
			out.Thumbnails = append(out.Thumbnails, platform.Thumbnail{URL: u, Width: 9, Height: 16})
		}
	}
	add := func(id, raw string, size int64) {
		if u := c.media(raw); u != "" {
			f := ytdlp.File{ID: id, URL: u}
			if p.Duration > 0 {
				f.Bitrate = int64(float64(size) * 8 / p.Duration)
			}
			out.Files = append(out.Files, f)
		}
	}
	add("hd", p.HDPlay, p.HDSize)
	// Often the very same file under both names.
	if len(out.Files) == 0 || p.Size == 0 || p.Size != p.HDSize {
		add("sd", p.Play, p.Size)
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, out, Route)
}

// limited matches the service's own words, such as "Free Api Limit: 1
// request/second."
var limited = regexp.MustCompile(`(?i)limit|request/second|too many`)

func (c *Client) ask(ctx context.Context, page string) (*answer, error) {
	if err := c.turn(ctx); err != nil {
		return nil, err
	}
	form := url.Values{"url": {page}, "hd": {"1"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, network(ctx, err)
	}
	defer res.Body.Close()
	switch code := res.StatusCode; {
	case code == http.StatusUnauthorized:
		return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Unauthorized, Detail: "tikwm answered 401"}
	case code == http.StatusForbidden:
		return nil, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden, Detail: "tikwm answered 403"}
	case code == http.StatusTooManyRequests:
		return nil, apperr.New(apperr.RateLimited, "tikwm answered 429")
	case code >= 500:
		return nil, apperr.New(apperr.ServiceDown, "tikwm answered %d", code)
	case code != http.StatusOK:
		return nil, apperr.New(apperr.Unavailable, "tikwm answered %d", code)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return nil, network(ctx, err)
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, apperr.New(apperr.ServiceDown, "tikwm's answer is not readable")
	}
	switch {
	case a.Code == 0:
		return &a, nil
	case limited.MatchString(a.Msg):
		return nil, apperr.New(apperr.RateLimited, "tikwm asks to slow down")
	}
	// It says the same of a removed post and of one TikTok gives no
	// signed-out visitor, such as an episode of its short dramas.
	return nil, apperr.New(apperr.NotGiven, "tikwm could not read the post")
}

// turn waits until the service may be asked again.
func (c *Client) turn(ctx context.Context) error {
	c.mu.Lock()
	at := time.Now()
	if next := c.last.Add(c.Every); next.After(at) {
		at = next
	}
	c.last = at
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// media returns an accepted URL, or "". The service gives some as a path on
// its own host.
func (c *Client) media(raw string) string {
	if raw == "" {
		return ""
	}
	base, err := url.Parse(c.Endpoint)
	if err != nil {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil || !c.MediaAllowed(u) {
		return ""
	}
	return u.String()
}

func network(ctx context.Context, err error) error {
	var ae *apperr.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &ae):
		return ae
	}
	// The error's text would hold no secret, but names the service's URL.
	return apperr.New(apperr.Offline, "tikwm did not answer")
}

// title is the post's caption on one line.
func title(p post) string {
	t := strings.Join(strings.Fields(p.Title), " ")
	if t == "" {
		return "TikTok " + p.ID
	}
	if r := []rune(t); len(r) > 120 {
		t = strings.TrimSpace(string(r[:119])) + "…"
	}
	return t
}
