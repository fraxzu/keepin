package bilibili

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/webpage/webpagetest"
)

const (
	bv = "BV1bK411W797"
	// The shape of a real video page, cut down to what is read.
	chinaBody = `<html><script>window.__INITIAL_STATE__={"videoData":{"bvid":"BV1bK411W797","cid":100,"duration":6,
"title":"Lagu pembuka","pic":"http://i0.hdslb.com/bfs/archive/c.png","owner":{"name":"Penulis Contoh"},
"pages":[{"cid":100,"page":1,"part":"satu","duration":3},{"cid":200,"page":2,"part":"dua","duration":3}]}};(function(){}());</script></html>`
	host = "https://upos-sz-mirrorcosov.bilivideo.com/"
	// Two codecs at 480p, a third picture only in H.265, and sound.
	playBody = `{"code":0,"data":{"timelength":3000,"dash":{
"video":[{"baseUrl":"` + host + `v480.m4s","codecs":"avc1.64001F","width":852,"height":480,"bandwidth":400000},
{"baseUrl":"` + host + `h480.m4s","codecs":"hev1.1.6.L120.90","width":852,"height":480,"bandwidth":500000},
{"baseUrl":"https://evil.example/e.m4s","backupUrl":["` + host + `v360.m4s"],"codecs":"avc1.64001E","width":640,"height":360,"bandwidth":200000}],
"audio":[{"baseUrl":"` + host + `a.m4s","codecs":"mp4a.40.2","bandwidth":100000},
{"baseUrl":"` + host + `flac.m4s","codecs":"fLaC","bandwidth":900000}]}}}`
	stationBody = `{"code":0,"data":{"playurl":{"duration":3000,"video":[
{"video_resource":{"url":"","codecs":"avc1.640028","width":1920,"height":1080,"bandwidth":1600000}},
{"video_resource":{"url":"https://upos-sz-mirrorcosbstar1.bilivideo.com/v720.m4s","codecs":"avc1.64001F","width":1280,"height":720,"bandwidth":800000}}],
"audio_resource":[{"url":"https://upos-bstar1-mirrorakam.akamaized.net/a.m4s","codecs":"mp4a.40.2","bandwidth":100000}]}}}`
	stationPageBody = `<title>x</title><script type="application/ld+json">[{"@type":"Organization"},{"@type":"VideoObject",
"name":"Cuplikan Resmi - Bstation","thumbnailUrl":["https://pic.bstarstatic.com/ugc/c.jpg"]}]</script>`
)

// site serves the pages and answers, and the files from memory.
func site(t *testing.T, page, api func(*http.Request) (int, string)) (*Client, *webpagetest.Server) {
	t.Helper()
	files := webpagetest.MP4(t)
	c := New()
	s := webpagetest.Serve(t, c.HTTP, func(w http.ResponseWriter, r *http.Request) {
		answer := page
		switch {
		case strings.HasSuffix(r.URL.Path, ".m4s"):
			if strings.HasSuffix(r.URL.Path, "a.m4s") {
				webpagetest.Send(w, r, files.Audio)
			} else {
				webpagetest.Send(w, r, files.Video)
			}
			return
		case strings.HasPrefix(r.Host, "api."):
			answer = api
		}
		code, body := answer(r)
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	})
	return c, s
}

func ok(body string) func(*http.Request) (int, string) {
	return func(*http.Request) (int, string) { return 200, body }
}

func status(code int) func(*http.Request) (int, string) {
	return func(*http.Request) (int, string) { return code, "" }
}

