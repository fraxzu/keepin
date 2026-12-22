package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// Phase 4: the queue kept between runs, pause and resume, waiting for the
// network, and recovery without a second copy (PRD 4.4, 8, 10.2).

// cpEngine records the resume point each run gets and saves one, fails a
// run as told a number of times, and settles as told.
type cpEngine struct {
	*fakeEngine
	mu      sync.Mutex
	resumes []*engine.Checkpoint
	keys    []string
	failN   map[string]int // run failures left, by media ID
	failErr map[string]error
	settle  func(dir, key string, cp engine.Checkpoint) (*engine.Result, error)
}

func newCP() *cpEngine {
	return &cpEngine{fakeEngine: newFake(), failN: map[string]int{}, failErr: map[string]error{}}
}

func (c *cpEngine) Run(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error) {
	c.mu.Lock()
	c.resumes = append(c.resumes, job.Resume)
	c.keys = append(c.keys, job.Key)
	fail := c.failN[job.Media.ID] > 0
	if fail {
		c.failN[job.Media.ID]--
	}
	err := c.failErr[job.Media.ID]
	c.mu.Unlock()
	if job.Saved != nil {
		job.Saved(engine.Checkpoint{OptionID: job.Option.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 500}}})
	}
	if fail {
		return nil, err
	}
	return c.fakeEngine.Run(ctx, job, progress)
}

func (c *cpEngine) Settle(dir, key string, cp engine.Checkpoint) (*engine.Result, error) {
	if c.settle == nil {
		return nil, apperr.New(apperr.RestartNeeded, "gone")
	}
	return c.settle(dir, key, cp)
}

func (c *cpEngine) lastResume() *engine.Checkpoint {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.resumes) == 0 {
		return nil
	}
	return c.resumes[len(c.resumes)-1]
}

// memStore keeps the last queue saved, as JSON.
type memStore struct {
	mu   sync.Mutex
	last []byte
	n    int
	err  error
}

func (s *memStore) Save(q Saved) error {
	b, _ := json.Marshal(q)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	if s.err != nil {
		return s.err
	}
	s.last = b
	return nil
}

func (s *memStore) saved(t *testing.T) Saved {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var q Saved
	if err := json.Unmarshal(s.last, &q); err != nil {
		t.Fatalf("saved queue: %v", err)
	}
	return q
}

func (s *memStore) raw() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.last)
}

func optWithURL() planner.Option {
	return planner.Option{ID: "v1080-h264", Kind: planner.Video, Container: planner.MP4, Class: 1080,
		Streams: []platform.Stream{{ID: "137", URL: "https://media.example/secret-signature", Header: http.Header{"Cookie": {"secret-cookie"}}, Size: 1000, Identity: "lm1"}}}
}

