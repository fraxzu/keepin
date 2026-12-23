package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/tool"
)

const (
	ytID   = "dQw4w9WgXcQ"
	ytPage = "https://www.youtube.com/watch?v=" + ytID
	ytJSON = `{"_type":"video","id":"` + ytID + `","title":"secret-title","webpage_url":"` + ytPage + `","duration":10,"formats":[
 {"format_id":"18","url":"https://rr.googlevideo.com/v","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":1000}]}`
	botCheck = "ERROR: [youtube] " + ytID + ": Sign in to confirm you're not a bot. See https://example.invalid/secret\n"
	noAnswer = "ERROR: [youtube] " + ytID + ": Unable to download webpage: timed out\n"
	noJS     = "WARNING: [youtube] No supported JavaScript runtime could be found\n"
)

// refused is a lookup whose native route met the bot check, as when the
// engine turns to the fallback.
func refused(t *testing.T) (context.Context, *youtube.Diagnostics) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			fmt.Fprint(w, `{"responseContext":{"visitorData":"secret-visitor"}}`)
			return
		}
		fmt.Fprint(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"not a bot"}}`)
	}))
	t.Cleanup(srv.Close)
	yt := youtube.New()
	yt.BaseURL, yt.HTTP = srv.URL, srv.Client()
	ctx, d := youtube.WithDiagnostics(context.Background())
	if _, err := yt.Fetch(ctx, ytID); apperr.RefusalOf(err) != apperr.VerifyHuman {
		t.Fatalf("native route: %v, want the bot check", err)
	}
	return ctx, d
}

// stepsOf returns the lines after the native route's part of the report.
func stepsOf(t *testing.T, d *youtube.Diagnostics) string {
	t.Helper()
	_, steps, ok := strings.Cut(d.String(), "YouTube · LOGIN_REQUIRED")
	if !ok {
		t.Fatalf("report = %q", d)
	}
	return strings.TrimPrefix(steps, "\n")
}

type run struct{ out, err string }

// inTurn answers each run with the next of runs; one without output fails.
func inTurn(t *testing.T, runs ...run) *seqRunner {
	n := 0
	return &seqRunner{fn: func(c tool.Command) error {
		if n++; n > len(runs) {
			t.Errorf("run %d, want %d at most", n, len(runs))
			return &tool.ExitError{Code: 1}
		}
		fmt.Fprint(c.Stdout, runs[n-1].out)
		fmt.Fprint(c.Stderr, runs[n-1].err)
		if runs[n-1].out == "" {
			return &tool.ExitError{Code: 1}
		}
		return nil
	}}
}

func TestFetchNotesTheFallbackSteps(t *testing.T) {
	minted := func(context.Context, string) (POTResult, error) {
		return POTResult{VisitorData: "secret-visitor", StreamingPOT: "secret-gvs", PlayerPOT: "secret-player"}, nil
	}
	failed := func(context.Context, string) (POTResult, error) {
		return POTResult{}, errors.New("secret-script at https://example.invalid/" + ytID)
	}
	for _, c := range []struct {
		name     string
		pot      func(context.Context, string) (POTResult, error)
		families bool
		js       bool
		runs     []run
		want     []string
		code     apperr.Code
	}{
		{"refused, then IPv4 answers", minted, true, true, []run{{err: botCheck}, {out: ytJSON}},
			[]string{"BotGuard · berhasil", "yt-dlp · diminta verifikasi", "yt-dlp IPv4 · berhasil"}, ""},
		{"no family answers", minted, true, true, []run{{err: botCheck}, {err: noAnswer}, {err: botCheck}},
			[]string{"BotGuard · berhasil", "yt-dlp · diminta verifikasi", "yt-dlp IPv4 · tidak tersambung", "yt-dlp IPv6 · diminta verifikasi"}, apperr.SourceRefused},
		{"BotGuard fails, yt-dlp still runs", failed, true, true, []run{{out: ytJSON}},
			[]string{"BotGuard · gagal", "yt-dlp · berhasil"}, ""},
		{"no BotGuard, one family", nil, false, true, []run{{err: botCheck}},
			[]string{"yt-dlp · diminta verifikasi"}, apperr.SourceRefused},
		// yt-dlp ended well, but its answer is of no use.
		{"unreadable answer", nil, true, true, []run{{out: "secret-output"}},
			[]string{"yt-dlp · gagal"}, apperr.Internal},
		{"no usable format", nil, true, true, []run{{out: `{"id":"` + ytID + `","duration":10,"formats":[]}`}},
			[]string{"yt-dlp · gagal"}, apperr.NoFormat},
		{"Deno is missing", nil, true, false, []run{{out: ytJSON, err: noJS}},
			[]string{"yt-dlp · gagal"}, apperr.ToolRequired},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, d := refused(t)
			cl := client(nil, nil, components.YtDlp)
			cl.Runner, cl.POTProvider, cl.RetryIPFamilies = inTurn(t, c.runs...), c.pot, c.families
			if c.js {
				cl.JSRuntimes = []string{"quickjs:/data/libqjs.so"}
			}
			if _, err := cl.Fetch(ctx, parse(t, ytPage)); apperr.CodeOf(err) != c.code {
				t.Fatalf("err = %v, want code %q", err, c.code)
			}
			if got, want := stepsOf(t, d), strings.Join(c.want, "\n"); got != want {
				t.Errorf("steps:\n%s\nwant:\n%s", got, want)
			}
			for _, private := range []string{"secret", ytID, "http", "127.0.0.1", "googlevideo", "quickjs", "Sign in", "ERROR"} {
				if strings.Contains(d.String(), private) {
					t.Errorf("report contains %q", private)
				}
			}
		})
	}
}

// A lookup the user cancels ends there, with no step for what never ran.
func TestCanceledFallbackSteps(t *testing.T) {
	ctx, d := refused(t)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cl := client(nil, nil, components.YtDlp)
	cl.RetryIPFamilies = true
	cl.Runner = &seqRunner{fn: func(tool.Command) error { cancel(); return context.Canceled }}
	if _, err := cl.Fetch(ctx, parse(t, ytPage)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if got := stepsOf(t, d); got != "yt-dlp · dibatalkan" {
		t.Errorf("canceled run: steps = %q", got)
	}

	ctx, d = refused(t)
	ctx, cancel = context.WithCancel(ctx)
	defer cancel()
	cl.Runner = inTurn(t)
	cl.POTProvider = func(ctx context.Context, _ string) (POTResult, error) { cancel(); return POTResult{}, ctx.Err() }
	if _, err := cl.Fetch(ctx, parse(t, ytPage)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if got := stepsOf(t, d); got != "BotGuard · dibatalkan" {
		t.Errorf("canceled BotGuard: steps = %q", got)
	}
}

// yt-dlp's own time limit is not the user's cancellation.
func TestTimedOutFallbackStep(t *testing.T) {
	ctx, d := refused(t)
	cl := client(nil, nil, components.YtDlp)
	cl.Timeout = time.Millisecond
	cl.Runner = &waitRunner{}
	if _, err := cl.Fetch(ctx, parse(t, ytPage)); !apperr.Is(err, apperr.Offline) {
		t.Fatalf("err = %v", err)
	}
	if got := stepsOf(t, d); got != "yt-dlp · tidak tersambung" {
		t.Errorf("steps = %q", got)
	}
}

// waitRunner runs until its context ends.
type waitRunner struct{}

func (*waitRunner) Run(ctx context.Context, _ tool.Command) error { <-ctx.Done(); return ctx.Err() }

func TestOtherPlatformsNoteNoStep(t *testing.T) {
	for _, page := range []string{
		"https://www.tiktok.com/@someone/video/7059698374567611694",
		"https://www.instagram.com/reel/Cabcdefghij/",
		"https://x.com/a/status/1",
	} {
		ctx, d := refused(t)
		r := &fakeRunner{err: map[string]string{page: "ERROR: [x] HTTP Error 403\n"}, exit: map[string]int{page: 1}}
		cl := client(r, nil, components.YtDlp)
		cl.RetryIPFamilies = true
		cl.POTProvider = func(context.Context, string) (POTResult, error) {
			t.Errorf("%s: BotGuard asked", page)
			return POTResult{}, nil
		}
		if _, err := cl.Fetch(ctx, parse(t, page)); !apperr.Is(err, apperr.SourceRefused) || len(r.calls) != 1 {
			t.Fatalf("%s: err = %v, runs = %d", page, err, len(r.calls))
		}
		if got := stepsOf(t, d); got != "" {
			t.Errorf("%s: steps = %q", page, got)
		}
	}
}
