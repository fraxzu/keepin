// Package youtube reads a YouTube video's metadata and streams natively in
// Go, through YouTube's player API, asking as YouTube's visionOS app, signed
// out (PRD K04, 6.1). The approach follows MixMusic's direct route
// (github.com/fzn0x/mixmusic, docs/streams.md): this client's stream URLs
// play as given, with no signature or challenge to solve, so no JavaScript
// runtime is needed. Videos it gets no direct streams of go to the yt-dlp
// fallback (Phase 3), as does YouTube's bot check; this package itself
// never tries another route after a refusal.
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
	"os"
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
	ClientName    = "VISIONOS" // its files are served to it alone, and their URLs name it as "c"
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

	mu             sync.Mutex
	usedAt         time.Time // of the last request, by the wall clock
	visitor        string
	visitorAt      time.Time
	pendingVisitor *visitorRequest
}

// idleFor is how long an unused connection is kept, and pingAfter how long
// a silent one goes unproved.
const (
	idleFor   = 30 * time.Second
	pingAfter = 10 * time.Second
	pingWait  = 5 * time.Second
)

// NewTransport returns an HTTP transport tuned for YouTube's player API,
// optionally pinned to a network family such as "tcp4" or "tcp6".
func NewTransport(dialNetwork string) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.IdleConnTimeout = idleFor
	tr.HTTP2 = &http.HTTP2Config{SendPingTimeout: pingAfter, PingTimeout: pingWait}
	if dialNetwork == "tcp4" || dialNetwork == "tcp6" {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.DialContext(ctx, dialNetwork, addr)
		}
	}
	return tr
}

// New returns a client with sensible timeouts. Its connections are its own.
// One can die without a word, when a phone sleeps or a router forgets it,
// and HTTP/2 would send every request, retries too, down that same one
// until each times out: a ping finds it dead, and the retry opens another.
func New() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 20 * time.Second, Transport: NewTransport("")},
		BaseURL: DefaultBaseURL,
		Now:     time.Now,
		Backoff: []time.Duration{2 * time.Second, 8 * time.Second},
	}
}

// ResetVisitor clears the cached visitor session so the next request asks
// YouTube for a fresh visitor ID.
func (c *Client) ResetVisitor() {
	c.mu.Lock()
	c.visitor = ""
	c.visitorAt = time.Time{}
	c.mu.Unlock()
}