func TestPauseKeepsTheResumePoint(t *testing.T) {
	c := newCP()
	m := New(c, 2)
	j, _ := m.AddChosen(media("pausepause1"), optWithURL(), t.TempDir())
	c.inRun(t, 1)
	if js := m.Snapshot(); !js[0].Pausable {
		t.Fatalf("a transfer of Keepin's own is not pausable: %+v", js[0])
	}
	m.Pause(j.ID)
	waitFor(t, m, "paused", func(js []Job) bool { return js[0].State == Paused && !js[0].Interrupted })
	m.Resume(j.ID)
	c.inRun(t, 1)
	if cp := c.lastResume(); cp == nil || cp.Tracks[0].Stored != 500 {
		t.Fatalf("resumed without its saved point: %+v", cp)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
	if c.keys[0] != c.keys[1] || c.keys[0] == "" {
		t.Errorf("the job's folder changed between runs: %v", c.keys)
	}
}

// After Android kills the process, resuming starts with a fresh lookup.
// A refused lookup must not forget the saved tracks, even across another exit.
func TestRefusedLookupPreservesResumeAfterRestart(t *testing.T) {
	const url = "https://www.youtube.com/watch?v=restoredone"
	c := newCP()
	c.fail["lookup:"+url] = &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.VerifyHuman, Detail: "private diagnostic"}
	opt := stripped(c.options[0])
	cp := &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{
		{File: "src0.mp4", Stored: 500, Size: 1000, ETag: "same"},
	}}
	st := new(memStore)
	m := New(c, 1)
	m.Store = st
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 2, Jobs: []Record{{
		ID: 1, Key: "aa1234", Dir: t.TempDir(), PageURL: url, Option: &opt,
		State: Downloading, Done: 650, Total: 1000, Resume: cp,
	}}})
	m.Resume(1)
	js := waitFor(t, m, "refused", func(js []Job) bool { return js[0].State == Failed })
	if js[0].Err != apperr.SourceRefused || js[0].Done != 500 {
		t.Fatalf("refusal should show the last saved range, got %+v", js[0])
	}
	q := waitSaved(t, st, func(q Saved) bool { return len(q.Jobs) == 1 && q.Jobs[0].State == Failed })
	if q.Jobs[0].Resume == nil || strings.Contains(st.raw(), "private diagnostic") {
		t.Fatal("lost checkpoint or leaked diagnostic")
	}
	if len(c.looked) != 1 {
		t.Fatalf("unexpected automatic retry: %v", c.looked)
	}
	next := newCP()
	restored := New(next, 1)
	restored.Restore(q)
	if j := restored.Snapshot()[0]; j.Refusal != apperr.VerifyHuman || j.Done != 500 {
		t.Fatalf("restored failure: %+v", j)
	}
	restored.Retry(1)
	next.inRun(t, 1)
	if restored.Snapshot()[0].Refusal != 0 {
		t.Error("stale refusal on retry")
	}
	got := next.lastResume()
	if got == nil || got.Tracks[0].Stored != 500 || got.Tracks[0].ETag != "same" {
		t.Fatalf("resume = %+v", got)
	}
	next.release <- struct{}{}
	waitFor(t, restored, "done", func(js []Job) bool { return js[0].State == Done })
}

func TestOldRefusalCounterIsNotACheckpoint(t *testing.T) {
	m := New(newCP(), 1)
	m.Restore(Saved{SchemaVersion: QueueSchema, NextID: 2, Jobs: []Record{{
		ID: 1, Key: "aa12", Dir: t.TempDir(), PageURL: "https://youtu.be/restoredone",
		State: Failed, Err: apperr.SourceRefused, Done: 58600000, Total: 170000000,
	}}})
	if j := m.Snapshot()[0]; j.State != Failed || j.Done != 0 {
		t.Fatalf("stale progress: %+v", j)
	}
}