func parse(t *testing.T, raw string) link.Link {
	t.Helper()
	l, err := link.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func ids(m *platform.Media) []string {
	var out []string
	for _, s := range m.Streams {
		out = append(out, s.ID)
	}
	slices.Sort(out)
	return out
}

// mediaAsPage checks what the file servers were told: without a Referer and
// a browser's name they refuse.
func mediaAsPage(t *testing.T, s *webpagetest.Server, m *platform.Media, referer string) {
	t.Helper()
	n := 0
	for _, r := range s.Asked() {
		if strings.HasSuffix(r.URL.Path, ".m4s") {
			n++
			if r.Header.Get("Referer") != referer || r.Header.Get("User-Agent") != webpage.Desktop {
				t.Errorf("%s asked with %q, %q", r.URL.Path, r.Header.Get("Referer"), r.Header.Get("User-Agent"))
			}
		}
	}
	if n == 0 {
		t.Error("no file was read")
	}
	// The download that follows sends the same.
	for _, st := range m.Streams {
		if st.Header.Get("Referer") != referer || st.Header.Get("User-Agent") != webpage.Desktop {
			t.Errorf("stream %s carries %v", st.ID, st.Header)
		}
	}
}

func TestChina(t *testing.T) {
	c, s := site(t, ok(chinaBody), ok(playBody))
	m, err := c.Fetch(context.Background(), parse(t, "https://m.bilibili.com/video/"+bv+"?spm=1"))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != bv+"-p1" || m.Title != "Lagu pembuka - satu" || m.Author != "Penulis Contoh" || m.Duration != 3*time.Second ||
		m.Platform != "bilibili" || m.Route != "" || m.PageURL != "https://www.bilibili.com/video/"+bv+"/" {
		t.Errorf("media %+v", m)
	}
	// The H.265 file of a size that has H.264 is left out, as is what MP4
	// does not carry; the foreign address gives way to its backup.
	if got := fmt.Sprint(ids(m)); got != "[a0 v360-2 v480-0]" {
		t.Errorf("streams %s", got)
	}
	if o := planner.Options(m); len(o) == 0 || o[0].Kind != planner.Video || o[0].Muxed || len(o[0].Streams) != 2 || o[0].NoAudio {
		t.Errorf("options %+v", o)
	}
	if th, ok := m.BestThumbnail(); !ok || th.URL != "https://i0.hdslb.com/bfs/archive/c.png" {
		t.Errorf("thumbnail %q", th.URL)
	}
	mediaAsPage(t, s, m, chinaPage)
	if s.Hosts()["evil.example"] {
		t.Error("a file on a foreign host was fetched")
	}
}

func TestParts(t *testing.T) {
	c, s := site(t, ok(chinaBody), ok(playBody))
	m, err := c.Fetch(context.Background(), parse(t, "https://www.bilibili.com/video/"+bv+"/?p=2"))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != bv+"-p2" || m.Title != "Lagu pembuka - dua" {
		t.Errorf("media %q %q", m.ID, m.Title)
	}
	asked := ""
	for _, r := range s.Asked() {
		if r.Host == "api.bilibili.com" {
			asked = r.URL.Query().Get("cid")
		}
	}
	if asked != "200" {
		t.Errorf("asked for part %q", asked)
	}
	if _, err := c.Fetch(context.Background(), parse(t, "https://www.bilibili.com/video/"+bv+"/?p=9")); !apperr.Is(err, apperr.Unavailable) {
		t.Errorf("part 9: %v", err)
	}
	// A video of one part keeps its own name.
	one := strings.Replace(chinaBody, `,{"cid":200,"page":2,"part":"dua","duration":3}`, "", 1)
	c, _ = site(t, ok(one), ok(playBody))
	if m, err = c.Fetch(context.Background(), parse(t, "https://www.bilibili.com/video/"+bv)); err != nil || m.ID != bv || m.Title != "Lagu pembuka" {
		t.Errorf("one part: %+v %v", m, err)
	}
}

func TestShortLinks(t *testing.T) {
	to := func(where string) func(*http.Request) (int, string) {
		return func(r *http.Request) (int, string) {
			if r.Host == "b23.tv" || r.Host == "bili.im" {
				return 302, where
			}
			if strings.Contains(r.URL.Path, "video") {
				return 200, chinaBody
			}
			return 200, stationPageBody
		}
	}
	for _, c := range []struct{ short, to, id string }{
		{"https://b23.tv/AbC123", "https://www.bilibili.com/video/" + bv + "?p=2&share=x", bv + "-p2"},
		{"https://b23.tv/" + bv, "", bv + "-p1"},
		{"https://bili.im/XyZ1", "https://www.bilibili.tv/id/video/2045730385?bstar_from=share", "2045730385"},
	} {
		page := to(c.to)
		if c.to == "" {
			page = ok(chinaBody) // the short address names the video itself
		}
		var s *webpagetest.Server
		var cl *Client
		files := webpagetest.MP4(t)
		cl = New()
		s = webpagetest.Serve(t, cl.HTTP, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "a.m4s"):
				webpagetest.Send(w, r, files.Audio)
				return
			case strings.HasSuffix(r.URL.Path, ".m4s"):
				webpagetest.Send(w, r, files.Video)
				return
			case r.Host == "api.bilibili.com":
				fmt.Fprint(w, playBody)
				return
			case r.Host == "api.bilibili.tv":
				fmt.Fprint(w, stationBody)
				return
			}
			code, body := page(r)
			if code == 302 {
				http.Redirect(w, r, body, code)
				return
			}
			fmt.Fprint(w, body)
		})
		l := parse(t, c.short)
		m, err := cl.Fetch(context.Background(), l)
		if err != nil || m.ID != c.id || m.PageURL != l.URL {
			t.Errorf("%s: %+v %v (%v)", c.short, m, err, s.Hosts())
		}
	}
}

func TestShortLinkElsewhere(t *testing.T) {
	c := New()
	s := webpagetest.Serve(t, c.HTTP, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://bilibili.com.evil.example/video/"+bv, http.StatusFound)
	})
	if _, err := c.Fetch(context.Background(), parse(t, "https://b23.tv/AbC123")); !apperr.Is(err, apperr.Unsupported) {
		t.Errorf("%v", err)
	}
	if len(s.Asked()) != 1 {
		t.Errorf("%d requests", len(s.Asked()))
	}
}

