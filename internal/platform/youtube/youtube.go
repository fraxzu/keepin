// Package youtube reads a YouTube video's metadata and streams natively in
// Go, through YouTube's player API, asking as YouTube's visionOS app, signed
// out (PRD K04, 6.1). The approach follows MixMusic's direct route
// (github.com/fzn0x/mixmusic, docs/streams.md): this client's stream URLs
// play as given, with no signature or challenge to solve, so no JavaScript
// runtime is needed. Videos it gets no direct streams of go to the yt-dlp
// fallback (Phase 3); this package never tries another route to get around
// a refusal.
package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform"
)

// The client the player API is asked as. When YouTube changes what it asks
// of this client, these change with it in a Keepin release (PRD 9.4).
const (
	clientName    = "VISIONOS"
	clientVersion = "1.02"
	clientNumber  = "101"
	clientAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
	deviceMake    = "Apple"
	deviceModel   = "RealityDevice17,1"
	osName        = "visionOS"
	osVersion     = "26.5.23O471"
)

// DefaultBaseURL is the origin of YouTube's player API.
const DefaultBaseURL = "https://www.youtube.com"

// visitorTTL is how long one visitor ID is reused.
const visitorTTL = 6 * time.Hour

// maxAnswer bounds the player API's answer.
const maxAnswer = 16 << 20

// Client reads YouTube metadata. Its methods are safe for concurrent use.
type Client struct {
	HTTP    *http.Client
	BaseURL string
	// MediaHostAllowed decides which stream URL hosts are accepted. The
	// default accepts HTTPS URLs of *.googlevideo.com only; tests replace it.
	MediaHostAllowed func(u *url.URL) bool
	Now              func() time.Time
	// Backoff lists the waits before each retry of a request that failed
	// in the network, as a timeout or a dropped connection (PRD 8.2: two
	// retries, after 2 and 8 seconds). An answer, even a refusal, is never
	// retried.
	Backoff []time.Duration
	// Sleep waits, or returns early with ctx's error; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error

	mu        sync.Mutex
	visitor   string
	visitorAt time.Time
}

// New returns a client with sensible timeouts.
func New() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		BaseURL: DefaultBaseURL,
		Now:     time.Now,
		Backoff: []time.Duration{2 * time.Second, 8 * time.Second},
	}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) mediaAllowed(u *url.URL) bool {
	if c.MediaHostAllowed != nil {
		return c.MediaHostAllowed(u)
	}
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && strings.HasSuffix(host, ".googlevideo.com") && u.Port() == ""
}

// Fetch reads the metadata and streams of the video with the given ID.
func (c *Client) Fetch(ctx context.Context, videoID string) (*platform.Media, error) {
	if !link.ValidVideoID(videoID) {
		return nil, apperr.New(apperr.InvalidLink, "malformed video ID")
	}
	visitor, err := c.visitorID(ctx)
	if err != nil {
		return nil, err
	}
	ans, err := c.player(ctx, videoID, visitor)
	if err != nil {
		return nil, err
	}
	// A refusal, a sign-in or a verification (such as YouTube's bot check)
	// stops here: the request is not repeated, and no other route is tried
	// around it (PRD 6.1).
	if err := playability(ans); err != nil {
		return nil, err
	}
	c.keepVisitor(visitor)
	if ans.VideoDetails.VideoID != videoID {
		return nil, apperr.New(apperr.Internal, "player API answered for another video").WithFallback()
	}
	if ans.VideoDetails.IsLive || ans.VideoDetails.IsLiveContent && ans.VideoDetails.LengthSeconds == 0 {
		return nil, apperr.New(apperr.Unsupported, "live streams are outside v1")
	}
	return c.media(videoID, ans)
}

// botCheck tells whether a LOGIN_REQUIRED reason is YouTube's bot check.
func botCheck(reason string) bool {
	return strings.Contains(strings.ToLower(reason), "not a bot")
}

// playability maps the player API's status to a stable code. Every
// refusal, sign-in or verification stops the job without a fallback (PRD
// 6.1); only a status the client cannot interpret is a technical mismatch
// the yt-dlp fallback (Phase 3) may take.
func playability(ans *playerAnswer) error {
	st := ans.PlayabilityStatus
	reason := st.Reason
	switch st.Status {
	case "OK":
		return nil
	case "LOGIN_REQUIRED":
		if botCheck(reason) {
			return &apperr.Error{Code: apperr.SourceRefused, Detail: "YouTube asks to verify that this is not a bot"}
		}
		return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube requires sign-in: " + reason}
	case "AGE_CHECK_REQUIRED", "AGE_VERIFICATION_REQUIRED", "CONTENT_CHECK_REQUIRED":
		return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube requires an age or content check"}
	case "UNPLAYABLE":
		low := strings.ToLower(reason)
		if strings.Contains(low, "country") || strings.Contains(low, "member") || strings.Contains(low, "private") {
			return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube: " + reason}
		}
		return &apperr.Error{Code: apperr.Unavailable, Detail: "YouTube: " + reason}
	case "ERROR":
		return &apperr.Error{Code: apperr.Unavailable, Detail: "YouTube: " + reason}
	case "LIVE_STREAM_OFFLINE":
		return &apperr.Error{Code: apperr.Unavailable, Detail: "live stream is offline"}
	}
	return &apperr.Error{Code: apperr.Internal, Detail: "unknown YouTube status " + st.Status + ": " + reason, Fallback: true}
}