// VisitorData returns the current cached visitor ID or asks YouTube for a
// fresh one.
func (c *Client) VisitorData(ctx context.Context) (string, error) {
	return c.visitorID(ctx)
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// dropStale closes connections unused for idleFor. The transport's own timer
// stands still while a phone sleeps, so this reads the wall clock.
func (c *Client) dropStale(hc *http.Client) {
	now := c.now().Round(0) // no monotonic reading: it stops during sleep
	c.mu.Lock()
	idle := now.Sub(c.usedAt)
	c.usedAt = now
	c.mu.Unlock()
	if idle > idleFor || idle < 0 {
		hc.CloseIdleConnections()
	}
}

func (c *Client) mediaAllowed(u *url.URL) bool {
	if c.MediaHostAllowed != nil {
		return c.MediaHostAllowed(u)
	}
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && strings.HasSuffix(host, ".googlevideo.com") && u.Port() == ""
}

// Fetch reads the metadata and streams of the video with the given ID.
// When adaptive HD or every separate AAC stream had to be left out, it
// returns the media it could read together with a fallback error: the
// caller tries the fallback route, and keeps this media should that route
// fail or offer nothing better.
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
	diagnostics(ctx).player(ans.PlayabilityStatus.Status)
	// A refusal, a sign-in or a verification (such as YouTube's bot check)
	// stops here: the request is not repeated. The engine takes only the
	// bot check on to the yt-dlp fallback (PRD 6.1).
	if err := playability(ans); err != nil {
		if ans.PlayabilityStatus.Status == "LOGIN_REQUIRED" {
			c.ResetVisitor()
		}
		return nil, err
	}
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
			return &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.VerifyHuman, Detail: "YouTube asks to verify that this is not a bot"}
		}
		return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube requires sign-in: " + reason}
	case "AGE_CHECK_REQUIRED", "AGE_VERIFICATION_REQUIRED", "CONTENT_CHECK_REQUIRED":
		return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube requires an age or content check"}
	case "UNPLAYABLE":
		low := strings.ToLower(reason)
		if strings.Contains(low, "country") || strings.Contains(low, "member") || strings.Contains(low, "private") {
			return &apperr.Error{Code: apperr.Restricted, Detail: "YouTube: " + reason}
		}
		// Videos made for children play signed out, but not in the client
		// Keepin asks as; the fallback asks as others. A removed video is an
		// ERROR, which ends here.
		return &apperr.Error{Code: apperr.Unavailable, Detail: "YouTube: " + reason,
			Fallback: strings.HasPrefix(low, "this video is not available")}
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
	if u, err := url.Parse(ans.StreamingData.Playlist); err == nil && u.Scheme == "https" && u.Port() == "" && strings.HasSuffix(u.Hostname(), ".googlevideo.com") {
		m.Watch = u.String()
	}
	for _, t := range vd.Thumbnail.Thumbnails {
		if u, err := url.Parse(t.URL); err == nil && u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".ytimg.com") {
			m.Thumbnails = append(m.Thumbnails, platform.Thumbnail{URL: t.URL, Width: int(t.Width), Height: int(t.Height)})
		}
	}
	var (
		ciphered, drm, droppedHD, droppedAAC int
		droppedN, droppedOTF, droppedTarget  int
		droppedHost, droppedContainer        int
		droppedCodec, droppedSpatial         int
		hasKeptAdaptiveHD, hasKeptAAC        bool
		maxKept, maxMuxed, maxDropped        int
		playerLoudness                       *number
	)
	if ans.PlayerConfig.AudioConfig.LoudnessDB != nil {
		playerLoudness = ans.PlayerConfig.AudioConfig.LoudnessDB
	}
	type audioMark struct {
		idx          int
		hasTrack     bool
		explicitOrig bool
		isDefault    bool
	}
	var audioMarks []audioMark
	processList := func(list []playerFormat, adaptive bool) {
		for i := range list {
			f := &list[i]
			if len(f.DrmFamilies) > 0 {
				drm++
				continue
			}
			cls, isAACTrack := classifyFormat(f)
			isHD := cls > 360
			if f.URL == "" {
				ciphered++
				if adaptive && isHD {
					droppedHD++
				}
				if adaptive {
					maxDropped = max(maxDropped, cls)
				}
				if isAACTrack {
					droppedAAC++
				}
				continue
			}
			s, mark, reason := c.stream(f, playerLoudness)
			if reason != "" {
				switch reason {
				case "n":
					droppedN++
					if adaptive && isHD {
						droppedHD++
					}
					if adaptive {
						maxDropped = max(maxDropped, cls)
					}
					if isAACTrack {
						droppedAAC++
					}
				case "otf":
					droppedOTF++
					if adaptive && isHD {
						droppedHD++
					}
					if adaptive {
						maxDropped = max(maxDropped, cls)
					}
					if isAACTrack {
						droppedAAC++
					}
				case "target_dur":
					droppedTarget++
					if adaptive && isHD {
						droppedHD++
					}
					if adaptive {
						maxDropped = max(maxDropped, cls)
					}
					if isAACTrack {
						droppedAAC++
					}
				case "host":
					droppedHost++
				case "container":
					droppedContainer++
				case "codec":
					droppedCodec++
				case "spatial":
					droppedSpatial++
				}
				continue
			}
			if s.HasVideo() && s.HasAudio() && s.Container == "mp4" && mp4VideoCodec(s.VideoCodec) {
				maxMuxed = max(maxMuxed, s.Class())
			}
			if s.HasVideo() && !s.HasAudio() && s.Container == "mp4" && mp4VideoCodec(s.VideoCodec) {
				maxKept = max(maxKept, s.Class())
				if s.Class() > 360 {
					hasKeptAdaptiveHD = true
				}
			}
			if !s.HasVideo() && s.HasAudio() && s.Container == "mp4" && aacCodec(s.AudioCodec) {
				hasKeptAAC = true
			}
			if !s.HasVideo() && s.HasAudio() {
				audioMarks = append(audioMarks, audioMark{
					idx:          len(m.Streams),
					hasTrack:     mark.hasTrack,
					explicitOrig: mark.explicitOrig,
					isDefault:    mark.isDefault,
				})
			}
			m.Streams = append(m.Streams, s)
		}
	}
	processList(ans.StreamingData.Formats, false)
	processList(ans.StreamingData.AdaptiveFormats, true)
	// Prefer explicit "original" in DisplayName strictly over AudioIsDefault:
	// when any track is explicitly marked original, only those tracks get
	// AudioOriginal = true.
	anyExplicitOrig := false
	for _, am := range audioMarks {
		if am.explicitOrig {
			anyExplicitOrig = true
			break
		}
	}
	for _, am := range audioMarks {
		if !am.hasTrack {
			m.Streams[am.idx].AudioOriginal = true
			continue
		}
		if anyExplicitOrig {
			m.Streams[am.idx].AudioOriginal = am.explicitOrig
		} else {
			m.Streams[am.idx].AudioOriginal = am.isDefault
		}
	}
	if traceEnabled() {
		fmt.Fprintf(os.Stderr,
			"keepin-trace platform=youtube kept=%d kept_adaptive_hd=%v kept_aac=%v dropped_hd=%d dropped_aac=%d reasons={ciphered:%d n:%d otf:%d target_dur:%d host:%d drm:%d container:%d codec:%d spatial:%d}\n",
			len(m.Streams), hasKeptAdaptiveHD, hasKeptAAC, droppedHD, droppedAAC,
			ciphered, droppedN, droppedOTF, droppedTarget, droppedHost, drm, droppedContainer, droppedCodec, droppedSpatial,
		)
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
	// A higher class left out for a technical reason (a signature, the n
	// parameter, OTF) while the native route keeps 480p or less: the
	// fallback is asked for a better one (owner, 2026-12-20). A source that
	// only has 480p or 360p keeps its own classes, never upscaled.
	if best := max(maxKept, maxMuxed); maxDropped > 360 && maxDropped > best && best <= maxNativeOnly {
		return m, (&apperr.Error{Code: apperr.NoFormat, Detail: "higher classes need the fallback"}).WithFallback()
	}
	if hasKeptAdaptiveHD && !hasKeptAAC && droppedAAC > 0 {
		return m, (&apperr.Error{Code: apperr.NoFormat, Detail: "standalone AAC audio streams need the fallback"}).WithFallback()
	}
	return m, nil
}

