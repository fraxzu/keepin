package jobs

import (
	"context"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

func TestActOnTheWholeQueue(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	for _, id := range []string{"aaaaaaaaaa1", "aaaaaaaaaa2", "aaaaaaaaaa3"} {
		if _, err := m.AddChosen(media(id), opt1080, "D:/out"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, m, "the first running", func(js []Job) bool { return count(js, Downloading) == 1 && js[0].Pausable })
	m.PauseAll()
	waitFor(t, m, "all paused", func(js []Job) bool { return count(js, Paused) == 3 })
	f.mu.Lock()
	ran := len(f.order)
	f.mu.Unlock()
	if ran != 1 {
		t.Errorf("%d jobs started; one should not take the place of the one paused", ran)
	}
	m.ResumePaused()
	waitFor(t, m, "going on", func(js []Job) bool { return count(js, Downloading) == 1 && count(js, Waiting) == 2 })
	m.Cancel(3)
	f.release <- struct{}{}
	waitFor(t, m, "one done, one canceled", func(js []Job) bool { return count(js, Done) == 1 && count(js, Canceled) == 1 })
	m.ClearFinished()
	if js := m.Snapshot(); len(js) != 1 || js[0].ID != 2 {
		t.Fatalf("left %v", js)
	}
}

// slowToStop is an engine whose transfer takes a while to stop.
type slowToStop struct{ *fakeEngine }

func (s slowToStop) Run(ctx context.Context, j engine.Job, p func(engine.Progress)) (*engine.Result, error) {
	res, err := s.fakeEngine.Run(ctx, j, p)
	if err != nil {
		time.Sleep(50 * time.Millisecond)
	}
	return res, err
}

// Resuming all right after pausing all goes on with every job, the one
// whose transfer is still stopping included; pausing it once more holds it.
func TestResumeWhileStillPausing(t *testing.T) {
	m := New(slowToStop{newFake()}, 1)
	defer m.Shutdown(context.Background())
	for _, id := range []string{"aaaaaaaaaa1", "aaaaaaaaaa2"} {
		if _, err := m.AddChosen(media(id), opt1080, "D:/out"); err != nil {
			t.Fatal(err)
		}
	}
	running := func(js []Job) bool { return js[0].State == Downloading && js[0].Pausable }
	waitFor(t, m, "the first running", running)
	m.PauseAll()
	m.ResumePaused()
	time.Sleep(120 * time.Millisecond)
	js := waitFor(t, m, "going on", func(js []Job) bool { return count(js, Downloading) == 1 })
	if count(js, Paused) != 0 {
		t.Fatalf("left paused: %+v", js)
	}
	m.PauseAll()
	m.ResumePaused()
	m.PauseAll()
	time.Sleep(120 * time.Millisecond)
	waitFor(t, m, "all paused", func(js []Job) bool { return count(js, Paused) == 2 })
}

// A queue saved by an older Keepin names a cropped 4K video by its short
// side; read again it has its class, and the format it was chosen by.
func TestRestoredCroppedVideoHasItsClass(t *testing.T) {
	m := New(newFake(), 1)
	defer m.Shutdown(context.Background())
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 1, Jobs: []Record{{ID: 1, Key: "aa1234", Title: "Klip", PageURL: "https://youtu.be/aaaaaaaaaa1",
		Dir: t.TempDir(), State: Paused, Option: &planner.Option{ID: "v1646-av1", Kind: planner.Video, Container: planner.MP4, Width: 3840, Height: 1646, Class: 1646}}}})
	js := m.Snapshot()
	if len(js) != 1 || js[0].Option.Class != 2160 || js[0].OptionID != "v1646-av1" {
		t.Fatalf("restored %+v", js)
	}
	opts := planner.Options(&platform.Media{Streams: []platform.Stream{{ID: "1", Container: "mp4", VideoCodec: "av01.0.12M.08", Width: 3840, Height: 1646},
		{ID: "2", Container: "mp4", AudioCodec: "mp4a.40.2"}}})
	if len(opts) == 0 || opts[0].ID != js[0].OptionID || planner.ClassLabel(opts[0].Class) != "2160p (4K)" {
		t.Fatalf("offered %+v", opts)
	}
}
