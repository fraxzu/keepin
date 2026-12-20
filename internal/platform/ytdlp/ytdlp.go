// Package ytdlp reads a link's media through yt-dlp (PRD 6.1, 7.1): the
// main route of TikTok, Instagram, Facebook and X, and YouTube's fallback
// when its native route cannot read an answer. yt-dlp only reads metadata
// (-J): it never downloads, merges or converts, so FFmpeg never runs for
// video. Keepin transfers the chosen formats itself, joins and checks them
// natively, as for YouTube.
//
// yt-dlp runs with no configuration file, no plugin folder, no JavaScript
// runtime unless Deno is installed and the YouTube fallback needs it, and
// a cache in Keepin's own data folder. The temporary media URLs, headers
// and cookies it returns stay in memory; nothing of its raw output is
// logged or kept (PRD 10.3).
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4probe"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/tool"
)

// Tools leases installed components.
type Tools interface {
	Acquire(name components.Name) (*components.Lease, error)
}

// Client reads media through yt-dlp.
type Client struct {
	Runner tool.Runner
	Tools  Tools
	// HTTP probes formats whose codecs or size yt-dlp does not state.
	HTTP *http.Client
	// TempRoot is where each run gets a private folder for yt-dlp's and
	// Deno's caches, removed with what it holds once the run ends; ""
	// means the system's temporary folder. Nothing of the tools is kept in
	// Keepin's data folder (PRD 10.1; Codex review RC2-02).
	TempRoot string
	// Timeout bounds one yt-dlp run.
	Timeout time.Duration
}

// Route marks media read through yt-dlp (platform.Media.Route).
const Route = "yt-dlp"

const (
	maxJSON   = 48 << 20
	maxStderr = 64 << 10
	maxProbes = 8
)

// Fetch reads the media of l. For YouTube (the fallback) it may ask for
// Deno: only when yt-dlp reports that it needs a JavaScript runtime and no
// usable video format came back without one.
func (c *Client) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	yt, err := c.Tools.Acquire(components.YtDlp)
	if err != nil {
		return nil, err
	}
	defer yt.Release()
	var deno *components.Lease
	if l.Platform == link.YouTube {
		// Deno is used when installed, never asked for ahead of need.
		if d, err := c.Tools.Acquire(components.Deno); err == nil {
			deno = d
			defer deno.Release()
		}
	}
	out, warn, err := c.run(ctx, yt.Exe, deno, l.URL)
	if err != nil {
		return nil, err
	}
	m, err := c.parse(ctx, out, l)
	if err != nil {
		return nil, err
	}
	if l.Platform == link.YouTube && deno == nil && needsJS(warn) && !hasVideo(m) {
		return nil, apperr.NeedTool(string(components.Deno), "the YouTube fallback needs a JavaScript runtime")
	}
	return m, nil
}

var jsNeed = regexp.MustCompile(`No supported JavaScript runtime|Signature solving failed|n challenge solving failed`)

func needsJS(stderr []byte) bool { return jsNeed.Match(stderr) }

func hasVideo(m *platform.Media) bool {
	for _, s := range m.Streams {
		if s.HasVideo() {
			return true
		}
	}
	return false
}

func (c *Client) run(ctx context.Context, exe string, deno *components.Lease, page string) ([]byte, []byte, error) {
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes"}
	if deno != nil {
		args = append(args, "--js-runtimes", "deno:"+deno.Exe)
	}
	env := []string{"DENO_NO_UPDATE_CHECK=1"}
	if work, err := os.MkdirTemp(c.TempRoot, "keepin-ytdlp-"); err == nil {
		defer removeRunDir(work)
		args = append(args, "--cache-dir", filepath.Join(work, "yt-dlp"))
		env = append(env, "DENO_DIR="+filepath.Join(work, "deno"))
	} else {
		args = append(args, "--no-cache-dir")
	}
	args = append(args, "--no-playlist", "--socket-timeout", "30", "-J", "--", page)
	stdout := &tool.Limited{Max: maxJSON}
	stderr := &tool.Limited{Max: maxStderr}
	err := c.Runner.Run(ctx, tool.Command{Path: exe, Args: args, Env: env, Stdout: stdout, Stderr: stderr})
	if err != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, nil, apperr.New(apperr.Offline, "yt-dlp did not answer in time")
			}
			return nil, nil, ctx.Err()
		}
		var exit *tool.ExitError
		if errors.As(err, &exit) {
			return nil, nil, classify(stderr.Bytes())
		}
		return nil, nil, apperr.Wrap(apperr.Internal, err, "starting yt-dlp")
	}
	if stdout.Overflow() {
		return nil, nil, apperr.New(apperr.Internal, "yt-dlp's answer is too large")
	}
	return stdout.Bytes(), stderr.Bytes(), nil
}