type trackMark struct {
	hasTrack     bool
	explicitOrig bool
	isDefault    bool
}

func traceEnabled() bool { return os.Getenv("KEEPIN_TRACE") == "1" }

func aacCodec(c string) bool { return c == "mp4a.40.2" || c == "mp4a.40.5" || c == "mp4a.40.29" }

func mp4VideoCodec(c string) bool {
	return strings.HasPrefix(c, "avc1") || strings.HasPrefix(c, "avc3") || strings.HasPrefix(c, "av01")
}

// maxNativeOnly is the highest class the native route keeps without asking
// the fallback for a higher one it had to leave out.
const maxNativeOnly = 480

// classifyFormat returns the class (short side) of an MP4 video format
// Keepin can save (H.264, AV1), 0 for any other, and whether the format is
// stereo AAC audio of its own.
func classifyFormat(f *playerFormat) (class int, isStandaloneAAC bool) {
	mediaType, params, err := mime.ParseMediaType(f.MimeType)
	if err != nil {
		return 0, false
	}
	kind, container, _ := strings.Cut(mediaType, "/")
	codecs := splitCodecs(params["codecs"])
	switch kind {
	case "video":
		if container != "mp4" || len(codecs) == 0 || !mp4VideoCodec(codecs[0]) {
			break
		}
		w, h := int(f.Width), int(f.Height)
		if w > 0 && h > 0 {
			class = min(w, h)
		} else if h > 0 {
			class = h
		}
	case "audio":
		if container == "mp4" && len(codecs) > 0 && aacCodec(codecs[0]) && f.AudioChannels <= 2 && f.SpatialAudioType == "" {
			isStandaloneAAC = true
		}
	}
	return class, isStandaloneAAC
}

func splitCodecs(raw string) []string {
	codecs := strings.Split(raw, ",")
	for i := range codecs {
		codecs[i] = strings.TrimSpace(codecs[i])
	}
	return codecs
}

