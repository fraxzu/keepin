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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4probe"
	"keepin.my.id/desktop/internal/netroute"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/youtube"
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
	// Timeout bounds yt-dlp's work on one link, all its runs together.
	Timeout time.Duration
	// JSRuntimes overrides Deno auto-acquire with explicit --js-runtimes
	// specs (for example, "quickjs:/path/to/libqjs.so").
	JSRuntimes []string
	// POTProvider mints a YouTube BotGuard PO token bound to a video when set.
	POTProvider func(ctx context.Context, videoID string) (string, error)
	// YouTubeClients overrides YouTube player_client when non-empty. By
	// default yt-dlp's own choice is used, and with a JavaScript runtime
	// web_embedded too: where YouTube asks the others to verify, that one
	// often still answers (25 December 2026).
	YouTubeClients string
	// CookiesFile optionally passes --cookies <path> to yt-dlp.
	CookiesFile string
	// RetryIPFamilies retries YouTube runs with -4 and -6 on refusal or
	// network failure, pinning matching streams to the winning IP family.
	RetryIPFamilies bool
	// Net is the way out that yt-dlp is told to take; nil leaves it to the
	// environment. DNS over HTTPS is the one part yt-dlp cannot follow.
	Net *netroute.Route

	httpMu      sync.Mutex
	httpClients map[string]*http.Client
}

// Route marks media read through yt-dlp (platform.Media.Route).
const Route = "yt-dlp"

const (
	maxJSON   = 48 << 20
	maxStderr = 64 << 10
	maxProbes = 8

	// potWait bounds the wait for POTProvider: yt-dlp also runs without.
	potWait = 45 * time.Second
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
	if l.Platform == link.Instagram && l.ID == "" {
		// yt-dlp does not know Instagram's share links.
		if l, err = c.shared(ctx, l); err != nil {
			return nil, err
		}
	}
	var deno *components.Lease
	pot := ""
	if l.Platform == link.YouTube {
		if len(c.JSRuntimes) == 0 {
			// Deno is used when installed, never asked for ahead of need.
			if d, err := c.Tools.Acquire(components.Deno); err == nil {
				deno = d
				defer deno.Release()
			}
		}
		if c.POTProvider != nil {
			potCtx, cancel := context.WithTimeout(ctx, potWait)
			got, err := c.POTProvider(potCtx, l.ID)
			cancel()
			youtube.NoteStep(ctx, youtube.StepBotGuard, err)
			if err == nil {
				pot = got
			} else if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
	}
	way, err := c.wayOut(l.URL)
	if err != nil {
		return nil, err
	}
	families := []string{""}
	switch {
	case way.proxied: // the proxy's own connection is not Keepin's to choose
	case c.Net != nil && c.Net.IP() != "":
		families = []string{c.Net.IP()}
	case l.Platform == link.YouTube && c.RetryIPFamilies:
		families = []string{"", "tcp4", "tcp6"}
	}
	deadline := time.Now().Add(cmp.Or(c.Timeout, 2*time.Minute))
	var lastErr error
	for _, dialNet := range families {
		m, err := c.attempt(ctx, yt.Exe, deno, l, pot, dialNet, deadline)
		if l.Platform == link.YouTube {
			youtube.NoteStep(ctx, familySteps[dialNet], err)
		}
		if err == nil {
			return m, nil
		}
		if l.Platform == link.TikTok && l.ID == "" && apperr.Is(err, apperr.NoVideo) {
			return c.shortSlideshow(ctx, yt.Exe, l, deadline, err)
		}
		if ctx.Err() != nil || (!apperr.Is(err, apperr.SourceRefused) && !apperr.Is(err, apperr.Offline)) {
			return nil, err
		}
		// A refusal stays the reason told: a family the network lacks says
		// only "offline", and the queue would ask again by itself.
		if !apperr.Is(lastErr, apperr.SourceRefused) {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			break
		}
	}
	return nil, lastErr
}

// familySteps names each IP family's run in the connection report.
var familySteps = map[string]youtube.Step{
	"": youtube.StepYtDlp, "tcp4": youtube.StepYtDlpV4, "tcp6": youtube.StepYtDlpV6,
}

// attempt runs yt-dlp once over dialNet and reads its answer.
func (c *Client) attempt(ctx context.Context, exe string, deno *components.Lease, l link.Link, pot string, dialNet string, deadline time.Time) (*platform.Media, error) {
	out, warn, err := c.run(ctx, exe, deno, l, pot, dialNet, deadline)
	noJS := l.Platform == link.YouTube && deno == nil && len(c.JSRuntimes) == 0 && needsJS(warn)
	if noJS && apperr.RefusalOf(err) == apperr.VerifyHuman {
		return nil, apperr.NeedTool(string(components.Deno), "the client YouTube may still answer needs a JavaScript runtime")
	}
	if l.Platform == link.TikTok {
		// yt-dlp itself gives only the music of a slideshow, or fails.
		if m := slideshow(out, l); m != nil {
			return m, nil
		}
		out = answer(out)
	}
	if err != nil {
		return nil, err
	}
	m, err := c.parse(ctx, out, l, dialNet)
	if err != nil {
		return nil, err
	}
	if noJS && offeredClass(m) <= maxWithoutJS {
		return nil, apperr.NeedTool(string(components.Deno), "the YouTube fallback needs a JavaScript runtime")
	}
	return m, nil
}

// shared follows a share link of Instagram to its post, never off Instagram.
func (c *Client) shared(ctx context.Context, l link.Link) (link.Link, error) {
	hc := *cmp.Or(c.HTTP, http.DefaultClient)
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.URL, nil)
		if err != nil {
			return l, apperr.Wrap(apperr.InvalidLink, err, "the share link")
		}
		resp, err := hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return l, ctx.Err()
			}
			return l, apperr.Unreached(err, "Instagram could not be reached")
		}
		resp.Body.Close()
		to, err := resp.Location()
		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			return l, apperr.New(apperr.RateLimited, "Instagram asks to wait")
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return l, apperr.New(apperr.SourceRefused, "Instagram refused the share link")
		case err != nil:
			return l, apperr.New(apperr.Unavailable, "the share link leads nowhere")
		case strings.HasPrefix(to.Path, "/accounts/"):
			return l, apperr.New(apperr.Restricted, "Instagram asks to sign in")
		}
		next, err := link.Parse(to.String())
		if err != nil || next.Platform != l.Platform {
			return l, apperr.New(apperr.Unsupported, "the share link does not lead to a post")
		}
		if l = next; l.ID != "" {
			return l, nil
		}
	}
	return l, apperr.New(apperr.Unavailable, "the share link goes in circles")
}

