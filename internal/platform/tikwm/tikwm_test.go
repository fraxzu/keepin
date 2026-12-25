package tikwm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
)

const page = "https://www.tiktok.com/@a/video/7311111111111111111"

// service stands in for tikwm.com and TikTok's media servers.
type service struct {
	*Client
	mu    sync.Mutex
	forms []url.Values
	times []time.Time
}

// serve answers the n-th request with answers[n], the last one from then on.
// "%s" in an answer is the server's address; one of the form "!503" is a
// status.
func serve(t *testing.T, answers ...string) *service {
	t.Helper()
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1}
	if err := mp4test.WriteProgressive(filepath.Join(dir, "av.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}
	v.H265 = "hvc1" // 720x1280
	if err := mp4test.WriteProgressive(filepath.Join(dir, "h265.mp4"), true, v, a); err != nil {
		t.Fatal(err)
	}
	s := &service{Client: New()}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/" {
			http.ServeFile(w, r, filepath.Join(dir, filepath.Base(r.URL.Path)))
			return
		}
		if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
			t.Errorf("%s request: %v", r.Method, err)
		}
		s.mu.Lock()
		s.forms = append(s.forms, r.PostForm)
		s.times = append(s.times, time.Now())
		body := answers[min(len(s.forms), len(answers))-1]
		s.mu.Unlock()
		if code := 0; strings.HasPrefix(body, "!") {
			fmt.Sscanf(body, "!%d", &code)
			w.WriteHeader(code)
			return
		}
		fmt.Fprint(w, strings.ReplaceAll(body, "%s", "https://"+r.Host))
	}))
	t.Cleanup(srv.Close)
	s.HTTP.Transport = srv.Client().Transport
	s.Endpoint = srv.URL + "/api/"
	s.Every = 0
	s.MediaAllowed = func(u *url.URL) bool { return "https://"+u.Host == srv.URL }
	return s
}

func (s *service) fetch(t *testing.T, raw string) (*result, error) {
	t.Helper()
	l, err := link.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Fetch(context.Background(), l)
	if err != nil {
		return nil, err
	}
	r := &result{title: m.Title, author: m.Author, page: m.PageURL, id: m.ID, route: m.Route}
	for _, st := range m.Streams {
		r.streams = append(r.streams, st.ID+st.Fetcher)
	}
	for _, o := range planner.Options(m) {
		if o.Tool == "" {
			r.options = append(r.options, o.ID)
		}
	}
	if th, ok := m.BestThumbnail(); ok {
		r.thumb = th.URL
	}
	return r, nil
}

type result struct {
	title, author, page, id, route, thumb string
	streams, options                      []string
}

const good = `{"code":0,"msg":"success","data":{"id":"7311111111111111111","title":"Resep  nasi\ngoreng","duration":3,
"origin_cover":"%s/cover.jpg","play":"/video/media/av.mp4","hdplay":"%s/hd/av.mp4","size":100,"hd_size":200,
"wmplay":"%s/wm.mp4","music":"%s/song.mp3","author":{"nickname":"Dapur Kita","unique_id":"dapur"}}}`

func TestFetch(t *testing.T) {
	s := serve(t, good)
	r, err := s.fetch(t, page)
	if err != nil {
		t.Fatal(err)
	}
	// Keepin transfers the files itself, and offers the video's own sound.
	if fmt.Sprint(r.streams) != "[hd sd]" || len(r.options) != 2 || r.options[1] != "a-m4a" {
		t.Errorf("streams %v, options %v", r.streams, r.options)
	}
	if r.title != "Resep nasi goreng" || r.author != "Dapur Kita" || r.page != page || r.route != Route || !strings.HasSuffix(r.thumb, "/cover.jpg") {
		t.Errorf("post %+v", r)
	}
	if f := s.forms[0]; len(s.forms) != 1 || f.Get("url") != page || f.Get("hd") != "1" || len(f) != 2 {
		t.Errorf("asked %v", s.forms)
	}
}

