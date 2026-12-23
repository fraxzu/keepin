// Package selfupdate puts a verified Keepin release in place of the running
// one when Keepin closes, and puts the earlier one back when the new one
// does not start (PRD 9.4). It works the same for the installed copy and
// the standalone EXE: it only renames files beside Keepin.exe, which any
// installer that leaves Keepin.exe in a folder of the user can live with.
//
// On close, after the queue is saved and every job stopped:
//
//  1. the download is checked again, then run with -keepin-probe: it must
//     start and answer with the version its manifest names;
//  2. it is copied beside Keepin.exe as Keepin.exe.new and checked again;
//  3. Keepin.exe becomes Keepin.exe.prev, the last valid copy, and
//     Keepin.exe.new becomes Keepin.exe. Windows lets a running program's
//     file be renamed; it is never overwritten in place.
//
// At each start of the new version the start is counted, until it has run
// a while or closed normally. A version that started MaxStarts times
// without either is taken back: Keepin.exe.prev returns, the earlier
// version starts and says so once, and that release is never offered
// again. Nothing restarts Windows.
//
// It is a host package: it knows Windows' file rules and runs processes.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/update"
)

// ProbeArg asks Keepin.exe to print its version and exit, touching nothing.
const ProbeArg = "-keepin-probe"

// WaitArg, followed by a process ID, asks Keepin to wait for that process
// to end before it starts: the one that launched it still holds the
// single-instance lock.
const WaitArg = "-keepin-wait"

// MaxStarts is how many starts a new version has to come up healthy.
const MaxStarts = 2

// maxRefused bounds the releases kept as refused.
const maxRefused = 16

// Phases of apply.json.
const (
	Applying   = "applying"   // the files are being swapped
	Installed  = "installed"  // the new version is in place, not yet healthy
	Healthy    = "healthy"    // it ran; Keepin.exe.prev is the last valid copy
	RolledBack = "rolledback" // it did not start; the earlier one is back
)

// Reasons an update was not put in place, kept for Settings.
const (
	FailWrite = "write" // the folder of Keepin.exe takes no files
	FailStart = "start" // the new version did not start or answer
	FailOther = "other"
)

// Errors of an update not applied. The running version stays.
var (
	ErrNoExe   = errors.New("selfupdate: the running Keepin.exe is not known")
	ErrProbe   = errors.New("selfupdate: the new version did not start")
	ErrRefused = errors.New("selfupdate: this release was taken back before")
	ErrWrite   = errors.New("selfupdate: the folder of Keepin.exe takes no files")
)