var jsNeed = regexp.MustCompile(`No supported JavaScript runtime|Signature solving failed|n challenge solving failed`)

func needsJS(stderr []byte) bool { return jsNeed.Match(stderr) }

func traceEnabled() bool { return os.Getenv("KEEPIN_TRACE") == "1" }

// maxWithoutJS is the highest class taken from a fallback that needed a
// JavaScript runtime and had none: the same bound as the native route's
// (480p) before it asks the fallback (owner, 2026-12-20).
const maxWithoutJS = 480

// offeredClass is the highest video class Keepin offers from m: a VP9 or
// muxed HD it cannot save in MP4 does not count.
func offeredClass(m *platform.Media) int {
	best := 0
	for _, o := range planner.Options(m) {
		if o.Kind == planner.Video && o.Class > best {
			best = o.Class
		}
	}
	return best
}

func maxVideoClass(m *platform.Media) int {
	best := 0
	for _, s := range m.Streams {
		if s.HasVideo() {
			if cls := s.Class(); cls > best {
				best = cls
			}
		}
	}
	return best
}

// extractors are yt-dlp's readers for each platform. No other may run: a
// post without media would have it read whatever page the post links to.
var extractors = map[link.Platform]string{
	link.YouTube: `youtube.*`, link.TikTok: `(vm\.)?tiktok.*`, link.Instagram: `instagram.*`, link.Facebook: `facebook.*`, link.X: `twitter.*`,
}

// wayOut is how one run of yt-dlp reaches the site: proxied tells that the
// page itself is asked for through the proxy.
type wayOut struct {
	args, env []string
	proxied   bool
}

// wayOut asks the route about the site of page. The proxy goes in the
// environment, which other users of the computer do not see as they do the
// arguments: it may hold a password.
func (c *Client) wayOut(page string) (wayOut, error) {
	if c.Net == nil {
		return wayOut{}, nil
	}
	u, err := url.Parse(page)
	if err != nil {
		return wayOut{}, apperr.New(apperr.InvalidLink, "the page's address")
	}
	p, except, err := c.Net.Program(u)
	if err != nil {
		return wayOut{}, err
	}
	if p == nil {
		return wayOut{args: []string{"--proxy", ""}}, nil // not the system's either
	}
	// The names in lower case win over others inherited.
	return wayOut{env: []string{"http_proxy=" + p.String(), "https_proxy=" + p.String(), "all_proxy=" + p.String(), "no_proxy=" + strings.Join(except, ",")},
		proxied: !slices.Contains(except, strings.ToLower(u.Hostname()))}, nil
}

func (c *Client) run(ctx context.Context, exe string, deno *components.Lease, l link.Link, pot string, dialNet string, deadline time.Time) ([]byte, []byte, error) {
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	args := []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes"}
	if len(c.JSRuntimes) > 0 {
		for _, rt := range c.JSRuntimes {
			if rt != "" {
				args = append(args, "--js-runtimes", rt)
			}
		}
	} else if deno != nil {
		args = append(args, "--js-runtimes", "deno:"+deno.Exe)
	}
	switch dialNet {
	case "tcp4":
		args = append(args, "-4")
	case "tcp6":
		args = append(args, "-6")
	}
	if c.CookiesFile != "" {
		args = append(args, "--cookies", c.CookiesFile)
	}
	if l.Platform == link.YouTube {
		clients := c.YouTubeClients
		if clients == "" && (deno != nil || len(c.JSRuntimes) > 0) {
			clients = "default,web_embedded"
		}
		if ea := youtubeExtractorArgs(clients, pot); ea != "" {
			args = append(args, "--extractor-args", ea)
		}
	}
	way, err := c.wayOut(l.URL)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, way.args...)
	env := append([]string{"DENO_NO_UPDATE_CHECK=1"}, way.env...)
	// A private folder for this run, or no run: without one Deno would
	// keep its cache in a folder of its own choosing.
	work, err := os.MkdirTemp(c.TempRoot, "keepin-ytdlp-")
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.FolderDenied, err, "creating the run's temporary folder")
	}
	defer removeRunDir(work)
	args = append(args, "--cache-dir", filepath.Join(work, "yt-dlp"))
	// The JavaScript runtime's script goes there too: a run that is ended
	// early does not remove it.
	env = append(env, "DENO_DIR="+filepath.Join(work, "deno"), "TMPDIR="+work)
	address := l.URL
	if l.Platform == link.TikTok {
		address = videoAddress(l)
		args = append(args, showPages...)
	}
	if l.Platform == link.Instagram {
		args = append(args, keepPictures)
	}
	args = append(args, "--use-extractors", extractors[l.Platform], "--no-playlist", "--socket-timeout", "30", "-J", "--", address)
	stdout := &tool.Limited{Max: maxJSON}
	stderr := &tool.Limited{Max: maxStderr}
	err = c.Runner.Run(ctx, tool.Command{Path: exe, Args: args, Env: env, Stdout: stdout, Stderr: stderr})
	if err != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, nil, apperr.New(apperr.Offline, "yt-dlp did not answer in time")
			}
			return nil, nil, ctx.Err()
		}
		var exit *tool.ExitError
		if errors.As(err, &exit) {
			return stdout.Bytes(), stderr.Bytes(), classify(stderr.Bytes(), way.proxied)
		}
		return nil, nil, apperr.Wrap(apperr.Internal, err, "starting yt-dlp")
	}
	if stdout.Overflow() {
		return nil, nil, apperr.New(apperr.Internal, "yt-dlp's answer is too large")
	}
	return stdout.Bytes(), stderr.Bytes(), nil
}

