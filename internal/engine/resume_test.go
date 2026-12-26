package engine

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/planner"
)

// Phase 4: a job stopped to go on later keeps what it saved, and goes on
// only with the same representation (PRD 8.2, 14.1 U15, U16).

type saves struct {
	mu   sync.Mutex
	last Checkpoint
	all  []Checkpoint
}

func (s *saves) add(cp Checkpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = cp
	s.all = append(s.all, cp)
}

func (s *saves) get() Checkpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func lookupJob(t *testing.T, e *Engine, dir, key string) Job {
	t.Helper()
	e.MaxChunk = 4096 // several ranges per track
	e.Now = func() time.Time { return time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC) }
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, err := planner.Choose(lk.Options, planner.Auto)
	if err != nil {
		t.Fatal(err)
	}
	return Job{Media: lk.Media, Option: opt, Dir: dir, Key: key}
}

func fileHash(t *testing.T, p string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

// stopAfter runs job until part of a track is saved, then stops it to go
// on later, and returns the last resume point.
func stopAfter(t *testing.T, e *Engine, job Job) Checkpoint {
	t.Helper()
	var sv saves
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	// Stopped at the first range saved of a track not yet complete, so
	// that at least one track stops part way.
	job.Saved = func(cp Checkpoint) {
		sv.add(cp)
		for _, tr := range cp.Tracks {
			if tr.Stored > 0 && tr.Stored < tr.Size {
				cancel(ErrStopped)
			}
		}
	}
	_, err := e.Run(ctx, job, nil)
	if err == nil {
		t.Fatal("the run was not stopped")
	}
	cp := sv.get()
	stored := int64(0)
	for _, tr := range cp.Tracks {
		stored += tr.Stored
	}
	if stored == 0 {
		t.Fatalf("nothing saved before the stop: %+v", cp)
	}
	return cp
}

func TestRefusedTransferKeepsPartialTracks(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	job := lookupJob(t, e, t.TempDir(), "aa0301")
	cp := stopAfter(t, e, job)
	job.Resume = &cp
	f.refuse403.Store(2)
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.SourceRefused) {
		t.Fatalf("wanted refusal, got %v", err)
	}
	for _, tr := range cp.Tracks {
		if tr.Stored == 0 {
			continue
		}
		st, err := os.Stat(filepath.Join(WorkDir(job.Dir, job.Key), tr.File))
		if err != nil || st.Size() < tr.Stored {
			t.Fatalf("missing saved track %s: %v", tr.File, err)
		}
	}
	before := f.ranged.Load()
	result, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	var left int64
	for _, tr := range cp.Tracks {
		left += tr.Size - tr.Stored
	}
	if got := f.ranged.Load() - before; got > left {
		t.Errorf("downloaded %d bytes, only %d left", got, left)
	}
	whole, err := e.Run(context.Background(), lookupJob(t, e, t.TempDir(), "aa0302"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, result.Path) != fileHash(t, whole.Path) {
		t.Fatal("resumed output differs")
	}
}

func TestStoppedRunGoesOnToTheSameFile(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	// The reference: one run from start to end.
	whole, err := e.Run(context.Background(), lookupJob(t, e, t.TempDir(), "aa01"), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := fileHash(t, whole.Path)

	dir := t.TempDir()
	cp := stopAfter(t, e, lookupJob(t, e, dir, "aa02"))
	work := WorkDir(dir, "aa02")
	for _, tr := range cp.Tracks {
		st, err := os.Stat(filepath.Join(work, tr.File))
		if err != nil || st.Size() < tr.Stored {
			t.Fatalf("resume point ahead of the data: %+v, %v", tr, err)
		}
	}
	before := f.ranged.Load()
	job := lookupJob(t, e, dir, "aa02") // Keepin restarted: the link is read again
	job.Resume = &cp
	res, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stored, size int64
	for _, tr := range cp.Tracks {
		stored += tr.Stored
		size += tr.Size
	}
	if got := f.ranged.Load() - before; got > size-stored {
		t.Errorf("going on downloaded %d bytes; %d were left", got, size-stored)
	}
	if fileHash(t, res.Path) != want {
		t.Error("the resumed result differs from the whole one")
	}
	if _, err := os.Stat(work); err == nil {
		t.Error("the job folder stayed after the job ended")
	}
}

// A connection cut within every range: each run goes on from the last, and
// the file is the one a whole run gives (0.5.2, bug 13).
func TestCutConnectionsStillReachTheEnd(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	e.Downloader.Sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	whole, err := e.Run(context.Background(), lookupJob(t, e, t.TempDir(), "aa11"), nil)
	if err != nil {
		t.Fatal(err)
	}
	f.cut.Store(1000)
	var sv saves
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "aa12")
	e.MaxChunk = 1 << 20 // the whole track is one range
	job.Saved = sv.add
	last := int64(0)
	for range 200 {
		res, err := e.Run(context.Background(), job, nil)
		if err == nil {
			if fileHash(t, res.Path) != fileHash(t, whole.Path) {
				t.Error("the result put together from cut ranges differs")
			}
			return
		}
		if !apperr.Is(err, apperr.Offline) {
			t.Fatal(err)
		}
		cp, now := sv.get(), int64(0)
		for _, tr := range cp.Tracks {
			now += tr.Stored
		}
		if now <= last {
			t.Fatalf("a run moved no further than %d bytes", last)
		}
		last, job.Resume = now, &cp
	}
	t.Fatal("never finished")
}

func TestGoingOnNeedsTheSameRepresentation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(f *fakeYouTube, work string, cp *Checkpoint)
	}{
		{"another version", func(f *fakeYouTube, _ string, _ *Checkpoint) { f.version = "9" }},
		{"another etag", func(f *fakeYouTube, _ string, _ *Checkpoint) { f.etag.Store(`"b"`) }},
		{"a shorter local file", func(f *fakeYouTube, work string, cp *Checkpoint) {
			for _, tr := range cp.Tracks {
				if tr.Stored > 0 {
					os.Truncate(filepath.Join(work, tr.File), tr.Stored-1)
				}
			}
		}},
		{"another format", func(f *fakeYouTube, _ string, cp *Checkpoint) { cp.OptionID = "a-m4a" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.etag.Store(`"a"`)
			e := newEngine(f)
			dir := t.TempDir()
			cp := stopAfter(t, e, lookupJob(t, e, dir, "bb01"))
			work := WorkDir(dir, "bb01")
			tc.change(f, work, &cp)
			job := lookupJob(t, e, dir, "bb01")
			job.Resume = &cp
			before := f.ranged.Load()
			_, err := e.Run(context.Background(), job, nil)
			if apperr.CodeOf(err) != apperr.RestartNeeded {
				t.Fatalf("err = %v, want restart_needed", err)
			}
			if f.ranged.Load() != before {
				t.Error("bytes were added to a source that changed")
			}
			if _, err := os.Stat(work); err != nil {
				t.Error("the saved bytes went before the user decided (PRD 8.2.4)")
			}
		})
	}
}

