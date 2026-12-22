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
	ran  chan int
}

func (r *renewing) Lookup(context.Context, string) (*engine.Lookup, error) {
	return nil, apperr.New(apperr.Internal, "looked up again")
}

func (r *renewing) Run(ctx context.Context, job engine.Job, _ func(engine.Progress)) (*engine.Result, error) {
	r.mu.Lock()
	r.urls = append(r.urls, job.Option.Streams[0].URL)
	n := len(r.urls)
	r.mu.Unlock()
	r.ran <- n
	if n == 1 {
		s := job.Option.Streams[0]
		s.URL = "https://renewed.invalid/"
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