// media turns the player API's answer into the shared result shape.
func (c *Client) media(videoID string, ans *playerAnswer) (*platform.Media, error) {
	vd := ans.VideoDetails
	m := &platform.Media{
		Platform:  string(link.YouTube),
		ID:        videoID,
		PageURL:   "https://www.youtube.com/watch?v=" + videoID,
		Title:     strings.TrimSpace(vd.Title),
		Author:    vd.Author,
		Duration:  time.Duration(vd.LengthSeconds) * time.Second,
		FetchedAt: c.now(),
	}
	if exp := ans.StreamingData.ExpiresInSeconds; exp > 0 {
		m.Expires = m.FetchedAt.Add(time.Duration(exp) * time.Second)
	}
	for _, t := range vd.Thumbnail.Thumbnails {
		if u, err := url.Parse(t.URL); err == nil && u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".ytimg.com") {
			m.Thumbnails = append(m.Thumbnails, platform.Thumbnail{URL: t.URL, Width: int(t.Width), Height: int(t.Height)})
		}
	}
	var ciphered, drm int
	all := append(append([]playerFormat{}, ans.StreamingData.Formats...), ans.StreamingData.AdaptiveFormats...)
	for i := range all {
		f := &all[i]
		switch {
		case len(f.DrmFamilies) > 0:
			drm++
			continue
		case f.URL == "":
			ciphered++
			continue
		}
		s, ok := c.stream(f)
		if !ok {
			continue
		}
		m.Streams = append(m.Streams, s)
	}
	// A precise duration, from the video streams, rather than YouTube's
	// whole seconds.
	var precise time.Duration
	for _, s := range m.Streams {
		if s.HasVideo() {
			precise = max(precise, s.Duration)
		}
	}
	if precise > 0 {
		m.Duration = precise
	}
	if len(m.Streams) == 0 {
		switch {
		case drm > 0:
			return nil, &apperr.Error{Code: apperr.Restricted, Detail: "the video's streams are protected (DRM)"}
		case ciphered > 0:
			return nil, &apperr.Error{Code: apperr.NoFormat, Detail: "streams need a signature only the fallback solves", Fallback: true}
		}
		return nil, &apperr.Error{Code: apperr.NoFormat, Detail: "YouTube listed no streams for this client", Fallback: true}
	}
	return m, nil
}

// stream converts one listed format. It keeps formats whose URL plays as
// given, of the original dynamics, whole, and of a known codec.
func (c *Client) stream(f *playerFormat) (platform.Stream, bool) {
	u, err := url.Parse(f.URL)
	if err != nil || !c.mediaAllowed(u) || u.Query().Has("n") {
		// A URL with an "n" parameter needs a challenge solved first.
		return platform.Stream{}, false
	}
	if f.IsDrc || f.Type == "FORMAT_STREAM_TYPE_OTF" || f.TargetDurationSec > 0 {
		return platform.Stream{}, false
	}
	mediaType, params, err := mime.ParseMediaType(f.MimeType)
	if err != nil {
		return platform.Stream{}, false
	}
	kind, container, _ := strings.Cut(mediaType, "/")
	if container != "mp4" && container != "webm" {
		return platform.Stream{}, false
	}
	s := platform.Stream{
		ID:            strconv.Itoa(int(f.Itag)),
		URL:           f.URL,
		Header:        http.Header{"User-Agent": {clientAgent}},
		MimeType:      f.MimeType,
		Container:     container,
		Width:         int(f.Width),
		Height:        int(f.Height),
		FPS:           int(f.FPS),
		Bitrate:       int64(firstPositive(f.AverageBitrate, f.Bitrate)),
		Size:          int64(f.ContentLength),
		Duration:      time.Duration(f.ApproxDurationMs) * time.Millisecond,
		AudioChannels: int(f.AudioChannels),
		SampleRate:    int(f.AudioSampleRate),
		Identity:      f.LastModified,
		// YouTube's adaptive MP4 streams are DASH, fragmented.
		Fragmented: container == "mp4" && f.IndexRange != nil,
	}
	codecs := strings.Split(params["codecs"], ",")
	for i := range codecs {
		codecs[i] = strings.TrimSpace(codecs[i])
	}
	switch kind {
	case "video":
		if len(codecs) == 0 || codecs[0] == "" {
			return platform.Stream{}, false
		}
		s.VideoCodec = codecs[0]
		if len(codecs) > 1 {
			s.AudioCodec = codecs[1] // a muxed stream, such as itag 18
		}
	case "audio":
		if len(codecs) == 0 || codecs[0] == "" {
			return platform.Stream{}, false
		}
		s.AudioCodec = codecs[0]
		if f.AudioChannels > 2 || f.SpatialAudioType != "" {
			return platform.Stream{}, false
		}
		if t := f.AudioTrack; t != nil {
			s.AudioTrack = t.ID
			s.AudioOriginal = strings.Contains(strings.ToLower(t.DisplayName), "original") || t.AudioIsDefault
			if strings.Contains(strings.ToLower(t.DisplayName), "descriptive") {
				s.AudioOriginal = false
			}
		} else {
			s.AudioOriginal = true
		}
	default:
		return platform.Stream{}, false
	}
	return s, true
}