// rules map yt-dlp's error lines to Keepin's codes, first match wins. A
// refusal, a sign-in or a verification stops the job (PRD 6.1); none is
// retried another way.
var rules = []struct {
	re   *regexp.Regexp
	code apperr.Code
	why  string
}{
	{regexp.MustCompile(`(?i)Unsupported URL`), apperr.Unsupported, "yt-dlp does not support this link"},
	{regexp.MustCompile(`(?i)IP address is blocked|HTTP Error 403|not a bot|confirm you.re not|captcha|verif`), apperr.SourceRefused, "the platform refused this request"},
	{regexp.MustCompile(`(?i)HTTP Error 429|Too Many Requests|rate.?limit`), apperr.RateLimited, "the platform asks to wait"},
	{regexp.MustCompile(`(?i)logged.?in|log ?in|sign ?in|cookies|authenticat|private|age.?restrict|members.?only|not available in your country|geo.?restrict`), apperr.Restricted, "the media needs access the user did not give"},
	{regexp.MustCompile(`(?i)DRM|protected`), apperr.Restricted, "the media is protected"},
	{regexp.MustCompile(`(?i)HTTP Error 404|Video unavailable|No video (could be )?found|not available|no longer available|removed|does not exist|deleted`), apperr.Unavailable, "the media is unavailable"},
	{regexp.MustCompile(`(?i)urlopen error|getaddrinfo|timed out|Connection (reset|refused|aborted)|Network is unreachable|Unable to download (webpage|API)`), apperr.Offline, "the platform could not be reached"},
}

// classify maps yt-dlp's last error line to a code. The line itself, which
// may hold addresses or titles, is not kept.
func classify(stderr []byte) error {
	var last string
	for _, l := range strings.Split(string(stderr), "\n") {
		if strings.HasPrefix(l, "ERROR:") {
			last = l
		}
	}
	if last == "" {
		return apperr.New(apperr.Internal, "yt-dlp ended without an error message")
	}
	extractor := ""
	if m := regexp.MustCompile(`^ERROR: \[([\w:]+)\]`).FindStringSubmatch(last); m != nil {
		extractor = m[1]
	}
	for _, r := range rules {
		if r.re.MatchString(last) {
			return apperr.New(r.code, "yt-dlp [%s]: %s", extractor, r.why)
		}
	}
	return apperr.New(apperr.Internal, "yt-dlp [%s] failed", extractor)
}

