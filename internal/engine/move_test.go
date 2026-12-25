package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

// heldStorage fails the final move as Windows does while another program
// holds the file.
type heldStorage struct {
	portableStorage
	fails atomic.Int32
	moves atomic.Int32
}

func (h *heldStorage) Move(src, dst string) error {
	h.moves.Add(1)
	if h.fails.Add(-1) >= 0 {
		return errors.New("being used by another process")
	}
	return h.portableStorage.Move(src, dst)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range entries {
		out = append(out, x.Name())
	}
	return out
}

// A result held for a moment is moved once it is free (0.5.2, bug 11).
func TestHeldResultIsMovedAgain(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	h := new(heldStorage)
	h.fails.Store(2)
	e.Storage = h
	dir := t.TempDir()
	res, err := e.Run(context.Background(), lookupJob(t, e, dir, "ad01"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != filepath.Base(res.Path) {
		t.Errorf("files = %v", got)
	}
}

// Held for longer, the finished file stays, and the next run only moves it.
func TestHeldResultIsKeptForTheNextRun(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	whole, err := e.Run(context.Background(), lookupJob(t, e, t.TempDir(), "ad02"), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := new(heldStorage)
	h.fails.Store(1 << 20)
	e.Storage = h
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "ad03")
	var sv saves
	job.Saved = sv.add
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("err = %v, want folder_denied", err)
	}
	if n := h.moves.Load(); n != int32(len(moveWaits))+1 {
		t.Errorf("%d tries", n)
	}
	cp := sv.get()
	if cp.Out == "" || cp.Final != "" || cp.Size != whole.Size {
		t.Fatalf("resume point = %+v", cp)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != ".keepin-ad03" {
		t.Fatalf("files = %v, want the job folder alone", got)
	}
	h.fails.Store(0)
	served, players := f.served.Load(), f.players.Load()
	job.Resume = &cp
	var stages []Stage
	res, err := e.Run(context.Background(), job, func(p Progress) { stages = append(stages, p.Stage) })
	if err != nil {
		t.Fatal(err)
	}
	if f.served.Load() != served || f.players.Load() != players {
		t.Error("the finished file was asked for again")
	}
	if len(stages) != 1 || stages[0] != StageFinalizing {
		t.Errorf("stages = %v", stages)
	}
	if fileHash(t, res.Path) != fileHash(t, whole.Path) || res.Size != whole.Size {
		t.Error("the result differs")
	}
	if got := names(t, dir); len(got) != 1 || got[0] != filepath.Base(whole.Path) {
		t.Errorf("files = %v", got)
	}
}

// Stopping ends the wait for a held file, not the finished work.
func TestStopEndsTheWaitForAHeldResult(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	h := new(heldStorage)
	h.fails.Store(1 << 20)
	e.Storage = h
	dir := t.TempDir()
	job := lookupJob(t, e, dir, "ad04")
	var sv saves
	job.Saved = sv.add
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	_, err := e.Run(ctx, job, func(p Progress) {
		if p.Stage == StageFinalizing {
			cancel(ErrStopped)
		}
	})
	if err == nil || h.moves.Load() != 1 {
		t.Fatalf("err = %v after %d moves", err, h.moves.Load())
	}
	cp := sv.get()
	if st, err := os.Stat(filepath.Join(WorkDir(dir, "ad04"), cp.Out)); err != nil || st.Size() != cp.Size {
		t.Fatalf("the finished file went: %v (%+v)", err, cp)
	}
}

// The finished file must be the one left there, and the folder there at all.
func TestPlaceTakesOnlyTheFinishedFile(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := filepath.Join(t.TempDir(), "out")
	job := lookupJob(t, e, dir, "ad05")
	work := WorkDir(dir, "ad05")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "out.mp4"), []byte("half"), 0o644)
	os.WriteFile(filepath.Join(dir, "other.mp4"), []byte("the user's"), 0o644)
	for _, tc := range []struct {
		cp   Checkpoint
		want apperr.Code
	}{
		{Checkpoint{Out: "out.mp4", Size: 8}, apperr.RestartNeeded},
		{Checkpoint{Out: "gone.mp4", Size: 4}, apperr.RestartNeeded},
		{Checkpoint{Out: "../other.mp4", Size: 10}, apperr.RestartNeeded},
	} {
		tc.cp.OptionID = job.Option.ID
		job.Resume = &tc.cp
		if _, err := e.Run(context.Background(), job, nil); apperr.CodeOf(err) != tc.want {
			t.Errorf("%+v: err = %v, want %s", tc.cp, err, tc.want)
		}
	}
	job.Resume = &Checkpoint{OptionID: job.Option.ID, Out: "out.mp4", Size: 4}
	os.Rename(dir, dir+"-away")
	if _, err := e.Run(context.Background(), job, nil); !apperr.Is(err, apperr.FolderDenied) {
		t.Errorf("folder away: %v", err)
	}
	os.Rename(dir+"-away", dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "other.mp4")); string(b) != "the user's" {
		t.Error("another file was touched")
	}
	if got := strings.Join(names(t, work), " "); got != "out.mp4" {
		t.Errorf("job folder = %s", got)
	}
}

// Settling at the start waits a moment too, and releases the name of what
// it cannot move.
func TestSettleOfAHeldResult(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	h := new(heldStorage)
	e.Storage = h
	dir := t.TempDir()
	work := WorkDir(dir, "ad06")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "out.mp4"), []byte("done"), 0o644)
	cp := Checkpoint{Out: "out.mp4", Final: filepath.Join(dir, "Klip.mp4"), Size: 4}
	os.WriteFile(cp.Final, nil, 0o644)
	h.fails.Store(1 << 20)
	if _, err := e.Settle(dir, "ad06", cp); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("err = %v, want folder_denied", err)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("files = %v", got)
	}
	h.fails.Store(1)
	if res, err := e.Settle(dir, "ad06", cp); err != nil || res.Size != 4 {
		t.Fatalf("%+v %v", res, err)
	}
}
