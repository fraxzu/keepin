package jobs

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// fakeEngine runs jobs that wait for a release, so tests control them.
type fakeEngine struct {
	mu          sync.Mutex
	running     int
	maxRunning  int
	lookups     int
	maxLookups  int
	order       []string
	release     chan struct{} // one send lets one Run or Lookup finish
	fail        map[string]error
	options     []planner.Option
	byID        map[string][]planner.Option // a video's own formats, if set
	quiet       map[string]bool             // AllowNoAudio of each run, by media ID
	lookupBlock bool
	looked      []string // every lookup's media ID, in order
}

func newFake() *fakeEngine {
	return &fakeEngine{release: make(chan struct{}), fail: map[string]error{},
		options: []planner.Option{
			{ID: "v1080-h264", Kind: planner.Video, Container: planner.MP4, Class: 1080},
			{ID: "v720-h264", Kind: planner.Video, Container: planner.MP4, Class: 720},
			{ID: "a-m4a", Kind: planner.Audio, Container: planner.M4A},
		}}
}

func (f *fakeEngine) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	f.mu.Lock()
	f.lookups++
	f.maxLookups = max(f.maxLookups, f.lookups)
	f.looked = append(f.looked, text[len(text)-11:])
	block := f.lookupBlock
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.lookups--; f.mu.Unlock() }()
	if block {
		select {
		case <-f.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := f.fail["lookup:"+text]; err != nil {
		return nil, err
	}
	id := text[len(text)-11:]
	opts := f.options
	f.mu.Lock()
	if o, ok := f.byID[id]; ok {
		opts = o
	}
	f.mu.Unlock()
	return &engine.Lookup{Media: &platform.Media{Platform: "youtube", ID: id, Title: "Judul " + id, PageURL: text},
		Options: append([]planner.Option(nil), opts...)}, nil
}

func (f *fakeEngine) Run(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
	f.mu.Lock()
	f.running++
	f.maxRunning = max(f.maxRunning, f.running)
	f.order = append(f.order, job.Media.ID)
	if f.quiet == nil {
		f.quiet = map[string]bool{}
	}
	f.quiet[job.Media.ID] = job.AllowNoAudio
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.running--; f.mu.Unlock() }()
	progress(engine.Progress{Stage: engine.StageDownloading, Total: 1000})
	select {
	case <-f.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := f.fail["run:"+job.Media.ID]; err != nil {
		return nil, err
	}
	progress(engine.Progress{Stage: engine.StageDownloading, Done: 1000, Total: 1000})
	progress(engine.Progress{Stage: engine.StageMuxing})
	progress(engine.Progress{Stage: engine.StageFinalizing})
	return &engine.Result{Path: job.Dir + "/" + job.Media.ID + ".mp4", Size: 990, Downloaded: 1000}, nil
}

func media(id string) *platform.Media {
	return &platform.Media{Platform: "youtube", ID: id, Title: "Judul " + id, PageURL: "https://www.youtube.com/watch?v=" + id}
}

var opt1080 = planner.Option{ID: "v1080-h264", Kind: planner.Video, Container: planner.MP4}

// inRun waits until n fake runs are inside Run.
func (f *fakeEngine) inRun(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		r := f.running
		f.mu.Unlock()
		if r == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%d runs never started", n)
}

// waitFor polls the manager until cond holds.
func waitFor(t *testing.T, m *Manager, what string, cond func([]Job) bool) []Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if js := m.Snapshot(); cond(js) {
			return js
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s: %+v", what, m.Snapshot())
	return nil
}

func count(js []Job, st State) int {
	n := 0
	for _, j := range js {
		if j.State == st {
			n++
		}
	}
	return n
}

func TestConcurrencyLimitAndOrder(t *testing.T) {
	f := newFake()
	m := New(f, 2)
	defer m.Shutdown(context.Background())
	ids := []string{"aaaaaaaaaa1", "aaaaaaaaaa2", "aaaaaaaaaa3", "aaaaaaaaaa4"}
	for _, id := range ids {
		if _, err := m.AddChosen(media(id), opt1080, "D:/out"); err != nil {
			t.Fatal(err)
		}
	}
	// The first two, in the order they came in, start; the others wait.
	js := waitFor(t, m, "two running", func(js []Job) bool { return count(js, Downloading) == 2 && count(js, Waiting) == 2 })
	if js[0].State != Downloading || js[1].State != Downloading || js[2].State != Waiting || js[3].State != Waiting {
		t.Fatalf("start order: %v %v %v %v", js[0].State, js[1].State, js[2].State, js[3].State)
	}
	f.inRun(t, 2)
	for range ids {
		f.release <- struct{}{}
	}
	js = waitFor(t, m, "all done", func(js []Job) bool { return count(js, Done) == 4 })
	if f.maxRunning != 2 {
		t.Errorf("ran %d at once, want 2", f.maxRunning)
	}
	for i, j := range js {
		if j.ID != i+1 || j.Path == "" || j.Attempt != 1 {
			t.Errorf("job %d = %+v", i, j)
		}
	}
}

func TestDuplicateChoiceIsOneJob(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	j1, err := m.AddChosen(media("bbbbbbbbbb1"), opt1080, "D:/out")
	if err != nil {
		t.Fatal(err)
	}
	j2, err := m.AddChosen(media("bbbbbbbbbb1"), opt1080, "D:/out")
	if !errors.Is(err, ErrDuplicate) || j2.ID != j1.ID || len(m.Snapshot()) != 1 {
		t.Fatalf("double click: %+v, %v", j2, err)
	}
	// Another quality of the same video is another job.
	if _, err := m.AddChosen(media("bbbbbbbbbb1"), planner.Option{ID: "a-m4a"}, "D:/out"); err != nil {
		t.Fatal(err)
	}
	f.release <- struct{}{}
	f.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return count(js, Done) == 2 })
	// Finished, the same choice can be queued again.
	if _, err := m.AddChosen(media("bbbbbbbbbb1"), opt1080, "D:/out"); err != nil {
		t.Fatalf("after done: %v", err)
	}
	f.release <- struct{}{}
}

