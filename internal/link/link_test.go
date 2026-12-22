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