// rules map yt-dlp's error lines to Keepin's codes, first match wins. A
// refusal, a sign-in or a verification stops the job (PRD 6.1). Only for
// YouTube is a refused run tried once more over IPv4 and over IPv6.
var rules = []struct {
	re   *regexp.Regexp
	code apperr.Code
	why  string
}{
	{regexp.MustCompile(`No suitable extractor`), apperr.NoVideo, "the post holds no media of the platform"},
	{regexp.MustCompile(`(?i)Unsupported URL`), apperr.Unsupported, "yt-dlp does not support this link"},
	// Before the refusals, whose "verif" is for a human verification.
	{regexp.MustCompile(`(?i)certificate.?verify`), apperr.Offline, "the secure connection could not be verified"},
	{regexp.MustCompile(`(?i)IP address is blocked|HTTP Error 403|not a bot|confirm you.re not|captcha|verif`), apperr.SourceRefused, "the platform refused this request"},
	{regexp.MustCompile(`(?i)HTTP Error 429|Too Many Requests|rate.?limit`), apperr.RateLimited, "the platform asks to wait"},
	{regexp.MustCompile(`(?i)logged.?in|log ?in|sign ?in|cookies|authenticat|private|age.?restrict|members.?only|not available in your country|geo.?restrict`), apperr.Restricted, "the media needs access the user did not give"},
	{regexp.MustCompile(`(?i)DRM|protected`), apperr.Restricted, "the media is protected"},
	{regexp.MustCompile(`(?i)HTTP Error 404|Video unavailable|No video (could be )?found|not available|no longer available|removed|does not exist|deleted`), apperr.Unavailable, "the media is unavailable"},
	{regexp.MustCompile(`(?i)HTTP Error 5\d\d|retrieve guest token|querying API|empty JSON|Failed to parse JSON`), apperr.ServiceDown, "the platform's own service does not answer as it should"},
	{regexp.MustCompile(`(?i)urlopen error|getaddrinfo|timed out|Connection (reset|refused|aborted)|Network is unreachable|Unable to download (webpage|API)`), apperr.Offline, "the platform could not be reached"},
}

// proxyTrouble is what yt-dlp says when the proxy it was given fails.
var proxyTrouble = regexp.MustCompile(`(?i)proxy|socks|actively refused|connection refused`)

var verifyHumanRe = regexp.MustCompile(`(?i)not a bot|confirm you.re not`)

// webpoClients take the PO token of a video, for its player and its media.
// tv_simply is not among them: its media servers refuse such a token.
var webpoClients = []string{"mweb", "web", "web_safari", "web_embedded"}

// youtubeExtractorArgs names the clients to ask and their PO token. No
// visitor goes along: YouTube binds the web clients' tokens to the video,
// and answers web_embedded with an error when it gets a visitor of another
// client (error 152, 26 December 2026).
func youtubeExtractorArgs(clients, pot string) string {
	var parts []string
	if clients != "" {
		parts = append(parts, "player_client="+clients)
	}
	if pot != "" {
		// yt-dlp takes base64 only with its padding.
		pot = strings.TrimRight(pot, "=")
		pot += strings.Repeat("=", (4-len(pot)%4)%4)
		var pots []string
		for _, use := range []string{"gvs", "player"} {
			for _, cl := range webpoClients {
				pots = append(pots, cl+"."+use+"+"+pot)
			}
		}
		parts = append(parts, "po_token="+strings.Join(pots, ","))
	}
	if len(parts) == 0 {
		return ""
	}
	return "youtube:" + strings.Join(parts, ";")
}

