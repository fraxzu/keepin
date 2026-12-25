package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/transfer"
)

const videoID = "aqz-KE-bpKQ"

// portableStorage is a Storage of package os alone, as a phone's could be:
// the engine needs nothing of the desktop's hostfs.
type portableStorage struct{}

func (portableStorage) FreeSpace(string) (uint64, error) { return 1 << 40, nil }
func (portableStorage) HideWorkDir(string)               {}
func (portableStorage) Claim(dir, base, ext string) (string, error) {
	return fsutil.Claim(dir, base, ext)
}
func (portableStorage) Move(src, dst string) error { return os.Rename(src, dst) }

// fakeYouTube serves the player API and range requests of synthetic
// DASH streams, as YouTube's servers do for the visionOS client.
type fakeYouTube struct {
	srv      *httptest.Server
	files    map[string][]byte // itag -> bytes
	status   string            // playability status
	reason   string
	stall    atomic.Bool // hold media responses until the request ends
	stalled  atomic.Int32
	requests atomic.Int64
	// refuse403 refuses this many audio range requests with 403.
	refuse403 atomic.Int32
	served    atomic.Int64 // media bytes served
	ranged    atomic.Int64 // media bytes served in ranges, not one-byte checks
	players   atomic.Int32
	// cut, when set, drops the connection after so many bytes of a range.
	cut atomic.Int64
	// noFormats answers with streams the native route cannot use.
	noFormats bool
	// durations overrides the approxDurationMs of an itag.
	durations map[string]int
	title     string
	// version changes the sources' lastModified (their identity), etag
	// the validator sent with media.
	version string
	etag    atomic.Value
	// edit changes the player answer before it is sent.
	edit func(ans map[string]any)
}