func TestCancelWaitingAndRunning(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	a, _ := m.AddChosen(media("cccccccccc1"), opt1080, "D:/out")
	b, _ := m.AddChosen(media("cccccccccc2"), opt1080, "D:/out")
	waitFor(t, m, "a running", func(js []Job) bool { return js[0].State == Downloading })
	m.Cancel(b.ID) // waiting
	m.Cancel(a.ID) // running
	js := waitFor(t, m, "both canceled", func(js []Job) bool { return count(js, Canceled) == 2 })
	if js[0].Err != "" || js[1].Err != "" {
		t.Errorf("a cancellation is no failure: %+v", js)
	}
	if m.Running() {
		t.Error("nothing should run")
	}
	// Retry keeps the ID and counts the attempt.
	m.Retry(a.ID)
	js = waitFor(t, m, "retried", func(js []Job) bool { return js[0].State == Downloading })
	if js[0].ID != a.ID || js[0].Attempt != 2 {
		t.Fatalf("retry = %+v", js[0])
	}
	f.release <- struct{}{}
	waitFor(t, m, "retry done", func(js []Job) bool { return js[0].State == Done })
}

func TestFailureCarriesCode(t *testing.T) {
	f := newFake()
	f.fail["run:dddddddddd1"] = &apperr.Error{Code: apperr.SourceRefused, Detail: "refused"}
	f.fail["run:dddddddddd2"] = &apperr.Error{Code: apperr.RateLimited, RetryAfter: 180}
	m := New(f, 2)
	defer m.Shutdown(context.Background())
	m.AddChosen(media("dddddddddd1"), opt1080, "D:/out")
	m.AddChosen(media("dddddddddd2"), opt1080, "D:/out")
	f.release <- struct{}{}
	f.release <- struct{}{}
	js := waitFor(t, m, "failed", func(js []Job) bool { return count(js, Failed) == 2 })
	if js[0].Err != apperr.SourceRefused || js[1].Err != apperr.RateLimited || js[1].RetryAfter != 180 {
		t.Fatalf("failures = %+v", js)
	}
	if !js[0].State.Attention() {
		t.Error("a failure needs attention")
	}
}

