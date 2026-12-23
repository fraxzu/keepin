package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

const (
	bgBaseURL   = "https://www.youtube.com"
	bgSiteKey   = "O43z0dpjhgX20SCx4KAo"
	bgAPIKey    = "AIzaSyDyT5W0Jh49F30Pqqtyfdf7pDLFKLJoAnw"
	bgUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	bgMaxBody   = 4 << 20

	// bgWebVersion is the version of yt-dlp's own "web" client, which uses
	// the visitor: change it with the yt-dlp in the app.
	bgWebVersion = "2.20260708.00.00"
	bgMaxVisitor = 1 << 20
)

// botGuard mints cookie-less BotGuard PO tokens through Android's offline
// WebView VM while keeping all WAA network requests in Go.
type botGuard struct {
	http     *http.Client
	baseURL  string
	snapshot func(ctx context.Context, interpreterJS, program, globalName string) (string, error)
	mint     func(ctx context.Context, integrityTokenB64, contentBinding string) (string, error)
	now      func() time.Time

	once sync.Once
	turn chan struct{} // held during requests and WebView calls: one at a time

	cacheMu sync.Mutex // held briefly, never during a call
	cached  bgSession
	resets  int // a session fetched across a reset is not kept
}

// bgSession is an integrity token and the visitor its PO tokens are for,
// kept in memory only.
type bgSession struct {
	token   string
	visitor string
	until   time.Time
}

func newBotGuard(hc *http.Client, ph device) *botGuard {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &botGuard{
		http:     hc,
		baseURL:  bgBaseURL,
		snapshot: ph.BGSnapshot,
		mint:     ph.BGMint,
		now:      time.Now,
	}
}

func (b *botGuard) pot(ctx context.Context, videoID string) (ytdlp.POTResult, error) {
	if b == nil || b.snapshot == nil || b.mint == nil {
		return ytdlp.POTResult{}, errors.New("botguard: not configured")
	}
	b.once.Do(func() { b.turn = make(chan struct{}, 1) })
	select {
	case b.turn <- struct{}{}:
		defer func() { <-b.turn }()
	case <-ctx.Done():
		return ytdlp.POTResult{}, ctx.Err()
	}
	s, fresh, err := b.session(ctx)
	if err != nil {
		return ytdlp.POTResult{}, err
	}
	streamingPOT, err := b.mint(ctx, s.token, extractVisitorID(s.visitor))
	if err != nil && !fresh {
		b.reset()
		s, _, err = b.session(ctx)
		if err != nil {
			return ytdlp.POTResult{}, err
		}
		streamingPOT, err = b.mint(ctx, s.token, extractVisitorID(s.visitor))
	}
	if err != nil {
		return ytdlp.POTResult{}, err
	}
	playerPOT := ""
	if videoID != "" {
		playerPOT, err = b.mint(ctx, s.token, videoID)
		if err != nil {
			return ytdlp.POTResult{}, err
		}
	}
	return ytdlp.POTResult{
		VisitorData:  s.visitor,
		StreamingPOT: streamingPOT,
		PlayerPOT:    playerPOT,
	}, nil
}

// session returns the cached session, or a new one with fresh true. The
// caller holds b.turn.
func (b *botGuard) session(ctx context.Context) (s bgSession, fresh bool, err error) {
	now := b.now
	if now == nil {
		now = time.Now
	}
	b.cacheMu.Lock()
	s, resets := b.cached, b.resets
	b.cacheMu.Unlock()
	if s.token != "" && now().Round(0).Before(s.until) {
		return s, false, nil
	}
	if s.visitor, err = b.newVisitor(ctx); err != nil {
		return bgSession{}, false, err
	}
	interp, program, globalName, err := b.create(ctx)
	if err != nil {
		return bgSession{}, false, err
	}
	bgResp, err := b.snapshot(ctx, interp, program, globalName)
	if err != nil {
		return bgSession{}, false, err
	}
	var ttl time.Duration
	if s.token, ttl, err = b.generateIT(ctx, bgResp); err != nil {
		return bgSession{}, false, err
	}
	refreshAfter := 10 * time.Minute
	switch {
	case ttl > 11*time.Minute:
		refreshAfter = ttl - 10*time.Minute
	case ttl > 2*time.Minute:
		refreshAfter = ttl / 2
	}
	s.until = now().Round(0).Add(refreshAfter) // sleep counts
	b.cacheMu.Lock()
	if b.resets == resets {
		b.cached = s
	}
	b.cacheMu.Unlock()
	return s, true, nil
}

// reset forgets the session, which belongs to the network the phone left.
// It runs on the UI thread, so it never waits for a request or the WebView:
// a session being fetched serves its own call and is not kept.
func (b *botGuard) reset() {
	if b == nil {
		return
	}
	b.cacheMu.Lock()
	defer b.cacheMu.Unlock()
	b.cached = bgSession{}
	b.resets++
}

