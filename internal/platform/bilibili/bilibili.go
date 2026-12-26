// Package bilibili reads a public video of Bilibili (bilibili.com) or of its
// international site, Bstation (bilibili.tv), signed out. Both name separate
// picture and sound files, which their servers give only to a request that
// says it comes from their pages. What a site keeps for signed-in or paying
// viewers is not asked for (PRD 6.1).
package bilibili

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Client reads both sites. The zero value is not usable; see New.
type Client struct{ HTTP *http.Client }

// media are the servers the files are on; pictures those of the covers.
var (
	media    = []string{"bilivideo.com", "bilivideo.cn", "akamaized.net"}
	pictures = []string{"hdslb.com", "bstarstatic.com"}
)

// New returns a client that keeps no cookies.
func New() *Client {
	return &Client{HTTP: webpage.Client(func(u *url.URL) error {
		if webpage.OnHost(u, append([]string{"bilibili.com", "b23.tv", "bilibili.tv", "bili.im"}, media...)...) {
			return nil
		}
		return apperr.New(apperr.Unsupported, "the link led away from Bilibili")
	})}
}

// Fetch reads the video of l.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	at := l
	if l.ID == "" {
		var err error
		if at, err = webpage.Resolve(ctx, c.HTTP, l, map[string]string{"User-Agent": webpage.Desktop}); err != nil {
			return nil, err
		}
	}
	read := c.china
	if l.Platform == link.Bstation {
		read = c.station
	}
	post, err := read(ctx, at)
	if err != nil {
		return nil, err
	}
	return ytdlp.FromPost(ctx, c.HTTP, l, post, "")
}

func (c *Client) get(ctx context.Context, l link.Link, address, referer string) ([]byte, error) {
	body, _, err := webpage.Get(ctx, c.HTTP, l.Platform.Name(), address, map[string]string{"User-Agent": webpage.Desktop, "Referer": referer})
	return body, err
}

// file is one picture or sound file. A video has several of each picture
// size, one per codec.
type file struct {
	urls          []string
	codec         string
	width, height int
	bitrate       int64
}

// add names the files to post: per size the H.264 one, which plays
// everywhere, or else what there is, and the sound.
func add(post *ytdlp.Post, video, audio []file, referer string) error {
	header := map[string]string{"User-Agent": webpage.Desktop, "Referer": referer}
	h264 := map[int]bool{}
	for _, f := range video {
		h264[f.height] = h264[f.height] || strings.HasPrefix(f.codec, "avc1")
	}
	pictures := 0
	for i, f := range video {
		address := webpage.Allowed(f.urls, media...)
		if address == "" || h264[f.height] && !strings.HasPrefix(f.codec, "avc1") {
			continue
		}
		pictures++
		post.Files = append(post.Files, ytdlp.File{ID: fmt.Sprintf("v%d-%d", f.height, i), URL: address, VideoCodec: f.codec, AudioCodec: "none",
			Width: f.width, Height: f.height, Bitrate: f.bitrate, Header: header})
	}
	if pictures == 0 {
		return apperr.New(apperr.Restricted, "every file is kept for signed-in viewers")
	}
	for i, f := range audio {
		if address := webpage.Allowed(f.urls, media...); address != "" && strings.HasPrefix(f.codec, "mp4a") {
			post.Files = append(post.Files, ytdlp.File{ID: fmt.Sprintf("a%d", i), URL: address, VideoCodec: "none", AudioCodec: f.codec,
				Bitrate: f.bitrate, Header: header})
		}
	}
	return nil
}

func cover(raw string) []platform.Thumbnail {
	if u := webpage.Allowed([]string{raw}, pictures...); u != "" {
		return []platform.Thumbnail{{URL: u, Width: 1, Height: 1}}
	}
	return nil
}

const chinaPage = "https://www.bilibili.com/"

type state struct {
	Video struct {
		ID       string  `json:"bvid"`
		CID      int64   `json:"cid"`
		Title    string  `json:"title"`
		Picture  string  `json:"pic"`
		Duration float64 `json:"duration"`
		Owner    struct {
			Name string `json:"name"`
		} `json:"owner"`
		Pages []struct {
			CID      int64   `json:"cid"`
			Page     int     `json:"page"`
			Part     string  `json:"part"`
			Duration float64 `json:"duration"`
		} `json:"pages"`
	} `json:"videoData"`
}