// classify maps yt-dlp's last error line to a code. The line itself, which
// may hold addresses or titles, is not kept.
func classify(stderr []byte, proxied bool) error {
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
	if proxied && proxyTrouble.MatchString(last) {
		return apperr.New(apperr.ProxyFailed, "yt-dlp [%s]: the proxy does not work", extractor)
	}
	for _, r := range rules {
		if r.re.MatchString(last) {
			err := apperr.New(r.code, "yt-dlp [%s]: %s", extractor, r.why)
			if r.code == apperr.SourceRefused && verifyHumanRe.MatchString(last) {
				err.Refusal = apperr.VerifyHuman
			}
			return err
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
	ID                 string            `json:"format_id"`
	URL                string            `json:"url"`
	Protocol           string            `json:"protocol"`
	Ext                string            `json:"ext"`
	VCodec             *string           `json:"vcodec"`
	ACodec             *string           `json:"acodec"`
	Width              int               `json:"width"`
	Height             int               `json:"height"`
	FPS                float64           `json:"fps"`
	Filesize           int64             `json:"filesize"`
	Approx             float64           `json:"filesize_approx"`
	TBR                float64           `json:"tbr"`
	ABR                float64           `json:"abr"`
	IsDrc              bool              `json:"is_drc"`
	LanguagePreference int               `json:"language_preference"`
	Note               string            `json:"format_note"`
	Headers            map[string]string `json:"http_headers"`
	Cookies            string            `json:"cookies"`
	HasDRM             any               `json:"has_drm"`
	AudioChans         int               `json:"audio_channels"`
	ASR                int               `json:"asr"`
}

func (c *Client) parse(ctx context.Context, raw []byte, l link.Link, dialNet string) (*platform.Media, error) {
	var in info
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		return nil, apperr.Wrap(apperr.Internal, err, "reading yt-dlp's answer")
	}
	if l.Platform == link.Instagram {
		if m := instagramPictures(in, l); m != nil {
			return m, nil
		}
	}
	return c.build(ctx, in, l, Route, dialNet)
}

// Post is one video read from a platform's public page by Keepin itself,
// where yt-dlp does not run (Android).
type Post struct {
	ID, Title, Author string
	// PageURL is where the page's redirects ended.
	PageURL    string
	Duration   time.Duration
	Thumbnails []platform.Thumbnail
	Files      []File
}

// File is one MP4 of a post. An empty codec was not stated: the file is read
// for it. "none" tells that there is no such track.
type File struct {
	ID, URL, VideoCodec, AudioCodec string
	Width, Height                   int
	Bitrate                         int64
	// Header is what the file's server asks for beside its address.
	Header map[string]string
}

// FromPost holds a post read by Keepin to the rules of one read by yt-dlp:
// the files are probed, and those Keepin cannot save are left out. route is
// the media's Route.
func FromPost(ctx context.Context, hc *http.Client, l link.Link, p Post, route string) (*platform.Media, error) {
	in := info{ID: p.ID, Title: p.Title, Uploader: p.Author, Duration: p.Duration.Seconds(), WebpageURL: p.PageURL}
	for _, t := range p.Thumbnails {
		in.Thumbnails = append(in.Thumbnails, thumb{t.URL, t.Width, t.Height})
	}
	stated := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	for _, f := range p.Files {
		in.Formats = append(in.Formats, format{ID: f.ID, URL: f.URL, Protocol: "https", Ext: "mp4",
			VCodec: stated(f.VideoCodec), ACodec: stated(f.AudioCodec),
			Width: f.Width, Height: f.Height, TBR: float64(f.Bitrate) / 1000, Headers: f.Header})
	}
	return (&Client{HTTP: hc}).build(ctx, in, l, route, "")
}

// build turns a post into media Keepin can offer.
func (c *Client) build(ctx context.Context, in info, l link.Link, route, dialNet string) (*platform.Media, error) {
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
		Route:     route,
	}
	if m.ID == "" {
		return nil, apperr.New(apperr.Unavailable, "the platform named no media")
	}
	for _, t := range in.Thumbnails {
		if strings.HasPrefix(t.URL, "https://") {
			m.Thumbnails = append(m.Thumbnails, platform.Thumbnail{URL: t.URL, Width: t.Width, Height: t.Height})
		}
	}
	if len(m.Thumbnails) == 0 && strings.HasPrefix(in.Thumbnail, "https://") {
		m.Thumbnails = []platform.Thumbnail{{URL: in.Thumbnail, Width: 1, Height: 1}}
	}
	var (
		probe                               []int
		droppedProto, droppedDRM, droppedWM int
		droppedExt, droppedCodec, droppedTT int
		probeStats                          probeReport
	)
	for _, f := range in.Formats {
		s, reason := stream(f, l.Platform, m.Duration)
		if route != Route {
			s.Fetcher = "" // these files answer Keepin itself
		}
		s.DialNetwork = dialNet
		// A stated length is often rounded to the second (TikTok): it is
		// shown, but the result is held to the sources' own lengths, read
		// from their files (a probe, or the engine after the download).
		s.Duration = 0
		if reason != "" {
			switch reason {
			case "protocol":
				droppedProto++
			case "drm":
				droppedDRM++
			case "watermark":
				droppedWM++
			case "ext":
				droppedExt++
			case "codec":
				droppedCodec++
			case "tiktok_audio":
				droppedTT++
			}
			continue
		}
		if needsProbe(s) {
			probe = append(probe, len(m.Streams))
		}
		m.Streams = append(m.Streams, s)
	}
	probe = keepOriginalSound(m, probe)
	if len(probe) > 0 {
		probeStats = c.probeAll(ctx, m, probe)
	}
	// Formats whose probe failed without sufficient metadata, or that turned
	// out unreadable, go.
	droppedProbe := 0
	kept := m.Streams[:0]
	for _, s := range m.Streams {
		if s.VideoCodec != unknown && s.AudioCodec != unknown {
			kept = append(kept, s)
		} else {
			droppedProbe++
		}
	}
	m.Streams = kept
	// Every probe refused (401/403) and nothing left: the source refused
	// Keepin, which is not a missing format (PRD 11, owner 2026-12-20).
	if len(m.Streams) == 0 && probeStats.failed > 0 && (probeStats.refused == probeStats.failed || probeStats.signIn > 0) {
		return nil, probeStats.refusal(l.Platform)
	}
	// Nor is a file that could not be read for a reason that passes. A post
	// whose pictures all went that way is not one of sound only.
	if len(m.Streams) == 0 || probeStats.lostVideo && !slices.ContainsFunc(m.Streams, func(s platform.Stream) bool { return s.HasVideo() }) {
		if err := probeStats.passing(ctx, l.Platform); err != nil {
			return nil, err
		}
	}
	// Finalize AudioOriginal strictly across surviving audio-only streams:
	// when any audio-only stream carries an explicit "original" marker, only
	// those tracks get AudioOriginal = true. Otherwise promote neutral tracks
	// with positive language_preference without letting dubbed/descriptive win.
	anyExplicitOrig := false
	for _, s := range m.Streams {
		if !s.HasVideo() && s.HasAudio() && s.AudioOriginal {
			anyExplicitOrig = true
			break
		}
	}
	if !anyExplicitOrig {
		for i := range m.Streams {
			s := &m.Streams[i]
			if !s.HasVideo() && s.HasAudio() && !s.AudioDubbed && s.AudioLanguagePref > 0 {
				s.AudioOriginal = true
			}
		}
	}
	if traceEnabled() {
		fmt.Fprintf(os.Stderr,
			"keepin-trace platform=%s route=%s total=%d kept=%d max_class=%d probes={ran:%d frag:%d failed:%d skipped_kept:%d skipped_dropped:%d} reasons={protocol:%d drm:%d watermark:%d ext:%d codec:%d tiktok_audio:%d probe_dropped:%d}\n",
			l.Platform, cmp.Or(route, "native"), len(in.Formats), len(m.Streams), maxVideoClass(m),
			probeStats.ran, probeStats.fragmented, probeStats.failed, probeStats.skippedKept, probeStats.skippedDropped,
			droppedProto, droppedDRM, droppedWM, droppedExt, droppedCodec, droppedTT, droppedProbe,
		)
	}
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
// rejects it: only plain HTTPS files of MP4, M4A or WebM, or a YouTube HLS
// playlist Keepin can join itself (no other HLS or DASH manifests, which
// would need FFmpeg), no watermarked copies, and
// for TikTok no separate audio, which is the catalog song rather than the
// video's own sound (PRD 6.1).
func stream(f format, p link.Platform, mediaDur time.Duration) (platform.Stream, string) {
	if drm(f.HasDRM) {
		return platform.Stream{}, "drm"
	}
	if f.Protocol == "m3u8_native" && p == link.YouTube {
		if s, ok := playlist(f); ok {
			return s, ""
		}
		return platform.Stream{}, "protocol"
	}
	if f.Protocol != "https" || !strings.HasPrefix(f.URL, "https://") {
		return platform.Stream{}, "protocol"
	}
	noteLow := strings.ToLower(f.Note)
	if strings.Contains(noteLow, "watermark") {
		return platform.Stream{}, "watermark"
	}
	container := ""
	switch f.Ext {
	case "mp4", "m4a", "mov":
		container = "mp4"
	case "webm":
		container = "webm"
	default:
		return platform.Stream{}, "ext"
	}
	v, a := codec(f.VCodec), codec(f.ACodec)
	if v == "" && a == "" {
		return platform.Stream{}, "codec"
	}
	if p == link.TikTok && v == "" {
		return platform.Stream{}, "tiktok_audio"
	}
	s := platform.Stream{
		ID: f.ID, URL: f.URL, Container: container,
		VideoCodec: v, AudioCodec: a, Width: f.Width, Height: f.Height, FPS: int(f.FPS + 0.5),
		Size: f.Filesize, AudioChannels: f.AudioChans, SampleRate: f.ASR,
		Header: header(f), Duration: mediaDur,
		AudioLanguagePref: f.LanguagePreference,
		IsDrc:             f.IsDrc || strings.HasSuffix(strings.ToLower(f.ID), "-drc") || hasToken(noteLow, "drc"),
	}
	if v == "" && a != "" {
		s.AudioDubbed = isDubbedNote(noteLow)
		s.AudioOriginal = isExplicitOriginalNote(noteLow)
	}
	if p == link.YouTube {
		s.Identity = youtubeIdentity(f.URL)
	}
	if p == link.TikTok {
		// TikTok's media servers answer 403 to every client but yt-dlp's
		// own, whatever the headers and cookies (Phase 3 tests): yt-dlp
		// transfers the chosen format itself.
		s.Fetcher = Route
	}
	if v == "" && f.ABR > 0 {
		s.Bitrate = int64(f.ABR * 1000)
	} else if f.TBR > 0 {
		s.Bitrate = int64(f.TBR * 1000)
	} else if f.Approx > 0 && mediaDur > 0 {
		s.Bitrate = int64(f.Approx * 8 / mediaDur.Seconds())
	}
	return s, ""
}

// playlist reads one of YouTube's HLS formats of H.264 with AAC. To some
// clients YouTube gives a file of 360p only, and more than that as a
// playlist. Its address names the two tracks it is made of, with their
// bytes, lengths and versions; one that does not is left out, as nothing
// would tell a later run that it still is the same video.
func playlist(f format) (platform.Stream, bool) {
	v, a := codec(f.VCodec), codec(f.ACodec)
	if !strings.HasPrefix(v, "avc1.") || !strings.HasPrefix(a, "mp4a.") || f.Width <= 0 || f.Height <= 0 {
		return platform.Stream{}, false
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".googlevideo.com") {
		return platform.Stream{}, false
	}
	video, ok1 := trackOf(u.Path, "sgovp")
	audio, ok2 := trackOf(u.Path, "sgoap")
	if !ok1 || !ok2 {
		return platform.Stream{}, false
	}
	return platform.Stream{
		ID: f.ID, URL: f.URL, Container: "mp4", VideoCodec: v, AudioCodec: a,
		Width: f.Width, Height: f.Height, FPS: int(f.FPS + 0.5),
		Bitrate: int64(float64(video.size+audio.size) * 8 / max(video.length, audio.length).Seconds()),
		Header:  header(f), Identity: "hls-" + video.version + "-" + audio.version,
		AudioLanguagePref: f.LanguagePreference,
		Playlist:          &platform.Playlist{Size: video.size + audio.size, Video: video.length, Audio: audio.length},
	}, true
}

type track struct {
	size    int64
	length  time.Duration
	version string
}

// trackOf reads "/<name>/clen=…;dur=…;lmt=…" in the path of a playlist.
func trackOf(path, name string) (track, bool) {
	_, rest, found := strings.Cut(path, "/"+name+"/")
	if !found {
		return track{}, false
	}
	rest, _, _ = strings.Cut(rest, "/")
	q := map[string]string{}
	for _, kv := range strings.Split(rest, ";") {
		k, v, _ := strings.Cut(kv, "=")
		q[k] = v
	}
	size, err1 := strconv.ParseInt(q["clen"], 10, 64)
	dur, err2 := strconv.ParseFloat(q["dur"], 64)
	t := track{size, seconds(dur), q["itag"] + "." + q["lmt"]}
	return t, err1 == nil && err2 == nil && size > 0 && dur > 0 && dur < 1e6 && q["lmt"] != ""
}

// keepOriginalSound leaves out the playlists of a video with several
// languages that carry another sound than the preferred one. probe holds
// positions in m.Streams, and is returned for what is left.
func keepOriginalSound(m *platform.Media, probe []int) []int {
	best := math.MinInt
	for _, s := range m.Streams {
		if s.Playlist != nil {
			best = max(best, s.AudioLanguagePref)
		}
	}
	var kept []platform.Stream
	var left []int
	for i, s := range m.Streams {
		if s.Playlist != nil && s.AudioLanguagePref < best {
			continue
		}
		if slices.Contains(probe, i) {
			left = append(left, len(kept))
		}
		kept = append(kept, s)
	}
	m.Streams = kept
	return left
}

// youtubeIdentity is the version of a YouTube stream: its URL names the
// time the native route calls lastModified, so that a download goes on
// from its saved bytes whichever route read it.
func youtubeIdentity(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(u.Hostname(), ".googlevideo.com") {
		return ""
	}
	return u.Query().Get("lmt")
}

func isDubbedNote(noteLow string) bool {
	return strings.Contains(noteLow, "dub") || strings.Contains(noteLow, "descriptive")
}

func isExplicitOriginalNote(noteLow string) bool {
	return strings.Contains(noteLow, "original") && !isDubbedNote(noteLow)
}

func hasToken(s, tok string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}) {
		if f == tok {
			return true
		}
	}
	return false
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
	if s.Container != "mp4" || s.Playlist != nil {
		return false
	}
	return s.VideoCodec == unknown || s.AudioCodec == unknown || s.Size == 0 ||
		(s.HasVideo() && (s.Width == 0 || s.Height == 0))
}

