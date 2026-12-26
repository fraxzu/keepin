package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/transfer"
)

// goOn runs job again with what the fallback read, as the queue does.
func goOn(t *testing.T, e *Engine, job Job, err error) error {
	t.Helper()
	var other *Rerouted
	if !errors.As(err, &other) || !apperr.Is(err, apperr.RestartNeeded) {
		t.Fatalf("err = %v, want the fallback's media", err)
	}
	opt, ok := planner.FindAgain(planner.Options(other.Media), job.Option.ID)
	if !ok {
		t.Fatal("the quality is gone")
	}
	job.Media, job.Option = other.Media, opt
	_, err = e.Run(context.Background(), job, nil)
	return err
}

// The video was read, and as it downloads the media server refuses the URLs
// or YouTube asks the native route to verify a human: the fallback is asked
// once.
func TestRefusedDownloadFallsBackOnce(t *testing.T) {
	const page = "https://www.youtube.com/watch?v=" + videoID
	setup := func(t *testing.T, formats string) (*Engine, *fakeYouTube, *fakeTools, Job) {
		f := newFake(t)
		cdn := httptest.NewTLSServer(http.HandlerFunc(f.serve))
		t.Cleanup(cdn.Close)
		client := &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if strings.HasSuffix(addr, ".googlevideo.com:443") {
					addr = cdn.Listener.Addr().String()
				}
				return new(net.Dialer).DialContext(ctx, network, addr)
			}}}
		t.Cleanup(client.CloseIdleConnections)
		ft := &fakeTools{ytdlp: map[string]string{page: fmt.Sprintf(`{"_type":"video","id":"%s","webpage_url":"%s","duration":4,"formats":[%s]}`,
			videoID, page, strings.NewReplacer("SIZE137", fmt.Sprint(len(f.files["137"])), "SIZE140", fmt.Sprint(len(f.files["140"]))).Replace(formats))},
			client: client}
		e := newEngine(f)
		e.Downloader = transfer.New(client)
		e.MaxChunk = 4096 // several ranges per track
		e.Runner, e.Tools = ft, tools{components.YtDlp: true}
		e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools), HTTP: client}
		lk, err := e.Lookup(context.Background(), page)
		if err != nil {
			t.Fatal(err)
		}
		opt, _ := planner.Choose(lk.Options, planner.Auto)
		if len(opt.Streams) != 2 || ft.ytRuns != 0 {
			t.Fatalf("%d streams, %d yt-dlp runs", len(opt.Streams), ft.ytRuns)
		}
		f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
		f.refuse403.Store(1)
		return e, f, ft, Job{Media: lk.Media, Option: opt, Dir: t.TempDir(), Key: NewKey()}
	}
	const video = `{"format_id":"137","url":"https://rr1.googlevideo.com/videoplayback/137?lmt=1700000000137","protocol":"https","ext":"mp4","vcodec":"avc1.640028","acodec":"none","width":1920,"height":1080,"filesize":SIZE137},`
	const sound = `{"format_id":"140","url":"https://rr1.googlevideo.com/videoplayback/140?lmt=%s","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","audio_channels":2,"filesize":SIZE140}`

	formats := video + fmt.Sprintf(sound, "1700000000140")

	t.Run("bot check", func(t *testing.T) {
		e, f, ft, job := setup(t, formats)
		before := f.players.Load()
		_, err := e.Run(context.Background(), job, nil)
		if err := goOn(t, e, job, err); err != nil {
			t.Fatal(err)
		}
		if ft.ytRuns != 1 || f.players.Load()-before != 1 {
			t.Errorf("%d yt-dlp runs, %d player requests, want 1 and 1", ft.ytRuns, f.players.Load()-before)
		}
	})
	t.Run("fallback refused too", func(t *testing.T) {
		e, f, _, job := setup(t, formats)
		e.YtDlp.Runner = &botRunner{stderr: "ERROR: [youtube] x: Sign in to confirm you're not a bot\n", code: 1}
		before := f.players.Load()
		if _, err := e.Run(context.Background(), job, nil); apperr.RefusalOf(err) != apperr.VerifyHuman {
			t.Fatalf("err = %v", err)
		}
		if n := f.players.Load() - before; n != 1 {
			t.Errorf("%d player requests, want 1", n)
		}
	})
	t.Run("media server", func(t *testing.T) {
		e, f, ft, job := setup(t, formats)
		f.status, f.reason = "OK", ""
		f.refuse403.Store(2) // the URL and its renewal
		_, err := e.Run(context.Background(), job, nil)
		if err := goOn(t, e, job, err); err != nil || ft.ytRuns != 1 {
			t.Fatalf("going on: %v, %d yt-dlp runs", err, ft.ytRuns)
		}
	})
	// What the native route saved counts where the streams are the same;
	// another version of one is the user's to decide on.
	for name, want := range map[string]apperr.Code{"1700000000140": "", "1800000000140": apperr.RestartNeeded} {
		t.Run("part way "+name, func(t *testing.T) {
			e, f, _, job := setup(t, video+fmt.Sprintf(sound, name))
			f.status, f.reason = "OK", ""
			f.refuse403.Store(0)
			cp := stopAfter(t, e, job)
			job.Resume = &cp
			if cp.Tracks[1].Stored == int64(len(f.files["140"])) {
				t.Fatal("the sound was complete already")
			}
			f.refuse403.Store(2)
			_, err := e.Run(context.Background(), job, nil)
			got := f.ranged.Load()
			if err := goOn(t, e, job, err); apperr.CodeOf(err) != want {
				t.Fatalf("going on: %v, want %q", err, want)
			}
			left := int64(len(f.files["137"])+len(f.files["140"])) - cp.Tracks[0].Stored - cp.Tracks[1].Stored
			if want == "" && f.ranged.Load()-got > left {
				t.Errorf("%d bytes got again, %d were left", f.ranged.Load()-got, left)
			}
		})
	}
	// The fallback's own streams refused: that is final.
	t.Run("only once", func(t *testing.T) {
		e, f, ft, job := setup(t, formats)
		f.status, f.reason = "OK", ""
		f.refuse403.Store(100)
		_, err := e.Run(context.Background(), job, nil)
		if ft.ytRuns != 1 {
			t.Fatalf("%d yt-dlp runs, want 1", ft.ytRuns)
		}
		var other *Rerouted
		if err := goOn(t, e, job, err); !apperr.Is(err, apperr.SourceRefused) || errors.As(err, &other) {
			t.Fatalf("err = %v, want the refusal", err)
		}
	})
	t.Run("fallback fails", func(t *testing.T) {
		e, f, _, job := setup(t, formats)
		f.status, f.reason = "OK", ""
		f.refuse403.Store(100)
		e.YtDlp.Runner = &botRunner{stderr: "ERROR: [youtube] x: timed out\n", code: 1}
		if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.SourceRefused) || apperr.RefusalOf(err) != 0 {
			t.Fatalf("err = %v, want the media server's refusal", err)
		}
	})
}

