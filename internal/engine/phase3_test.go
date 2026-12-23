package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
	"keepin.my.id/desktop/internal/transfer"
)

// tools leases fake installed components.
type tools map[components.Name]bool

func (t tools) Acquire(n components.Name) (*components.Lease, error) {
	if !t[n] {
		return nil, apperr.NeedTool(string(n), "%s is not installed", n)
	}
	return &components.Lease{Exe: filepath.Join(os.TempDir(), "keepin-fake", string(n)+".exe")}, nil
}

// fakeTools plays yt-dlp (a JSON per page) and FFmpeg (an MP3 of the
// input's audio length, refusing any input that holds video).
type fakeTools struct {
	mu          sync.Mutex
	ytdlp       map[string]string
	ytRuns      int
	ffRuns      int
	ffArgs      [][]string
	running     atomic.Int32
	maxRunning  int32
	ffHold      chan struct{}
	ffSawVideo  bool
	ffInputKind string
	// client fetches a format when yt-dlp is asked to download it.
	client  *http.Client
	ytFetch int
	// ytWarn is what yt-dlp prints on stderr.
	ytWarn string
}

func (f *fakeTools) Run(ctx context.Context, c tool.Command) error {
	switch filepath.Base(c.Path) {
	case "yt-dlp.exe":
		f.mu.Lock()
		f.ytRuns++
		out := f.ytdlp[c.Args[len(c.Args)-1]]
		f.mu.Unlock()
		if i := slices.Index(c.Args, "-o"); i >= 0 {
			return f.download(ctx, out, c.Args[slices.Index(c.Args, "-f")+1], c.Args[i+1], c.Stdout)
		}
		if c.Stderr != nil && f.ytWarn != "" {
			fmt.Fprint(c.Stderr, f.ytWarn)
		}
		fmt.Fprint(c.Stdout, out)
		return nil
	case "ffmpeg.exe":
		n := f.running.Add(1)
		defer f.running.Add(-1)
		f.mu.Lock()
		f.ffRuns++
		f.ffArgs = append(f.ffArgs, c.Args)
		f.maxRunning = max(f.maxRunning, n)
		hold := f.ffHold
		f.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		in := c.Args[slices.Index(c.Args, "-i")+1]
		out := c.Args[len(c.Args)-1]
		var dur time.Duration
		if rep, err := mp4check.File(in, mp4check.Expect{}); err == nil {
			f.mu.Lock()
			f.ffSawVideo = f.ffSawVideo || rep.Video() != nil
			f.ffInputKind = "mp4"
			f.mu.Unlock()
			dur = rep.Audio().Duration
		}
		fmt.Fprintf(c.Stdout, "out_time_us=%d\nprogress=end\n", dur.Microseconds())
		return os.WriteFile(out, mp3Frames(dur), 0o644)
	}
	return fmt.Errorf("unexpected tool %s", c.Path)
}

// download plays yt-dlp transferring one format: it never merges, fixes
// up or runs FFmpeg, as Keepin's arguments require.
func (f *fakeTools) download(ctx context.Context, js, id, dst string, stdout io.Writer) error {
	f.mu.Lock()
	f.ytFetch++
	f.mu.Unlock()
	var info struct {
		Formats []struct {
			ID  string `json:"format_id"`
			URL string `json:"url"`
		} `json:"formats"`
	}
	if err := json.Unmarshal([]byte(js), &info); err != nil {
		return err
	}
	for _, fm := range info.Formats {
		if fm.ID != id {
			continue
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fm.URL, nil)
		res, err := f.client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		defer out.Close()
		n, err := io.Copy(out, res.Body)
		fmt.Fprintf(stdout, "KEEPIN %d %d NA\n", n, n)
		return err
	}
	return &tool.ExitError{Code: 1}
}

// mp3Frames writes MPEG-1 Layer III frames (44.1 kHz) lasting about d.
func mp3Frames(d time.Duration) []byte {
	n := int(d.Seconds()*44100/1152 + 0.5)
	var buf bytes.Buffer
	for range n {
		f := make([]byte, 417)
		copy(f, []byte{0xff, 0xfb, 0x90, 0x00})
		buf.Write(f)
	}
	return buf.Bytes()
}