// stream converts one listed format. It keeps formats whose URL plays as
// given, whole, and of a known codec; DRC streams are kept and marked
// IsDrc so the planner prefers non-DRC tracks when available.
func (c *Client) stream(f *playerFormat, playerLoudness *number) (platform.Stream, trackMark, string) {
	u, err := url.Parse(f.URL)
	if err != nil || !c.mediaAllowed(u) {
		return platform.Stream{}, trackMark{}, "host"
	}
	if u.Query().Has("n") {
		// A URL with an "n" parameter needs a challenge solved first.
		return platform.Stream{}, trackMark{}, "n"
	}
	if f.Type == "FORMAT_STREAM_TYPE_OTF" {
		return platform.Stream{}, trackMark{}, "otf"
	}
	if f.TargetDurationSec > 0 {
		return platform.Stream{}, trackMark{}, "target_dur"
	}
	mediaType, params, err := mime.ParseMediaType(f.MimeType)
	if err != nil {
		return platform.Stream{}, trackMark{}, "container"
	}
	kind, container, _ := strings.Cut(mediaType, "/")
	if container != "mp4" && container != "webm" {
		return platform.Stream{}, trackMark{}, "container"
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
		IsDrc:         f.IsDrc,
		Identity:      f.LastModified,
		// YouTube's adaptive MP4 streams are DASH, fragmented.
		Fragmented: container == "mp4" && f.IndexRange != nil,
	}
	if f.LoudnessDB != nil {
		s.LoudnessDB = float64(*f.LoudnessDB)
	} else if playerLoudness != nil {
		s.LoudnessDB = float64(*playerLoudness)
	}
	codecs := splitCodecs(params["codecs"])
	var mark trackMark
	switch kind {
	case "video":
		if len(codecs) == 0 || codecs[0] == "" {
			return platform.Stream{}, trackMark{}, "codec"
		}
		s.VideoCodec = codecs[0]
		if len(codecs) > 1 {
			s.AudioCodec = codecs[1] // a muxed stream, such as itag 18
		}
	case "audio":
		if len(codecs) == 0 || codecs[0] == "" {
			return platform.Stream{}, trackMark{}, "codec"
		}
		s.AudioCodec = codecs[0]
		if f.AudioChannels > 2 || f.SpatialAudioType != "" {
			return platform.Stream{}, trackMark{}, "spatial"
		}
		if t := f.AudioTrack; t != nil {
			s.AudioTrack = t.ID
			dn := strings.ToLower(t.DisplayName)
			isDubbed := strings.Contains(dn, "descriptive") || strings.Contains(dn, "dub")
			s.AudioDubbed = isDubbed
			mark = trackMark{
				hasTrack:     true,
				explicitOrig: strings.Contains(dn, "original") && !isDubbed,
				isDefault:    t.AudioIsDefault && !isDubbed,
			}
		} else {
			s.AudioOriginal = true
		}
	default:
		return platform.Stream{}, trackMark{}, "container"
	}
	return s, mark, ""
}

func firstPositive(a, b number) number {
	if a > 0 {
		return a
	}
	return b
}

type visitorRequest struct {
	done chan struct{}
	id   string
	err  error
}

// visitorID returns the client's visitor ID, asking YouTube for one when
// it has none or an old one. The ID lives in memory only.
func (c *Client) visitorID(ctx context.Context) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		c.mu.Lock()
		if c.visitor != "" && c.now().Round(0).Sub(c.visitorAt) < visitorTTL {
			v := c.visitor
			c.mu.Unlock()
			diagnostics(ctx).visitor(true)
			return v, nil
		}
		// The queue and a link check (or both tracks renewing) can start
		// together. Only one caller should establish the visitor session.
		if active := c.pendingVisitor; active != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-active.done:
				// A cancelled owner must not cancel another user's lookup.
				if active.err == context.Canceled || active.err == context.DeadlineExceeded {
					continue
				}
				if active.err == nil {
					diagnostics(ctx).visitor(true)
				}
				return active.id, active.err
			}
		}
		active := &visitorRequest{done: make(chan struct{})}
		c.pendingVisitor = active
		c.mu.Unlock()
		active.id, active.err = c.newVisitor(ctx)
		c.mu.Lock()
		if active.err == nil {
			c.visitor, c.visitorAt = active.id, c.now().Round(0) // sleep counts
		}
		c.pendingVisitor = nil
		close(active.done)
		c.mu.Unlock()
		return active.id, active.err
	}
}

func (c *Client) newVisitor(ctx context.Context) (string, error) {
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
	diagnostics(ctx).visitor(false)
	return ans.ResponseContext.VisitorData, nil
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
		"clientName":       ClientName,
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
	c.dropStale(hc)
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
		d := diagnostics(ctx)
		req, step := d.observe(req, endpoint)
		res, err = hc.Do(req)
		d.received(step, res)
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
		why := apperr.Forbidden
		if res.StatusCode == http.StatusUnauthorized {
			why = apperr.Unauthorized
		}
		return &apperr.Error{Code: apperr.SourceRefused, Refusal: why, Detail: fmt.Sprintf("player API answered HTTP %d", res.StatusCode)}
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