// yt-dlp asks the client that was refused as well: where another one gives
// the quality too, its streams are taken.
func TestRefusedClientIsLeftOut(t *testing.T) {
	const files = "https://rr1.googlevideo.com/videoplayback?c="
	h264, av1, aac := "avc1.640028", "av01.0.08M.08", "mp4a.40.2"
	video := func(id, codec string, h int) platform.Stream {
		return platform.Stream{ID: id, URL: files + "VISIONOS", Container: "mp4", VideoCodec: codec, Width: h * 16 / 9, Height: h, Size: 1 << 20}
	}
	sound := platform.Stream{ID: "140", URL: files + "VISIONOS", Container: "mp4", AudioCodec: aac, Size: 1 << 18}
	list := platform.Stream{ID: "301", URL: "https://manifest.googlevideo.com/x", Container: "mp4", VideoCodec: h264, AudioCodec: aac,
		Width: 1920, Height: 1080, Playlist: &platform.Playlist{Size: 1 << 20}}
	small := platform.Stream{ID: "18", URL: files + "MWEB", Container: "mp4", VideoCodec: h264, AudioCodec: aac, Width: 640, Height: 360, Size: 1 << 18}
	silent := list
	silent.AudioCodec = ""
	all := []platform.Stream{video("401", av1, 2160), video("137", h264, 1080), sound, list, small}
	for _, c := range []struct {
		name    string
		streams []platform.Stream
		class   int // 0: sound
		want    string
	}{
		{"playlist", all, 1080, "301"},
		{"other client's file", all, 360, "18"},
		{"only the refused one has it", all, 2160, "401"},
		{"the others have no sound", []platform.Stream{video("137", h264, 1080), sound, silent}, 1080, "137"},
		{"sound", all, 0, "140"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := &platform.Media{Platform: "youtube", ID: videoID, Streams: c.streams}
			n := len(c.streams)
			i := slices.IndexFunc(planner.Options(m), func(o planner.Option) bool {
				return o.Class == c.class && (o.Kind == planner.Video) == (c.class > 0)
			})
			opt := planner.Options(m)[i]
			got, ok := planner.FindAgain(planner.Options(withoutRefused(m, opt)), opt.ID)
			if !ok || got.Streams[0].ID != c.want || got.NoAudio {
				t.Errorf("takes %+v, want %s", got, c.want)
			}
			if len(m.Streams) != n || m.Streams[0].ID != c.streams[0].ID {
				t.Error("the reading was changed")
			}
		})
	}
}