func TestChinaFailures(t *testing.T) {
	change := func(body, old, new string) string { return strings.Replace(body, old, new, 1) }
	for name, c := range map[string]struct {
		page, api func(*http.Request) (int, string)
		code      apperr.Code
	}{
		"412":            {status(412), ok(playBody), apperr.SourceRefused},
		"429":            {status(429), ok(playBody), apperr.RateLimited},
		"503":            {status(503), ok(playBody), apperr.ServiceDown},
		"missing":        {status(404), ok(playBody), apperr.Unavailable},
		"no data":        {ok("<html>verify</html>"), ok(playBody), apperr.SourceRefused},
		"no video":       {ok(`<script>window.__INITIAL_STATE__={"videoData":{}};</script>`), ok(playBody), apperr.Unavailable},
		"api 412":        {ok(chinaBody), status(412), apperr.SourceRefused},
		"api guard":      {ok(chinaBody), ok(`{"code":-352}`), apperr.SourceRefused},
		"api sign in":    {ok(chinaBody), ok(`{"code":-10403}`), apperr.Restricted},
		"api gone":       {ok(chinaBody), ok(`{"code":-404}`), apperr.Unavailable},
		"api unreadable": {ok(chinaBody), ok("<html>"), apperr.ServiceDown},
		"preview":        {ok(change(chinaBody, `"part":"satu","duration":3`, `"part":"satu","duration":600`)), ok(playBody), apperr.Restricted},
		"no files":       {ok(chinaBody), ok(`{"code":0,"data":{"timelength":3000,"dash":{}}}`), apperr.Restricted},
		"foreign files":  {ok(chinaBody), ok(strings.ReplaceAll(playBody, "bilivideo.com", "evil.example")), apperr.Restricted},
	} {
		t.Run(name, func(t *testing.T) {
			cl, s := site(t, c.page, c.api)
			_, err := cl.Fetch(context.Background(), parse(t, "https://www.bilibili.com/video/"+bv))
			if apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
			if s.Hosts()["evil.example"] || s.Hosts()["upos-sz-mirrorcosov.evil.example"] {
				t.Error("a file on a foreign host was fetched")
			}
		})
	}
}

func TestStation(t *testing.T) {
	for raw, want := range map[string][2]string{
		"https://www.bilibili.tv/id/video/2045730385":  {"aid", "2045730385"},
		"https://www.bilibili.tv/en/play/34613/341736": {"ep_id", "341736"},
	} {
		c, s := site(t, ok(stationPageBody), ok(stationBody))
		m, err := c.Fetch(context.Background(), parse(t, raw))
		if err != nil {
			t.Fatal(raw, err)
		}
		if m.ID != want[1] || m.Title != "Cuplikan Resmi" || m.Duration != 3*time.Second || m.Platform != "bstation" {
			t.Errorf("%s: %+v", raw, m)
		}
		// The size named without an address is kept for signed-in viewers.
		if got := fmt.Sprint(ids(m)); got != "[a0 v720-0]" {
			t.Errorf("streams %s", got)
		}
		if th, ok := m.BestThumbnail(); !ok || th.URL != "https://pic.bstarstatic.com/ugc/c.jpg" {
			t.Errorf("thumbnail %q", th.URL)
		}
		for _, r := range s.Asked() {
			if r.Host == "api.bilibili.tv" && r.URL.Query().Get(want[0]) != want[1] {
				t.Errorf("asked %s", r.URL.RawQuery)
			}
		}
		mediaAsPage(t, s, m, stationPage)
	}
}

func TestStationFailures(t *testing.T) {
	const raw = "https://www.bilibili.tv/id/video/2045730385"
	locked := strings.Replace(stationBody, "https://upos-sz-mirrorcosbstar1.bilivideo.com/v720.m4s", "", 1)
	for name, c := range map[string]struct {
		api  func(*http.Request) (int, string)
		code apperr.Code
	}{
		"412":        {status(412), apperr.SourceRefused},
		"429":        {status(429), apperr.RateLimited},
		"503":        {status(503), apperr.ServiceDown},
		"unreadable": {ok("<html>"), apperr.ServiceDown},
		"sign in":    {ok(`{"code":10004004,"data":null}`), apperr.Restricted},
		"missing":    {ok(`{"code":10003003,"data":null}`), apperr.Unavailable},
		"all locked": {ok(locked), apperr.Restricted},
	} {
		t.Run(name, func(t *testing.T) {
			cl, _ := site(t, ok(stationPageBody), c.api)
			if _, err := cl.Fetch(context.Background(), parse(t, raw)); apperr.CodeOf(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
	// The video can be saved without its title.
	for _, page := range []func(*http.Request) (int, string){status(503), ok("<html></html>")} {
		cl, _ := site(t, page, ok(stationBody))
		m, err := cl.Fetch(context.Background(), parse(t, raw))
		if err != nil || m.Title != "Bstation 2045730385" {
			t.Errorf("%+v %v", m, err)
		}
	}
}