// Record is apply.json, in the updates folder.
type Record struct {
	SchemaVersion int    `json:"schemaVersion"`
	Phase         string `json:"phase,omitempty"`
	// Exe is the Keepin.exe the phase is about: an installed and a
	// standalone copy may share one profile.
	Exe    string `json:"exe,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	// Starts counts starts of To that did not yet come up healthy.
	Starts int `json:"starts,omitempty"`
	// Notice is a rollback not yet told to the user.
	Notice bool `json:"notice,omitempty"`
	// Refused are the SHA-256 of releases taken back or that answered as
	// another version.
	Refused []string `json:"refused,omitempty"`
	// Failed is why the last update was not put in place (FailWrite...),
	// and FailedVersion which; cleared once one is.
	Failed        string `json:"failed,omitempty"`
	FailedVersion string `json:"failedVersion,omitempty"`
}

// Config is where Keepin runs from and how it starts programs.
type Config struct {
	// Exe is the running Keepin.exe, links resolved.
	Exe string
	// Dir is the updates folder, which holds apply.json.
	Dir     string
	Running string
	Replace func(src, dst string) error
	// Probe runs exe with ProbeArg and returns what it printed.
	Probe func(ctx context.Context, exe string) (string, error)
	// Launch starts exe with args, without waiting for it.
	Launch func(exe string, args ...string) error
}

// Updater is the single writer of apply.json.
type Updater struct {
	cfg  Config
	file fsutil.StateFile
	mu   sync.Mutex
	rec  Record
}

// Notice tells that an update was taken back at this start.
type Notice struct {
	Failed, Back string // the version that did not start, the one running
}

// New reads apply.json. A damaged or newer one is left as it is, and
// nothing is applied or taken back from it.
func New(cfg Config) *Updater {
	u := &Updater{cfg: cfg, file: fsutil.StateFile{Path: filepath.Join(cfg.Dir, "apply.json"), Schema: 1, Replace: cfg.Replace}}
	if cfg.Dir != "" {
		var r Record
		if u.file.Load(&r) == nil {
			u.rec = r
		}
	}
	return u
}

func (u *Updater) newPath() string  { return u.cfg.Exe + ".new" }
func (u *Updater) prevPath() string { return u.cfg.Exe + ".prev" }
func (u *Updater) badPath() string  { return u.cfg.Exe + ".bad" }

// Exe is the running Keepin.exe, "" when it is not known.
func (u *Updater) Exe() string { return u.cfg.Exe }

// ours reports whether r is about the running Keepin.exe. A record of an
// earlier Keepin without Exe is taken as ours.
func (u *Updater) ours(r Record) bool {
	return r.Exe == "" || strings.EqualFold(filepath.Clean(r.Exe), filepath.Clean(u.cfg.Exe))
}

// Record returns apply.json as it is now.
func (u *Updater) Record() Record {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.rec
	r.Refused = append([]string(nil), r.Refused...)
	return r
}

// Refused reports whether a release was taken back or answered as another
// version here: it is not offered again.
func (u *Updater) Refused(sha string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, r := range u.rec.Refused {
		if r == sha {
			return true
		}
	}
	return false
}

// Begin runs first at each start, once the single-instance lock is held.
// It counts a start of a new version and, past MaxStarts, takes it back:
// exit is then true, the earlier version has been launched, and this
// process must end at once. notice is a rollback to tell the user.
func (u *Updater) Begin() (exit bool, notice *Notice) {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.rec
	if !u.ours(r) {
		return false, nil // about another copy of Keepin
	}
	switch {
	case r.Phase == Applying && u.cfg.Running == r.To:
		// The swap was done; only its record was not.
		r.Phase, r.Starts = Installed, 0
		fallthrough
	case r.Phase == Installed && u.cfg.Running == r.To:
		r.Starts++
		if r.Starts > MaxStarts {
			err := u.rollbackLocked(r)
			if err == nil {
				return true, nil
			}
			if errors.Is(err, ErrNoExe) || errors.Is(err, os.ErrNotExist) {
				// Nothing to go back to: this version stays, counted no more.
				r.Phase, r.Starts = Healthy, 0
			}
			// Otherwise (a file held a moment) it is tried at the next start.
		}
		if err := u.saveLocked(r); err != nil && r.Phase == Installed {
			// A start that cannot be counted is not taken as safe: the
			// version goes back now if it can.
			if u.rollbackLocked(r) == nil {
				return true, nil
			}
		}
	case r.Phase == Installed && u.cfg.Running == r.From && exists(u.badPath()):
		// Taken back, but its record was not saved: settle it as such.
		os.Remove(u.badPath())
		r.Phase, r.Starts, r.Notice = RolledBack, 0, false
		r.Refused = refuse(r.Refused, r.SHA256)
		u.saveLocked(r)
		notice = &Notice{Failed: r.To, Back: r.From}
	case r.Phase == Applying:
		// Closed or failed before the swap: the running version stayed.
		os.Remove(u.newPath())
		r.Phase, r.From, r.To, r.SHA256, r.Starts = "", "", "", "", 0
		u.saveLocked(r)
	case r.Phase == RolledBack && u.cfg.Running == r.From:
		os.Remove(u.badPath()) // not running any more
		if r.Notice {
			notice = &Notice{Failed: r.To, Back: r.From}
			r.Notice = false
			u.saveLocked(r)
		}
	}
	return false, notice
}

// rollbackLocked puts Keepin.exe.prev back and launches it.
func (u *Updater) rollbackLocked(r Record) error {
	if u.cfg.Exe == "" {
		return ErrNoExe
	}
	if _, err := os.Stat(u.prevPath()); err != nil {
		return err
	}
	os.Remove(u.badPath())
	if err := os.Rename(u.cfg.Exe, u.badPath()); err != nil {
		return err
	}
	if err := os.Rename(u.prevPath(), u.cfg.Exe); err != nil {
		if rerr := os.Rename(u.badPath(), u.cfg.Exe); rerr != nil {
			_ = copyFile(u.badPath(), u.cfg.Exe) // never no Keepin.exe
		}
		return err
	}
	r.Phase, r.Notice, r.Starts = RolledBack, true, 0
	r.Refused = refuse(r.Refused, r.SHA256)
	u.saveLocked(r)
	if u.cfg.Launch != nil {
		_ = u.cfg.Launch(u.cfg.Exe, WaitArg, fmt.Sprint(os.Getpid()))
	}
	return nil
}

// MarkHealthy tells that the new version came up: it ran a while, or
// closed normally. Keepin.exe.prev stays as the last valid copy.
func (u *Updater) MarkHealthy() {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.rec
	if r.Phase != Installed || u.cfg.Running != r.To || !u.ours(r) {
		return
	}
	r.Phase, r.Starts = Healthy, 0
	u.saveLocked(r)
}

// Apply puts the verified download ready of a in place of the running
// Keepin.exe. It runs as Keepin closes, after every job stopped and the
// queue was saved. On any error the running version is left as it was.
func (u *Updater) Apply(ctx context.Context, ready string, a update.Artifact) error {
	if u.cfg.Exe == "" {
		return ErrNoExe
	}
	if u.Refused(a.SHA256) {
		return ErrRefused
	}
	u.mu.Lock()
	r := u.rec
	u.mu.Unlock()
	if (r.Phase == Installed || r.Phase == Healthy) && r.SHA256 == a.SHA256 && u.ours(r) && verifyFile(u.cfg.Exe, a) == nil {
		return nil // already in place: this is the earlier copy, closing late
	}
	if err := verifyFile(ready, a); err != nil {
		return u.failed(FailOther, a, err)
	}
	// A folder that takes no files is found before anything is run.
	if err := writable(filepath.Dir(u.cfg.Exe)); err != nil {
		return u.failed(FailWrite, a, fmt.Errorf("%w: %v", ErrWrite, err))
	}
	if u.cfg.Probe == nil {
		return u.failed(FailStart, a, fmt.Errorf("%w: no way to run it", ErrProbe))
	}
	got, err := u.cfg.Probe(ctx, ready)
	if err != nil {
		// Not run, or not to its end (a session ending, a slow scan): tried
		// again at a later close.
		return u.failed(FailStart, a, fmt.Errorf("%w: %v", ErrProbe, err))
	}
	if got != a.Version {
		// It ran and is another version: never offered again.
		u.mu.Lock()
		r := u.rec
		r.Refused = refuse(r.Refused, a.SHA256)
		r.Failed, r.FailedVersion = FailStart, a.Version
		u.saveLocked(r)
		u.mu.Unlock()
		return fmt.Errorf("%w: answered %q", ErrProbe, got)
	}
	// A copy beside Keepin.exe, on its volume, so that the swap is two
	// renames.
	if err := copyFile(ready, u.newPath()); err != nil {
		os.Remove(u.newPath())
		return u.failed(FailWrite, a, err)
	}
	if err := verifyFile(u.newPath(), a); err != nil {
		os.Remove(u.newPath())
		return u.failed(FailOther, a, err)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	before := u.rec
	r = before
	r.SchemaVersion = 1
	r.Phase, r.Exe, r.From, r.To, r.SHA256, r.Starts, r.Notice = Applying, u.cfg.Exe, u.cfg.Running, a.Version, a.SHA256, 0, false
	r.Failed, r.FailedVersion = "", ""
	if err := u.saveLocked(r); err != nil {
		os.Remove(u.newPath())
		return err
	}
	undo := func(err error) error {
		os.Remove(u.newPath())
		before.Failed, before.FailedVersion = FailWrite, a.Version
		u.saveLocked(before)
		return err
	}
	if err := os.Remove(u.prevPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return undo(err)
	}
	if err := os.Rename(u.cfg.Exe, u.prevPath()); err != nil {
		return undo(err)
	}
	// From here until the next rename there is no Keepin.exe: a few
	// microseconds, which a power loss could still hit.
	if err := os.Rename(u.newPath(), u.cfg.Exe); err != nil {
		if rerr := os.Rename(u.prevPath(), u.cfg.Exe); rerr != nil {
			if cerr := copyFile(u.prevPath(), u.cfg.Exe); cerr != nil {
				return fmt.Errorf("selfupdate: %v, and putting Keepin.exe back: %v", err, rerr)
			}
		}
		return undo(err)
	}
	r.Phase = Installed
	u.saveLocked(r)
	return nil
}

// failed keeps why a was not put in place, for Settings, and returns err.
func (u *Updater) failed(why string, a update.Artifact, err error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.rec
	r.Failed, r.FailedVersion = why, a.Version
	u.saveLocked(r)
	return err
}

// Restart launches Keepin.exe as this process ends.
func (u *Updater) Restart() error {
	if u.cfg.Exe == "" || u.cfg.Launch == nil {
		return ErrNoExe
	}
	return u.cfg.Launch(u.cfg.Exe, WaitArg, fmt.Sprint(os.Getpid()))
}

func (u *Updater) saveLocked(r Record) error {
	r.SchemaVersion = 1
	if u.cfg.Dir != "" {
		if err := os.MkdirAll(u.cfg.Dir, 0o755); err != nil {
			return err
		}
		if err := u.file.Save(r); err != nil {
			return err
		}
	}
	u.rec = r
	return nil
}

func refuse(list []string, sha string) []string {
	if sha == "" {
		return list
	}
	for _, s := range list {
		if s == sha {
			return list
		}
	}
	list = append(list, sha)
	if len(list) > maxRefused {
		list = list[len(list)-maxRefused:]
	}
	return list
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writable checks that dir takes a new file.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".keepin-write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

func verifyFile(path string, a update.Artifact) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return update.VerifyArtifact(f, a)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
