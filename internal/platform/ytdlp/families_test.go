package ytdlp

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/tool"
)

const noIPv6 = "ERROR: [youtube] " + ytID + ": Unable to download API page: No remote IPv6 addresses available for connect\n"

// On a network without IPv6 the last run always fails as offline. That must
// not hide the refusal: the queue would ask again by itself, without end.
func TestRefusalOutlivesAMissingFamily(t *testing.T) {
	cl := client(nil, nil, components.YtDlp)
	cl.JSRuntimes, cl.RetryIPFamilies = []string{"quickjs:/data/libqjs.so"}, true
	cl.Runner = inTurn(t, run{err: botCheck}, run{err: botCheck}, run{err: noIPv6})
	if _, err := cl.Fetch(context.Background(), parse(t, ytPage)); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Errorf("refused, then no IPv6: %v", err)
	}
	cl.Runner = inTurn(t, run{err: noAnswer}, run{err: botCheck}, run{err: noIPv6})
	if _, err := cl.Fetch(context.Background(), parse(t, ytPage)); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Errorf("offline, refused, no IPv6: %v", err)
	}
	cl.Runner = inTurn(t, run{err: noAnswer}, run{err: noAnswer}, run{err: noIPv6})
	if _, err := cl.Fetch(context.Background(), parse(t, ytPage)); !apperr.Is(err, apperr.Offline) {
		t.Errorf("offline throughout: %v", err)
	}
}

type hanging struct{ runs int }

func (h *hanging) Run(ctx context.Context, _ tool.Command) error {
	h.runs++
	<-ctx.Done()
	return ctx.Err()
}

// The limit is for all runs together: a dead route is not waited for thrice.
func TestTimeoutCoversEveryFamily(t *testing.T) {
	h := &hanging{}
	cl := client(nil, nil, components.YtDlp)
	cl.Runner, cl.RetryIPFamilies, cl.Timeout = h, true, 50*time.Millisecond
	if _, err := cl.Fetch(context.Background(), parse(t, ytPage)); !apperr.Is(err, apperr.Offline) || h.runs != 1 {
		t.Fatalf("%d runs, %v; want one and offline", h.runs, err)
	}
}

// What a run leaves behind when it is ended early goes with its folder.
func TestTemporaryFilesStayInTheRunFolder(t *testing.T) {
	cl := client(nil, nil, components.YtDlp)
	cl.TempRoot = t.TempDir()
	cl.Runner = &seqRunner{fn: func(c tool.Command) error {
		work := filepath.Dir(c.Args[slices.Index(c.Args, "--cache-dir")+1])
		if !slices.Contains(c.Env, "TMPDIR="+work) || !strings.HasPrefix(work, cl.TempRoot) {
			t.Errorf("env = %q, run folder %q", c.Env, work)
		}
		return &tool.ExitError{Code: 1}
	}}
	_, _ = cl.Fetch(context.Background(), parse(t, ytPage))
}

// The native route and yt-dlp name the same version of a stream alike, so a
// download goes on whichever route reads it next.
func TestYouTubeStreamsKeepTheirVersion(t *testing.T) {
	for raw, want := range map[string]string{
		"https://rr1---sn-x.googlevideo.com/videoplayback?itag=137&lmt=1700000000137000&n=x": "1700000000137000",
		"https://rr1---sn-x.googlevideo.com/videoplayback?itag=137":                          "",
		"https://googlevideo.com.example.invalid/videoplayback?lmt=17":                       "",
		"::": "",
	} {
		if got := youtubeIdentity(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	cl := client(nil, nil, components.YtDlp)
	cl.JSRuntimes = []string{"quickjs:/data/libqjs.so"}
	cl.Runner = inTurn(t, run{out: strings.Replace(ytJSON, "googlevideo.com/v", "googlevideo.com/v?lmt=17", 1)})
	m, err := cl.Fetch(context.Background(), parse(t, ytPage))
	if err != nil || m.Streams[0].Identity != "17" {
		t.Fatalf("%+v, %v", m, err)
	}
}