func TestYtDlpTransfersAreNotPausable(t *testing.T) {
	c := newCP()
	m := New(c, 2)
	opt := optWithURL()
	opt.Streams[0].Fetcher = "yt-dlp"
	j, _ := m.AddChosen(media("tiktokvideo"), opt, t.TempDir())
	c.inRun(t, 1)
	if js := m.Snapshot(); js[0].Pausable {
		t.Error("a yt-dlp transfer offered Jeda")
	}
	m.Pause(j.ID)
	time.Sleep(20 * time.Millisecond)
	if js := m.Snapshot(); js[0].State != Downloading {
		t.Errorf("paused a transfer that would start over: %v", js[0].State)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

// queue.json holds the public link and the resume point, never a media
// URL, a header or a finished job (PRD 10.1, 10.3).
func TestQueueIsSavedWithoutSecrets(t *testing.T) {
	c := newCP()
	st := &memStore{}
	m := New(c, 1)
	m.Store = st
	dir := t.TempDir()
	m.AddChosen(media("savedsaved1"), optWithURL(), dir)
	m.AddChosen(media("savedsaved2"), optWithURL(), dir)
	c.inRun(t, 1)
	waitSaved(t, st, func(q Saved) bool { return len(q.Jobs) == 2 && q.Jobs[0].Resume != nil })
	raw := st.raw()
	for _, secret := range []string{"secret-signature", "secret-cookie", "media.example"} {
		if strings.Contains(raw, secret) {
			t.Errorf("queue.json holds %q: %s", secret, raw)
		}
	}
	if !strings.Contains(raw, "watch?v=savedsaved1") {
		t.Error("queue.json lacks the page link")
	}
	c.release <- struct{}{}
	waitFor(t, m, "first done", func(js []Job) bool { return js[0].State == Done })
	waitSaved(t, st, func(q Saved) bool { return len(q.Jobs) == 1 && q.Jobs[0].MediaID == "savedsaved2" })
	c.release <- struct{}{}
	waitFor(t, m, "second done", func(js []Job) bool { return js[1].State == Done })
	waitSaved(t, st, func(q Saved) bool { return len(q.Jobs) == 0 && q.NextID == 2 })
}

func waitSaved(t *testing.T, st *memStore, cond func(Saved) bool) Saved {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st.raw() != "" {
			if q := st.saved(t); cond(q) {
				return q
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("queue never saved as expected: %s", st.raw())
	return Saved{}
}

// Put back after a restart, jobs wait for Lanjutkan before using the
// network, then go on from their saved point with the format chosen
// before (PRD 4.4).
func TestRestoreWaitsForTheUser(t *testing.T) {
	c := newCP()
	m := New(c, 2)
	dir := t.TempDir()
	opt := stripped(optWithURL())
	cp := &engine.Checkpoint{OptionID: opt.ID, Tracks: []engine.Track{{File: "src0.mp4", Size: 1000, Stored: 700}}}
	m.Restore(Saved{SchemaVersion: 1, NextID: 7, NextGroup: 2, Jobs: []Record{
		{ID: 5, Key: "abc123", Title: "Judul restoredone", Platform: "youtube", PageURL: "https://www.youtube.com/watch?v=restoredone",
			MediaID: "restoredone", Option: &opt, Dir: dir, State: Downloading, Attempt: 2, Resume: cp, Done: 700, Total: 1000},
		{ID: 6, Key: "abc124", Group: 2, Line: 1, Title: "x", Platform: "youtube", PageURL: "https://www.youtube.com/watch?v=restoredtwo",
			MediaID: "restoredtwo", Dir: dir, State: Looking, Pref: string(planner.Up1080)},
		{ID: 4, Key: "abc125", Title: "y", Platform: "youtube", PageURL: "https://www.youtube.com/watch?v=restoredfai",
			Dir: dir, State: Failed, Err: apperr.Unavailable},
		{ID: 9, Key: "../../x", Dir: dir, State: Waiting}, // not a key: dropped
	}})
	js := m.Snapshot()
	if len(js) != 3 || js[0].State != Paused || !js[0].Interrupted || js[1].State != Paused || js[2].State != Failed {
		t.Fatalf("restored: %+v", js)
	}
	if m.Pending() != 2 {
		t.Errorf("pending = %d", m.Pending())
	}
	time.Sleep(30 * time.Millisecond)
	c.mu.Lock()
	looked := len(c.looked)
	c.mu.Unlock()
	if looked != 0 {
		t.Fatal("restored jobs used the network before the user said so")
	}
	m.ResumeAll()
	c.inRun(t, 2) // both read their links again and go on
	c.mu.Lock()
	var got *engine.Checkpoint
	for _, r := range c.resumes {
		if r != nil {
			got = r
		}
	}
	c.mu.Unlock()
	if got == nil || got.Tracks[0].Stored != 700 {
		t.Fatalf("not resumed from its saved point: %+v", got)
	}
	if js := m.Snapshot(); js[0].OptionID != "v1080-h264" || js[0].ID != 5 || js[0].Attempt != 2 {
		t.Errorf("job changed: %+v", js[0])
	}
	if j, _ := m.AddChosen(media("newjobnewj1"), opt1080, dir); j.ID != 8 {
		t.Errorf("new job ID %d after a restored queue with next 7", j.ID)
	}
}

// A job cut off while finalizing is settled at once and counted once.
func TestRestoreSettlesTheFinalMove(t *testing.T) {
	c := newCP()
	dir := t.TempDir()
	c.settle = func(d, key string, cp engine.Checkpoint) (*engine.Result, error) {
		return &engine.Result{Path: cp.Final, Size: cp.Size}, nil
	}
	m := New(c, 2)
	var mu sync.Mutex
	var done []Job
	m.OnDone = func(j Job) { mu.Lock(); done = append(done, j); mu.Unlock() }
	rec := Record{ID: 3, Key: "def456", Title: "Judul", Platform: "youtube", PageURL: "https://youtu.be/finalfinal1", Dir: dir, State: Finalizing,
		Resume: &engine.Checkpoint{Out: "out.mp4", Final: filepath.Join(dir, "Judul.mp4"), Size: 42}}
	m.Restore(Saved{SchemaVersion: 1, NextID: 3, Jobs: []Record{rec}})
	m.Restore(Saved{SchemaVersion: 1, NextID: 3, Jobs: []Record{rec}}) // the same job again: ignored
	js := m.Snapshot()
	if len(js) != 1 || js[0].State != Done || js[0].Path != rec.Resume.Final {
		t.Fatalf("settled: %+v", js)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(done) != 1 || done[0].Key != "def456" {
		t.Errorf("OnDone = %+v", done)
	}
	// Not settled: the user decides on a new start.
	c.settle = nil
	m2 := New(c, 2)
	m2.Restore(Saved{SchemaVersion: 1, Jobs: []Record{rec}})
	if js := m2.Snapshot(); js[0].State != NeedsAction || js[0].Err != apperr.RestartNeeded {
		t.Errorf("unsettled: %+v", js[0])
	}
}

func TestOfflineWaitsAndTriesAgain(t *testing.T) {
	c := newCP()
	c.failN["netnetnet01"], c.failErr["netnetnet01"] = 1, apperr.New(apperr.Offline, "reset")
	m := New(c, 2)
	m.NetWaits = []time.Duration{40 * time.Millisecond}
	m.AddChosen(media("netnetnet01"), optWithURL(), t.TempDir())
	js := waitFor(t, m, "waiting for the network", func(js []Job) bool { return js[0].State == WaitingNetwork })
	if js[0].RetryAt.IsZero() || js[0].Err != apperr.Offline {
		t.Errorf("no next try shown: %+v", js[0])
	}
	c.inRun(t, 1) // tried again by itself
	if r := c.lastResume(); r == nil {
		t.Error("the new try did not go on from the saved point")
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

func TestFullDiskAsksForAnotherFolder(t *testing.T) {
	c := newCP()
	c.failN["fulldisk001"], c.failErr["fulldisk001"] = 1, apperr.New(apperr.DiskFull, "no space")
	m := New(c, 2)
	old, next := t.TempDir(), t.TempDir()
	j, _ := m.AddChosen(media("fulldisk001"), optWithURL(), old)
	waitFor(t, m, "asks", func(js []Job) bool { return js[0].State == NeedsAction && js[0].Err == apperr.DiskFull })
	work := engine.WorkDir(old, j.Key)
	os.MkdirAll(work, 0o755)
	m.ChangeDir(j.ID, next)
	c.inRun(t, 1)
	if js := m.Snapshot(); js[0].Dir != next {
		t.Errorf("dir = %s", js[0].Dir)
	}
	if r := c.lastResume(); r != nil {
		t.Error("the new folder went on from the old folder's bytes")
	}
	if _, err := os.Stat(work); err == nil {
		t.Error("the old folder's temporary files stayed")
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

func TestStartOverAfterTheSourceChanged(t *testing.T) {
	c := newCP()
	c.failN["changed0001"], c.failErr["changed0001"] = 1, apperr.New(apperr.RestartNeeded, "another version")
	m := New(c, 2)
	dir := t.TempDir()
	j, _ := m.AddChosen(media("changed0001"), optWithURL(), dir)
	waitFor(t, m, "asks", func(js []Job) bool { return js[0].State == NeedsAction && js[0].Err == apperr.RestartNeeded })
	work := engine.WorkDir(dir, j.Key)
	os.MkdirAll(work, 0o755)
	if _, err := os.Stat(work); err != nil {
		t.Fatal(err)
	}
	m.StartOver(j.ID)
	c.inRun(t, 1)
	if r := c.lastResume(); r != nil {
		t.Error("a new start went on from the old bytes")
	}
	if _, err := os.Stat(work); err == nil {
		t.Error("the old bytes stayed after Unduh dari awal")
	}
	if js := m.Snapshot(); js[0].Attempt != 2 {
		t.Errorf("attempt = %d", js[0].Attempt)
	}
	c.release <- struct{}{}
	waitFor(t, m, "done", func(js []Job) bool { return js[0].State == Done })
}

func TestCancelAndRemoveClearTheirFiles(t *testing.T) {
	c := newCP()
	dir := t.TempDir()
	m := New(c, 2)
	m.Restore(Saved{SchemaVersion: 1, Jobs: []Record{
		{ID: 1, Key: "aa0001", PageURL: "https://youtu.be/cancelcanc1", Dir: dir, State: Paused},
		{ID: 2, Key: "aa0002", PageURL: "https://youtu.be/removeremo1", Dir: dir, State: Paused},
	}})
	for _, k := range []string{"aa0001", "aa0002"} {
		os.MkdirAll(engine.WorkDir(dir, k), 0o755)
	}
	m.Cancel(1)
	m.Remove(2)
	for _, k := range []string{"aa0001", "aa0002"} {
		if _, err := os.Stat(engine.WorkDir(dir, k)); err == nil {
			t.Errorf("%s's temporary files stayed", k)
		}
	}
	if js := m.Snapshot(); len(js) != 1 || js[0].State != Canceled {
		t.Errorf("jobs = %+v", js)
	}
}

func TestClosingKeepsTheQueue(t *testing.T) {
	c := newCP()
	c.lookupBlock = true
	st := &memStore{}
	m := New(c, 2)
	m.Store = st
	dir := t.TempDir()
	m.AddChosen(media("closeclose1"), optWithURL(), dir)
	m.AddLines(link.Lines("https://youtu.be/closeclose2"), planner.Auto, dir)
	waitFor(t, m, "busy", func(js []Job) bool { return js[0].State == Downloading && js[1].State == Looking })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	q := st.saved(t)
	if len(q.Jobs) != 2 || q.Jobs[0].State != Paused || q.Jobs[0].Resume == nil || q.Jobs[1].State != Paused {
		t.Fatalf("saved at close: %s", st.raw())
	}
}

func TestSaveFailureIsReported(t *testing.T) {
	c := newCP()
	st := &memStore{err: errors.New("disk refused")}
	m := New(c, 1)
	m.Store = st
	m.AddChosen(media("savefail001"), optWithURL(), t.TempDir())
	deadline := time.Now().Add(3 * time.Second)
	for m.SaveErr() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if m.SaveErr() == nil {
		t.Fatal("a failed save went unreported")
	}
	st.mu.Lock()
	st.err = nil
	st.mu.Unlock()
	m.Pause(1)
	for m.SaveErr() != nil && time.Now().Before(deadline.Add(3*time.Second)) {
		time.Sleep(5 * time.Millisecond)
	}
	if m.SaveErr() != nil {
		t.Error("the error stayed after a save succeeded")
	}
}

// queue.json of a newer Keepin is never written; a damaged one is kept
// beside the first save (PRD 10.2).
func TestQueueFileRules(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "queue.json")
	newer := `{"schemaVersion":2,"jobs":"elsewhere"}`
	os.WriteFile(p, []byte(newer), 0o644)
	fs := NewFileStore(p, nil)
	if _, err := fs.Load(); !errors.Is(err, fsutil.ErrNewerFile) {
		t.Fatalf("newer: %v", err)
	}
	if err := fs.Save(Saved{SchemaVersion: 1}); !errors.Is(err, fsutil.ErrNewerFile) {
		t.Fatalf("saved over a newer queue: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != newer {
		t.Fatal("newer queue rewritten")
	}
	os.WriteFile(p, []byte(`{"schemaVersion":1,"jobs":{`), 0o644)
	fs = NewFileStore(p, nil)
	if _, err := fs.Load(); !errors.Is(err, fsutil.ErrDamagedFile) {
		t.Fatalf("damaged: %v", err)
	}
	if err := fs.Save(Saved{SchemaVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p + ".damaged"); string(b) != `{"schemaVersion":1,"jobs":{` {
		t.Errorf("damaged copy = %q", b)
	}
	fs = NewFileStore(p, nil)
	if q, err := fs.Load(); err != nil || q.SchemaVersion != 1 {
		t.Errorf("after the save: %+v %v", q, err)
	}
}

// A job the user paused stays paused after a restart, and Lanjutkan for
// the jobs Keepin's closing stopped leaves it (PRD 4.4).
func TestUserPauseOutlastsARestart(t *testing.T) {
	c := newCP()
	st := &memStore{}
	m := New(c, 2)
	m.Store = st
	dir := t.TempDir()
	j, _ := m.AddChosen(media("userpause01"), optWithURL(), dir)
	m.AddChosen(media("closedrun01"), optWithURL(), dir)
	c.inRun(t, 2)
	m.Pause(j.ID)
	waitFor(t, m, "paused", func(js []Job) bool { return js[0].State == Paused })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m.Shutdown(ctx)
	q := st.saved(t)
	if q.Jobs[0].Interrupted || !q.Jobs[1].Interrupted {
		t.Fatalf("saved: %s", st.raw())
	}
	m2 := New(c, 2)
	m2.Restore(q)
	if js := m2.Snapshot(); js[0].State != Paused || js[0].Interrupted || !js[1].Interrupted {
		t.Fatalf("restored: %+v", js)
	}
	if m2.Pending() != 1 {
		t.Errorf("pending = %d", m2.Pending())
	}
	m2.ResumeAll()
	c.inRun(t, 1)
	if js := m2.Snapshot(); js[0].State != Paused {
		t.Errorf("Lanjutkan went on with a job the user paused: %v", js[0].State)
	}
	c.release <- struct{}{}
}

// U13: a hundred links in one paste, with duplicates and lines to fix,
// each valid line a job in its order with the quality of the moment, and
// the queue saved whole (PRD 14.1).
func TestHundredLinksInOnePaste(t *testing.T) {
	c := newCP()
	c.lookupBlock = true // nothing finishes meanwhile
	dir := t.TempDir()
	fs := NewFileStore(filepath.Join(t.TempDir(), "queue.json"), nil)
	m := New(c, 2)
	m.Store = fs
	var lines []string
	for i := 0; i < 100; i++ {
		switch {
		case i%25 == 7:
			lines = append(lines, "bukan tautan")
		case i%25 == 9:
			lines = append(lines, "https://example.com/video")
		case i%25 == 11:
			lines = append(lines, fmt.Sprintf("https://youtu.be/hund%07d", i-1)) // the line before, again
		default:
			lines = append(lines, fmt.Sprintf("https://youtu.be/hund%07d", i))
		}
	}
	start := time.Now()
	sum := m.AddLines(link.Lines(strings.Join(lines, "\r\n")), planner.Up720, dir)
	if took := time.Since(start); took > time.Second {
		t.Errorf("queuing a hundred links took %v", took)
	}
	if sum.Queued != 92 || len(sum.Problems) != 8 {
		t.Fatalf("queued %d, problems %d", sum.Queued, len(sum.Problems))
	}
	js := m.Snapshot()
	dups := 0
	for i, j := range js {
		if i > 0 && j.Line <= js[i-1].Line {
			t.Fatalf("out of order at %d: %d after %d", i, j.Line, js[i-1].Line)
		}
		if j.Duplicate {
			dups++
		}
	}
	if dups != 4 {
		t.Errorf("%d duplicates marked, want 4", dups)
	}
	for _, p := range sum.Problems {
		if p.No%25 != 8 && p.No%25 != 10 {
			t.Errorf("problem at line %d", p.No)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m.Shutdown(ctx)
	q, err := fs.Load()
	if err != nil || len(q.Jobs) != 92 || q.Jobs[0].Pref != string(planner.Up720) {
		t.Fatalf("saved %d jobs, %v", len(q.Jobs), err)
	}
}

// U14: one paused, one canceled, one waiting for a component; the others
// run, and nothing of the canceled one goes on.
func TestPauseCancelAndWaitLetOthersRun(t *testing.T) {
	c := newCP()
	m := New(c, 2)
	miss := &missing{m: map[string]bool{"ffmpeg": true}}
	m.Missing = miss.has
	dir := t.TempDir()
	mp3 := optWithURL()
	mp3.ID, mp3.Tool, mp3.Container = "a-mp3", "ffmpeg", planner.MP3
	a, _ := m.AddChosen(media("othersaaaa1"), optWithURL(), dir)
	b, _ := m.AddChosen(media("othersbbbb1"), optWithURL(), dir)
	w, _ := m.AddChosen(media("othersmp3a1"), mp3, dir)
	d, _ := m.AddChosen(media("othersdddd1"), optWithURL(), dir)
	c.inRun(t, 2) // a and b
	m.Pause(a.ID)
	m.Cancel(b.ID)
	js := waitFor(t, m, "two more run", func(js []Job) bool {
		return js[0].State == Paused && js[1].State == Canceled && js[3].State == Downloading
	})
	if js[2].State != WaitingTool {
		t.Errorf("the MP3 job does not wait for FFmpeg: %v", js[2].State)
	}
	c.release <- struct{}{}
	waitFor(t, m, "the fourth done", func(js []Job) bool { return js[3].State == Done })
	c.mu.Lock()
	runs := len(c.keys)
	c.mu.Unlock()
	if runs != 3 {
		t.Errorf("%d runs: the canceled job ran again, or the paused one went on", runs)
	}
	_ = w
	_ = d
}

// U16: Keepin stopped while saving queue.json leaves the old file whole.
func TestStopWhileSavingKeepsAWholeQueue(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "queue.json")
	fs := NewFileStore(p, nil)
	first := Saved{SchemaVersion: 1, NextID: 1, Jobs: []Record{{ID: 1, Key: "aa", PageURL: "https://youtu.be/firstfirst1", Dir: dir, State: Paused}}}
	if err := fs.Save(first); err != nil {
		t.Fatal(err)
	}
	// The move never happens: as if the process died between writing the
	// new copy and replacing the file.
	broken := NewFileStore(p, func(src, dst string) error { return errors.New("stopped") })
	if err := broken.Save(Saved{SchemaVersion: 1, NextID: 2}); err == nil {
		t.Fatal("a failed replace reported success")
	}
	q, err := NewFileStore(p, nil).Load()
	if err != nil || q.NextID != 1 || len(q.Jobs) != 1 {
		t.Fatalf("after the stop: %+v %v", q, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("left beside the queue: %v", names)
	}
}

// A paused job shows the bytes confirmed on disk, not those of a range
// that was under way (found in the real window).
func TestPausedShowsOnlyWhatIsKept(t *testing.T) {
	c := newCP()
	m := New(c, 2)
	j, _ := m.AddChosen(media("keptkept001"), optWithURL(), t.TempDir())
	c.inRun(t, 1)
	m.progress(m.find(j.ID), m.find(j.ID).gen, engine.Progress{Stage: engine.StageDownloading, Done: 900, Total: 1000})
	m.Pause(j.ID)
	js := waitFor(t, m, "paused", func(js []Job) bool { return js[0].State == Paused })
	if js[0].Done != 500 {
		t.Errorf("shows %d bytes kept; 500 are on disk", js[0].Done)
	}
}