// info is the part of yt-dlp's JSON Keepin reads.
type info struct {
	Type       string   `json:"_type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Uploader   string   `json:"uploader"`
	Duration   float64  `json:"duration"`
	WebpageURL string   `json:"webpage_url"`
	Thumbnail  string   `json:"thumbnail"`
	Thumbnails []thumb  `json:"thumbnails"`
	Formats    []format `json:"formats"`
	Entries    []info   `json:"entries"`
	IsLive     bool     `json:"is_live"`
	LiveStatus string   `json:"live_status"`
	Extractor  string   `json:"extractor_key"`
	HasDRM     any      `json:"has_drm"`
}

type thumb struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type format struct {
	ID         string            `json:"format_id"`
	URL        string            `json:"url"`
	Protocol   string            `json:"protocol"`
	Ext        string            `json:"ext"`
	VCodec     *string           `json:"vcodec"`
	ACodec     *string           `json:"acodec"`
	Width      int               `json:"width"`
	Height     int               `json:"height"`
	FPS        float64           `json:"fps"`
	Filesize   int64             `json:"filesize"`
	Approx     float64           `json:"filesize_approx"`
	TBR        float64           `json:"tbr"`
	Note       string            `json:"format_note"`
	Headers    map[string]string `json:"http_headers"`
	Cookies    string            `json:"cookies"`
	HasDRM     any               `json:"has_drm"`
	AudioChans int               `json:"audio_channels"`
	ASR        int               `json:"asr"`
}

func (c *Client) parse(ctx context.Context, raw []byte, l link.Link) (*platform.Media, error) {
	var in info
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		return nil, apperr.Wrap(apperr.Internal, err, "reading yt-dlp's answer")
	}
	if in.Type == "playlist" || in.Type == "multi_video" || len(in.Entries) > 0 {
		var videos []info
		for _, e := range in.Entries {
			if len(e.Formats) > 0 {
				videos = append(videos, e)
			}
		}
		// One media per line (PRD 3): a post of several videos asks for
		// the link of the one meant.
		if len(videos) != 1 {
			return nil, apperr.New(apperr.Unsupported, "the post holds %d videos; paste the link of one", len(videos))
		}
		page := in.WebpageURL
		in = videos[0]
		if in.WebpageURL == "" {
			in.WebpageURL = page
		}
	}
	if in.IsLive || in.LiveStatus == "is_live" || in.LiveStatus == "is_upcoming" {
		return nil, apperr.New(apperr.Unsupported, "live streams are outside v1")
	}
	if drm(in.HasDRM) {
		return nil, apperr.New(apperr.Restricted, "the media is protected")
	}
	// Every redirect of a short link must land on the same platform.
	if in.WebpageURL != "" {
		if got, err := link.Parse(in.WebpageURL); err != nil || got.Platform != l.Platform {
			return nil, apperr.New(apperr.Unsupported, "the link led away from %s", l.Platform.Name())
		}
	}
	m := &platform.Media{
		Platform:  string(l.Platform),
		ID:        in.ID,
		PageURL:   l.URL,
		Title:     strings.TrimSpace(in.Title),
		Author:    in.Uploader,
		Duration:  seconds(in.Duration),
		FetchedAt: time.Now(),
		Route:     Route,
	}
	if m.ID == "" {
		return nil, apperr.New(apperr.Unavailable, "yt-dlp named no media")
	}
	for _, t := range in.Thumbnails {
		if strings.HasPrefix(t.URL, "https://") {
			m.Thumbnails = append(m.Thumbnails, platform.Thumbnail{URL: t.URL, Width: t.Width, Height: t.Height})
		}
	}
	if len(m.Thumbnails) == 0 && strings.HasPrefix(in.Thumbnail, "https://") {
		m.Thumbnails = []platform.Thumbnail{{URL: in.Thumbnail, Width: 1, Height: 1}}
	}
	var probe []int
	for _, f := range in.Formats {
		s, ok := stream(f, l.Platform, m.Duration)
		// A stated length is often rounded to the second (TikTok): it is
		// shown, but the result is held to the sources' own lengths, read
		// from their files (a probe, or the engine after the download).
		s.Duration = 0
		if !ok {
			continue
		}
		if needsProbe(s) {
			probe = append(probe, len(m.Streams))
		}
		m.Streams = append(m.Streams, s)
	}
	if len(probe) > 0 {
		c.probeAll(ctx, m, probe)
	}
	// Formats whose probe failed, or that turned out unreadable, go.
	kept := m.Streams[:0]
	for _, s := range m.Streams {
		if s.VideoCodec != unknown && s.AudioCodec != unknown {
			kept = append(kept, s)
		}
	}
	m.Streams = kept
	if m.Duration == 0 {
		for _, s := range m.Streams {
			m.Duration = max(m.Duration, s.Duration)
		}
	}
	if len(m.Streams) == 0 {
		return nil, (&apperr.Error{Code: apperr.NoFormat, Detail: "no format Keepin can save"})
	}
	return m, nil
}

func drm(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != "" && x != "false"
	}
	return false
}

func seconds(f float64) time.Duration {
	if f <= 0 {
		return 0
	}
	return time.Duration(f * float64(time.Second))
}

// unknown marks a codec yt-dlp did not state; a probe reads it.
const unknown = "?"

// stream turns one yt-dlp format into a stream Keepin can transfer, or
// rejects it: only plain HTTPS files of MP4, M4A or WebM (no HLS or DASH
// manifests, which would need FFmpeg to join), no watermarked copies, and
// for TikTok no separate audio, which is the catalog song rather than the
// video's own sound (PRD 6.1).
func stream(f format, p link.Platform, mediaDur time.Duration) (platform.Stream, bool) {
	if f.Protocol != "https" || !strings.HasPrefix(f.URL, "https://") || drm(f.HasDRM) {
		return platform.Stream{}, false
	}
	if strings.Contains(strings.ToLower(f.Note), "watermark") {
		return platform.Stream{}, false
	}
	container := ""
	switch f.Ext {
	case "mp4", "m4a", "mov":
		container = "mp4"
	case "webm":
		container = "webm"
	default:
		return platform.Stream{}, false
	}
	v, a := codec(f.VCodec), codec(f.ACodec)
	if v == "" && a == "" {
		return platform.Stream{}, false
	}
	if p == link.TikTok && v == "" {
		return platform.Stream{}, false
	}
	s := platform.Stream{
		ID: f.ID, URL: f.URL, Container: container,
		VideoCodec: v, AudioCodec: a, Width: f.Width, Height: f.Height, FPS: int(f.FPS + 0.5),
		Size: f.Filesize, AudioChannels: f.AudioChans, SampleRate: f.ASR,
		Header: header(f), Duration: mediaDur, AudioOriginal: true,
	}
	if p == link.TikTok {
		// TikTok's media servers answer 403 to every client but yt-dlp's
		// own, whatever the headers and cookies (Phase 3 tests): yt-dlp
		// transfers the chosen format itself.
		s.Fetcher = Route
	}
	if f.TBR > 0 {
		s.Bitrate = int64(f.TBR * 1000)
	} else if f.Approx > 0 && mediaDur > 0 {
		s.Bitrate = int64(f.Approx * 8 / mediaDur.Seconds())
	}
	return s, true
}

// codec normalizes a yt-dlp codec name to the RFC 6381 form the planner
// reads: "" for none, unknown when not stated.
func codec(c *string) string {
	if c == nil || *c == "" {
		return unknown
	}
	v := strings.ToLower(*c)
	switch {
	case v == "none":
		return ""
	case v == "h264" || v == "avc":
		return "avc1"
	case v == "aac":
		return "mp4a.40.2"
	case v == "vp9":
		return "vp09"
	case v == "av1":
		return "av01"
	case v == "h265" || v == "hevc" || v == "bytevc1":
		return "hvc1"
	}
	if strings.HasPrefix(v, "avc1.") || strings.HasPrefix(v, "mp4a.") {
		return *c
	}
	return v
}

// needsProbe tells a stream whose MP4 Keepin must read first: codecs,
// dimensions or size unstated, or a bare "avc1" with no profile.
func needsProbe(s platform.Stream) bool {
	if s.Container != "mp4" {
		return false
	}
	return s.VideoCodec == unknown || s.AudioCodec == unknown || s.Size == 0 ||
		(s.HasVideo() && (s.Width == 0 || s.Height == 0))
}

// probeAll reads the moov of streams that need it, a few at a time.
func (c *Client) probeAll(ctx context.Context, m *platform.Media, idx []int) {
	if len(idx) > maxProbes {
		for _, i := range idx[maxProbes:] {
			m.Streams[i].VideoCodec = unknown // dropped
		}
		idx = idx[:maxProbes]
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	for _, i := range idx {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			s := &m.Streams[i]
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			info, err := mp4probe.Probe(pctx, c.reader(s))
			if err != nil || info.Fragmented {
				s.VideoCodec = unknown
				return
			}
			s.VideoCodec, s.AudioCodec = "", ""
			if info.Video != nil {
				s.VideoCodec, s.Width, s.Height = info.Video.Codec, info.Video.Width, info.Video.Height
			}
			if info.Audio != nil {
				s.AudioCodec, s.SampleRate, s.AudioChannels = info.Audio.Codec, info.Audio.SampleRate, info.Audio.Channels
			}
			s.Size = info.Size
			if info.Duration > 0 {
				s.Duration = info.Duration
			}
		}()
	}
	wg.Wait()
}

// reader reads ranges of a stream with its headers.
func (c *Client) reader(s *platform.Stream) mp4probe.ReadRange {
	return func(ctx context.Context, off, n int64) ([]byte, int64, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
		if err != nil {
			return nil, 0, err
		}
		for k, v := range s.Header {
			req.Header[k] = v
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
		req.Header.Set("Accept-Encoding", "identity")
		client := c.HTTP
		if client == nil {
			client = http.DefaultClient
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusPartialContent:
			total := int64(-1)
			if cr := res.Header.Get("Content-Range"); cr != "" {
				if i := strings.LastIndex(cr, "/"); i >= 0 {
					total, _ = strconv.ParseInt(cr[i+1:], 10, 64)
				}
			}
			b, err := io.ReadAll(io.LimitReader(res.Body, n))
			return b, total, err
		case http.StatusOK:
			// The server ignored the range: read up to what was asked.
			b := make([]byte, 0, min(n, 1<<20))
			buf := bytes.NewBuffer(b)
			io.CopyN(buf, res.Body, off+n)
			all := buf.Bytes()
			if int64(len(all)) <= off {
				return nil, res.ContentLength, nil
			}
			return all[off:], res.ContentLength, nil
		case http.StatusRequestedRangeNotSatisfiable:
			return nil, -1, nil
		}
		return nil, 0, fmt.Errorf("probe answered %d", res.StatusCode)
	}
}

// header builds a format's request headers, with only the cookies yt-dlp
// set for the format's own host (memory only, never logged).
func header(f format) http.Header {
	h := http.Header{}
	for k, v := range f.Headers {
		h.Set(k, v)
	}
	if f.Cookies != "" {
		if u, err := url.Parse(f.URL); err == nil {
			if c := cookieHeader(f.Cookies, u.Hostname()); c != "" {
				h.Set("Cookie", c)
			}
		}
	}
	return h
}

// cookieHeader reads yt-dlp's cookie string ("name=value; Domain=d;
// Path=/; Secure; Expires=t; name2=...") and returns the pairs whose
// domain matches host.
func cookieHeader(s, host string) string {
	type cookie struct{ name, value, domain string }
	var all []cookie
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		switch strings.ToLower(k) {
		case "domain":
			if len(all) > 0 {
				all[len(all)-1].domain = strings.TrimPrefix(strings.ToLower(v), ".")
			}
		case "path", "secure", "expires", "max-age", "httponly", "samesite", "version", "comment":
		default:
			all = append(all, cookie{name: k, value: v})
		}
	}
	host = strings.ToLower(host)
	var out []string
	for _, c := range all {
		// A cookie without a domain is sent nowhere.
		if c.domain != "" && (host == c.domain || strings.HasSuffix(host, "."+c.domain)) {
			out = append(out, c.name+"="+c.value)
		}
	}
	return strings.Join(out, "; ")
}

// Download has yt-dlp transfer one format of the page to dst, alone: no
// merging, no fixup, and an FFmpeg location that does not exist, so it
// never runs FFmpeg (PRD 7.2). progress receives the bytes so far and the
// total, 0 while unknown. yt-dlp reads the page again, so the format's
// temporary address and cookies never leave its process.
func (c *Client) Download(ctx context.Context, page, formatID, dst string, progress func(done, total int64)) error {
	yt, err := c.Tools.Acquire(components.YtDlp)
	if err != nil {
		return err
	}
	defer yt.Release()
	args := []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "--no-cache-dir", "--no-playlist",
		"--socket-timeout", "30", "--retries", "2", "--fragment-retries", "2",
		"--fixup", "never", "--ffmpeg-location", dst + ".no-ffmpeg",
		"--no-mtime", "--no-continue", "--no-part", "--no-overwrites",
		"--newline", "--quiet", "--progress", "--progress-template",
		"download:KEEPIN %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"-f", formatID, "-o", dst, "--", page}
	stderr := &tool.Limited{Max: maxStderr}
	out := &progressLines{fn: progress}
	err = c.Runner.Run(ctx, tool.Command{Path: yt.Exe, Args: args, Env: []string{"DENO_NO_UPDATE_CHECK=1"}, Stdout: out, Stderr: stderr})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exit *tool.ExitError
		if errors.As(err, &exit) {
			if regexp.MustCompile(`(?i)Requested format is not available`).Match(stderr.Bytes()) {
				return apperr.New(apperr.RestartNeeded, "the format is no longer offered")
			}
			return classify(stderr.Bytes())
		}
		return apperr.Wrap(apperr.Internal, err, "starting yt-dlp")
	}
	return nil
}

// progressLines reads "KEEPIN <done> <total> <estimate>" lines.
type progressLines struct {
	fn   func(done, total int64)
	line []byte
}

func (p *progressLines) Write(b []byte) (int, error) {
	for _, ch := range b {
		if ch != '\n' && ch != '\r' {
			if len(p.line) < 256 {
				p.line = append(p.line, ch)
			}
			continue
		}
		f := strings.Fields(string(p.line))
		p.line = p.line[:0]
		if len(f) < 3 || f[0] != "KEEPIN" || p.fn == nil {
			continue
		}
		done, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		total, _ := strconv.ParseInt(f[2], 10, 64)
		p.fn(done, max(total, 0))
	}
	return len(b), nil
}

// removeRunDir removes a run's private folder: made new for this run
// under a name no one else holds, it holds only what the run wrote.
// Links and junctions in it are not followed or removed; a folder goes
// only once empty.
func removeRunDir(dir string) {
	var dirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			_ = os.Remove(p)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d)
	}
}