func TestCancelRemovesWhatWasSaved(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "cc01")
	ctx, cancel := context.WithCancel(context.Background())
	_, err := e.Run(ctx, job, func(p Progress) {
		if p.Stage == StageDownloading && p.Done > 0 {
			cancel()
		}
	})
	if apperr.CodeOf(err) != apperr.Canceled {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a canceled job left %v", entries)
	}
}

// Cut off while joining: the complete tracks are joined again, none is
// downloaded again (PRD 8.2.5).
func TestCompleteTracksAreNotDownloadedAgain(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	var sv saves
	job := lookupJob(t, e, dir, "dd01")
	job.Saved = sv.add
	ctx, cancel := context.WithCancelCause(context.Background())
	_, err := e.Run(ctx, job, func(p Progress) {
		if p.Stage == StageMuxing {
			cancel(ErrStopped)
		}
	})
	if err == nil {
		// A fast join can finish before the stop is seen.
		t.Skip("the join ended before it could be stopped")
	}
	cp := sv.get()
	before := f.ranged.Load()
	job = lookupJob(t, e, dir, "dd01")
	job.Resume = &cp
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.ranged.Load() - before; got != 0 {
		t.Errorf("%d media bytes downloaded again", got)
	}
}

// The name is claimed and saved before the result moves into it, so a
// run cut off there is settled once (PRD 10.2, 14.1 U16).
func TestFinalizingSavesTheClaimFirst(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	var sv saves
	job := lookupJob(t, e, dir, "ee01")
	job.Saved = sv.add
	res, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	var claim *Checkpoint
	for i := range sv.all {
		if sv.all[i].Final != "" {
			claim = &sv.all[i]
			break
		}
	}
	if claim == nil || claim.Final != res.Path || claim.Out == "" || claim.Size != res.Size {
		t.Fatalf("claim = %+v, result %s", claim, res.Path)
	}
}

