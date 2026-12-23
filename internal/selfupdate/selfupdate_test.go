package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/update"
)

const versionEnv = "SELFUPDATE_TEST_VERSION"

// The test binary stands in for Keepin.exe: with ProbeArg it answers the
// version in versionEnv, with -sleep it keeps running.
func TestMain(m *testing.M) {
	for _, a := range os.Args[1:] {
		switch a {
		case ProbeArg:
			if os.Getenv(versionEnv) == "hang" {
				time.Sleep(time.Minute)
			}
			if v := os.Getenv(versionEnv); v != "" {
				fmt.Println(v)
				os.Exit(0)
			}
			os.Exit(3)
		case "-sleep":
			time.Sleep(time.Minute)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

type setup struct {
	dir, exe, ready string
	art             update.Artifact
	launched        [][]string
}

// newSetup lays out Keepin.exe (the running version, oldBytes unless
// running is set) and a verified download of the new one: a copy of the
// test binary, which answers the probe.
func newSetup(t *testing.T, runningExe bool) *setup {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	st := &setup{dir: dir, exe: filepath.Join(dir, "app", "Keepin.exe"), ready: filepath.Join(dir, "updates", "Keepin-new.exe")}
	_ = os.MkdirAll(filepath.Dir(st.exe), 0o755)
	_ = os.MkdirAll(filepath.Dir(st.ready), 0o755)
	if runningExe {
		if err := copyFile(self, st.exe); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(st.exe, []byte("old Keepin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(self, st.ready); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(st.ready)
	sum := sha256.Sum256(b)
	st.art = update.Artifact{Version: "0.6.0", URL: "https://example.com/Keepin.exe", Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}
	t.Setenv(versionEnv, "0.6.0")
	return st
}

func (st *setup) updater(running string) *Updater {
	return New(Config{Exe: st.exe, Dir: filepath.Join(st.dir, "updates"), Running: running, Replace: hostfs.Replace,
		Probe: RunProbe,
		Launch: func(exe string, args ...string) error {
			st.launched = append(st.launched, append([]string{exe}, args...))
			return nil
		}})
}

func same(t *testing.T, a, b string) bool {
	t.Helper()
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

func TestApplySwapsAndKeepsThePreviousCopy(t *testing.T) {
	st := newSetup(t, false)
	u := st.updater("0.5.0")
	if err := u.Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	if !same(t, st.exe, st.ready) {
		t.Fatal("Keepin.exe is not the new version")
	}
	if b, _ := os.ReadFile(st.exe + ".prev"); string(b) != "old Keepin" {
		t.Fatalf("Keepin.exe.prev = %q, want the earlier version", b)
	}
	if _, err := os.Stat(st.exe + ".new"); err == nil {
		t.Fatal("Keepin.exe.new left behind")
	}
	r := st.updater("0.5.0").Record() // as read back from apply.json
	if r.Phase != Installed || r.From != "0.5.0" || r.To != "0.6.0" || r.SHA256 != st.art.SHA256 {
		t.Fatalf("record = %+v", r)
	}
}

func TestApplyRenamesTheFileOfARunningKeepin(t *testing.T) {
	st := newSetup(t, true)
	// Keepin.exe runs while it is replaced, as it does when Keepin closes.
	cmd := exec.Command(st.exe, "-sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	old, _ := os.ReadFile(st.exe)
	// A distinct new version: the copy with one byte more.
	b, _ := os.ReadFile(st.ready)
	b = append(b, 0)
	_ = os.WriteFile(st.ready, b, 0o755)
	sum := sha256.Sum256(b)
	st.art.Size, st.art.SHA256 = int64(len(b)), hex.EncodeToString(sum[:])
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatalf("Apply while Keepin.exe runs: %v", err)
	}
	if got, _ := os.ReadFile(st.exe); !bytes.Equal(got, b) {
		t.Fatal("Keepin.exe is not the new version")
	}
	if got, _ := os.ReadFile(st.exe + ".prev"); !bytes.Equal(got, old) {
		t.Fatal("Keepin.exe.prev is not the running version")
	}
}

func TestAVersionThatDoesNotAnswerIsNotApplied(t *testing.T) {
	for name, answer := range map[string]string{"another version": "0.6.1", "no answer": ""} {
		t.Run(name, func(t *testing.T) {
			refused := name == "another version" // a probe that did not end is tried again
			st := newSetup(t, false)
			t.Setenv(versionEnv, answer)
			u := st.updater("0.5.0")
			if err := u.Apply(context.Background(), st.ready, st.art); !errors.Is(err, ErrProbe) {
				t.Fatalf("Apply = %v, want ErrProbe", err)
			}
			if b, _ := os.ReadFile(st.exe); string(b) != "old Keepin" {
				t.Fatal("Keepin.exe changed")
			}
			for _, p := range []string{st.exe + ".new", st.exe + ".prev"} {
				if _, err := os.Stat(p); err == nil {
					t.Fatalf("%s left behind", filepath.Base(p))
				}
			}
			if got := st.updater("0.5.0").Refused(st.art.SHA256); got != refused {
				t.Fatalf("refused = %v, want %v", got, refused)
			}
			if r := st.updater("0.5.0").Record(); r.Failed != FailStart || r.FailedVersion != "0.6.0" {
				t.Fatalf("failure kept = %q %q", r.Failed, r.FailedVersion)
			}
		})
	}
}

func TestADamagedDownloadIsNotApplied(t *testing.T) {
	st := newSetup(t, false)
	b, _ := os.ReadFile(st.ready)
	b[len(b)/2] ^= 1
	_ = os.WriteFile(st.ready, b, 0o755)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); !errors.Is(err, update.ErrArtifact) {
		t.Fatalf("Apply = %v, want ErrArtifact", err)
	}
	if b, _ := os.ReadFile(st.exe); string(b) != "old Keepin" {
		t.Fatal("Keepin.exe changed")
	}
}

func TestANewVersionThatNeverComesUpIsTakenBack(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= MaxStarts; i++ {
		if exit, _ := st.updater("0.6.0").Begin(); exit {
			t.Fatalf("taken back at start %d", i)
		}
	}
	exit, _ := st.updater("0.6.0").Begin()
	if !exit {
		t.Fatalf("start %d of a version never healthy was not taken back", MaxStarts+1)
	}
	if b, _ := os.ReadFile(st.exe); string(b) != "old Keepin" {
		t.Fatal("Keepin.exe is not the earlier version again")
	}
	if !same(t, st.exe+".bad", st.ready) {
		t.Fatal("the failed version is not set aside")
	}
	if len(st.launched) != 1 || st.launched[0][0] != st.exe || st.launched[0][1] != WaitArg {
		t.Fatalf("launched %v, want Keepin.exe %s <pid>", st.launched, WaitArg)
	}
	// The earlier version tells it once, and removes what it set aside.
	back := st.updater("0.5.0")
	_, n := back.Begin()
	if n == nil || n.Failed != "0.6.0" || n.Back != "0.5.0" {
		t.Fatalf("notice = %+v", n)
	}
	if _, err := os.Stat(st.exe + ".bad"); err == nil {
		t.Fatal("Keepin.exe.bad left behind")
	}
	if _, n := st.updater("0.5.0").Begin(); n != nil {
		t.Fatal("the rollback told twice")
	}
	if err := back.Apply(context.Background(), st.ready, st.art); !errors.Is(err, ErrRefused) {
		t.Fatalf("Apply of the release taken back = %v, want ErrRefused", err)
	}
}

func TestAHealthyVersionIsNeverTakenBack(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	u := st.updater("0.6.0")
	u.Begin()
	u.MarkHealthy()
	for i := 0; i < 2*MaxStarts; i++ {
		if exit, _ := st.updater("0.6.0").Begin(); exit {
			t.Fatal("a healthy version was taken back")
		}
	}
	if r := st.updater("0.6.0").Record(); r.Phase != Healthy {
		t.Fatalf("phase = %q", r.Phase)
	}
	if b, _ := os.ReadFile(st.exe + ".prev"); string(b) != "old Keepin" {
		t.Fatal("the last valid copy was not kept")
	}
}

func TestAnInterruptedApplyIsSettledAtTheNextStart(t *testing.T) {
	t.Run("before the swap", func(t *testing.T) {
		st := newSetup(t, false)
		u := st.updater("0.5.0")
		u.saveLocked(Record{Phase: Applying, From: "0.5.0", To: "0.6.0", SHA256: st.art.SHA256})
		_ = os.WriteFile(st.exe+".new", []byte("half"), 0o755)
		if exit, _ := st.updater("0.5.0").Begin(); exit {
			t.Fatal("exit")
		}
		if _, err := os.Stat(st.exe + ".new"); err == nil {
			t.Fatal("Keepin.exe.new left behind")
		}
		if r := st.updater("0.5.0").Record(); r.Phase != "" {
			t.Fatalf("phase = %q", r.Phase)
		}
	})
	t.Run("after the swap", func(t *testing.T) {
		st := newSetup(t, false)
		st.updater("0.5.0").saveLocked(Record{Phase: Applying, From: "0.5.0", To: "0.6.0", SHA256: st.art.SHA256})
		st.updater("0.6.0").Begin()
		if r := st.updater("0.6.0").Record(); r.Phase != Installed || r.Starts != 1 {
			t.Fatalf("record = %+v, want installed and counted", r)
		}
	})
}

func TestWithoutAPreviousCopyTheNewVersionStays(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(st.exe + ".prev")
	for i := 0; i < MaxStarts+2; i++ {
		if exit, _ := st.updater("0.6.0").Begin(); exit {
			t.Fatal("exited with nothing to go back to")
		}
	}
	if len(st.launched) != 0 {
		t.Fatalf("launched %v", st.launched)
	}
}

func TestRunProbeIsBounded(t *testing.T) {
	self, _ := os.Executable()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	t.Setenv(versionEnv, "1.2.3")
	if v, err := RunProbe(ctx, self); err != nil || v != "1.2.3" {
		t.Fatalf("RunProbe = %q, %v", v, err)
	}
}

func TestRunProbeTimesOut(t *testing.T) {
	old := probeTimeout
	probeTimeout = time.Second
	defer func() { probeTimeout = old }()
	self, _ := os.Executable()
	t.Setenv(versionEnv, "hang")
	start := time.Now()
	if _, err := RunProbe(context.Background(), self); err == nil {
		t.Fatal("a probe that never answers succeeded")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("the probe took %v", d)
	}
}

// The earlier copy, closing late after the swap, finds the release in
// place and leaves it, record and all (review of Phase 5).
func TestASecondApplyOfTheSameReleaseChangesNothing(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatalf("second Apply = %v", err)
	}
	if r := st.updater("0.5.0").Record(); r.Phase != Installed || r.To != "0.6.0" {
		t.Fatalf("record = %+v, want still installed", r)
	}
	if !same(t, st.exe, st.ready) {
		t.Fatal("Keepin.exe changed")
	}
}

// A rollback that fails for a moment (a file held) is tried at the next
// start, never taken as healthy.
func TestAFailedRollbackIsTriedAgain(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxStarts; i++ {
		st.updater("0.6.0").Begin()
	}
	// Keepin.exe.bad is a folder: the rename onto it fails.
	_ = os.MkdirAll(filepath.Join(st.exe+".bad", "held"), 0o755)
	if exit, _ := st.updater("0.6.0").Begin(); exit {
		t.Fatal("exit though the rollback failed")
	}
	if r := st.updater("0.6.0").Record(); r.Phase != Installed {
		t.Fatalf("phase = %q, want still installed", r.Phase)
	}
	_ = os.RemoveAll(st.exe + ".bad")
	if exit, _ := st.updater("0.6.0").Begin(); !exit {
		t.Fatal("not taken back at the next start")
	}
}

// A rollback whose record was not saved is settled by the earlier version.
func TestARollbackWithoutItsRecordIsSettled(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	// The files as a rollback leaves them; the record still says installed.
	_ = os.Rename(st.exe, st.exe+".bad")
	_ = os.Rename(st.exe+".prev", st.exe)
	u := st.updater("0.5.0")
	_, n := u.Begin()
	if n == nil || n.Failed != "0.6.0" {
		t.Fatalf("notice = %+v", n)
	}
	if !u.Refused(st.art.SHA256) {
		t.Fatal("the release taken back is offered again")
	}
	if _, err := os.Stat(st.exe + ".bad"); err == nil {
		t.Fatal("Keepin.exe.bad left behind")
	}
}

// A record about another copy of Keepin.exe is left alone.
func TestAnotherCopysRecordIsLeftAlone(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	other := New(Config{Exe: filepath.Join(st.dir, "portable", "Keepin.exe"), Dir: filepath.Join(st.dir, "updates"),
		Running: "0.6.0", Replace: hostfs.Replace})
	for i := 0; i < MaxStarts+2; i++ {
		if exit, _ := other.Begin(); exit {
			t.Fatal("another copy took this one back")
		}
	}
	other.MarkHealthy()
	if r := st.updater("0.6.0").Record(); r.Phase != Installed || r.Starts != 0 {
		t.Fatalf("record = %+v, want untouched", r)
	}
}

func TestAFolderThatTakesNoFilesIsFoundBeforeTheProbe(t *testing.T) {
	st := newSetup(t, false)
	probed := false
	u := New(Config{Exe: filepath.Join(st.dir, "missing", "Keepin.exe"), Dir: filepath.Join(st.dir, "updates"),
		Running: "0.5.0", Replace: hostfs.Replace,
		Probe: func(context.Context, string) (string, error) { probed = true; return "0.6.0", nil }})
	if err := u.Apply(context.Background(), st.ready, st.art); !errors.Is(err, ErrWrite) {
		t.Fatalf("Apply = %v, want ErrWrite", err)
	}
	if probed {
		t.Fatal("probed before finding the folder takes no files")
	}
	if r := u.Record(); r.Failed != FailWrite {
		t.Fatalf("failure kept = %q", r.Failed)
	}
}

// Installed again by hand, an earlier version takes the same release anew.
func TestTheSameReleaseAfterADowngrade(t *testing.T) {
	st := newSetup(t, false)
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.exe, []byte("old Keepin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.updater("0.5.0").Apply(context.Background(), st.ready, st.art); err != nil {
		t.Fatal(err)
	}
	if !same(t, st.exe, st.ready) {
		t.Fatal("the release was not put in place")
	}
}