func TestBulkLines(t *testing.T) {
	f := newFake()
	f.lookupBlock = true
	m := New(f, 2)
	m.Missing = func(tool string) bool { return tool == "yt-dlp" } // not installed
	defer m.Shutdown(context.Background())
	m.AddChosen(media("eeeeeeeeee1"), opt1080, "D:/out") // unfinished, for the duplicate
	text := "https://youtu.be/eeeeeeeeee1\nhttps://youtu.be/eeeeeeeeee2\nhttps://youtu.be/eeeeeeeeee3\nhttps://youtu.be/eeeeeeeeee4\n\nhttps://vt.tiktok.com/ZSabc/\nhalo\nhttps://example.com/x"
	sum := m.AddLines(link.Lines(text), planner.Up720, "D:/bulk")
	if sum.Queued != 5 || len(sum.Problems) != 2 || sum.Problems[0].No != 7 || sum.Problems[1].No != 8 {
		t.Fatalf("summary = %+v", sum)
	}
	js := m.Snapshot()
	if !js[1].Duplicate || js[1].State != NeedsAction {
		t.Errorf("duplicate link: %+v", js[1])
	}
	if js[5].State != WaitingTool || js[5].Err != apperr.ToolRequired || js[5].Line != 6 || js[5].Tool != "yt-dlp" {
		t.Errorf("tiktok line: %+v", js[5])
	}
	// At most two lookups at once.
	waitFor(t, m, "two lookups", func(js []Job) bool { return count(js, Looking) == 2 })
	time.Sleep(20 * time.Millisecond)
	if js := m.Snapshot(); count(js, Looking) != 2 {
		t.Fatalf("lookups at once: %d", count(js, Looking))
	}
	// Releases: 3 lookups, then their 3 transfers at the 720p preference.
	for range 6 {
		f.release <- struct{}{}
	}
	f.release <- struct{}{} // the first single job
	js = waitFor(t, m, "bulk done", func(js []Job) bool { return count(js, Done) == 4 })
	for _, j := range js[2:5] {
		if j.OptionID != "v720-h264" || j.Dir != "D:/bulk" || j.Group != sum.Group {
			t.Errorf("bulk job = %+v", j)
		}
	}
	if f.maxLookups > 2 {
		t.Errorf("%d lookups at once", f.maxLookups)
	}
	// The duplicate downloads once confirmed.
	m.Confirm(js[1].ID)
	f.release <- struct{}{}
	f.release <- struct{}{}
	waitFor(t, m, "duplicate done", func(js []Job) bool { return js[1].State == Done })
}

func TestPreferenceNotOfferedAsksToChoose(t *testing.T) {
	f := newFake()
	f.options = []planner.Option{{ID: "v1080-h264", Kind: planner.Video, Container: planner.MP4, Class: 1080}}
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/ffffffffff1\nhttps://youtu.be/ffffffffff2"), planner.Up720, "D:/out")
	js := waitFor(t, m, "needs action", func(js []Job) bool { return count(js, NeedsAction) == 2 })
	if js[0].Err != apperr.NoFormat || len(js[0].Options) != 1 {
		t.Fatalf("job = %+v", js[0])
	}
	if err := m.Choose(js[0].ID, "v1080-h264"); err != nil {
		t.Fatal(err)
	}
	f.release <- struct{}{}
	waitFor(t, m, "chosen done", func(js []Job) bool { return js[0].State == Done && js[0].OptionID == "v1080-h264" })
	if err := m.Choose(js[1].ID, "nope"); apperr.CodeOf(err) != apperr.NoFormat {
		t.Fatalf("unknown option: %v", err)
	}
}

func TestSpeedAndETA(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC).UnixNano())
	m := New(newFake(), 1)
	m.Now = func() time.Time { return time.Unix(0, clock.Load()) }
	e := &entry{job: Job{ID: 1, State: Downloading, ETA: -1}, gen: 1}
	m.entries = []*entry{e}
	m.progress(e, 1, engine.Progress{Stage: engine.StageDownloading, Done: 0, Total: 10_000_000})
	clock.Add(int64(time.Second))
	m.progress(e, 1, engine.Progress{Stage: engine.StageDownloading, Done: 2_000_000, Total: 10_000_000})
	j := m.Snapshot()[0]
	if j.Speed != 2_000_000 || j.ETA != 4*time.Second || j.Fraction() != 0.2 {
		t.Fatalf("speed %v eta %v fraction %v", j.Speed, j.ETA, j.Fraction())
	}
	// Unknown total: no ETA, no percentage.
	m.progress(e, 1, engine.Progress{Stage: engine.StageDownloading, Done: 3_000_000})
	if j := m.Snapshot()[0]; j.ETA != -1 || j.Fraction() != -1 {
		t.Fatalf("unknown total: %+v", j)
	}
	// An older run's events are ignored.
	m.progress(e, 0, engine.Progress{Stage: engine.StageMuxing})
	if m.Snapshot()[0].State != Downloading {
		t.Fatal("stale event applied")
	}
}