func TestSettleMakesOneResult(t *testing.T) {
	setup := func(t *testing.T) (*Engine, string, Checkpoint) {
		f := newFake(t)
		e := newEngine(f)
		dir := t.TempDir()
		work := WorkDir(dir, "ff01")
		os.MkdirAll(work, 0o755)
		os.WriteFile(filepath.Join(work, "out.mp4"), []byte("verified result"), 0o644)
		final := filepath.Join(dir, "Klip.mp4")
		return e, dir, Checkpoint{Out: "out.mp4", Final: final, Size: int64(len("verified result"))}
	}
	results := func(dir string) []string {
		var names []string
		entries, _ := os.ReadDir(dir)
		for _, x := range entries {
			names = append(names, x.Name())
		}
		return names
	}
	t.Run("claimed, not moved", func(t *testing.T) {
		e, dir, cp := setup(t)
		os.WriteFile(cp.Final, nil, 0o644)
		res, err := e.Settle(dir, "ff01", cp)
		if err != nil || res.Path != cp.Final || res.Size != cp.Size {
			t.Fatalf("%+v %v", res, err)
		}
		if got := results(dir); len(got) != 1 {
			t.Errorf("files = %v", got)
		}
	})
	t.Run("moved", func(t *testing.T) {
		e, dir, cp := setup(t)
		os.Rename(filepath.Join(WorkDir(dir, "ff01"), "out.mp4"), cp.Final)
		res, err := e.Settle(dir, "ff01", cp)
		if err != nil || res.Path != cp.Final {
			t.Fatalf("%+v %v", res, err)
		}
		if got := results(dir); len(got) != 1 {
			t.Errorf("files = %v", got)
		}
	})
	t.Run("claim removed", func(t *testing.T) {
		e, dir, cp := setup(t)
		res, err := e.Settle(dir, "ff01", cp)
		if err != nil || res.Path != cp.Final {
			t.Fatalf("%+v %v", res, err)
		}
	})
	t.Run("gone", func(t *testing.T) {
		e, dir, cp := setup(t)
		os.RemoveAll(WorkDir(dir, "ff01"))
		if _, err := e.Settle(dir, "ff01", cp); apperr.CodeOf(err) != apperr.RestartNeeded {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("outside its folder", func(t *testing.T) {
		e, dir, cp := setup(t)
		cp.Final = filepath.Join(t.TempDir(), "elsewhere.mp4")
		if _, err := e.Settle(dir, "ff01", cp); apperr.CodeOf(err) != apperr.RestartNeeded {
			t.Fatalf("err = %v", err)
		}
		cp.Final, cp.Out = filepath.Join(dir, "Klip.mp4"), "../x"
		if _, err := e.Settle(dir, "ff01", cp); apperr.CodeOf(err) != apperr.RestartNeeded {
			t.Fatalf("err = %v", err)
		}
	})
}

// A result gone after the name was claimed leaves no empty file behind
// (review of Phase 4).
func TestSettleRemovesAnEmptyClaim(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	os.MkdirAll(WorkDir(dir, "ab01"), 0o755)
	final := filepath.Join(dir, "Klip.mp4")
	os.WriteFile(final, nil, 0o644)
	if _, err := e.Settle(dir, "ab01", Checkpoint{Out: "out.mp4", Final: final, Size: 15}); apperr.CodeOf(err) != apperr.RestartNeeded {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(final); err == nil {
		t.Error("the empty claim stayed")
	}
}

// Streams that state no size: a track saved whole is known as whole by
// the size the server told, and is not asked for again (review of
// Phase 4).
func TestCompleteTrackOfUnknownSizeGoesOn(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "ab02")
	real := make([]int64, len(job.Option.Streams))
	unsized := func(j *Job) {
		j.Option.Streams = append(j.Option.Streams[:0:0], j.Option.Streams...)
		for i := range j.Option.Streams {
			real[i] = max(real[i], j.Option.Streams[i].Size)
			j.Option.Streams[i].Size = 0
		}
	}
	unsized(&job)
	var sv saves
	ctx, cancel := context.WithCancelCause(context.Background())
	job.Saved = func(cp Checkpoint) {
		sv.add(cp)
		whole, part := false, false
		for i, tr := range cp.Tracks {
			whole = whole || tr.Stored == real[i]
			part = part || (tr.Stored > 0 && tr.Stored < real[i])
		}
		if whole && part {
			cancel(ErrStopped)
		}
	}
	if _, err := e.Run(ctx, job, nil); err == nil {
		t.Skip("both tracks finished before the stop")
	}
	cp := sv.get()
	again := lookupJob(t, e, dir, "ab02")
	unsized(&again)
	again.Resume = &cp
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatalf("going on: %v (resume point %+v)", err, cp.Tracks)
	}
}

// A folder, or a file in it, that cannot be written keeps what was saved,
// and the job goes on once it can (0.5.2, bug 12).
func TestDeniedFolderKeepsPartialTracks(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	whole, err := e.Run(context.Background(), lookupJob(t, e, t.TempDir(), "ac01"), nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "drive")
	job := lookupJob(t, e, dir, "ac02")
	cp := stopAfter(t, e, job)
	job.Resume = &cp
	denied := func(what string) {
		t.Helper()
		if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.FolderDenied) {
			t.Fatalf("%s: err = %v, want folder_denied", what, err)
		}
	}
	// The drive is away: its folder cannot even be made.
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir, nil, 0o644)
	denied("folder away")
	os.Remove(dir)
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	// Back, and the unfinished files cannot be written.
	files, _ := filepath.Glob(filepath.Join(WorkDir(dir, "ac02"), "src*"))
	for _, p := range files {
		os.Chmod(p, 0o444)
	}
	denied("files locked")
	for _, p := range files {
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatalf("a saved track went: %v", err)
		}
	}
	before := f.ranged.Load()
	res, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	var left int64
	for _, tr := range cp.Tracks {
		left += tr.Size - tr.Stored
	}
	if got := f.ranged.Load() - before; got > left {
		t.Errorf("downloaded %d bytes, only %d were left", got, left)
	}
	if fileHash(t, res.Path) != fileHash(t, whole.Path) {
		t.Error("the resumed result differs")
	}
}

// A run that ended before any byte was saved goes on as a new one, whatever
// the source offers by then: there is nothing to ask the user about.
func TestGoingOnWithNothingSaved(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "bb02")
	if err := os.Mkdir(WorkDir(dir, "bb02"), 0o755); err != nil {
		t.Fatal(err)
	}
	job.Resume = &Checkpoint{OptionID: job.Option.ID + "-muxed", Tracks: []Track{{File: "src0.mp4", Identity: "other"}}}
	if _, err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatal(err)
	}
}