type probeReport struct {
	ran, fragmented, failed, retried, refused, skippedKept, skippedDropped int
	// limited, down and offline count the failures that may pass.
	limited, down, offline int
	// lost is the first of offline's.
	lost error
	// signIn counts the refusals that ask to sign in.
	signIn int
	// lostVideo tells that a file with a picture, or that may have one, was
	// left out for a failure that may pass.
	lostVideo bool
}

// refusal is the error of a source that refused its files.
func (r probeReport) refusal(p link.Platform) error {
	if r.signIn > 0 {
		return apperr.New(apperr.Restricted, "%s asks to sign in for the media", p)
	}
	return apperr.New(apperr.SourceRefused, "%s refused to serve the media", p)
}

// passing is why files could not be read, when trying later may change that;
// nil when the servers' answers were final. Beside a refusal the refusal is
// told: "offline" would have the queue ask the source again by itself
// (PRD 6.1).
func (r probeReport) passing(ctx context.Context, p link.Platform) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	case r.limited+r.down+r.offline == 0:
		return nil
	case r.refused > 0:
		return r.refusal(p)
	case r.limited > 0:
		return apperr.New(apperr.RateLimited, "%s's media server answered 429", p)
	case r.down > 0:
		return apperr.New(apperr.ServiceDown, "%s's media server does not work", p)
	}
	return apperr.Unreached(r.lost, "%s's media server did not answer", p)
}