type dash struct {
	URL     string   `json:"baseUrl"`
	Backup  []string `json:"backupUrl"`
	Codecs  string   `json:"codecs"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	Bitrate int64    `json:"bandwidth"`
}

// china reads bilibili.com: the page names the video and its parts, and the
// player's service the files of one part.
func (c *Client) china(ctx context.Context, l link.Link) (ytdlp.Post, error) {
	var post ytdlp.Post
	body, err := c.get(ctx, l, l.URL, chinaPage)
	if err != nil {
		return post, err
	}
	var st state
	_, after, ok := bytes.Cut(body, []byte("window.__INITIAL_STATE__="))
	if !ok || json.NewDecoder(bytes.NewReader(after)).Decode(&st) != nil {
		return post, apperr.New(apperr.SourceRefused, "Bilibili's page holds no data")
	}
	v := st.Video
	if v.ID == "" || v.CID == 0 {
		return post, apperr.New(apperr.Unavailable, "Bilibili's page holds no public video")
	}
	post = ytdlp.Post{ID: v.ID, Title: webpage.Title(v.Title, "Bilibili "+v.ID), Author: v.Owner.Name, Thumbnails: cover(v.Picture)}
	cid, length := v.CID, v.Duration
	if len(v.Pages) > 0 {
		number := 1
		if u, err := url.Parse(l.URL); err == nil && u.Query().Get("p") != "" {
			number, _ = strconv.Atoi(u.Query().Get("p"))
		}
		found := false
		for _, p := range v.Pages {
			if p.Page != number {
				continue
			}
			found, cid, length = true, p.CID, p.Duration
			if len(v.Pages) > 1 {
				post.ID += "-p" + strconv.Itoa(number)
				post.Title = webpage.Title(v.Title+" - "+p.Part, post.Title)
			}
		}
		if !found {
			return post, apperr.New(apperr.Unavailable, "the video has no such part")
		}
	}
	q := url.Values{"bvid": {v.ID}, "cid": {strconv.FormatInt(cid, 10)}, "fnval": {"4048"}}
	body, err = c.get(ctx, l, "https://api.bilibili.com/x/player/playurl?"+q.Encode(), chinaPage)
	if err != nil {
		return post, err
	}
	var a struct {
		Code int `json:"code"`
		Data struct {
			Length float64 `json:"timelength"` // milliseconds
			Dash   struct {
				Video []dash `json:"video"`
				Audio []dash `json:"audio"`
			} `json:"dash"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &a) != nil {
		return post, apperr.New(apperr.ServiceDown, "Bilibili's answer is not readable")
	}
	switch a.Code {
	case 0:
	case -412, -352: // its guard against too many questions
		return post, &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden, Detail: "Bilibili refused"}
	case -10403, -101:
		return post, apperr.New(apperr.Restricted, "Bilibili answered %d", a.Code)
	default:
		return post, apperr.New(apperr.Unavailable, "Bilibili answered %d", a.Code)
	}
	// Of a paid video a signed-out viewer gets the beginning.
	if got := a.Data.Length / 1000; length > 0 && got > 0 && got < length*0.9-5 {
		return post, apperr.New(apperr.Restricted, "only a preview is public")
	}
	post.Duration = time.Duration(a.Data.Length) * time.Millisecond
	files := func(in []dash) (out []file) {
		for _, d := range in {
			out = append(out, file{append([]string{d.URL}, d.Backup...), d.Codecs, d.Width, d.Height, d.Bitrate})
		}
		return out
	}
	return post, add(&post, files(a.Data.Dash.Video), files(a.Data.Dash.Audio), chinaPage)
}

const stationPage = "https://www.bilibili.tv/"

type resource struct {
	URL     string   `json:"url"`
	Backup  []string `json:"backup_url"`
	Codecs  string   `json:"codecs"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	Bitrate int64    `json:"bandwidth"`
}

var described = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

// station reads bilibili.tv: its player's service names the files, and the
// page only the title and the cover.
func (c *Client) station(ctx context.Context, l link.Link) (ytdlp.Post, error) {
	var post ytdlp.Post
	kind := "aid"
	if strings.Contains(l.URL, "/play/") {
		kind = "ep_id"
	}
	q := url.Values{"platform": {"web"}, kind: {l.ID}}
	body, err := c.get(ctx, l, "https://api.bilibili.tv/intl/gateway/web/playurl?"+q.Encode(), stationPage)
	if err != nil {
		return post, err
	}
	var a struct {
		Code int `json:"code"`
		Data struct {
			Play struct {
				Length float64 `json:"duration"` // milliseconds
				Video  []struct {
					Resource resource `json:"video_resource"`
				} `json:"video"`
				Audio []resource `json:"audio_resource"`
			} `json:"playurl"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &a) != nil {
		return post, apperr.New(apperr.ServiceDown, "Bstation's answer is not readable")
	}
	switch a.Code {
	case 0:
	case 10004004, 10004005, 10023006, 10004001: // sign in, pay, or another country
		return post, apperr.New(apperr.Restricted, "Bstation answered %d", a.Code)
	default:
		return post, apperr.New(apperr.Unavailable, "Bstation answered %d", a.Code)
	}
	post = ytdlp.Post{ID: l.ID, Title: "Bstation " + l.ID, Duration: time.Duration(a.Data.Play.Length) * time.Millisecond}
	var video, audio []file
	of := func(r resource) file {
		return file{append([]string{r.URL}, r.Backup...), r.Codecs, r.Width, r.Height, r.Bitrate}
	}
	for _, v := range a.Data.Play.Video {
		// A size kept for signed-in viewers is named without an address.
		if v.Resource.URL != "" {
			video = append(video, of(v.Resource))
		}
	}
	for _, r := range a.Data.Play.Audio {
		audio = append(audio, of(r))
	}
	if err := add(&post, video, audio, stationPage); err != nil {
		return post, err
	}
	// The video can be saved without its title.
	page, err := c.get(ctx, l, l.URL, stationPage)
	if err != nil {
		return post, ctx.Err()
	}
	for _, m := range described.FindAllSubmatch(page, -1) {
		var all []struct {
			Type    string          `json:"@type"`
			Name    string          `json:"name"`
			Picture json.RawMessage `json:"thumbnailUrl"`
		}
		if json.Unmarshal(m[1], &all) != nil {
			continue
		}
		for _, d := range all {
			if d.Type != "VideoObject" {
				continue
			}
			post.Title = webpage.Title(strings.TrimSuffix(d.Name, " - Bstation"), post.Title)
			var one string
			var several []string
			if json.Unmarshal(d.Picture, &one) != nil && json.Unmarshal(d.Picture, &several) == nil && len(several) > 0 {
				one = several[0]
			}
			post.Thumbnails = cover(one)
			return post, nil
		}
	}
	return post, nil
}