func newFake(t *testing.T) *fakeYouTube {
	t.Helper()
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 90000, Samples: 120, Dur: 3000, GOP: 30,
		CtoPattern: []int32{6000, 15000, 6000, 0, 3000, 9000}, SampleSize: 900, PerFragment: 30}
	a := mp4test.Track{Timescale: 44100, Samples: 173, Dur: 1024, SampleSize: 300, PerFragment: 43, Mark: 1}
	vp, ap := filepath.Join(dir, "v.mp4"), filepath.Join(dir, "a.m4a")
	if err := mp4test.WriteFragmented(vp, v); err != nil {
		t.Fatal(err)
	}
	if err := mp4test.WriteFragmented(ap, a); err != nil {
		t.Fatal(err)
	}
	vb, _ := os.ReadFile(vp)
	ab, _ := os.ReadFile(ap)
	f := &fakeYouTube{
		files:     map[string][]byte{"137": vb, "140": ab},
		status:    "OK",
		durations: map[string]int{"137": 4000, "140": 4017},
		title:     `Klip: uji "Keepin" / Phase 1`,
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeYouTube) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/youtubei/v1/visitor_id"):
		fmt.Fprint(w, `{"responseContext":{"visitorData":"visitor-1"}}`)
	case strings.HasSuffix(r.URL.Path, "/youtubei/v1/player"):
		var body struct {
			VideoID string `json:"videoId"`
			Context struct {
				Client struct {
					ClientName string `json:"clientName"`
				} `json:"client"`
			} `json:"context"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Context.Client.ClientName != "VISIONOS" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.players.Add(1)
		ans := f.answer(body.VideoID)
		if f.edit != nil {
			f.edit(ans)
		}
		json.NewEncoder(w).Encode(ans)
	case strings.HasPrefix(r.URL.Path, "/videoplayback/"):
		f.requests.Add(1)
		var first, last int64
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &first, &last); err != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Stalling holds the transfer, not the one-byte checks before it.
		if f.stall.Load() && last > first {
			f.stalled.Add(1)
			<-r.Context().Done()
			return
		}
		itag := strings.TrimPrefix(r.URL.Path, "/videoplayback/")
		if itag == "140" && f.refuse403.Add(-1) >= 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data := f.files[itag]
		last = min(last, int64(len(data))-1)
		if tag, _ := f.etag.Load().(string); tag != "" {
			w.Header().Set("ETag", tag)
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		f.served.Add(last - first + 1)
		if last > first {
			f.ranged.Add(last - first + 1)
		}
		if n := f.cut.Load(); n > 0 && last-first+1 > n {
			w.Write(data[first : first+n])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(data[first : last+1])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeYouTube) answer(id string) map[string]any {
	ans := map[string]any{
		"responseContext":   map[string]any{"visitorData": "visitor-1"},
		"playabilityStatus": map[string]any{"status": f.status, "reason": f.reason},
	}
	if f.status != "OK" {
		return ans
	}
	ans["videoDetails"] = map[string]any{
		"videoId": id, "title": f.title, "author": "Keepin", "lengthSeconds": "4",
		"thumbnail": map[string]any{"thumbnails": []map[string]any{{"url": "https://i.ytimg.com/vi/" + id + "/hq720.jpg", "width": 1280, "height": 720}}},
	}
	format := func(itag, mime string, w, h int) map[string]any {
		return map[string]any{
			"itag": itag, "url": f.srv.URL + "/videoplayback/" + itag + "?expire=1", "mimeType": mime,
			"width": w, "height": h, "fps": 30, "bitrate": 500000, "contentLength": fmt.Sprint(len(f.files[itag])),
			"approxDurationMs": fmt.Sprint(f.durations[itag]), "lastModified": "1700000000" + itag + f.version,
			"indexRange": map[string]any{"start": "0", "end": "10"}, "audioChannels": 2, "audioSampleRate": "44100",
		}
	}
	ans["streamingData"] = map[string]any{
		"expiresInSeconds": "21540",
		"adaptiveFormats": []any{
			format("137", `video/mp4; codecs="avc1.640028"`, 1920, 1080),
			format("140", `audio/mp4; codecs="mp4a.40.2"`, 0, 0),
		},
	}
	if f.noFormats {
		ans["streamingData"] = map[string]any{"expiresInSeconds": "21540", "adaptiveFormats": []any{
			format("248", `video/webm; codecs="vp9"`, 1920, 1080)}}
	}
	return ans
}

func newEngine(f *fakeYouTube) *Engine {
	e := New(portableStorage{})
	e.YouTube.BaseURL = f.srv.URL
	e.YouTube.MediaHostAllowed = func(u *url.URL) bool { return strings.HasPrefix(u.String(), f.srv.URL) }
	e.Downloader = transfer.New(f.srv.Client())
	e.Downloader.Chunk = 4096
	e.ProgressEvery = 0
	return e
}

func TestLookupAndRun(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "Lihat ini https://youtu.be/"+videoID+"?si=abc")
	if err != nil {
		t.Fatal(err)
	}
	if lk.Media.Title != f.title || lk.Media.Duration != 4*time.Second || len(lk.Options) != 3 {
		t.Fatalf("lookup = %+v, %d options", lk.Media, len(lk.Options))
	}
	opt, err := planner.Choose(lk.Options, planner.Up1080)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "Keepin")
	var stages []Stage
	res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, func(p Progress) {
		if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
			stages = append(stages, p.Stage)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(res.Path) != `Klip- uji 'Keepin' - Phase 1.mp4` {
		t.Errorf("name = %q", filepath.Base(res.Path))
	}
	if want := []Stage{StageDownloading, StageMuxing, StageVerifying, StageFinalizing}; fmt.Sprint(stages) != fmt.Sprint(want) {
		t.Errorf("stages = %v", stages)
	}
	if _, err := mp4check.File(res.Path, mp4check.Expect{Video: true, Audio: true, VideoDuration: 4 * time.Second}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("destination holds %d entries, want only the result", len(entries))
	}

	// The same job again gets a new name; the first file stays.
	res2, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(res2.Path) != `Klip- uji 'Keepin' - Phase 1 (2).mp4` {
		t.Errorf("second name = %q", filepath.Base(res2.Path))
	}

	// M4A from the same lookup.
	m4a, _ := planner.Choose(lk.Options, planner.PrefM4A)
	res3, err := e.Run(context.Background(), Job{Media: lk.Media, Option: m4a, Dir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res3.MP4 == nil || res3.MP4.Video() != nil || res3.MP4.Audio() == nil || filepath.Ext(res3.Path) != ".m4a" {
		t.Fatalf("m4a result = %+v", res3)
	}
}

// TestRunRenewsRefusedURL: the media server refuses the audio URL once;
// the engine renews it once through the player API and finishes. A
// session refused again stops before any media is downloaded.
func TestRunRenewsRefusedURL(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	f.refuse403.Store(1)
	before := f.players.Load()
	res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Refreshes != 1 || f.players.Load()-before != 1 {
		t.Fatalf("refreshes %d, player calls %d", res.Refreshes, f.players.Load()-before)
	}
	// Refused again after the renewal: the job stops at the check.
	f.refuse403.Store(2)
	dir := t.TempDir()
	served := f.served.Load()
	_, err = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.SourceRefused || ae.Fallback {
		t.Fatalf("persistent refusal: %v, want source_refused without fallback", err)
	}
	if got := f.served.Load() - served; got > 2 {
		t.Fatalf("%d media bytes served before stopping; want only the check bytes", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed job left %v", entries)
	}
}

func TestRunCancelLeavesNothing(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://www.youtube.com/shorts/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	if !lk.Link.Short {
		t.Error("shorts link not marked")
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	dir := t.TempDir()
	f.stall.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for f.stalled.Load() < 2 { // both transfers under way
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	_, err = e.Run(ctx, Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
	if apperr.CodeOf(err) != apperr.Canceled {
		t.Fatalf("err = %v, want canceled", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cancel took %v", d)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("canceled job left %v", entries)
	}
}

func TestRunRejectsWrongDuration(t *testing.T) {
	f := newFake(t)
	f.durations["137"] = 9000 // the source claims 9 s; the media lasts 4 s
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	dir := t.TempDir()
	_, err = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
	if apperr.CodeOf(err) != apperr.MediaInvalid {
		t.Fatalf("err = %v, want media_invalid", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed job left %v", entries)
	}
}

func TestRunRejectsCorruptSource(t *testing.T) {
	f := newFake(t)
	b := f.files["137"]
	f.files["137"] = append([]byte("garbage!"), b[8:]...) // break the ftyp
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	dir := t.TempDir()
	if _, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil); err == nil {
		t.Fatal("corrupt source produced a result")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("failed job left %v", entries)
	}
}

func TestLookupRefusals(t *testing.T) {
	cases := []struct {
		status, reason string
		code           apperr.Code
	}{
		{"LOGIN_REQUIRED", "Sign in to confirm your age", apperr.Restricted},
		{"LOGIN_REQUIRED", "Sign in to confirm you're not a bot", apperr.SourceRefused},
		{"ERROR", "Video unavailable", apperr.Unavailable},
		{"UNPLAYABLE", "The uploader has not made this video available in your country", apperr.Restricted},
		{"UNPLAYABLE", "Playback on other websites has been disabled", apperr.Unavailable},
	}
	for _, c := range cases {
		f := newFake(t)
		f.status, f.reason = c.status, c.reason
		_, err := newEngine(f).Lookup(context.Background(), "https://youtu.be/"+videoID)
		if apperr.CodeOf(err) != c.code {
			t.Errorf("%s %q: %v, want %s", c.status, c.reason, err, c.code)
		}
	}
}

func TestLookupOtherPlatformsNeedTool(t *testing.T) {
	e := New(portableStorage{})
	_, err := e.Lookup(context.Background(), "https://vt.tiktok.com/ZSabc/")
	if apperr.CodeOf(err) != apperr.ToolRequired {
		t.Fatalf("tiktok: %v", err)
	}
	if _, err := e.Lookup(context.Background(), "https://example.com/a.mp4"); apperr.CodeOf(err) != apperr.Unsupported {
		t.Fatalf("unknown domain: %v", err)
	}
}

// TestMediaHostCheck: stream URLs outside googlevideo.com are dropped by
// the default client, so a tampered answer cannot point downloads at
// another host.
func TestMediaHostCheck(t *testing.T) {
	f := newFake(t)
	c := youtube.New()
	c.BaseURL = f.srv.URL // MediaHostAllowed left at its default
	_, err := c.Fetch(context.Background(), videoID)
	if apperr.CodeOf(err) != apperr.NoFormat {
		t.Fatalf("non-googlevideo streams accepted: %v", err)
	}
}
