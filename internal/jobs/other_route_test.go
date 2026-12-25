package jobs

import (
	"context"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// rerouted is an engine whose first run ends with the video served another
// way.
type rerouted struct {
	*fakeEngine
	media *platform.Media
	runs  atomic.Int32
	last  engine.Job
}

func (r *rerouted) Run(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
	if r.runs.Add(1) == 1 {
		return nil, &engine.Rerouted{Media: r.media}
	}
	r.last = job
	return r.fakeEngine.Run(ctx, job, progress)
}

// The fallback renewed a job's URLs with other streams: the job goes on
// with them in the same quality, without reading the link again.
func TestReroutedRunGoesOn(t *testing.T) {
	const id = "reroutedaaa"
	hls := platform.Stream{ID: "300", Container: "mp4", VideoCodec: "avc1.4d4020", AudioCodec: "mp4a.40.2", Width: 1280, Height: 720,
		Playlist: &platform.Playlist{Size: 1000}}
	r := &rerouted{fakeEngine: newFake(), media: media(id)}
	r.media.Route, r.media.Streams = "yt-dlp", []platform.Stream{hls}
	m := New(r, 1)
	defer m.Shutdown(context.Background())
	m.AddChosen(media(id), planner.Option{ID: "v720-h264", Kind: planner.Video, Container: planner.MP4, Class: 720}, "D:/out")
	r.inRun(t, 1)
	if r.last.Media != r.media || r.last.Option.ID != "v720-h264-muxed" || len(r.lookedUp()) != 0 {
		t.Errorf("goes on with %s of %q after %d lookups", r.last.Option.ID, r.last.Media.Route, len(r.lookedUp()))
	}
	r.release <- struct{}{}
	if j := waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })[0]; j.OptionID != "v720-h264-muxed" {
		t.Errorf("saved %s", j.OptionID)
	}
}

// YouTube serves one quality as files at one moment and as a playlist the
// next. A job going on keeps the quality chosen either way, and the engine
// still gets the resume point, to ask before it lets go of the saved bytes.
// Another codec is another choice: the user picks.
func TestGoingOnKeepsTheQualityFromAnotherRoute(t *testing.T) {
	for _, tc := range []struct{ saved, offered string }{
		{"v720-h264", "v720-h264-muxed"},
		{"v720-h264-muxed", "v720-h264"},
		{"v720-h264", "v720-av1"},
	} {
		c := newCP()
		c.options = []planner.Option{
			{ID: "v1080-h264-muxed", Kind: planner.Video, Container: planner.MP4, Class: 1080},
			{ID: tc.offered, Kind: planner.Video, Container: planner.MP4, Class: 720},
		}
		opt := planner.Option{ID: tc.saved, Kind: planner.Video, Container: planner.MP4, Class: 720}
		m := New(c, 1)
		m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 2, Jobs: []Record{{
			ID: 1, Key: "aa1234", Dir: t.TempDir(), PageURL: "https://www.youtube.com/watch?v=restoredone", Option: &opt,
			State: Paused, Done: 500, Total: 1000,
			Resume: &engine.Checkpoint{OptionID: tc.saved, Tracks: []engine.Track{{File: "src0.mp4", Stored: 500, Size: 1000}}},
		}}})
		m.Resume(1)
		if tc.offered == "v720-av1" {
			if j := waitFor(t, m, "choice", func(js []Job) bool { return js[0].State == NeedsAction })[0]; len(j.Options) != 2 {
				t.Errorf("%s to %s: %+v", tc.saved, tc.offered, j)
			}
			continue
		}
		c.inRun(t, 1)
		if j := m.Snapshot()[0]; j.OptionID != tc.offered || j.Option.ID != tc.offered {
			t.Errorf("%s to %s: goes on with %s", tc.saved, tc.offered, j.OptionID)
		}
		if cp := c.lastResume(); cp == nil || cp.OptionID != tc.saved || cp.Tracks[0].Stored != 500 {
			t.Errorf("%s to %s: resume point %+v", tc.saved, tc.offered, cp)
		}
		c.release <- struct{}{}
		waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	}
}