func firstPositive(a, b number) number {
	if a > 0 {
		return a
	}
	return b
}

// visitorID returns the client's visitor ID, asking YouTube for one when
// it has none or an old one. The ID lives in memory only.
func (c *Client) visitorID(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.visitor != "" && c.now().Sub(c.visitorAt) < visitorTTL {
		v := c.visitor
		c.mu.Unlock()
		return v, nil
	}
	c.mu.Unlock()
	var ans struct {
		ResponseContext struct {
			VisitorData string `json:"visitorData"`
		} `json:"responseContext"`
	}
	if err := c.call(ctx, "visitor_id", nil, "", &ans); err != nil {
		return "", err
	}
	if ans.ResponseContext.VisitorData == "" {
		return "", apperr.New(apperr.Internal, "player API gave no visitor ID").WithFallback()
	}
	c.keepVisitor(ans.ResponseContext.VisitorData)
	return ans.ResponseContext.VisitorData, nil
}

func (c *Client) keepVisitor(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.visitor != id {
		c.visitor, c.visitorAt = id, c.now()
	}
}

func (c *Client) player(ctx context.Context, videoID, visitor string) (*playerAnswer, error) {
	body := map[string]any{
		"videoId": videoID,
		"playbackContext": map[string]any{
			"contentPlaybackContext": map[string]any{"html5Preference": "HTML5_PREF_WANTS"},
		},
		"contentCheckOk": true,
		"racyCheckOk":    true,
	}
	var ans playerAnswer
	if err := c.call(ctx, "player", body, visitor, &ans); err != nil {
		return nil, err
	}
	return &ans, nil
}

// call posts body, with the visionOS client's context, to an endpoint of
// YouTube's API. It sends no cookie and no account.
func (c *Client) call(ctx context.Context, endpoint string, body map[string]any, visitor string, out any) error {
	client := map[string]any{
		"clientName":       clientName,
		"clientVersion":    clientVersion,
		"deviceMake":       deviceMake,
		"deviceModel":      deviceModel,
		"osName":           osName,
		"osVersion":        osVersion,
		"userAgent":        clientAgent,
		"hl":               "en",
		"timeZone":         "UTC",
		"utcOffsetMinutes": 0,
	}
	if visitor != "" {
		client["visitorData"] = visitor
	}
	payload := map[string]any{"context": map[string]any{"client": client}}
	for k, v := range body {
		payload[k] = v
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	u := strings.TrimRight(base, "/") + "/youtubei/v1/" + endpoint + "?prettyPrint=false"
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	var res *http.Response
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", clientAgent)
		req.Header.Set("Origin", DefaultBaseURL)
		req.Header.Set("X-YouTube-Client-Name", clientNumber)
		req.Header.Set("X-YouTube-Client-Version", clientVersion)
		if visitor != "" {
			req.Header.Set("X-Goog-Visitor-Id", visitor)
		}
		res, err = hc.Do(req)
		if err == nil {
			break
		}
		if ctx.Err() != nil || attempt >= len(c.Backoff) {
			return NetworkError(ctx, err, "asking the player API")
		}
		if serr := c.sleep(ctx, c.Backoff[attempt]); serr != nil {
			return serr
		}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return &apperr.Error{Code: apperr.RateLimited, Detail: "player API answered 429", RetryAfter: retryAfter(res.Header)}
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return &apperr.Error{Code: apperr.SourceRefused, Detail: fmt.Sprintf("player API answered HTTP %d", res.StatusCode)}
	case res.StatusCode >= 500:
		return &apperr.Error{Code: apperr.Offline, Detail: fmt.Sprintf("player API answered HTTP %d", res.StatusCode), RetryAfter: retryAfter(res.Header)}
	case res.StatusCode != http.StatusOK:
		// Another client error means the request no longer fits the API:
		// a technical mismatch.
		return (&apperr.Error{Code: apperr.Internal, Detail: fmt.Sprintf("player API answered HTTP %d", res.StatusCode)}).WithFallback()
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return NetworkError(ctx, err, "reading the player API")
	}
	if len(raw) > maxAnswer {
		return apperr.New(apperr.Internal, "player API answer too large").WithFallback()
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return apperr.Wrap(apperr.Internal, err, "unexpected player API answer").WithFallback()
	}
	return nil
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// NetworkError maps a transport error: cancellation stays cancellation,
// anything else is offline. The error text never quotes the URL, which may
// carry signed parameters.
func NetworkError(ctx context.Context, err error, what string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return apperr.Wrap(apperr.Offline, err, "%s timed out", what)
	}
	return apperr.Wrap(apperr.Offline, err, "%s", what)
}

func retryAfter(h http.Header) int {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return n
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return int(d.Seconds()) + 1
		}
	}
	return 0
}