// tikwm's "hdplay" is an H.265 file where TikTok has the HD in no other
// codec: it is offered beside the H.264 one.
func TestHDInH265(t *testing.T) {
	s := serve(t, strings.Replace(good, "/hd/av.mp4", "/hd/h265.mp4", 1))
	l, _ := link.Parse(page)
	m, err := s.Fetch(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	st := m.Streams[0]
	if st.ID != "hd" || st.VideoCodec != "hvc1" || st.Width != 720 || st.Height != 1280 || st.Unverified {
		t.Fatalf("hd = %+v", st)
	}
	// With the smaller H.264 file TikTok gives beside it.
	m.Streams[1].Width, m.Streams[1].Height = 576, 1024
	opts := planner.Options(m)
	if opts[0].ID != "v720-h265-muxed" || opts[1].ID != "v576-h264-muxed" {
		t.Errorf("options %s, %s", opts[0].ID, opts[1].ID)
	}
}

func TestSameFileOnce(t *testing.T) {
	s := serve(t, strings.Replace(good, `"hd_size":200`, `"hd_size":100`, 1))
	r, err := s.fetch(t, "https://vt.tiktok.com/ZSabc123/")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(r.streams) != "[hd]" || r.page != "https://vt.tiktok.com/ZSabc123/" {
		t.Errorf("%+v", r)
	}
}

func TestFailures(t *testing.T) {
	const slow = `{"code":-1,"msg":"Free Api Limit: 1 request/second."}`
	post := func(old, new string) string { return strings.Replace(good, old, new, 1) }
	for name, c := range map[string]struct {
		answers []string
		code    apperr.Code
		refusal apperr.Refusal
		asked   int
	}{
		"slow down once":  {answers: []string{slow, good}, asked: 2},
		"429 once":        {answers: []string{"!429", good}, asked: 2},
		"slow down twice": {answers: []string{slow, slow, good}, code: apperr.RateLimited, asked: 2},
		"refused":         {answers: []string{"!403", good}, code: apperr.SourceRefused, refusal: apperr.Forbidden, asked: 1},
		"unauthorized":    {answers: []string{"!401", good}, code: apperr.SourceRefused, refusal: apperr.Unauthorized, asked: 1},
		"down":            {answers: []string{"!502", good}, code: apperr.ServiceDown, asked: 1},
		"not JSON":        {answers: []string{"<html>", good}, code: apperr.ServiceDown, asked: 1},
		"unreadable post": {answers: []string{`{"code":-1,"msg":"Url parsing is failed! Please check url."}`, good}, code: apperr.Unavailable, asked: 1},
		"empty list":      {answers: []string{`{"code":0,"data":[]}`}, code: apperr.Unavailable, asked: 1},
		"another post":    {answers: []string{post("7311111111111111111", "42")}, code: apperr.Unavailable, asked: 1},
		"slideshow":       {answers: []string{post(`"duration":3`, `"images":["https://a/1.jpg"]`)}, code: apperr.NoVideo, asked: 1},
		"foreign files":   {answers: []string{post(`"/video/media/av.mp4","hdplay":"%s/hd/av.mp4"`, `"http://127.0.0.1/a.mp4","hdplay":"https://evil.example/a.mp4"`)}, code: apperr.NoFormat, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, c.answers...)
			_, err := s.fetch(t, page)
			if apperr.CodeOf(err) != c.code || apperr.RefusalOf(err) != c.refusal || len(s.forms) != c.asked {
				t.Errorf("%v, refusal %d, asked %d times", err, apperr.RefusalOf(err), len(s.forms))
			}
		})
	}
}

func TestPauseBetweenRequests(t *testing.T) {
	s := serve(t, good)
	s.Every = 300 * time.Millisecond
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			l, _ := link.Parse(page)
			if _, err := s.Fetch(context.Background(), l); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := 1; i < len(s.times); i++ {
		if d := s.times[i].Sub(s.times[i-1]); d < 200*time.Millisecond {
			t.Errorf("request %d came %v after the one before", i, d)
		}
	}
	// A canceled check does not wait for its turn.
	s.Every = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	l, _ := link.Parse(page)
	if _, err := s.Fetch(ctx, l); err != context.DeadlineExceeded || len(s.times) != 3 {
		t.Errorf("%v after %d requests", err, len(s.times))
	}
}

func TestAllowed(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://v16m.tiktokcdn-us.com/a.mp4":      true,
		"https://www.tikwm.com/video/media/1.mp4":  true,
		"http://v16m.tiktokcdn-us.com/a.mp4":       false,
		"https://v16m.tiktokcdn-us.com:8443/a.mp4": false,
		"https://u@v16m.tiktokcdn-us.com/a.mp4":    false,
		"https://tiktokcdn-us.com.evil.example/a":  false,
		"https://eviltiktokcdn.com/a":              false,
		"https://127.0.0.1/a":                      false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if allowed(u) != want {
			t.Errorf("%s: %v", raw, !want)
		}
	}
}
