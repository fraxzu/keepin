package link

import (
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

func TestParseYouTube(t *testing.T) {
	cases := []struct {
		in    string
		id    string
		short bool
	}{
		{"https://www.youtube.com/watch?v=aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
		{"http://youtube.com/watch?v=aqz-KE-bpKQ&t=30s", "aqz-KE-bpKQ", false},
		{"https://m.youtube.com/watch?v=aqz-KE-bpKQ&list=PL123", "aqz-KE-bpKQ", false},
		{"https://music.youtube.com/watch?v=aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
		{"https://youtu.be/aqz-KE-bpKQ?si=abc", "aqz-KE-bpKQ", false},
		{"https://www.youtube.com/shorts/aqz-KE-bpKQ", "aqz-KE-bpKQ", true},
		{"https://youtube.com/shorts/aqz-KE-bpKQ?feature=share", "aqz-KE-bpKQ", true},
		{"https://www.youtube.com/embed/aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
		{"https://www.youtube-nocookie.com/embed/aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
		{"HTTPS://WWW.YOUTUBE.COM/watch?v=aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
		{"https://www.youtube.com:443/watch?v=aqz-KE-bpKQ", "aqz-KE-bpKQ", false},
	}
	for _, c := range cases {
		l, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if l.Platform != YouTube || l.ID != c.id || l.Short != c.short {
			t.Errorf("Parse(%q) = %+v", c.in, l)
		}
	}
}

func TestParseRejects(t *testing.T) {
	cases := []struct {
		in   string
		code apperr.Code
	}{
		{"https://www.youtube.com.evil.example/watch?v=aqz-KE-bpKQ", apperr.Unsupported},
		{"https://notyoutube.com/watch?v=aqz-KE-bpKQ", apperr.Unsupported},
		{"https://user:pass@www.youtube.com/watch?v=aqz-KE-bpKQ", apperr.InvalidLink},
		{"https://www.youtube.com:8080/watch?v=aqz-KE-bpKQ", apperr.InvalidLink},
		{"https://127.0.0.1/watch?v=aqz-KE-bpKQ", apperr.InvalidLink},
		{"https://192.168.1.10/x", apperr.InvalidLink},
		{"https://[::1]/x", apperr.InvalidLink},
		{"file:///C:/Windows/win.ini", apperr.InvalidLink},
		{"ftp://www.youtube.com/watch?v=aqz-KE-bpKQ", apperr.InvalidLink},
		{"https://www.youtube.com/watch?v=short", apperr.InvalidLink},
		{"https://www.youtube.com/watch", apperr.InvalidLink},
		{"https://www.youtube.com/playlist?list=PL123", apperr.Unsupported},
		{"https://www.youtube.com/@channel", apperr.InvalidLink},
		{"https://studio.youtube.com/video/aqz-KE-bpKQ", apperr.Unsupported},
		{"https://example.com/video.mp4", apperr.Unsupported},
	}
	for _, c := range cases {
		_, err := Parse(c.in)
		if got := apperr.CodeOf(err); got != c.code {
			t.Errorf("Parse(%q) code = %q, want %q (err %v)", c.in, got, c.code, err)
		}
	}
}

func TestParseOtherPlatforms(t *testing.T) {
	cases := map[string]Platform{
		"https://vm.tiktok.com/ZMabc/":        TikTok,
		"https://www.tiktok.com/@a/video/1":   TikTok,
		"https://www.instagram.com/reel/abc/": Instagram,
		"https://fb.watch/abc/":               Facebook,
		"https://www.facebook.com/watch/?v=1": Facebook,
		"https://x.com/a/status/1":            X,
		"http://twitter.com/a/status/1":       X,
	}
	for in, want := range cases {
		l, err := Parse(in)
		if err != nil || l.Platform != want {
			t.Errorf("Parse(%q) = %+v, %v; want %s", in, l, err, want)
		}
		if err == nil && l.URL[:8] != "https://" {
			t.Errorf("Parse(%q) did not upgrade to https: %s", in, l.URL)
		}
	}
}

func TestParseText(t *testing.T) {
	text := "\r\n  Tonton ini ya: https://youtu.be/aqz-KE-bpKQ?si=x.\r\n\r\n"
	l, err := ParseText(text)
	if err != nil || l.ID != "aqz-KE-bpKQ" {
		t.Fatalf("ParseText = %+v, %v", l, err)
	}
	if l, err := ParseText("youtu.be/aqz-KE-bpKQ"); err != nil || l.ID != "aqz-KE-bpKQ" {
		t.Fatalf("bare link = %+v, %v", l, err)
	}
	if _, err := ParseText("tidak ada tautan"); apperr.CodeOf(err) != apperr.InvalidLink {
		t.Fatalf("no link: %v", err)
	}
	if _, err := ParseText("https://youtu.be/aqz-KE-bpKQ https://youtu.be/jNQXAC9IVRw"); apperr.CodeOf(err) != apperr.InvalidLink {
		t.Fatalf("two links: %v", err)
	}
}

// TestPostShapes: links of the four yt-dlp platforms are accepted only in
// the forms of one post, cleaned of tracking parameters (PRD 6.1).
func TestPostShapes(t *testing.T) {
	ok := map[string][2]string{
		"https://www.tiktok.com/@patroxofficial/video/6742501081818877190?langCountry=en": {"https://www.tiktok.com/@patroxofficial/video/6742501081818877190", "6742501081818877190"},
		"https://vm.tiktok.com/ZTR45GpSF/":                                                {"https://vm.tiktok.com/ZTR45GpSF/", ""},
		"https://vt.tiktok.com/ZSe4FqkKd":                                                 {"https://vt.tiktok.com/ZSe4FqkKd", ""},
		"https://www.tiktok.com/t/ZT8abc/":                                                {"https://www.tiktok.com/t/ZT8abc/", ""},
		"https://www.instagram.com/reel/Chunk8-jurw/?igsh=abc":                            {"https://www.instagram.com/reel/Chunk8-jurw/", "Chunk8-jurw"},
		"https://instagram.com/p/BQ0eAlwhDrw":                                             {"https://instagram.com/p/BQ0eAlwhDrw", "BQ0eAlwhDrw"},
		"https://www.instagram.com/share/AbC12_-x?igsh=abc":                               {"https://www.instagram.com/share/AbC12_-x", ""},
		"https://www.instagram.com/share/reel/AbC12/":                                     {"https://www.instagram.com/share/reel/AbC12/", ""},
		"https://www.instagram.com/someone/reel/CDUMkliABpa/":                             {"https://www.instagram.com/someone/reel/CDUMkliABpa/", "CDUMkliABpa"},
		"https://www.facebook.com/cnn/videos/10155529876156509/":                          {"https://www.facebook.com/cnn/videos/10155529876156509/", "10155529876156509"},
		"https://www.facebook.com/watch/?v=647537299265662&ref=sharing":                   {"https://www.facebook.com/watch/?v=647537299265662", "647537299265662"},
		"https://fb.watch/aBcD12/":                                                        {"https://fb.watch/aBcD12/", ""},
		"https://www.facebook.com/reel/1234567890":                                        {"https://www.facebook.com/reel/1234567890", "1234567890"},
		"https://www.facebook.com/share/v/1AbCdEf/":                                       {"https://www.facebook.com/share/v/1AbCdEf/", ""},
		"https://twitter.com/captainamerica/status/719944021058060289?s=20":               {"https://twitter.com/captainamerica/status/719944021058060289", "719944021058060289"},
		"https://x.com/i/web/status/910031516746514432":                                   {"https://x.com/i/web/status/910031516746514432", "910031516746514432"},
		"http://mobile.twitter.com/a_b/status/1/video/1":                                  {"https://mobile.twitter.com/a_b/status/1/video/1", "1"},
	}
	for in, want := range ok {
		l, err := Parse(in)
		if err != nil || l.URL != want[0] || l.ID != want[1] {
			t.Errorf("%s → %+v %v, want %v", in, l, err, want)
		}
	}
	for _, in := range []string{
		"https://www.tiktok.com/@patroxofficial",
		"https://www.tiktok.com/",
		"https://www.tiktok.com/?_r=1",
		"https://www.instagram.com/instagram/",
		"https://www.instagram.com/stories/someone/123/",
		"https://www.facebook.com/cnn",
		"https://www.facebook.com/watch/?v=abc",
		"https://www.facebook.com/watch/",
		"https://x.com/home",
		"https://twitter.com/someone",
		"https://x.com/someone/status/12x",
	} {
		if l, err := Parse(in); !apperr.Is(err, apperr.InvalidLink) {
			t.Errorf("%s accepted: %+v %v", in, l, err)
		}
	}
}

// TestSiteShapes: every accepted form of the platforms read from their own
// pages, with the address it is normalized to and the ID the link gives.
func TestSiteShapes(t *testing.T) {
	const (
		bv     = "BV1bK411W797"
		bvPage = "https://www.bilibili.com/video/" + bv + "/"
		sv     = "v4DgeCSICQCyUNVcAAAAAA"
		note   = "679778c5000000001801a11c"
		dy     = "6961737553342991651"
		dyPage = "https://www.douyin.com/video/" + dy
	)
	for in, want := range map[string]struct {
		p       Platform
		url, id string
	}{
		"https://www.tiktok.com/@a/photo/731?is_from=1": {TikTok, "https://www.tiktok.com/@a/photo/731", "731"},

		dyPage + "/": {Douyin, dyPage + "/", dy},
		"https://www.douyin.com/discover?modal_id=" + dy:        {Douyin, dyPage, dy},
		"https://www.douyin.com/user/MS4w?modal_id=" + dy:       {Douyin, dyPage, dy},
		"https://www.iesdouyin.com/share/video/" + dy + "/?x=1": {Douyin, "https://www.iesdouyin.com/share/video/" + dy + "/", dy},
		"https://v.douyin.com/Ab_c-12/":                         {Douyin, "https://v.douyin.com/Ab_c-12/", ""},

		"https://www.bilibili.com/video/" + bv + "/?spm_id_from=1": {Bilibili, bvPage, bv},
		"https://m.bilibili.com/video/" + bv:                       {Bilibili, bvPage, bv},
		"https://bilibili.com/en/video/" + bv:                      {Bilibili, bvPage, bv},
		"https://www.bilibili.com/video/av170001":                  {Bilibili, "https://www.bilibili.com/video/av170001/", "av170001"},
		"https://www.bilibili.com/video/" + bv + "?p=2&t=9":        {Bilibili, bvPage + "?p=2", bv},
		"https://www.bilibili.com/video/" + bv + "?p=1":            {Bilibili, bvPage, bv},
		"https://www.bilibili.com/video/" + bv + "?p=0":            {Bilibili, bvPage, bv},
		"https://www.bilibili.com/video/" + bv + "?p=2x":           {Bilibili, bvPage, bv},
		"https://b23.tv/" + bv:                                     {Bilibili, bvPage, bv},
		"https://b23.tv/AbC123?x=1":                                {Bilibili, "https://b23.tv/AbC123", ""},

		"https://www.bilibili.tv/video/2045730385":            {Bstation, "https://www.bilibili.tv/video/2045730385", "2045730385"},
		"https://www.bilibili.tv/id/video/2045730385?bstar=1": {Bstation, "https://www.bilibili.tv/id/video/2045730385", "2045730385"},
		"https://m.bilibili.tv/en/play/34613/341736":          {Bstation, "https://m.bilibili.tv/en/play/34613/341736", "341736"},
		"https://bili.im/XyZ1":                                {Bstation, "https://bili.im/XyZ1", ""},

		"https://www.threads.com/@nasa/post/DW_t-1?xmt=1": {Threads, "https://www.threads.com/@nasa/post/DW_t-1", "DW_t-1"},
		"https://threads.net/@a.b_c/post/Ab1/embed":       {Threads, "https://threads.net/@a.b_c/post/Ab1/embed", "Ab1"},
		"https://www.threads.com/@a/post/Ab1/media":       {Threads, "https://www.threads.com/@a/post/Ab1/media", "Ab1"},
		"http://www.threads.net/t/Ab1/":                   {Threads, "https://www.threads.net/t/Ab1/", "Ab1"},
		"https://www.threads.com/t/Ab1/embed":             {Threads, "https://www.threads.com/t/Ab1/embed", "Ab1"},

		"https://id.pinterest.com/pin/123/sent/?invite=x":  {Pinterest, "https://www.pinterest.com/pin/123/", "123"},
		"https://www.pinterest.co.uk/pin/some-title--123/": {Pinterest, "https://www.pinterest.com/pin/123/", "123"},
		"https://pinterest.com.au/pin/123":                 {Pinterest, "https://www.pinterest.com/pin/123/", "123"},
		"https://pin.it/1aBcD?x=1":                         {Pinterest, "https://pin.it/1aBcD", ""},

		"https://sv.shopee.co.id/share-video/" + sv + "==?c=1":  {Shopee, "https://sv.shopee.co.id/share-video/" + sv + "==", sv},
		"https://sv.shopee.com.my/share-video/" + sv + "%3D%3D": {Shopee, "https://sv.shopee.com.my/share-video/" + sv + "==", sv},
		"https://sv.shopee.sg/share-video/" + sv:                {Shopee, "https://sv.shopee.sg/share-video/" + sv + "==", sv},
		"https://id.shp.ee/AbC123?x=1":                          {Shopee, "https://id.shp.ee/AbC123", ""},

		"https://www.xiaohongshu.com/explore/" + note:                                        {RedNote, "https://www.xiaohongshu.com/explore/" + note, note},
		"https://xiaohongshu.com/discovery/item/" + note + "?xsec_token=a&xsec_source=b&s=1": {RedNote, "https://xiaohongshu.com/discovery/item/" + note + "?xsec_source=b&xsec_token=a", note},
		"https://www.rednote.com/explore/" + note + "?xhsshare=1":                            {RedNote, "https://www.rednote.com/explore/" + note, note},
		"http://xhslink.com/a/AbC123":                                                        {RedNote, "https://xhslink.com/a/AbC123", ""},
		"https://xhslink.cn/AbC123":                                                          {RedNote, "https://xhslink.cn/AbC123", ""},
	} {
		l, err := Parse(in)
		if err != nil || l.Platform != want.p || l.URL != want.url || l.ID != want.id {
			t.Errorf("%s → %+v %v, want %v", in, l, err, want)
			continue
		}
		// The normalized address reads the same again.
		if again, err := Parse(l.URL); err != nil || again != l {
			t.Errorf("%s again → %+v %v", l.URL, again, err)
		}
	}

	for code, links := range map[apperr.Code][]string{
		apperr.NotGiven: {"https://www.tiktok.com/shortdrama/episode/123", "https://tiktok.com/shortdrama/x"},
		// A shop, a profile or a feed is not one video.
		apperr.InvalidLink: {
			"https://www.douyin.com/?modal_id=12x",
			"https://www.douyin.com/user/MS4w",
			"https://www.bilibili.com/bangumi/play/ep1",
			"https://space.bilibili.com/1",
			"https://www.bilibili.tv/id/play/34613",
			"https://www.threads.com/@nasa",
			"https://www.pinterest.com/someone/board/",
			"https://sv.shopee.co.id/product/1/2",
			"https://sv.shopee.co.id/share-video/short",
			"https://www.xiaohongshu.com/user/profile/" + note,
			"https://www.xiaohongshu.com/explore/123",
		},
		apperr.Unsupported: {
			"https://shopee.co.id/product/1/2",
			"https://shopee.co.id/share-video/" + sv,
			"https://sv.shopee.evil.example/share-video/" + sv,
			"https://sv.shopee.co.id.evil.example/share-video/" + sv,
			"https://shp.ee.evil.example/AbC",
			"https://evilshp.ee/AbC",
			"https://pinterest.com.evil.example/pin/1/",
			"https://pinterest.evil/pin/1/",
			"https://evilpin.it/1a",
			"https://douyin.com.evil.example/video/" + dy,
			"https://evil.example/?modal_id=" + dy,
			"https://bilibili.com.evil.example/video/" + bv,
			"https://evilb23.tv/a",
			"https://bili.im.evil.example/a",
			"https://threads.com.evil.example/t/Ab1",
			"https://xhslink.com.evil.example/a",
			"https://evilrednote.com/explore/" + note,
		},
	} {
		for _, in := range links {
			if l, err := Parse(in); apperr.CodeOf(err) != code {
				t.Errorf("%s: %+v %v, want %s", in, l, err, code)
			}
		}
	}
}

// The share texts of Chinese apps go on after the link without a space.
func TestLinkInChineseShareText(t *testing.T) {
	for text, want := range map[string]Platform{
		"看看这个 http://xhslink.com/a/AbC123，复制本条信息，打开【小红书】App查看精彩内容！": RedNote,
		"【标题】https://b23.tv/AbC123。":              Bilibili,
		"《标题》（https://v.douyin.com/AbC123/）复制此链接": Douyin,
	} {
		if l, err := ParseText(text); err != nil || l.Platform != want {
			t.Errorf("%s: %+v %v", text, l, err)
		}
	}
}
