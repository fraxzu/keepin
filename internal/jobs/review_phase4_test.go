package jobs

// Written by the independent review of Phase 4 (core): a cancel after a
// pause, the name claimed before the move, a pause during a lookup whose
// answer still comes, and a cancel that races a network failure.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
)

// reviewEngine mimics engine.Run's folder policy: it creates the job folder,
// and on a stop keeps it only when keeps() would (cause ErrStopped).
type reviewEngine struct {
	*fakeEngine
	mu        sync.Mutex
	runs      int
	onRun     func(job engine.Job)
	lookupGo  chan struct{} // Lookup waits for it, ignoring ctx
	runResult func(ctx context.Context, job engine.Job) (*engine.Result, error)
}

func (a *reviewEngine) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	if a.lookupGo != nil {
		<-a.lookupGo // the answer arrives even though ctx was canceled
		id := text[len(text)-11:]
		return &engine.Lookup{Media: media(id), Options: a.options}, nil
	}
	return a.fakeEngine.Lookup(ctx, text)
}

func (a *reviewEngine) Run(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
	a.mu.Lock()
	a.runs++
	a.mu.Unlock()
	if a.runResult != nil {
		return a.runResult(ctx, job)
	}
	work := engine.WorkDir(job.Dir, job.Key)
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "src0.mp4"), []byte("partial"), 0o644)
	if job.Saved != nil {
		job.Saved(engine.Checkpoint{OptionID: job.Option.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 7}}})
	}
	a.fakeEngine.mu.Lock()
	a.fakeEngine.running++
	a.fakeEngine.mu.Unlock()
	defer func() { a.fakeEngine.mu.Lock(); a.fakeEngine.running--; a.fakeEngine.mu.Unlock() }()
	progress(engine.Progress{Stage: engine.StageDownloading, Total: 1000})
	<-ctx.Done()
	// The real engine's run takes a moment to wind down (requests close,
	// files sync) before its deferred cleanup.
	time.Sleep(50 * time.Millisecond)
	if !errors.Is(context.Cause(ctx), engine.ErrStopped) {
		os.RemoveAll(work)
	}
	return nil, ctx.Err()
}

// R4A-1: Pause then Cancel while the run winds down: the job ends Canceled
// but its temporary folder stays (the engine keeps it, cause ErrStopped;
// failLocked's Canceled branch does not discard).
func TestCancelAfterPauseClearsTheFolder(t *testing.T) {
	a := &reviewEngine{fakeEngine: newFake()}
	m := New(a, 1)
	dir := t.TempDir()
	j, _ := m.AddChosen(media("pausecancl1"), optWithURL(), dir)
	a.inRun(t, 1)
	m.Pause(j.ID)
	m.Cancel(j.ID)
	waitFor(t, m, "finished", func(js []Job) bool { return !js[0].State.Busy() && js[0].State != Downloading })
	js := m.Snapshot()
	t.Logf("state after pause+cancel: %s", js[0].State)
	if js[0].State == Canceled {
		if _, err := os.Stat(engine.WorkDir(dir, j.Key)); err == nil {
			t.Errorf("job is Canceled but its temporary folder %s stayed", engine.WorkDir(dir, j.Key))
		}
	}
}

// R4A-2: the claimed final name must be in queue.json before the move
// (engine comment, PRD 14.1 U16). The manager saves it asynchronously, at
// most one save every 500 ms: a process killed right after the move finds
// a queue.json without Final and restarts the job (a second copy).
func TestFinalClaimIsSavedBeforeTheMove(t *testing.T) {
	st := &memStore{}
	a := &reviewEngine{fakeEngine: newFake()}
	var finalSavedBeforeMove bool
	a.runResult = func(ctx context.Context, job engine.Job) (*engine.Result, error) {
		job.Saved(engine.Checkpoint{OptionID: job.Option.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 500}}})
		time.Sleep(50 * time.Millisecond) // the writer saved that and sleeps now
		job.Saved(engine.Checkpoint{OptionID: job.Option.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 1000}},
			Out: "out.mp4", Final: filepath.Join(job.Dir, "Judul.mp4"), Size: 990})
		// engine.Run calls Storage.Move here. A kill now must find Final.
		q := st.saved(t)
		finalSavedBeforeMove = len(q.Jobs) == 1 && q.Jobs[0].Resume != nil && q.Jobs[0].Resume.Final != ""
		return &engine.Result{Path: filepath.Join(job.Dir, "Judul.mp4"), Size: 990}, nil
	}
	m := New(a, 1)
	m.Store = st
	m.AddChosen(media("finaldurab1"), optWithURL(), t.TempDir())
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	if !finalSavedBeforeMove {
		t.Errorf("queue.json had no Final when the result moved: last saved %s", st.raw())
	}
}

