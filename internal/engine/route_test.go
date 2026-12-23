package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// A video read over IPv6 goes on after the device moved to a network
// without it: the pinned address cannot be dialed, over another family the
// server refuses the URL, and one lookup renews it for both tracks.
func TestPinnedMediaIsRenewedOnAnotherNetwork(t *testing.T) {
	f := newFake(t)
	cdn := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("old") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.serve(w, r)
	}))
	defer cdn.Close()
	page := "https://www.youtube.com/watch?v=" + videoID
	ft := &fakeTools{ytdlp: map[string]string{page: fmt.Sprintf(`{"_type":"video","id":"%s","webpage_url":"%s","duration":4,"formats":[
{"format_id":"137","url":"%[3]s/videoplayback/137","protocol":"https","ext":"mp4","vcodec":"avc1.640028","acodec":"none","width":1920,"height":1080,"filesize":%[4]d},
{"format_id":"140","url":"%[3]s/videoplayback/140","protocol":"https","ext":"m4a","vcodec":"none","acodec":"mp4a.40.2","audio_channels":2,"filesize":%[5]d}]}`,
		videoID, page, cdn.URL, len(f.files["137"]), len(f.files["140"]))}}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true})
	m, err := newEngine(f).YouTube.Fetch(context.Background(), videoID)
	if err != nil {
		t.Fatal(err)
	}
	m.Route, m.PageURL = ytdlp.Route, page
	for i := range m.Streams {
		s := &m.Streams[i]
		s.URL, s.DialNetwork, s.Identity = cdn.URL+"/videoplayback/"+s.ID+"?old=1", "tcp6", ""
	}
	opt, _ := planner.Choose(planner.Options(m), planner.Auto)
	if len(opt.Streams) != 2 {
		t.Fatalf("option of %d streams, want a video and its sound", len(opt.Streams))
	}
	renewals := 0
	job := Job{Media: m, Option: opt, Dir: t.TempDir(), Key: NewKey(), Renewed: func(*platform.Media) { renewals++ }}
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatalf("on a network without IPv6: %v", err)
	}
	if ft.ytRuns != 1 || renewals != 1 {
		t.Fatalf("%d yt-dlp runs and %d renewals told, want 1 for both tracks", ft.ytRuns, renewals)
	}
}

// Truly offline, a pinned download stays offline and asks nothing.
func TestPinnedMediaOffline(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	for i := range opt.Streams {
		opt.Streams[i].DialNetwork = "tcp6"
	}
	before := f.players.Load()
	f.srv.Close()
	_, err = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir(), Key: NewKey()}, nil)
	if !apperr.Is(err, apperr.Offline) || f.players.Load() != before {
		t.Fatalf("err = %v", err)
	}
}

// After the bot check, a fallback that lacks only a JavaScript runtime asks
// for it instead of telling the refusal.
func TestDenoIsAskedForAfterTheBotCheck(t *testing.T) {
	f := newFake(t)
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
	page := "https://www.youtube.com/watch?v=" + videoID
	ft := &fakeTools{ytdlp: map[string]string{page: `{"_type":"video","id":"` + videoID + `","webpage_url":"` + page + `","duration":4,"formats":[` +
		`{"format_id":"18","url":"https://rr1.googlevideo.com/18","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize":100000}]}`},
		ytWarn: "WARNING: [youtube] No supported JavaScript runtime could be found.\n"}
	e := newEngine(f)
	e.Runner, e.Tools = ft, tools{components.YtDlp: true}
	e.YtDlp = &ytdlp.Client{Runner: ft, Tools: e.Tools.(tools)}
	if _, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID); apperr.ToolOf(err) != "deno" {
		t.Fatalf("err = %v, want Deno asked for", err)
	}
}

// Bytes saved before yt-dlp's streams named their version still count. A
// version that differs does not.
func TestResumeWithoutASavedIdentity(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "src0.mp4"), make([]byte, 60), 0o600); err != nil {
		t.Fatal(err)
	}
	job := Job{Option: planner.Option{ID: "o", Streams: []platform.Stream{{ID: "18", Container: "mp4", Size: 100, Identity: "17"}}}}
	for saved, want := range map[string]apperr.Code{"": "", "17": "", "16": apperr.RestartNeeded} {
		got, err := resumeTracks(job, work, &Checkpoint{OptionID: "o", Tracks: []Track{{File: "src0.mp4", Identity: saved, Size: 100, Stored: 50}}})
		if apperr.CodeOf(err) != want {
			t.Errorf("saved %q: %v", saved, err)
		} else if err == nil && (got[0].Stored != 50 || got[0].Identity != "17") {
			t.Errorf("saved %q: %+v", saved, got[0])
		}
	}
}
