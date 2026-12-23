package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/platform"
)

// renewing is an engine whose first run renews its URLs and is then cut off.
type renewing struct {
	mu   sync.Mutex
	urls []string
	dial []string
	ran  chan int
}

func (r *renewing) Lookup(context.Context, string) (*engine.Lookup, error) {
	return nil, apperr.New(apperr.Internal, "looked up again")
}

func (r *renewing) Run(ctx context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
	r.mu.Lock()
	r.urls = append(r.urls, job.Option.Streams[0].URL)
	r.dial = append(r.dial, job.Option.Streams[0].DialNetwork)
	n := len(r.urls)
	r.mu.Unlock()
	r.ran <- n
	if n == 1 {
		s := job.Option.Streams[0]
		s.URL, s.DialNetwork = "https://renewed.invalid/", "tcp4"
		job.Renewed(&platform.Media{Streams: []platform.Stream{s}})
		return nil, apperr.New(apperr.Offline, "cut off")
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *renewing) next(t *testing.T, want int) {
	t.Helper()
	select {
	case n := <-r.ran:
		if n != want {
			t.Fatalf("run %d, want %d", n, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no run %d", want)
	}
}

// The next run starts from the URLs the last one had to ask for, instead of
// asking the player API once more.
func TestRenewedURLsServeTheNextRun(t *testing.T) {
	r := &renewing{ran: make(chan int, 4)}
	m := New(r, 1)
	m.NetWaits = []time.Duration{time.Millisecond}
	opt := optWithURL()
	old := opt.Streams[0].URL
	if _, err := m.AddChosen(media("renewrenew1"), opt, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown(context.Background())
	r.next(t, 1)
	r.next(t, 2)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.urls[0] != old || r.urls[1] != "https://renewed.invalid/" {
		t.Fatalf("URLs %q", r.urls)
	}
	if r.dial[0] != "" || r.dial[1] != "tcp4" {
		t.Fatalf("IP families %q", r.dial)
	}
	if opt.Streams[0].URL != old {
		t.Fatal("the caller's option changed")
	}
}

// A network that is back starts a waiting job, but one that comes and goes
// does not make it try faster than its first wait.
func TestNetworkBackKeepsTheFirstWait(t *testing.T) {
	r := &renewing{ran: make(chan int, 4)}
	m := New(r, 1)
	var mu sync.Mutex
	now := time.Now()
	m.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	if _, err := m.AddChosen(media("backbackbac"), optWithURL(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown(context.Background())
	r.next(t, 1)
	waitFor(t, m, "waiting", func(js []Job) bool { return js[0].State == WaitingNetwork })
	for range 5 {
		m.NetworkBack()
	}
	if js := m.Snapshot(); js[0].State != WaitingNetwork || js[0].RetryAt.IsZero() {
		t.Fatalf("tried at once: %+v", js[0].State)
	}
	mu.Lock()
	now = now.Add(16 * time.Second)
	mu.Unlock()
	m.NetworkBack()
	r.next(t, 2)
	m.Pause(m.Snapshot()[0].ID)
	waitFor(t, m, "paused", func(js []Job) bool { return js[0].State == Paused })
	m.NetworkBack()
	if js := m.Snapshot(); js[0].State != Paused {
		t.Fatal("a paused job went on by itself")
	}
}

// lookupFails fails the first lookup with err.
type lookupFails struct {
	*cpEngine
	err  error
	once sync.Once
}

func (l *lookupFails) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	var err error
	l.once.Do(func() { err = l.err })
	if err != nil {
		return nil, err
	}
	return l.cpEngine.Lookup(ctx, text)
}

// After a restart the link is read again. When that fails, the bytes saved
// are still there, and the next try goes on from them.
func TestFailedLookupKeepsTheSavedBytes(t *testing.T) {
	e := &lookupFails{cpEngine: newCP(), err: apperr.New(apperr.Unavailable, "a passing answer")}
	opt := optWithURL()
	m := New(e, 1)
	defer m.Shutdown(context.Background())
	m.Restore(Saved{SchemaVersion: 1, NextID: 2, Jobs: []Record{{ID: 1, Key: "abc123", PageURL: "https://youtu.be/lookupfail1", MediaID: "lookupfail1",
		Platform: "youtube", Dir: t.TempDir(), State: Downloading, Option: &opt, Done: 500, Total: 1000,
		Resume: &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 500}}}}}})
	m.Resume(1)
	js := waitFor(t, m, "failed", func(js []Job) bool { return js[0].State == Failed })
	if js[0].Err != apperr.Unavailable || js[0].Done != 500 {
		t.Fatalf("after the lookup: %+v", js[0])
	}
	m.Retry(1)
	e.inRun(t, 1)
	if cp := e.lastResume(); cp == nil || cp.Tracks[0].Stored != 500 {
		t.Fatalf("the next try starts from %+v", cp)
	}
	e.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

// While nothing arrives, each wait for the network is longer than the last;
// a run's start alone is no sign of life.
func TestNetworkWaitsGrow(t *testing.T) {
	m := New(nil, 1)
	e := &entry{}
	cp := func(stored int64) engine.Checkpoint {
		return engine.Checkpoint{Tracks: []engine.Track{{Stored: stored}}}
	}
	m.checkpoint(e, 0, cp(100))
	e.netTries = 2
	m.checkpoint(e, 0, cp(100))
	if e.netTries != 2 {
		t.Error("a run that saved nothing begins the waits anew")
	}
	m.checkpoint(e, 0, cp(200))
	if e.netTries != 0 {
		t.Error("the waits stay long although bytes came")
	}
}

// Once Shutdown returned, the queue's file is left alone: the save put off
// before it does not come after it.
func TestNoSaveAfterShutdown(t *testing.T) {
	s := &memStore{}
	m := New(newCP(), 1)
	m.Store = s
	count := func() int { s.mu.Lock(); defer s.mu.Unlock(); return s.n }
	m.dirty()
	for end := time.Now().Add(5 * time.Second); count() == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	m.dirty() // waits for saveEvery to pass
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := count()
	time.Sleep(saveEvery + 200*time.Millisecond)
	if got := count(); n == 0 || got != n {
		t.Errorf("%d saves, then %d", n, got)
	}
}