// hasSufficientMeta reports whether yt-dlp already gave enough metadata
// (known codecs and video dimensions) to keep the stream even if a size
// probe is skipped or fails.
func hasSufficientMeta(s platform.Stream) bool {
	if s.VideoCodec == unknown || s.AudioCodec == unknown {
		return false
	}
	if s.HasVideo() && (s.Width <= 0 || s.Height <= 0) {
		return false
	}
	return true
}

func prioritizeProbes(streams []platform.Stream, idx []int) []int {
	var aud, vid []int
	for _, i := range idx {
		s := &streams[i]
		if !s.HasVideo() && s.HasAudio() {
			aud = append(aud, i)
		} else {
			vid = append(vid, i)
		}
	}
	slices.SortFunc(aud, func(a, b int) int {
		sa, sb := &streams[a], &streams[b]
		if ma, mb := hasSufficientMeta(*sa), hasSufficientMeta(*sb); ma != mb {
			if !ma {
				return -1
			}
			return 1
		}
		if sa.AudioOriginal != sb.AudioOriginal {
			if sa.AudioOriginal {
				return -1
			}
			return 1
		}
		if sa.AudioDubbed != sb.AudioDubbed {
			if !sa.AudioDubbed {
				return -1
			}
			return 1
		}
		if sa.AudioLanguagePref != sb.AudioLanguagePref {
			return sb.AudioLanguagePref - sa.AudioLanguagePref
		}
		if stereoA, stereoB := sa.AudioChannels <= 2, sb.AudioChannels <= 2; stereoA != stereoB {
			if stereoA {
				return -1
			}
			return 1
		}
		if ua, ub := sa.Bitrate >= 96_000, sb.Bitrate >= 96_000; ua != ub {
			if ua {
				return -1
			}
			return 1
		}
		if sa.IsDrc != sb.IsDrc {
			if !sa.IsDrc {
				return -1
			}
			return 1
		}
		if sa.Bitrate != sb.Bitrate {
			if sa.Bitrate > sb.Bitrate {
				return -1
			}
			return 1
		}
		return a - b
	})
	slices.SortFunc(vid, func(a, b int) int {
		sa, sb := &streams[a], &streams[b]
		if ma, mb := hasSufficientMeta(*sa), hasSufficientMeta(*sb); ma != mb {
			if !ma {
				return -1
			}
			return 1
		}
		if ca, cb := sa.Class(), sb.Class(); ca != cb {
			return cb - ca
		}
		if ra, rb := planner.VideoRank(sa.VideoCodec), planner.VideoRank(sb.VideoCodec); ra != rb {
			return rb - ra
		}
		if sa.FPS != sb.FPS {
			return sb.FPS - sa.FPS
		}
		if sa.Bitrate != sb.Bitrate {
			if sa.Bitrate > sb.Bitrate {
				return -1
			}
			return 1
		}
		return a - b
	})
	// Reserve up to 2 slots for top AAC/audio candidates so HD video candidates
	// cannot starve out standalone audio probing.
	out := make([]int, 0, len(idx))
	takeAud := min(2, len(aud))
	out = append(out, aud[:takeAud]...)
	aud = aud[takeAud:]
	out = append(out, vid...)
	out = append(out, aud...)
	return out
}

