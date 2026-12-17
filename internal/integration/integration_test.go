// Package integration holds Keepin's tests against the real world: the
// components installed from their real publishers, FFmpeg's MP3 encoder,
// and public sample posts of each platform read through yt-dlp. They need
// the network and run only when KEEPIN_INTEGRATION_DIR names a folder
// that keeps the installed components between runs:
//
//	KEEPIN_INTEGRATION_DIR=C:\tmp\keepin-it go test -v -count=1 ./internal/integration
//
// Downloaded media go to the test's temporary folder and are deleted
// after the test; nothing is committed.
package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostexec"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
	"keepin.my.id/desktop/internal/transfer"
)

type decisions struct {
	mu sync.Mutex
	m  map[components.Name][2]string
}

func (d *decisions) Decision(n components.Name) (components.Decision, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return components.Decision(d.m[n][0]), d.m[n][1]
}

func (d *decisions) SetDecision(n components.Name, dec components.Decision, pub string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.m == nil {
		d.m = map[components.Name][2]string{}
	}
	d.m[n] = [2]string{string(dec), pub}
	return nil
}

func dataDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("KEEPIN_INTEGRATION_DIR")
	if dir == "" {
		t.Skip("KEEPIN_INTEGRATION_DIR is not set")
	}
	return dir
}

