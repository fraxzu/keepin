package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	if n := h.moves.Load(); n != int32(len(heldWaits))+1 {
		t.Errorf("%d tries", n)
	}
	cp := sv.get()
	if cp.Out == "" || cp.Final == "" || cp.Size != whole.Size {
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

// The finished file must be the one left there.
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
	if b, _ := os.ReadFile(filepath.Join(dir, "other.mp4")); string(b) != "the user's" {
		t.Error("another file was touched")
	}
	if got := strings.Join(names(t, work), " "); got != "out.mp4" {
		t.Errorf("job folder = %s", got)
	}
}

// The finished file goes with a folder the user deleted: the job can start
// anew. While its drive is away nothing is known of it.
func TestDeletedFolderIsNotADriveAway(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	top := filepath.Join(t.TempDir(), "Keepin")
	for _, tc := range []struct {
		name, dir string
		want      apperr.Code
	}{
		{"folder deleted", top, apperr.RestartNeeded},
		{"drive away", awayDir(t), apperr.FolderDenied},
	} {
		job := lookupJob(t, e, tc.dir, "ad09")
		cp := Checkpoint{OptionID: job.Option.ID, Out: "out.mp4", Final: filepath.Join(tc.dir, "Klip.mp4"), Size: 4}
		job.Resume = &cp
		if _, err := e.Run(context.Background(), job, nil); apperr.CodeOf(err) != tc.want {
			t.Errorf("%s, run: %v, want %s", tc.name, err, tc.want)
		}
		if _, err := e.Settle(tc.dir, "ad09", cp); apperr.CodeOf(err) != tc.want {
			t.Errorf("%s, settle: %v, want %s", tc.name, err, tc.want)
		}
	}
	if runtime.GOOS == "windows" { // the drive is there, whatever went on it
		cp := Checkpoint{Out: "out.mp4", Final: filepath.Join(top, "Musik", "Klip.mp4"), Size: 4}
		if _, err := e.Settle(filepath.Join(top, "Musik"), "ad09", cp); !apperr.Is(err, apperr.RestartNeeded) {
			t.Errorf("the folder above deleted too: %v", err)
		}
	}
}