// probeAll reads the moov of streams that need it, a few at a time.
// Fragmented MP4s (YouTube DASH) are kept with Fragmented=true because
// mp4mux handles them natively. Highest-resolution videos and best audio
// tracks are prioritized within maxProbes; overflow streams that already
// carry sufficient yt-dlp metadata are kept rather than dropped.
func (c *Client) probeAll(ctx context.Context, m *platform.Media, idx []int) probeReport {
	var rep probeReport
	idx = prioritizeProbes(m.Streams, idx)
	if len(idx) > maxProbes {
		for _, i := range idx[maxProbes:] {
			if hasSufficientMeta(m.Streams[i]) {
				rep.skippedKept++
				continue
			}
			m.Streams[i].VideoCodec = unknown // dropped
			rep.skippedDropped++
		}
		idx = idx[:maxProbes]
	}
	rep.ran = len(idx)
	var (
		wg sync.WaitGroup
		mu sync.Mutex
	)
	sem := make(chan struct{}, 3)
	for _, i := range idx {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			s := &m.Streams[i]
			probe := func() (*mp4probe.Info, error) {
				pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				return mp4probe.Probe(pctx, c.reader(s))
			}
			info, err := probe()
			// A passing failure (a timeout, a reset, 408, 429, 5xx) is tried
			// once more; a definite one is not (owner, 2026-12-20).
			if err != nil && !definite(err) && redirectRefused(err) == "" && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				select {
				case <-time.After(probeRetryWait):
					mu.Lock()
					rep.retried++
					mu.Unlock()
					info, err = probe()
				case <-ctx.Done():
				}
			}
			if err != nil {
				var se *statusError
				answered := errors.As(err, &se)
				led := redirectRefused(err)
				mu.Lock()
				rep.failed++
				switch {
				case led == apperr.Restricted:
					rep.refused++
					rep.signIn++
				case led != "": // the server answered: elsewhere
				case answered && (se.code == http.StatusUnauthorized || se.code == http.StatusForbidden):
					rep.refused++
				case answered && se.code == http.StatusTooManyRequests:
					rep.limited++
				case answered && se.code >= 500:
					rep.down++
				case !definite(err):
					rep.offline++
					rep.lost = cmp.Or(rep.lost, err)
				}
				passing := !definite(err) && led == ""
				rep.lostVideo = rep.lostVideo || passing && s.HasVideo() && !hasSufficientMeta(*s)
				mu.Unlock()
				// Kept, marked unverified, only when the failure may pass and
				// yt-dlp's metadata is complete (codec and dimensions); a file
				// refused, gone or not an MP4 goes, so a valid alternative is
				// chosen instead.
				// A stream only yt-dlp's own client may fetch (TikTok) is
				// refused to Keepin's probe by design: its metadata decides.
				if ((definite(err) || led == apperr.Restricted) && s.Fetcher == "") || !hasSufficientMeta(*s) {
					s.VideoCodec = unknown
				} else {
					s.Unverified = true
				}
				return
			}
			if info.Fragmented {
				mu.Lock()
				rep.fragmented++
				mu.Unlock()
			}
			s.Fragmented = info.Fragmented
			s.VideoCodec, s.AudioCodec = "", ""
			if info.Video != nil {
				s.VideoCodec, s.Width, s.Height = info.Video.Codec, info.Video.Width, info.Video.Height
			}
			if info.Audio != nil {
				s.AudioCodec, s.SampleRate, s.AudioChannels = info.Audio.Codec, info.Audio.SampleRate, info.Audio.Channels
			}
			if info.Size > 0 {
				s.Size = info.Size
			}
			if info.Duration > 0 {
				s.Duration = info.Duration
			}
		}()
	}
	wg.Wait()
	return rep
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
		client := c.httpClient(s.DialNetwork)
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
			// The server ignored the range: what comes before it is read
			// past, not kept. Only a clean end is the file's end.
			if _, err := io.CopyN(io.Discard, res.Body, off); err == io.EOF {
				return nil, res.ContentLength, nil
			} else if err != nil {
				return nil, 0, err
			}
			b, err := io.ReadAll(io.LimitReader(res.Body, n))
			return b, res.ContentLength, err
		case http.StatusRequestedRangeNotSatisfiable:
			return nil, -1, nil
		}
		return nil, 0, &statusError{res.StatusCode}
	}
}

