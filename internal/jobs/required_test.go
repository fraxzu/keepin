package jobs

import (
	"context"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
)

// PRD 4.2/4.3 v1.4: with yt-dlp required, every line waits for it, YouTube
// included; nothing is looked up or transferred meanwhile; once it is
// ready each waiting job goes on exactly once, and a canceled one never.
func TestEveryLineWaitsForTheRequiredComponent(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	miss := &missing{m: map[string]bool{"yt-dlp": true}}
	m.Missing, m.Required = miss.has, "yt-dlp"
	m.AddLines(link.Lines("https://youtu.be/eeeeeeeeee1\nhttps://www.tiktok.com/@a/video/1111111111111111111\nhttps://youtu.be/eeeeeeeeee2"), planner.Auto, "D:/out")
	js := waitFor(t, m, "all wait", func(js []Job) bool { return count(js, WaitingTool) == 3 })
	for _, j := range js {
		if j.Tool != "yt-dlp" || j.Err != apperr.ToolRequired {
			t.Errorf("waiting job = %+v", j)
		}
	}
	if n := len(f.lookedUp()); n != 0 {
		t.Fatalf("%d lookups before yt-dlp", n)
	}
	// A Retry or Lanjutkan of a waiting job does not get past the gate.
	m.Retry(js[0].ID)
	m.ResumeAll()
	if n := len(f.lookedUp()); n != 0 {
		t.Fatalf("%d lookups after Retry/ResumeAll", n)
	}
	m.Cancel(js[2].ID)
	miss.installed("yt-dlp")
	m.ToolReady("yt-dlp")
	f.release <- struct{}{}
	f.release <- struct{}{}
	js = waitFor(t, m, "both done", func(js []Job) bool { return js[0].State == Done && js[1].State == Done })
	if js[2].State != Canceled {
		t.Errorf("a canceled job started: %+v", js[2])
	}
	if n := len(f.lookedUp()); n != 2 {
		t.Errorf("lookups = %d, want exactly one each", n)
	}
	// A second readiness notice starts nothing again.
	m.ToolReady("yt-dlp")
	if n := len(f.lookedUp()); n != 2 {
		t.Errorf("lookups after a second notice = %d", n)
	}
}

// Removed while jobs wait their turn: the one running finishes, the others
// wait for it again (PRD 9.3: Hapus closes access).
func TestRemovingTheRequiredComponentHoldsTheRest(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	miss := &missing{m: map[string]bool{}}
	m.Missing, m.Required = miss.has, "yt-dlp"
	m.AddLines(link.Lines("https://youtu.be/rrrrrrrrrr1\nhttps://youtu.be/rrrrrrrrrr2"), planner.Auto, "D:/out")
	f.inRun(t, 1)
	miss.mu.Lock()
	miss.m["yt-dlp"] = true
	miss.mu.Unlock()
	f.release <- struct{}{}
	js := waitFor(t, m, "one done, the other waits", func(js []Job) bool { return count(js, Done) == 1 && count(js, WaitingTool) == 1 })
	for _, j := range js {
		if j.State == WaitingTool && j.Tool != "yt-dlp" {
			t.Errorf("waiting = %+v", j)
		}
	}
}