func TestNotificationsThrottledAndOrdered(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	m.Every = 40 * time.Millisecond
	var mu sync.Mutex
	var got [][]Job
	m.OnChange(func(js []Job) { mu.Lock(); got = append(got, js); mu.Unlock() })
	defer m.Shutdown(context.Background())
	m.AddChosen(media("gggggggggg1"), opt1080, "D:/out")
	waitFor(t, m, "running", func(js []Job) bool { return js[0].State == Downloading })
	f.inRun(t, 1) // the fake's first progress event is in
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	before := len(got)
	mu.Unlock()
	e := m.entries[0]
	m.mu.Lock()
	gen := e.gen
	m.mu.Unlock()
	for i := range 50 { // bytes only: throttled
		m.progress(e, gen, engine.Progress{Stage: engine.StageDownloading, Done: int64(i), Total: 1000})
	}
	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	n := len(got) - before
	last := got[len(got)-1][0]
	mu.Unlock()
	if n < 1 || n > 4 {
		t.Errorf("%d notifications for 50 byte updates", n)
	}
	if last.Done != 49 {
		t.Errorf("last delivered progress %d, want 49", last.Done)
	}
	f.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	final := got[len(got)-1][0]
	mu.Unlock()
	if final.State != Done {
		t.Errorf("the last notification shows %s, want done", final.State)
	}
}

func TestShutdownStopsEverything(t *testing.T) {
	f := newFake()
	f.lookupBlock = true
	m := New(f, 2)
	m.AddChosen(media("hhhhhhhhhh1"), opt1080, "D:/out")
	m.AddLines(link.Lines("https://youtu.be/hhhhhhhhhh2\nhttps://youtu.be/hhhhhhhhhh3"), planner.Auto, "D:/out")
	waitFor(t, m, "busy", func(js []Job) bool { return js[0].State == Downloading && count(js, Looking) == 2 })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	// Closing stops every job to go on at the next start (PRD 4.4).
	for _, j := range m.Snapshot() {
		if j.State != Paused || !j.Interrupted {
			t.Fatalf("after shutdown: %+v", j)
		}
	}
	if _, err := m.AddChosen(media("hhhhhhhhhh4"), opt1080, "D:/out"); err == nil {
		t.Fatal("a closed manager took a job")
	}
}

func TestRemove(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	a, _ := m.AddChosen(media("iiiiiiiiii1"), opt1080, "D:/out")
	waitFor(t, m, "running", func(js []Job) bool { return js[0].State == Downloading })
	m.Remove(a.ID) // running: stays
	if len(m.Snapshot()) != 1 {
		t.Fatal("a running job was removed")
	}
	f.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	m.Remove(a.ID)
	if len(m.Snapshot()) != 0 {
		t.Fatal("a finished job was not removed")
	}
}

// TestBulkResolvesEachVideo is U23: in a bulk paste Auto takes each video's
// own largest MP4 (2160p and 720p), a 1080p limit takes 1080p and 720p, and
// a source without MP4 gets no made-up MP4 option: it asks for a choice
// among what it really has.
func TestBulkResolvesEachVideo(t *testing.T) {
	stream := func(id string, w, h int, codec string) platform.Stream {
		return platform.Stream{ID: id, Container: "mp4", VideoCodec: codec, Width: w, Height: h, FPS: 30, Size: 1000}
	}
	aac := platform.Stream{ID: "140", Container: "mp4", AudioCodec: "mp4a.40.2", Size: 100, AudioOriginal: true}
	opus := platform.Stream{ID: "251", Container: "webm", AudioCodec: "opus", Size: 100, AudioOriginal: true}
	byID := map[string][]planner.Option{
		"uhd2160aaaa": planner.Options(&platform.Media{Streams: []platform.Stream{
			stream("401", 3840, 2160, "av01.0.13M.08"), stream("299", 1920, 1080, "avc1.64002A"),
			stream("298", 1280, 720, "avc1.4D4020"), aac}}),
		"hd720bbbbbb": planner.Options(&platform.Media{Streams: []platform.Stream{
			stream("136", 1280, 720, "avc1.4d401f"), aac}}),
		"nomp4cccccc": planner.Options(&platform.Media{Streams: []platform.Stream{
			{ID: "248", Container: "webm", VideoCodec: "vp9", Width: 1920, Height: 1080, Size: 1000}, opus}}),
	}
	paste := "https://youtu.be/uhd2160aaaa\nhttps://youtu.be/hd720bbbbbb\nhttps://youtu.be/nomp4cccccc"
	for _, c := range []struct {
		pref planner.Preference
		want [2]int
	}{{planner.Auto, [2]int{2160, 720}}, {planner.Up1080, [2]int{1080, 720}}} {
		f := newFake()
		f.byID = byID
		m := New(f, 4)
		m.AddLines(link.Lines(paste), c.pref, "D:/out")
		js := waitFor(t, m, "resolved", func(js []Job) bool {
			return len(js) == 3 && js[0].HasOption && js[1].HasOption && js[2].State == NeedsAction
		})
		for i, want := range c.want {
			if js[i].Option.Kind != planner.Video || js[i].Option.Class != want {
				t.Errorf("%s: item %d class %d, want %d", c.pref, i+1, js[i].Option.Class, want)
			}
		}
		if js[2].Err != apperr.NoFormat || js[2].HasOption {
			t.Errorf("%s: no-MP4 item = %+v", c.pref, js[2])
		}
		for _, o := range js[2].Options {
			if o.Kind == planner.Video || o.Container == planner.MP4 {
				t.Errorf("%s: no-MP4 item offers %+v", c.pref, o)
			}
		}
		m.Shutdown(context.Background())
	}
}

