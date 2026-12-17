// Package link finds a media link in pasted text and recognizes its
// platform (PRD 4.1, 4.2 and 6.1). It never contacts the network.
package link

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"keepin.my.id/desktop/internal/apperr"
)

// Platform identifies a supported platform.
type Platform string

const (
	YouTube   Platform = "youtube"
	TikTok    Platform = "tiktok"
	Instagram Platform = "instagram"
	Facebook  Platform = "facebook"
	X         Platform = "x"
)

// Name returns the platform's display name.
func (p Platform) Name() string {
	switch p {
	case YouTube:
		return "YouTube"
	case TikTok:
		return "TikTok"
	case Instagram:
		return "Instagram"
	case Facebook:
		return "Facebook"
	case X:
		return "X"
	}
	return string(p)
}

// Link is a recognized link.
type Link struct {
	Platform Platform
	// URL is the normalized HTTPS page URL.
	URL string
	// ID is the platform's media ID when it is known from the link alone
	// (the 11-character video ID for YouTube).
	ID string
	// Short tells that the link is a YouTube Shorts link.
	Short bool
}

// urlPattern finds http(s) URLs in free text, such as share text.
var urlPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'` + "`" + `]+`)

// FindURLs returns the http(s) URLs in text, in order, with trailing
// punctuation of the sentence around them removed.
func FindURLs(text string) []string {
	found := urlPattern.FindAllString(text, -1)
	out := found[:0]
	for _, u := range found {
		u = strings.TrimRight(u, ".,;:!?)]}»”’")
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

// ParseText finds the single link of a pasted text, such as a link with
// share text around it, and recognizes it. It fails with invalid_link when
// the text holds no URL, and also when it holds several, which the bulk
// flow (Phase 4) handles line by line.
func ParseText(text string) (Link, error) {
	urls := FindURLs(text)
	switch len(urls) {
	case 0:
		if strings.TrimSpace(text) != "" && looksLikeBareLink(strings.TrimSpace(text)) {
			return Parse("https://" + strings.TrimSpace(text))
		}
		return Link{}, apperr.New(apperr.InvalidLink, "no link in text")
	case 1:
		return Parse(urls[0])
	}
	return Link{}, apperr.New(apperr.InvalidLink, "%d links in one text; put one link per line", len(urls))
}

// looksLikeBareLink accepts "youtu.be/ID" or "www.youtube.com/..." typed
// without a scheme.
func looksLikeBareLink(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	host, _, _ := strings.Cut(s, "/")
	host = strings.ToLower(host)
	_, ok := platformOf(host)
	return ok
}

// videoID is the form of a YouTube video ID.
var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ValidVideoID reports whether id has the form of a YouTube video ID.
func ValidVideoID(id string) bool { return videoID.MatchString(id) }

// Parse recognizes a single URL. It accepts http and https URLs of a known
// platform domain and rejects credentials, unusual ports, local files,
// look-alike domains and private network addresses (PRD 6.1).
func Parse(raw string) (Link, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return Link{}, apperr.Wrap(apperr.InvalidLink, err, "url does not parse")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return Link{}, apperr.New(apperr.InvalidLink, "scheme %q is not http(s)", u.Scheme)
	}
	if u.User != nil {
		return Link{}, apperr.New(apperr.InvalidLink, "link carries credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return Link{}, apperr.New(apperr.InvalidLink, "link has no host")
	}
	if port := u.Port(); port != "" && !(port == "443" || port == "80" && scheme == "http") {
		return Link{}, apperr.New(apperr.InvalidLink, "unusual port %s", port)
	}
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if isPrivate(ip) {
			return Link{}, apperr.New(apperr.InvalidLink, "private network address")
		}
		return Link{}, apperr.New(apperr.Unsupported, "IP address links are not supported")
	}
	host = strings.TrimSuffix(host, ".")
	p, ok := platformOf(host)
	if !ok {
		return Link{}, apperr.New(apperr.Unsupported, "domain is not a supported platform")
	}
	if p != YouTube {
		u.Scheme = "https"
		u.Host = host
		u.User = nil
		return Link{Platform: p, URL: u.String()}, nil
	}
	return parseYouTube(host, u)
}

// isPrivate reports addresses that never belong to a public platform.
func isPrivate(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}

// domains maps each platform's registrable domains. A host matches when it
// equals one or is a subdomain of one: "youtube.com.example" and
// "notyoutube.com" do not.
var domains = []struct {
	domain   string
	platform Platform
}{
	{"youtube.com", YouTube},
	{"youtu.be", YouTube},
	{"youtube-nocookie.com", YouTube},
	{"tiktok.com", TikTok},
	{"instagram.com", Instagram},
	{"facebook.com", Facebook},
	{"fb.watch", Facebook},
	{"x.com", X},
	{"twitter.com", X},
}

func platformOf(host string) (Platform, bool) {
	for _, d := range domains {
		if host == d.domain || strings.HasSuffix(host, "."+d.domain) {
			return d.platform, true
		}
	}
	return "", false
}

// youtubeHosts are the YouTube hosts that serve watch pages.
var youtubeHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true, "music.youtube.com": true,
	"youtu.be": true, "www.youtube-nocookie.com": true, "youtube-nocookie.com": true,
}

func parseYouTube(host string, u *url.URL) (Link, error) {
	if !youtubeHosts[host] {
		return Link{}, apperr.New(apperr.Unsupported, "YouTube host %s does not serve videos", host)
	}
	path := strings.Trim(u.EscapedPath(), "/")
	parts := strings.Split(path, "/")
	var id string
	short := false
	switch {
	case host == "youtu.be":
		id = parts[0]
	case path == "watch":
		id = u.Query().Get("v")
	case len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "v" || parts[0] == "live" || parts[0] == "e"):
		id = parts[1]
		short = parts[0] == "shorts"
	case path == "playlist":
		return Link{}, apperr.New(apperr.Unsupported, "playlists are outside v1; paste one video link")
	default:
		return Link{}, apperr.New(apperr.InvalidLink, "YouTube link without a video")
	}
	if !ValidVideoID(id) {
		return Link{}, apperr.New(apperr.InvalidLink, "YouTube video ID is missing or malformed")
	}
	canonical := "https://www.youtube.com/watch?v=" + id
	if short {
		canonical = "https://www.youtube.com/shorts/" + id
	}
	return Link{Platform: YouTube, URL: canonical, ID: id, Short: short}, nil
}