// R4A-3: a Pause while the link is read, whose answer still arrives: the
// user's pause must hold, the job must not start downloading.
func TestPauseDuringALookupHolds(t *testing.T) {
	a := &reviewEngine{fakeEngine: newFake(), lookupGo: make(chan struct{})}
	a.runResult = func(ctx context.Context, job engine.Job) (*engine.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	m := New(a, 1)
	sum := m.AddLines(link.Lines("https://youtu.be/pauselook01"), planner.Auto, t.TempDir())
	_ = sum
	waitFor(t, m, "looking", func(js []Job) bool { return js[0].State == Looking })
	id := m.Snapshot()[0].ID
	m.Pause(id)
	close(a.lookupGo)
	time.Sleep(100 * time.Millisecond)
	js := m.Snapshot()
	a.mu.Lock()
	runs := a.runs
	a.mu.Unlock()
	if js[0].State != Paused || runs != 0 {
		t.Errorf("paused while looking, then: state %s, %d runs", js[0].State, runs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m.Shutdown(ctx)
}

// R4A-4: Cancel while a run is busy, and the run then returns a failure
// that is not a cancellation (it failed just as the user canceled): the
// user's Cancel must hold; it must not wait for the network and retry.
func TestCancelOutlastsAFailureOfTheRun(t *testing.T) {
	a := &reviewEngine{fakeEngine: newFake()}
	started := make(chan struct{})
	var once sync.Once
	a.runResult = func(ctx context.Context, job engine.Job) (*engine.Result, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return nil, apperr.New(apperr.Offline, "connection reset") // raced the cancel
	}
	m := New(a, 1)
	m.NetWaits = []time.Duration{30 * time.Millisecond}
	j, _ := m.AddChosen(media("cancelnet01"), optWithURL(), t.TempDir())
	<-started
	waitFor(t, m, "downloading", func(js []Job) bool { return js[0].State == Downloading })
	m.Cancel(j.ID)
	time.Sleep(150 * time.Millisecond)
	js := m.Snapshot()
	a.mu.Lock()
	runs := a.runs
	a.mu.Unlock()
	if js[0].State != Canceled || runs != 1 {
		t.Errorf("after Cancel: state %s, %d runs", js[0].State, runs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m.Shutdown(ctx)
}

// The history has a finished job before any listener hears of it, so a
// view reading the history then finds it (review of Phase 4).
func TestHistoryIsWrittenBeforeTheJobShowsDone(t *testing.T) {
	c := newCP()
	m := New(c, 1)
	var mu sync.Mutex
	recorded := map[int]bool{}
	m.OnDone = func(j Job) { mu.Lock(); recorded[j.ID] = true; mu.Unlock() }
	bad := make(chan int, 4)
	m.OnChange(func(js []Job) {
		for _, j := range js {
			mu.Lock()
			ok := recorded[j.ID]
			mu.Unlock()
			if j.State == Done && !ok {
				bad <- j.ID
			}
		}
	})
	j, _ := m.AddChosen(media("historyord1"), optWithURL(), t.TempDir())
	c.inRun(t, 1)
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	time.Sleep(20 * time.Millisecond)
	select {
	case id := <-bad:
		t.Errorf("job %d showed Done before its history entry (job %d)", id, j.ID)
	default:
	}
}

// A lookup's late answer after a pause is not kept: going on reads the
// link again, with URLs of the moment (second review of Phase 4).
func TestLateLookupAnswerIsNotUsed(t *testing.T) {
	a := &reviewEngine{fakeEngine: newFake(), lookupGo: make(chan struct{})}
	a.options = []planner.Option{optWithURL()}
	var mu sync.Mutex
	var urls []string
	a.runResult = func(ctx context.Context, job engine.Job) (*engine.Result, error) {
		mu.Lock()
		urls = append(urls, job.Option.Streams[0].URL)
		mu.Unlock()
		return &engine.Result{Path: filepath.Join(job.Dir, "x.mp4"), Size: 1}, nil
	}
	m := New(a, 1)
	dir := t.TempDir()
	opt := stripped(optWithURL())
	m.Restore(Saved{SchemaVersion: 1, Jobs: []Record{{ID: 1, Key: "ff0001", PageURL: "https://youtu.be/latelookup1", MediaID: "latelookup1",
		Option: &opt, Dir: dir, State: Paused, Interrupted: true,
		Resume: &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 10}}}}}})
	m.Resume(1)
	waitFor(t, m, "looking", func(js []Job) bool { return js[0].State == Looking })
	m.Pause(1)
	close(a.lookupGo) // the answer still comes
	waitFor(t, m, "paused", func(js []Job) bool { return js[0].State == Paused })
	a.lookupGo = nil
	m.Resume(1)
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	mu.Lock()
	defer mu.Unlock()
	if len(urls) != 1 || urls[0] == "" {
		t.Errorf("ran with stream URLs %q", urls)
	}
}

// A cancel during a lookup whose answer still comes removes the job's
// files (second review of Phase 4).
func TestCancelDuringALateLookupClears(t *testing.T) {
	a := &reviewEngine{fakeEngine: newFake(), lookupGo: make(chan struct{})}
	m := New(a, 1)
	dir := t.TempDir()
	opt := stripped(optWithURL())
	m.Restore(Saved{SchemaVersion: 1, Jobs: []Record{{ID: 1, Key: "ff0002", PageURL: "https://youtu.be/latelookup2", Option: &opt,
		Dir: dir, State: Paused, Interrupted: true,
		Resume: &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 10}}}}}})
	work := engine.WorkDir(dir, "ff0002")
	os.MkdirAll(work, 0o755)
	m.Resume(1)
	waitFor(t, m, "looking", func(js []Job) bool { return js[0].State == Looking })
	m.Cancel(1)
	close(a.lookupGo)
	waitFor(t, m, "canceled", func(js []Job) bool { return js[0].State == Canceled })
	if _, err := os.Stat(work); err == nil {
		t.Error("the canceled job's files stayed")
	}
}
