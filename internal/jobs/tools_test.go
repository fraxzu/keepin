package jobs

import (
	"context"
	"sync"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
)

// missing is a set of components not installed.
type missing struct {
	mu sync.Mutex
	m  map[string]bool
}

func (s *missing) has(tool string) bool  { s.mu.Lock(); defer s.mu.Unlock(); return s.m[tool] }
func (s *missing) installed(tool string) { s.mu.Lock(); delete(s.m, tool); s.mu.Unlock() }

// PRD 4.2's example: the YouTube line runs; the TikTok lines wait for
// yt-dlp, take no transfer slot, and go on once it is installed.
func TestLinesWaitForTheirComponent(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	miss := &missing{m: map[string]bool{"yt-dlp": true}}
	m.Missing = miss.has
	m.AddLines(link.Lines("https://www.tiktok.com/@a/video/1111111111111111111\nhttps://youtu.be/eeeeeeeeee1\nhttps://www.tiktok.com/@b/video/2222222222222222222\nhttps://www.tiktok.com/@c/video/3333333333333333333"), planner.Auto, "D:/out")
	js := waitFor(t, m, "youtube runs, tiktok waits", func(js []Job) bool {
		return js[1].State == Downloading && js[0].State == WaitingTool && js[2].State == WaitingTool && js[3].State == WaitingTool
	})
	for _, j := range []Job{js[0], js[2]} {
		if j.Tool != "yt-dlp" || j.Err != apperr.ToolRequired {
			t.Errorf("waiting job = %+v", j)
		}
	}
	if n := len(f.lookedUp()); n != 1 {
		t.Errorf("%d lookups before yt-dlp", n)
	}
	// Canceling one waiting job leaves the others waiting.
	m.Cancel(js[3].ID)
	f.release <- struct{}{}
	waitFor(t, m, "youtube done", func(js []Job) bool { return js[1].State == Done })
	// A canceled install calls nothing: they keep waiting.
	if js := m.Snapshot(); js[0].State != WaitingTool || js[2].State != WaitingTool {
		t.Fatalf("started by themselves: %+v", js)
	}
	miss.installed("yt-dlp")
	m.ToolReady("yt-dlp")
	f.release <- struct{}{}
	f.release <- struct{}{}
	js = waitFor(t, m, "tiktok done", func(js []Job) bool { return js[0].State == Done && js[2].State == Done })
	if js[3].State != Canceled || js[0].Tool != "" {
		t.Errorf("after install: %+v", js)
	}
}

func TestMP3WaitsForFFmpeg(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	miss := &missing{m: map[string]bool{"ffmpeg": true}}
	m.Missing = miss.has
	mp3 := planner.Option{ID: "a-mp3", Kind: planner.Audio, Container: planner.MP3, Tool: "ffmpeg"}
	j, err := m.AddChosen(media("mp3aaaaaaaa"), mp3, "D:/out")
	if err != nil || j.State != WaitingTool || j.Tool != "ffmpeg" {
		t.Fatalf("job = %+v %v", j, err)
	}
	// Another tool's readiness does nothing to it.
	m.ToolReady("yt-dlp")
	if j := m.Snapshot()[0]; j.State != WaitingTool {
		t.Fatalf("after yt-dlp = %+v", j)
	}
	miss.installed("ffmpeg")
	m.ToolReady("ffmpeg")
	f.inRun(t, 1)
	f.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

// toolEngine fails a lookup with tool_required, as the engine does when
// yt-dlp is removed or the YouTube fallback needs Deno.
type toolEngine struct {
	*fakeEngine
	mu   sync.Mutex
	need string
}

func (e *toolEngine) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	e.mu.Lock()
	need := e.need
	e.mu.Unlock()
	if need != "" {
		return nil, apperr.NeedTool(need, "%s missing", need)
	}
	return e.fakeEngine.Lookup(ctx, text)
}

func TestEngineNeedWaits(t *testing.T) {
	f := &toolEngine{fakeEngine: newFake(), need: "deno"}
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/denoaaaaaaa\nhttps://youtu.be/denobbbbbbb"), planner.Auto, "D:/out")
	js := waitFor(t, m, "waits for deno", func(js []Job) bool { return js[0].State == WaitingTool && js[1].State == WaitingTool })
	if js[0].Tool != "deno" {
		t.Fatalf("tool = %q", js[0].Tool)
	}
	f.mu.Lock()
	f.need = ""
	f.mu.Unlock()
	m.ToolReady("deno")
	f.release <- struct{}{}
	f.release <- struct{}{}
	waitFor(t, m, "both done", func(js []Job) bool { return count(js, Done) == 2 })
}

// A Retry of a TikTok job while yt-dlp is missing waits for it.
func TestRetryWaitsForMissingTool(t *testing.T) {
	f := newFake()
	f.fail["lookup:https://www.tiktok.com/@a/video/1111111111111111111"] = apperr.New(apperr.Unavailable, "x")
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	miss := &missing{m: map[string]bool{}}
	m.Missing = miss.has
	m.AddLines(link.Lines("https://www.tiktok.com/@a/video/1111111111111111111"), planner.Auto, "D:/out")
	j := waitFor(t, m, "failed", func(js []Job) bool { return js[0].State == Failed })[0]
	miss.mu.Lock()
	miss.m["yt-dlp"] = true // removed meanwhile
	miss.mu.Unlock()
	m.Retry(j.ID)
	if j := m.Snapshot()[0]; j.State != WaitingTool || j.Tool != "yt-dlp" || j.Attempt != 2 {
		t.Fatalf("retry = %+v", j)
	}
}