// awayDir is a folder on a drive that is not there.
func awayDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return filepath.Join(t.TempDir(), "card", "Keepin")
	}
	for c := 'Z'; c > 'C'; c-- {
		root := string(c) + `:\`
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			return root + "Keepin"
		}
	}
	t.Skip("every drive letter is taken")
	return ""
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

// The drive goes away during the final move and comes back: the next run
// takes the name claimed before, and leaves no empty file beside it.
func TestClaimedNameIsTakenAgainAfterTheDriveCameBack(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	dir := filepath.Join(t.TempDir(), "drive")
	away := &awayStorage{dir: dir}
	e.Storage = away
	job := lookupJob(t, e, dir, "ad07")
	var sv saves
	job.Saved = sv.add
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	away.gone = func() { cancel(ErrStopped) } // no need to wait for it here
	if _, err := e.Run(ctx, job, nil); !apperr.Is(err, apperr.FolderDenied) {
		t.Fatalf("err = %v, want folder_denied", err)
	}
	cp := sv.get()
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	e.Storage = portableStorage{}
	job.Resume = &cp
	res, err := e.Run(context.Background(), job, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != filepath.Base(res.Path) || strings.Contains(got[0], "(2)") {
		t.Errorf("files = %v", got)
	}
}

// awayStorage takes the destination away when the result is moved.
type awayStorage struct {
	portableStorage
	dir  string
	gone func()
}

func (a *awayStorage) Move(src, dst string) error {
	if err := os.Rename(a.dir, a.dir+"-away"); err != nil {
		return err
	}
	a.gone()
	return a.portableStorage.Move(src, dst)
}

// What a failed settling keeps is enough for a run: the result may have
// been moved before the stop, or its name taken by another file since.
func TestPlaceGoesOnFromAClaimedName(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	job := lookupJob(t, e, t.TempDir(), "ad08")
	final := filepath.Join(job.Dir, "Klip.mp4")
	job.Resume = &Checkpoint{OptionID: job.Option.ID, Out: "out.mp4", Final: final, Size: 4}
	work := WorkDir(job.Dir, job.Key)
	out := filepath.Join(work, "out.mp4")

	os.MkdirAll(work, 0o755)
	os.WriteFile(final, []byte("done"), 0o644)
	res, err := e.Run(context.Background(), job, nil)
	if err != nil || res.Path != final || res.Size != 4 {
		t.Fatalf("moved before: %+v %v", res, err)
	}
	if got := names(t, job.Dir); len(got) != 1 {
		t.Errorf("files = %v", got)
	}

	for _, again := range []func() (*Result, error){
		func() (*Result, error) { return e.Run(context.Background(), job, nil) },
		func() (*Result, error) { return e.Settle(job.Dir, job.Key, *job.Resume) },
	} {
		os.WriteFile(final, []byte("another file"), 0o644)
		os.MkdirAll(work, 0o755)
		os.WriteFile(out, []byte("done"), 0o644)
		res, err := again()
		if err != nil || res.Path == final {
			t.Fatalf("name taken: %+v %v", res, err)
		}
		if b, _ := os.ReadFile(res.Path); string(b) != "done" {
			t.Errorf("result = %q", b)
		}
		if b, _ := os.ReadFile(final); string(b) != "another file" {
			t.Error("another file was replaced")
		}
	}
}

// The drive goes away while the tracks are joined or checked: they stay,
// and the next run downloads nothing.
func TestDriveAwayWhileJoiningKeepsTheTracks(t *testing.T) {
	for i, stage := range []Stage{StageMuxing, StageVerifying} {
		f := newFake(t)
		e := newEngine(f)
		dir := filepath.Join(t.TempDir(), "drive")
		job := lookupJob(t, e, dir, "ad1"+string(rune('0'+i)))
		var sv saves
		job.Saved = sv.add
		_, err := e.Run(context.Background(), job, func(p Progress) {
			if p.Stage == stage {
				os.Rename(dir, dir+"-away")
			}
		})
		if !apperr.Is(err, apperr.FolderDenied) {
			t.Fatalf("%s: err = %v, want folder_denied", stage, err)
		}
		if err := os.Rename(dir+"-away", dir); err != nil {
			t.Fatal(err)
		}
		before := f.ranged.Load()
		cp := sv.get()
		job.Resume = &cp
		if _, err := e.Run(context.Background(), job, nil); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		if got := f.ranged.Load() - before; got != 0 {
			t.Errorf("%s: %d bytes downloaded again", stage, got)
		}
	}
}

// A file of the job folder that cannot be used is no fault of the media.
func TestFolderFailure(t *testing.T) {
	work := t.TempDir()
	in := &os.PathError{Op: "read", Path: filepath.Join(work, "out.mp4"), Err: errors.New("device error")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		work string
		err  error
		want apperr.Code
	}{
		{"file in it", context.Background(), work, apperr.Wrap(apperr.MediaInvalid, in, "result check"), apperr.FolderDenied},
		{"file elsewhere", context.Background(), work, &os.PathError{Op: "exec", Path: "ffmpeg.exe", Err: os.ErrNotExist}, apperr.Internal},
		{"bad media", context.Background(), work, apperr.New(apperr.MediaInvalid, "no track"), apperr.MediaInvalid},
		{"folder away", context.Background(), work + "-away", apperr.New(apperr.MediaInvalid, "no track"), apperr.FolderDenied},
		{"refused", context.Background(), work + "-away", apperr.New(apperr.SourceRefused, "no"), apperr.SourceRefused},
		{"canceled", ctx, work + "-away", ctx.Err(), apperr.Canceled},
		{"done", context.Background(), work, nil, ""},
	} {
		if got := apperr.CodeOf(folderFailure(tc.ctx, tc.work, tc.err)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