// cdnServer serves files with ranges, as a platform's media CDN.
func cdnServer(t *testing.T, files map[string]string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		p, ok := files[filepath.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, p)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// tiktokFixture writes a muxed MP4 (moov at the end, as some CDNs serve)
// and returns the yt-dlp JSON naming it.
func tiktokFixture(t *testing.T) (map[string]string, func(base string) string, time.Duration) {
	t.Helper()
	dir := t.TempDir()
	v := mp4test.Track{Video: true, Timescale: 12800, Samples: 75, Dur: 512, GOP: 25, SampleSize: 300}
	a := mp4test.Track{Timescale: 44100, Samples: 130, Dur: 1024, SampleSize: 200, Mark: 1}
	p := filepath.Join(dir, "clip.mp4")
	if err := mp4test.WriteProgressive(p, true, v, a); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	js := func(base string) string {
		return fmt.Sprintf(`{"_type":"video","id":"7059698374567611694","extractor_key":"TikTok","title":"Klip TikTok",
"webpage_url":"https://www.tiktok.com/@someone/video/7059698374567611694","duration":3,
"formats":[{"format_id":"h264_540p-0","url":"%s/clip.mp4","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac",
"width":576,"height":1024,"filesize":%d,"tbr":800}]}`, base, st.Size())
	}
	return map[string]string{"clip.mp4": p}, js, 3 * time.Second
}

func ytdlpEngine(t *testing.T, ft *fakeTools, cdn *httptest.Server, installed tools) *Engine {
	e := New(portableStorage{})
	e.Downloader = transfer.New(cdn.Client())
	e.Downloader.Chunk = 4096
	e.ProgressEvery = 0
	e.Runner = ft
	e.Tools = installed
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: installed, HTTP: cdn.Client()}
	ft.client = cdn.Client()
	return e
}

const tiktokPage = "https://www.tiktok.com/@someone/video/7059698374567611694"

func TestTikTokThroughYtDlp(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, _ := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true, components.FFmpeg: true})
	lk, err := e.Lookup(context.Background(), tiktokPage+"?lang=id")
	if err != nil {
		t.Fatal(err)
	}
	if lk.Media.Route != ytdlp.Route || lk.Options[0].Class != 576 || ft.ytRuns != 1 {
		t.Fatalf("lookup = %+v %+v", lk.Media, lk.Options)
	}
	dir := t.TempDir()
	for _, id := range []string{"v576-h264-muxed", "a-m4a"} {
		opt, _ := planner.Find(lk.Options, id)
		res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if !res.MP4.FastStart || (id == "a-m4a") != (res.MP4.Video() == nil) || filepath.Ext(res.Path) != opt.Container.Ext() {
			t.Errorf("%s: %+v at %s", id, res.MP4, res.Path)
		}
		if d := res.Duration; d < 2900*time.Millisecond || d > 3100*time.Millisecond {
			t.Errorf("%s lasts %v", id, d)
		}
	}
	if ft.ffRuns != 0 {
		t.Errorf("FFmpeg ran %d times for MP4 and M4A", ft.ffRuns)
	}
	// TikTok's media are transferred by yt-dlp, one format per run.
	if ft.ytFetch != 2 {
		t.Errorf("yt-dlp transfers = %d, want 2", ft.ytFetch)
	}
}

func TestMP3NeedsFFmpegBeforeAnyDownload(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, hits := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true})
	lk, err := e.Lookup(context.Background(), tiktokPage)
	if err != nil {
		t.Fatal(err)
	}
	opt, ok := planner.Find(lk.Options, "a-mp3")
	if !ok || opt.Tool != "ffmpeg" {
		t.Fatalf("MP3 option = %+v", opt)
	}
	before := hits.Load()
	_, err = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
	if apperr.ToolOf(err) != "ffmpeg" {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != before {
		t.Error("media moved for a conversion that could not run")
	}
}