// installed returns a manager with every component installed from its
// real publisher, installing what is missing.
func installed(t *testing.T, names ...components.Name) *components.Manager {
	t.Helper()
	m, err := components.New(components.Config{Dir: dataDir(t), Runner: hostexec.Runner{}, Decisions: &decisions{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if s := m.Status(n); s.Phase == components.Ready && !s.UpdateAvailable() {
			continue
		}
		start := time.Now()
		if err := m.Install(n); err != nil {
			t.Fatal(err)
		}
		var s components.Status
		for {
			s = m.Status(n)
			if s.Phase != components.Fetching && s.Phase != components.Checking {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if s.Phase != components.Ready {
			t.Fatalf("%s: %v %v", n, s, s.Err)
		}
		t.Logf("installed %s %s from %s in %v: package %d B, installed %d B in %d files",
			n, s.Installed.Version, s.Release.Publisher, time.Since(start).Round(time.Millisecond), s.Release.Size, s.Installed.Size, len(s.Installed.Files))
	}
	return m
}

// TestRealComponents installs yt-dlp, FFmpeg and Deno from their
// publishers: the official checksum lists, yt-dlp's signature, the exact
// sizes and hashes, the kept files and each executable's own report of
// its version (and FFmpeg's libmp3lame).
func TestRealComponents(t *testing.T) {
	m := installed(t, components.YtDlp, components.FFmpeg, components.Deno)
	for _, s := range m.All() {
		var files []string
		for f := range s.Installed.Files {
			files = append(files, f)
		}
		sort.Strings(files)
		t.Logf("%s %s: %s", s.Name, s.Installed.Version, strings.Join(files, " "))
		l, err := m.Acquire(s.Name)
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		l.Release()
	}
	ff := m.Status(components.FFmpeg)
	if len(ff.Installed.Files) != 9 || ff.Installed.Files["LICENSE.txt"] == "" {
		t.Errorf("FFmpeg keeps %v", ff.Installed.Files)
	}
}

// TestRealMP3 converts real AAC audio, separated natively from a real
// H.264 and AAC file, to MP3 with the real FFmpeg build, and decodes the
// result with it (the owner asked for libmp3lame to be proven).
func TestRealMP3(t *testing.T) {
	m := installed(t, components.FFmpeg)
	dir := t.TempDir()
	fixtures := filepath.Join("..", "media", "mp4mux", "testdata")
	src := filepath.Join(dir, "src.mp4")
	if _, err := mp4mux.Mux(context.Background(), []string{filepath.Join(fixtures, "one-b2.mp4"), filepath.Join(fixtures, "one-b2.m4a")}, src,
		mp4mux.Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(src)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, src) }))
	defer srv.Close()
	e := engine.New(hostfs.Local{})
	e.Tools, e.Runner = m, hostexec.Runner{}
	e.Downloader = transfer.New(srv.Client())
	media := &platform.Media{Platform: "tiktok", ID: "tone", Title: "Nada uji", Duration: time.Second, Route: ytdlp.Route,
		Streams: []platform.Stream{{ID: "s", Container: "mp4", VideoCodec: "avc1", AudioCodec: "mp4a.40.2", Width: 160, Height: 90, Size: st.Size(), URL: srv.URL + "/src.mp4"}}}
	opt, ok := planner.Find(planner.Options(media), "a-mp3")
	if !ok {
		t.Fatal("no MP3 option")
	}
	res, err := e.Run(context.Background(), engine.Job{Media: media, Option: opt, Dir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.MP3.SampleRate != 48000 || res.MP3.Frames == 0 || res.Duration < 900*time.Millisecond {
		t.Fatalf("mp3 = %+v", res.MP3)
	}
	lease, _ := m.Acquire(components.FFmpeg)
	defer lease.Release()
	out, err := run(lease.Exe, "-hide_banner", "-i", res.Path, "-f", "null", "-")
	if err != nil || !strings.Contains(out, "Audio: mp3") || strings.Contains(out, "Video:") {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	t.Logf("MP3: %d frames, %d Hz, %d ch, %v, %d B; FFmpeg decodes it as %q", res.MP3.Frames, res.MP3.SampleRate, res.MP3.Channels, res.Duration, res.Size, line(out, "Audio: mp3"))
}

func run(exe string, args ...string) (string, error) {
	var out tool.Limited
	out.Max = 1 << 20
	err := hostexec.Runner{}.Run(context.Background(), tool.Command{Path: exe, Args: args, Stdout: &out, Stderr: &out})
	return string(out.Bytes()), err
}

func line(s, sub string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// sample is one public post from yt-dlp's own extractor tests (owner's
// decision), with what Keepin should make of it.
type sample struct {
	platform, url string
	// want is the code expected when the post cannot be saved; "" when
	// it should be saved.
	want apperr.Code
}

var samples = []sample{
	{"TikTok", "https://www.tiktok.com/@patroxofficial/video/6742501081818877190", ""},
	{"TikTok", "https://www.tiktok.com/@pokemonlife22/video/7059698374567611694", ""},
	{"Instagram", "https://www.instagram.com/reel/CDUMkliABpa/", ""},
	{"Instagram", "https://www.instagram.com/reel/Chunk8-jurw/", ""},
	{"Instagram", "https://www.instagram.com/p/BQ0eAlwhDrw/", apperr.Unsupported}, // several videos
	{"Facebook", "https://www.facebook.com/cnn/videos/10155529876156509/", ""},
	{"Facebook", "https://www.facebook.com/watch/?v=647537299265662", ""},
	{"X", "https://twitter.com/captainamerica/status/719944021058060289", ""},
	{"X", "https://twitter.com/freethenipple/status/643211948184596480", apperr.Unavailable}, // no video
}

// platformCodes are refusals and absences that belong to the platform,
// not to Keepin (reported apart, PRD 2).
var platformCodes = map[apperr.Code]bool{apperr.SourceRefused: true, apperr.Restricted: true, apperr.Unavailable: true,
	apperr.RateLimited: true, apperr.Offline: true}

// TestRealPlatforms reads each sample through the real yt-dlp, fetches its
// thumbnail, saves the default video, its M4A and its MP3, decodes every
// result with FFmpeg, and cancels one transfer midway.
func TestRealPlatforms(t *testing.T) {
	m := installed(t, components.YtDlp, components.FFmpeg)
	e := engine.New(hostfs.Local{})
	e.Tools, e.Runner = m, hostexec.Runner{}
	e.YtDlp = &ytdlp.Client{Runner: hostexec.Runner{}, Tools: m, HTTP: e.HTTP, CacheDir: filepath.Join(dataDir(t), "cache")}
	ff, _ := m.Acquire(components.FFmpeg)
	defer ff.Release()
	dir := t.TempDir()
	for _, s := range samples {
		t.Run(s.platform+" "+s.url[strings.LastIndex(strings.TrimSuffix(s.url, "/"), "/")+1:], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			start := time.Now()
			lk, err := e.Lookup(ctx, s.url)
			if err != nil {
				code := apperr.CodeOf(err)
				switch {
				case code == s.want:
					t.Logf("as expected: %v", err)
				case platformCodes[code]:
					t.Logf("PLATFORM (not Keepin): %v", err)
				default:
					t.Errorf("KEEPIN: %v", err)
				}
				return
			}
			if s.want != "" {
				t.Errorf("expected %s, got media", s.want)
			}
			var names []string
			for _, o := range lk.Options {
				names = append(names, fmt.Sprintf("%s(%dx%d %s/%s %dB%s)", o.ID, o.Width, o.Height, planner.CodecName(o.VideoCodec), planner.CodecName(o.AudioCodec), o.Size, map[bool]string{true: " silent"}[o.NoAudio]))
			}
			t.Logf("lookup %v: %q, %v, %d thumbnails; options %s", time.Since(start).Round(time.Millisecond), lk.Media.Title, lk.Media.Duration, len(lk.Media.Thumbnails), strings.Join(names, ", "))
			if img, err := e.Thumbnail(ctx, lk.Media); err != nil {
				t.Logf("thumbnail: %v", err)
			} else {
				t.Logf("thumbnail %d B", len(img))
			}
			for _, pick := range []string{"video", "a-m4a", "a-mp3"} {
				var opt planner.Option
				var ok bool
				if pick == "video" {
					opt, err = planner.Choose(lk.Options, planner.Up1080)
					ok = err == nil
				} else {
					opt, ok = planner.Find(lk.Options, pick)
				}
				if !ok {
					t.Logf("%s: not offered", pick)
					continue
				}
				t0 := time.Now()
				res, err := e.Run(ctx, engine.Job{Media: lk.Media, Option: opt, Dir: dir, AllowNoAudio: true}, nil)
				if err != nil {
					if platformCodes[apperr.CodeOf(err)] {
						t.Logf("%s: PLATFORM (not Keepin): %v", opt.ID, err)
					} else {
						t.Errorf("%s: KEEPIN: %v", opt.ID, err)
					}
					continue
				}
				out, derr := run(ff.Exe, "-hide_banner", "-v", "error", "-i", res.Path, "-f", "null", "-")
				if derr != nil {
					t.Errorf("%s: the result does not decode: %v %s", opt.ID, derr, out)
				}
				t.Logf("%s: %s %d B in %v, lasts %v, decodes cleanly=%v", opt.ID, filepath.Ext(res.Path), res.Size, time.Since(t0).Round(time.Millisecond), res.Duration.Round(time.Millisecond), derr == nil && out == "")
				os.Remove(res.Path)
			}
		})
	}
	// Cancel a transfer midway: nothing stays, and no tool keeps running.
	t.Run("cancel", func(t *testing.T) {
		lk, err := e.Lookup(context.Background(), "https://www.facebook.com/watch/?v=647537299265662")
		if err != nil {
			t.Skipf("lookup: %v", err)
		}
		opt, err := planner.Choose(lk.Options, planner.Up1080)
		if err != nil {
			t.Skip(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cdir := t.TempDir()
		var at int64
		_, err = e.Run(ctx, engine.Job{Media: lk.Media, Option: opt, Dir: cdir}, func(p engine.Progress) {
			if p.Stage == engine.StageDownloading && p.Done > 0 && at == 0 {
				at = p.Done
				cancel()
			}
		})
		t.Logf("canceled at %d of %d B: %v", at, opt.Size, err)
		if !errors.Is(err, context.Canceled) && apperr.CodeOf(err) != apperr.Canceled {
			t.Errorf("cancel: %v", err)
		}
		if entries, _ := os.ReadDir(cdir); len(entries) != 0 {
			t.Errorf("cancel left %d entries", len(entries))
		}
	})
}