// newVisitor asks YouTube for a signed-out web visitor. The tokens are for
// web clients, so the native route's visitor does not fit them.
func (b *botGuard) newVisitor(ctx context.Context) (string, error) {
	var ans struct {
		ResponseContext struct {
			VisitorData string `json:"visitorData"`
		} `json:"responseContext"`
	}
	body := map[string]any{"context": map[string]any{"client": map[string]any{
		"clientName":       "WEB",
		"clientVersion":    bgWebVersion,
		"hl":               "en",
		"timeZone":         "UTC",
		"utcOffsetMinutes": 0,
	}}}
	err := b.post(ctx, "/youtubei/v1/visitor_id?prettyPrint=false", map[string]string{
		"Content-Type":             "application/json",
		"Origin":                   bgBaseURL,
		"X-YouTube-Client-Name":    "1",
		"X-YouTube-Client-Version": bgWebVersion,
	}, body, bgMaxVisitor, &ans)
	if err != nil {
		return "", err
	}
	if ans.ResponseContext.VisitorData == "" {
		return "", errors.New("botguard: no visitor ID")
	}
	return ans.ResponseContext.VisitorData, nil
}

func (b *botGuard) create(ctx context.Context) (interpreterJS, program, globalName string, err error) {
	var raw []json.RawMessage
	if err := b.waa(ctx, "/api/jnn/v1/Create", []any{bgSiteKey}, &raw); err != nil {
		return "", "", "", err
	}
	challenge := raw
	if len(raw) > 1 {
		var encoded string
		if json.Unmarshal(raw[1], &encoded) == nil && encoded != "" {
			decoded, derr := decodeCreateBlob(encoded)
			if derr != nil {
				return "", "", "", derr
			}
			if err := json.Unmarshal(decoded, &challenge); err != nil {
				return "", "", "", fmt.Errorf("botguard: decode challenge: %w", err)
			}
		} else {
			var inner []json.RawMessage
			if json.Unmarshal(raw[0], &inner) == nil {
				challenge = inner
			}
		}
	} else if len(raw) == 1 {
		var inner []json.RawMessage
		if json.Unmarshal(raw[0], &inner) == nil {
			challenge = inner
		}
	}
	if len(challenge) < 6 {
		return "", "", "", errors.New("botguard: incomplete create response")
	}
	interpreterJS = firstString(challenge[1])
	_ = json.Unmarshal(challenge[4], &program)
	_ = json.Unmarshal(challenge[5], &globalName)
	if interpreterJS == "" || program == "" || globalName == "" {
		return "", "", "", errors.New("botguard: missing challenge fields")
	}
	return interpreterJS, program, globalName, nil
}

func (b *botGuard) generateIT(ctx context.Context, bgResp string) (string, time.Duration, error) {
	var raw []json.RawMessage
	if err := b.waa(ctx, "/api/jnn/v1/GenerateIT", []any{bgSiteKey, bgResp}, &raw); err != nil {
		return "", 0, err
	}
	if len(raw) < 2 {
		return "", 0, errors.New("botguard: incomplete GenerateIT response")
	}
	var token string
	if err := json.Unmarshal(raw[0], &token); err != nil || token == "" {
		return "", 0, errors.New("botguard: missing integrity token")
	}
	var secs float64
	_ = json.Unmarshal(raw[1], &secs)
	return token, time.Duration(secs) * time.Second, nil
}

// waa asks Google's attestation service, which runs BotGuard.
func (b *botGuard) waa(ctx context.Context, path string, body, out any) error {
	return b.post(ctx, path, map[string]string{
		"Content-Type":   "application/json+protobuf",
		"x-goog-api-key": bgAPIKey,
		"x-user-agent":   "grpc-web-javascript/0.1",
	}, body, bgMaxBody, out)
}

// post sends body as JSON and reads an answer of at most limit bytes.
func (b *botGuard) post(ctx context.Context, path string, header map[string]string, body any, limit int64, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	base := b.baseURL
	if base == "" {
		base = bgBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", bgUserAgent)
	hc := b.http
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("botguard %s: HTTP %d", path, res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return errors.New("botguard: response too large")
	}
	return json.Unmarshal(raw, out)
}

func decodeCreateBlob(encoded string) ([]byte, error) {
	// Google answers in the standard alphabet; the URL one is read too.
	s := strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(encoded, "="))
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("botguard: base64 decode: %w", err)
	}
	for i := range b {
		b[i] = byte((int(b[i]) + 97) & 0xff)
	}
	return b, nil
}

func firstString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		for _, item := range arr {
			if found := firstString(item); found != "" {
				return found
			}
		}
	}
	return ""
}

// extractVisitorID decodes the 11-character visitor ID from raw visitorData
// to match yt-dlp's default WebPoPCSP GVS binding (pot/utils.py), falling
// back to the raw visitorData string if decoding fails.
func extractVisitorID(visitorData string) string {
	if visitorData == "" {
		return ""
	}
	s, err := url.QueryUnescape(visitorData)
	if err != nil {
		s = visitorData
	}
	s = strings.TrimRight(s, "=")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return visitorData
	}
	if len(b) >= 13 {
		id := string(b[2:13])
		if link.ValidVideoID(id) {
			return id
		}
	}
	return visitorData
}
