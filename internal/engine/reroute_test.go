package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/transfer"
)

// The video was read, and as its download starts the media server refuses
// the URLs and YouTube asks the native route to verify a human. The
// fallback renews them: a stream that is the same goes on in place, and
// others end the run with what the job needs to go on.
func TestBotCheckAtARenewalFallsBack(t *testing.T) {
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

	t.Run("same streams", func(t *testing.T) {
		e, f, ft, job := setup(t, video+fmt.Sprintf(sound, "1700000000140"))
		before := f.players.Load()
		if _, err := e.Run(context.Background(), job, nil); err != nil {
			t.Fatal(err)
		}
		if ft.ytRuns != 1 || f.players.Load()-before != 1 {
			t.Errorf("%d yt-dlp runs, %d player requests, want 1 and 1", ft.ytRuns, f.players.Load()-before)
		}
	})
	t.Run("other streams", func(t *testing.T) {
		e, _, ft, job := setup(t, video+fmt.Sprintf(sound, "1800000000140"))
		_, err := e.Run(context.Background(), job, nil)
		var other *Rerouted
		if !errors.As(err, &other) || !apperr.Is(err, apperr.RestartNeeded) || ft.ytRuns != 1 {
			t.Fatalf("err = %v after %d yt-dlp runs", err, ft.ytRuns)
		}
		// The job goes on with what was read, and asks nothing more.
		opt, ok := planner.FindAgain(planner.Options(other.Media), job.Option.ID)
		if !ok {
			t.Fatal("the quality is gone")
		}
		job.Media, job.Option = other.Media, opt
		if _, err := e.Run(context.Background(), job, nil); err != nil || ft.ytRuns != 1 {
			t.Fatalf("going on: %v, %d yt-dlp runs", err, ft.ytRuns)
		}
	})
	t.Run("fallback refused too", func(t *testing.T) {
		e, f, _, job := setup(t, video+fmt.Sprintf(sound, "1700000000140"))
		e.YtDlp.Runner = &botRunner{stderr: "ERROR: [youtube] x: Sign in to confirm you're not a bot\n", code: 1}
		before := f.players.Load()
		if _, err := e.Run(context.Background(), job, nil); apperr.RefusalOf(err) != apperr.VerifyHuman {
			t.Fatalf("err = %v", err)
		}
		if n := f.players.Load() - before; n != 1 {
			t.Errorf("%d player requests, want 1", n)
		}
	})
	// The media server's own refusal is not the bot check: it stops.
	t.Run("only the media refused", func(t *testing.T) {
		e, f, ft, job := setup(t, video+fmt.Sprintf(sound, "1700000000140"))
		f.status, f.reason = "OK", ""
		f.refuse403.Store(100)
		if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.SourceRefused) || ft.ytRuns != 0 {
			t.Fatalf("err = %v, %d yt-dlp runs", err, ft.ytRuns)
		}
	})
}