func TestMP3FeedsFFmpegAudioOnly(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, _ := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true, components.FFmpeg: true})
	lk, err := e.Lookup(context.Background(), tiktokPage)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Find(lk.Options, "a-mp3")
	var stages []Stage
	dir := t.TempDir()
	res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, func(p Progress) {
		if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
			stages = append(stages, p.Stage)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(res.Path) != ".mp3" || res.MP3 == nil || res.MP3.Frames == 0 {
		t.Fatalf("result = %+v", res)
	}
	if ft.ffRuns != 1 || ft.ffSawVideo || ft.ffInputKind != "mp4" {
		t.Errorf("FFmpeg runs=%d saw video=%v input=%s", ft.ffRuns, ft.ffSawVideo, ft.ffInputKind)
	}
	args := strings.Join(ft.ffArgs[0], " ")
	for _, want := range []string{"-vn", "-map 0:a:0", "-c:a libmp3lame", "-n ", "-nostdin"} {
		if !strings.Contains(args, want) {
			t.Errorf("FFmpeg args lack %q: %s", want, args)
		}
	}
	if !slices.Contains(stages, StageConverting) {
		t.Errorf("stages %v", stages)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("folder holds %d entries", len(entries))
	}
}

func TestOneConversionAtATime(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, _ := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}, ffHold: make(chan struct{})}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true, components.FFmpeg: true})
	lk, _ := e.Lookup(context.Background(), tiktokPage)
	opt, _ := planner.Find(lk.Options, "a-mp3")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
		}()
	}
	for deadline := time.Now().Add(5 * time.Second); ft.running.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	close(ft.ffHold)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || ft.maxRunning != 1 || ft.ffRuns != 2 {
		t.Fatalf("errs %v, at once %d, runs %d", errs, ft.maxRunning, ft.ffRuns)
	}
}

func TestCancelEndsConversion(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, _ := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}, ffHold: make(chan struct{})}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true, components.FFmpeg: true})
	lk, _ := e.Lookup(context.Background(), tiktokPage)
	opt, _ := planner.Find(lk.Options, "a-mp3")
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	done := make(chan error)
	go func() {
		_, err := e.Run(ctx, Job{Media: lk.Media, Option: opt, Dir: dir}, nil)
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); ft.running.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("the conversion never started: %v", <-done)
		}
	}
	cancel()
	if err := <-done; apperr.CodeOf(err) != apperr.Canceled {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("left %d entries", len(entries))
	}
}

// The native YouTube route runs no tool; age/login restrictions try no other
// route; bot verification and technical incompatibilities fall back to yt-dlp
// (PRD U09, 6.1).
func TestYouTubeRoutes(t *testing.T) {
	f := newFake(t)
	ft := &fakeTools{ytdlp: map[string]string{}}
	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true, components.Deno: true, components.FFmpeg: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); err != nil {
		t.Fatal(err)
	}
	if ft.ytRuns != 0 {
		t.Errorf("the native route ran yt-dlp %d times", ft.ytRuns)
	}
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm your age"
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); !apperr.Is(err, apperr.Restricted) || ft.ytRuns != 0 {
		t.Errorf("restricted refusal: %v, yt-dlp runs %d", err, ft.ytRuns)
	}
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.RefusalOf(err) != apperr.VerifyHuman || ft.ytRuns != 1 {
		t.Errorf("bot verification: %v, yt-dlp runs %d", err, ft.ytRuns)
	}
	f.status, f.reason, f.noFormats = "OK", "", true
	page := "https://www.youtube.com/watch?v=" + videoID
	ft.ytdlp[page] = `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","duration":4,"formats":[]}`
	_, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if ft.ytRuns != 2 {
		t.Fatalf("fallback: yt-dlp runs %d (%v)", ft.ytRuns, err)
	}
	// Without yt-dlp, the fallback asks for it.
	e.YtDlp.Tools = tools{}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.ToolOf(err) != "yt-dlp" {
		t.Errorf("fallback without yt-dlp: %v", err)
	}
}
