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
	Douyin    Platform = "douyin"
	Bilibili  Platform = "bilibili"
	Bstation  Platform = "bstation"
	Threads   Platform = "threads"
	Pinterest Platform = "pinterest"
	Shopee    Platform = "shopee"
	RedNote   Platform = "rednote"
)

// All is every platform, in the order they are named to the user.
var All = []Platform{YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee, RedNote}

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
	case Douyin:
		return "Douyin"
	case Bilibili:
		return "Bilibili"
	case Bstation:
		return "Bstation"
	case Threads:
		return "Threads"
	case Pinterest:
		return "Pinterest"
	case Shopee:
		return "Shopee Video"
	case RedNote:
		return "RedNote"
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

// urlPattern finds http(s) URLs in free text, such as share text. Chinese
// ones go on after the link with no space, but with their own punctuation.
var urlPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'` + "`" + `\x{3000}-\x{3002}\x{300a}-\x{3011}\x{ff01}\x{ff08}\x{ff09}\x{ff0c}\x{ff1a}\x{ff1b}\x{ff1f}]+`)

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
		return parseOther(p, host, u)
	}
	return parseYouTube(host, u)
}

// shapes are the link forms of one post per platform (PRD 6.1): a
// profile, a feed or a story is not one media. The first group, when
// there is one, is the media ID.
var shapes = map[Platform][]*regexp.Regexp{
	TikTok: {
		regexp.MustCompile(`^(?:www\.|m\.)?tiktok\.com/@[^/]+/(?:video|photo)/(\d+)/?$`),
		regexp.MustCompile(`^(?:www\.|m\.)?tiktok\.com/(?:v|embed/v2|embed)/(\d+)(?:\.html)?/?$`),
		regexp.MustCompile(`^(?:www\.)?tiktok\.com/t/[A-Za-z0-9]+/?$`),
		regexp.MustCompile(`^(?:vm|vt)\.tiktok\.com/[A-Za-z0-9]+/?$`),
	},
	Instagram: {
		// The app's share links, which lead to a post.
		regexp.MustCompile(`^(?:www\.)?instagram\.com/share/(?:(?:p|reel|r|v)/)?[A-Za-z0-9_-]+/?$`),
		regexp.MustCompile(`^(?:www\.)?instagram\.com/(?:[A-Za-z0-9._]+/)?(?:p|reel|reels|tv)/([A-Za-z0-9_-]+)/?$`),
	},
	Facebook: {
		regexp.MustCompile(`^(?:www\.|m\.|web\.)?facebook\.com/(?:watch/?|video\.php)$`), // ?v=ID
		regexp.MustCompile(`^(?:www\.|m\.|web\.)?facebook\.com/[^/]+/videos/(?:[^/]+/)?(\d+)/?$`),
		regexp.MustCompile(`^(?:www\.|m\.|web\.)?facebook\.com/(?:reel|reels)/(\d+)/?$`),
		regexp.MustCompile(`^(?:www\.|m\.|web\.)?facebook\.com/share/(?:v|r)/[A-Za-z0-9]+/?$`),
		regexp.MustCompile(`^(?:www\.|m\.|web\.)?facebook\.com/[^/]+/posts/[A-Za-z0-9]+/?$`),
		regexp.MustCompile(`^(?:www\.)?fb\.watch/[A-Za-z0-9_-]+/?$`),
	},
	X: {
		regexp.MustCompile(`^(?:www\.|mobile\.)?(?:x|twitter)\.com/(?:[A-Za-z0-9_]+|i(?:/web)?)/status/(\d+)(?:/(?:video|photo)/\d)?/?$`),
	},
	Douyin: {
		regexp.MustCompile(`^v\.douyin\.com/[A-Za-z0-9_-]+/?$`),
		regexp.MustCompile(`^(?:www\.|m\.)?douyin\.com/(?:share/)?video/(\d+)/?$`),
		regexp.MustCompile(`^(?:www\.|m\.)?iesdouyin\.com/share/video/(\d+)/?$`),
	},
	Bilibili: {
		regexp.MustCompile(`^(?:www\.|m\.)?bilibili\.com/(?:en/)?video/(BV1[0-9A-Za-z]{9}|av\d+)/?$`),
		regexp.MustCompile(`^b23\.tv/(BV1[0-9A-Za-z]{9}|av\d+)/?$`),
		regexp.MustCompile(`^b23\.tv/[0-9A-Za-z]+/?$`),
	},
	Bstation: {
		regexp.MustCompile(`^(?:www\.|m\.)?bilibili\.tv/(?:[a-z]{2}/)?video/(\d+)/?$`),
		regexp.MustCompile(`^(?:www\.|m\.)?bilibili\.tv/(?:[a-z]{2}/)?play/\d+/(\d+)/?$`),
		regexp.MustCompile(`^bili\.im/[0-9A-Za-z]+/?$`),
	},
	Threads: {
		regexp.MustCompile(`^(?:www\.)?threads\.(?:com|net)/@[A-Za-z0-9._]+/post/([A-Za-z0-9_-]+)(?:/(?:embed|media))?/?$`),
		regexp.MustCompile(`^(?:www\.)?threads\.(?:com|net)/t/([A-Za-z0-9_-]+)(?:/embed)?/?$`),
	},
	Pinterest: {
		regexp.MustCompile(`^(?:[a-z]{2,3}\.)?pinterest\.[a-z.]{2,6}/pin/(?:[^/]*--)?(\d+)(?:/sent)?/?$`),
		regexp.MustCompile(`^pin\.it/[0-9A-Za-z]+/?$`),
	},
	Shopee: {
		regexp.MustCompile(`^sv\.shopee\.[a-z.]{2,6}/share-video/([A-Za-z0-9_-]{22})(?:==|%3D%3D)?/?$`),
		regexp.MustCompile(`^[a-z]{2}\.shp\.ee/[0-9A-Za-z]+/?$`),
	},
	RedNote: {
		regexp.MustCompile(`^(?:www\.)?(?:xiaohongshu|rednote)\.com/(?:explore|discovery/item)/([0-9a-f]{24})/?$`),
		regexp.MustCompile(`^xhslink\.(?:com|cn)/(?:[a-z]/)?[0-9A-Za-z]+/?$`),
	},
}

