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
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

const (
	bgBaseURL   = "https://www.youtube.com"
	bgSiteKey   = "O43z0dpjhgX20SCx4KAo"
	bgAPIKey    = "AIzaSyDyT5W0Jh49F30Pqqtyfdf7pDLFKLJoAnw"
	bgUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.3"
	bgMaxBody   = 4 << 20
)

// botGuard mints cookie-less BotGuard PO tokens through Android's offline
// WebView VM while keeping all WAA network requests in Go.
type botGuard struct {
	http     *http.Client
	baseURL  string
	visitor  func(context.Context) (string, error)
	snapshot func(ctx context.Context, interpreterJS, program, globalName string) (string, error)
	mint     func(ctx context.Context, integrityTokenB64, contentBinding string) (string, error)
	now      func() time.Time

	mu    sync.Mutex
	token string
	until time.Time
}

func newBotGuard(yt *youtube.Client, ph device) *botGuard {
	hc := yt.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &botGuard{
		http:     hc,
		baseURL:  bgBaseURL,
		visitor:  yt.VisitorData,
		snapshot: ph.BGSnapshot,
		mint:     ph.BGMint,
		now:      time.Now,
	}
}

func (b *botGuard) pot(ctx context.Context, videoID string) (ytdlp.POTResult, error) {
	if b == nil || b.visitor == nil || b.snapshot == nil || b.mint == nil {
		return ytdlp.POTResult{}, errors.New("botguard: not configured")
	}
	visitorData, err := b.visitor(ctx)
	if err != nil {
		return ytdlp.POTResult{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	it, refreshed, err := b.ensureIntegrityLocked(ctx)
	if err != nil {
		return ytdlp.POTResult{}, err
	}
	streamingBinding := extractVisitorID(visitorData)
	streamingPOT, err := b.mint(ctx, it, streamingBinding)
	if err != nil && !refreshed {
		b.token, b.until = "", time.Time{}
		it, _, err = b.ensureIntegrityLocked(ctx)
		if err != nil {
			return ytdlp.POTResult{}, err
		}
		streamingPOT, err = b.mint(ctx, it, streamingBinding)
	}
	if err != nil {
		return ytdlp.POTResult{}, err
	}
	playerPOT := ""
	if videoID != "" {
		playerPOT, err = b.mint(ctx, it, videoID)
		if err != nil {
			return ytdlp.POTResult{}, err
		}
	}
	return ytdlp.POTResult{
		VisitorData:  visitorData,
		StreamingPOT: streamingPOT,
		PlayerPOT:    playerPOT,
	}, nil
}

func (b *botGuard) ensureIntegrityLocked(ctx context.Context) (token string, refreshed bool, err error) {
	now := b.now
	if now == nil {
		now = time.Now
	}
	if b.token != "" && now().Before(b.until) {
		return b.token, false, nil
	}
	interp, program, globalName, err := b.create(ctx)
	if err != nil {
		return "", false, err
	}
	bgResp, err := b.snapshot(ctx, interp, program, globalName)
	if err != nil {
		return "", false, err
	}
	it, ttl, err := b.generateIT(ctx, bgResp)
	if err != nil {
		return "", false, err
	}
	refreshAfter := 10 * time.Minute
	switch {
	case ttl > 11*time.Minute:
		refreshAfter = ttl - 10*time.Minute
	case ttl > 2*time.Minute:
		refreshAfter = ttl / 2
	}
	b.token = it
	b.until = now().Add(refreshAfter)
	return it, true, nil
}

func (b *botGuard) create(ctx context.Context) (interpreterJS, program, globalName string, err error) {
	var raw []json.RawMessage
	if err := b.post(ctx, "/api/jnn/v1/Create", []any{bgSiteKey}, &raw); err != nil {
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
	if err := b.post(ctx, "/api/jnn/v1/GenerateIT", []any{bgSiteKey, bgResp}, &raw); err != nil {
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

func (b *botGuard) post(ctx context.Context, path string, body any, out any) error {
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
	req.Header.Set("Content-Type", "application/json+protobuf")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-goog-api-key", bgAPIKey)
	req.Header.Set("x-user-agent", "grpc-web-javascript/0.1")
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
	raw, err := io.ReadAll(io.LimitReader(res.Body, bgMaxBody+1))
	if err != nil {
		return err
	}
	if len(raw) > bgMaxBody {
		return errors.New("botguard: response too large")
	}
	return json.Unmarshal(raw, out)
}

func decodeCreateBlob(encoded string) ([]byte, error) {
	s := strings.TrimRight(encoded, "=")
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