// TestSilentVideoWaitsForConsent is review P2-02: a video whose source has
// no sound waits in NeedsAction, single or bulk, and nothing is
// transferred until the user agrees for that job; only the job agreed to
// runs with AllowNoAudio, Cancel transfers nothing, and the other items go
// on (PRD 6.2).
func TestSilentVideoWaitsForConsent(t *testing.T) {
	silent := planner.Options(&platform.Media{Streams: []platform.Stream{
		{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}})
	if len(silent) != 1 || !silent[0].NoAudio {
		t.Fatal("the fixture should be a silent video")
	}
	f := newFake()
	f.byID = map[string][]planner.Option{"silentaaaaa": silent, "silentbbbbb": silent}
	m := New(f, 2)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/silentaaaaa\nhttps://youtu.be/silentbbbbb\nhttps://youtu.be/soundccccc1"), planner.Auto, "D:/out")
	js := waitFor(t, m, "two wait for consent", func(js []Job) bool {
		return len(js) == 3 && js[0].State == NeedsAction && js[1].State == NeedsAction && js[2].State == Downloading
	})
	for _, j := range js[:2] {
		if !j.Silent || j.Err != "" {
			t.Fatalf("silent item = %+v", j)
		}
	}
	// The item with sound goes on meanwhile.
	f.release <- struct{}{}
	waitFor(t, m, "sound item done", func(js []Job) bool { return js[2].State == Done })

	if err := m.AllowNoAudio(js[2].ID); err == nil {
		t.Error("consent accepted for a job that waits for none")
	}
	if err := m.AllowNoAudio(js[0].ID); err != nil {
		t.Fatal(err)
	}
	f.inRun(t, 1)
	m.Cancel(js[1].ID)
	f.release <- struct{}{}
	js = waitFor(t, m, "agreed done, other canceled", func(js []Job) bool { return js[0].State == Done && js[1].State == Canceled })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.quiet["silentaaaaa"] {
		t.Error("the job agreed to ran without AllowNoAudio")
	}
	if _, ran := f.quiet["silentbbbbb"]; ran {
		t.Error("the canceled silent job was transferred")
	}
	if f.quiet["soundccccc1"] {
		t.Error("a job with sound ran with AllowNoAudio")
	}
}

// TestSilentChosenWaitsForConsent: a silent option chosen on the result,
// or picked for a job that asked for a choice, waits for consent too.
func TestSilentChosenWaitsForConsent(t *testing.T) {
	silent := planner.Options(&platform.Media{Streams: []platform.Stream{
		{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}})
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	j, err := m.AddChosen(media("silentddddd"), silent[0], "D:/out")
	if err != nil || j.State != NeedsAction || !j.Silent {
		t.Fatalf("chosen silent job = %+v, %v", j, err)
	}
	f.byID = map[string][]planner.Option{"silenteeeee": silent}
	m.AddLines(link.Lines("https://youtu.be/silenteeeee"), planner.Up480, "D:/out")
	js := waitFor(t, m, "asks for a choice", func(js []Job) bool { return len(js) == 2 && js[1].State == NeedsAction && js[1].Err == apperr.NoFormat })
	if err := m.Choose(js[1].ID, silent[0].ID); err != nil {
		t.Fatal(err)
	}
	js = m.Snapshot()
	if js[1].State != NeedsAction || !js[1].Silent {
		t.Fatalf("chosen silent option = %+v", js[1])
	}
	m.Cancel(js[0].ID)
	m.Cancel(js[1].ID)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.order) != 0 {
		t.Errorf("transfers started: %v", f.order)
	}
}