// part is the number of one part of a Bilibili video.
var part = regexp.MustCompile(`^[1-9]\d{0,3}$`)

// parseOther checks a link of a platform other than YouTube. Its query is
// kept only where it names the media (Facebook's ?v=) or opens it;
// tracking parameters go.
func parseOther(p Platform, host string, u *url.URL) (Link, error) {
	// Douyin's site opens a video over the page it was found on, and its
	// address bar then says so in the query only.
	if v := u.Query().Get("modal_id"); p == Douyin && v != "" && strings.Trim(v, "0123456789") == "" {
		host, u = "www.douyin.com", &url.URL{Path: "/video/" + v}
	}
	path := host + u.EscapedPath()
	if p == TikTok && strings.HasPrefix(u.Path, "/shortdrama/") {
		return Link{}, apperr.New(apperr.NotGiven, "TikTok gives no file of its short dramas")
	}
	var id string
	matched := false
	for _, re := range shapes[p] {
		if m := re.FindStringSubmatch(path); m != nil {
			matched = true
			if len(m) > 1 {
				id = m[1]
			}
			break
		}
	}
	if !matched {
		return Link{}, apperr.New(apperr.InvalidLink, "%s link without one post", p.Name())
	}
	query := ""
	if p == Facebook && (strings.HasSuffix(u.Path, "/watch") || strings.HasSuffix(u.Path, "/watch/") || strings.HasSuffix(u.Path, "video.php")) {
		v := u.Query().Get("v")
		if v == "" || strings.Trim(v, "0123456789") != "" {
			return Link{}, apperr.New(apperr.InvalidLink, "Facebook watch link without a video")
		}
		id, query = v, "v="+v
	}
	path = u.Path
	switch {
	case p == Bilibili && id != "":
		// The same video, whichever of the site's addresses it was found at.
		host, path = "www.bilibili.com", "/video/"+id+"/"
		// One video can have several parts, each with a page number.
		if n := u.Query().Get("p"); n != "1" && part.MatchString(n) {
			query = "p=" + n
		}
	case p == Pinterest && id != "":
		host, path = "www.pinterest.com", "/pin/"+id+"/"
	case p == Shopee && id != "":
		path = "/share-video/" + id + "=="
	case p == RedNote && id != "":
		// The site opens a post only with the token its share link carries.
		q := url.Values{}
		for _, k := range []string{"xsec_token", "xsec_source"} {
			if v := u.Query().Get(k); v != "" {
				q.Set(k, v)
			}
		}
		query = q.Encode()
	}
	clean := url.URL{Scheme: "https", Host: host, Path: path, RawQuery: query}
	return Link{Platform: p, URL: clean.String(), ID: id}, nil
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
	{"douyin.com", Douyin},
	{"iesdouyin.com", Douyin},
	{"bilibili.com", Bilibili},
	{"b23.tv", Bilibili},
	{"bilibili.tv", Bstation},
	{"bili.im", Bstation},
	{"threads.com", Threads},
	{"threads.net", Threads},
	{"pin.it", Pinterest},
	{"shp.ee", Shopee},
	{"xiaohongshu.com", RedNote},
	{"rednote.com", RedNote},
	{"xhslink.com", RedNote},
	{"xhslink.cn", RedNote},
}

// Two sites have a domain in each country. Shopee's shop itself is not a
// platform: only its video pages are.
var (
	pinterest = regexp.MustCompile(`^(?:[a-z]{2,3}\.)?pinterest\.(?:com|at|ca|ch|cl|co\.kr|co\.uk|com\.au|com\.mx|de|dk|es|fr|ie|it|jp|nz|ph|pt|ru|se)$`)
	shopee    = regexp.MustCompile(`^sv\.shopee\.(?:co\.id|co\.th|com\.br|com\.my|ph|sg|tw|vn)$`)
)

func platformOf(host string) (Platform, bool) {
	for _, d := range domains {
		if host == d.domain || strings.HasSuffix(host, "."+d.domain) {
			return d.platform, true
		}
	}
	switch {
	case pinterest.MatchString(host):
		return Pinterest, true
	case shopee.MatchString(host):
		return Shopee, true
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