func (c *Client) httpClient(dialNet string) *http.Client {
	base := cmp.Or(c.HTTP, http.DefaultClient)
	if dialNet != "tcp4" && dialNet != "tcp6" {
		return base
	}
	c.httpMu.Lock()
	defer c.httpMu.Unlock()
	if hc, ok := c.httpClients[dialNet]; ok {
		return hc
	}
	var tr *http.Transport
	switch t := base.Transport.(type) {
	case nil:
		tr = http.DefaultTransport.(*http.Transport).Clone()
	case *http.Transport:
		tr = t.Clone()
	case *netroute.Transport:
		hc := *base
		hc.Transport = t.Over(dialNet)
		return c.keepClient(dialNet, &hc)
	default:
		return base
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, dialNet, addr)
	}
	hc := *base
	hc.Transport = tr
	return c.keepClient(dialNet, &hc)
}

// keepClient keeps hc for dialNet. The caller holds c.httpMu.
func (c *Client) keepClient(dialNet string, hc *http.Client) *http.Client {
	if c.httpClients == nil {
		c.httpClients = map[string]*http.Client{}
	}
	c.httpClients[dialNet] = hc
	return hc
}

// statusError is an HTTP status a probe got instead of the file's bytes.
type statusError struct{ code int }

func (e *statusError) Error() string { return fmt.Sprintf("probe answered %d", e.code) }

// probeRetryWait is the pause before a probe is tried once more.
var probeRetryWait = 500 * time.Millisecond

// definite reports a probe failure that another try cannot change: the
// server refused or lost the file (4xx other than 408 and 429), or it is
// not an MP4 Keepin can read.
func definite(err error) bool {
	var se *statusError
	if errors.As(err, &se) {
		return se.code >= 400 && se.code < 500 && se.code != http.StatusRequestTimeout && se.code != http.StatusTooManyRequests
	}
	return errors.Is(err, mp4probe.ErrNotMP4)
}

// redirectRefused is the code with which the reader's own client refused to
// follow a file's redirect: Restricted for a sign-in page, another for a
// server it does not know. "" for any other failure.
func redirectRefused(err error) apperr.Code {
	var ae *apperr.Error
	if errors.As(err, &ae) && !ae.Code.Network() { // that is the way out failing
		return ae.Code
	}
	return ""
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
	l, err := link.Parse(page)
	if err != nil {
		return err
	}
	// On Linux yt-dlp unpacks itself there, some 85 MB that a run ended early
	// does not remove.
	work, err := os.MkdirTemp(c.TempRoot, "keepin-ytdlp-")
	if err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "creating the run's temporary folder")
	}
	defer removeRunDir(work)
	args := []string{"--ignore-config", "--no-plugin-dirs", "--no-js-runtimes", "--no-cache-dir", "--no-playlist",
		"--use-extractors", extractors[l.Platform]}
	if c.CookiesFile != "" {
		args = append(args, "--cookies", c.CookiesFile)
	}
	way, err := c.wayOut(l.URL)
	if err != nil {
		return err
	}
	args = append(args, way.args...)
	args = append(args, "--socket-timeout", "30", "--retries", "2", "--fragment-retries", "2",
		"--fixup", "never", "--ffmpeg-location", dst+".no-ffmpeg",
		"--no-mtime", "--no-continue", "--no-part", "--no-overwrites",
		"--newline", "--quiet", "--progress", "--progress-template",
		"download:KEEPIN %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"-f", formatID, "-o", dst, "--", page)
	stderr := &tool.Limited{Max: maxStderr}
	out := &progressLines{fn: progress}
	err = c.Runner.Run(ctx, tool.Command{Path: yt.Exe, Args: args, Env: append([]string{"DENO_NO_UPDATE_CHECK=1", "TMPDIR=" + work}, way.env...), Stdout: out, Stderr: stderr})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exit *tool.ExitError
		if errors.As(err, &exit) {
			if regexp.MustCompile(`(?i)Requested format is not available`).Match(stderr.Bytes()) {
				return apperr.New(apperr.RestartNeeded, "the format is no longer offered")
			}
			return classify(stderr.Bytes(), way.proxied)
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
	// A process the run started may still hold a file a moment after it
	// was ended: tried once more a little later, without holding up the
	// answer.
	if removeRunFiles(dir) {
		go func() {
			time.Sleep(time.Second)
			removeRunFiles(dir)
		}()
	}
}

// removeRunFiles removes the run's plain files and then its empty
// folders; held reports that the run's folder is still there.
func removeRunFiles(dir string) (held bool) {
	var dirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			if os.Remove(p) != nil {
				held = true
			}
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d)
	}
	if _, err := os.Lstat(dir); err == nil {
		held = true
	}
	return held
}
