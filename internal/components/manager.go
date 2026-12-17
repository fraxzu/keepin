package components

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/tool"
)

// Decision is the user's answer for one component (PRD 9.2).
type Decision string

const (
	// Undecided: Keepin asks before it installs.
	Undecided Decision = ""
	// Granted: the user chose Pasang. It holds after a failed download and
	// across restarts, so a task needing it installs it without asking.
	Granted Decision = "granted"
	// Later: the user chose Nanti; Keepin does not ask again by itself.
	Later Decision = "later"
)

// Decisions keeps the user's decisions, with the publisher each was given
// for: a decision for another publisher counts as none (PRD 9.3). The
// desktop keeps them in settings.json (PRD 10.1).
type Decisions interface {
	Decision(name Name) (Decision, string)
	SetDecision(name Name, d Decision, publisher string) error
}

// Phase is where a component is.
type Phase string

const (
	Absent   Phase = "absent"
	Fetching Phase = "fetching" // downloading the package (Done of Total)
	Checking Phase = "checking" // verifying and placing its files
	Ready    Phase = "ready"
	// Broken: installed files no longer match their verified hashes, or
	// are missing. They are never run.
	Broken Phase = "broken"
)

// Installed is a verified installation, as components.json records it.
type Installed struct {
	Version   string `json:"version"`
	Publisher string `json:"publisher"`
	Asset     string `json:"asset"`
	// Dir is the folder, relative to the data folder, slash-separated.
	Dir string `json:"dir"`
	// Files maps each kept file to its SHA-256.
	Files map[string]string `json:"files"`
	Size  int64             `json:"size"`
	At    time.Time         `json:"installedAt"`
}

// Status describes one component for the UI.
type Status struct {
	Name Name
	// Release is the version Keepin approves.
	Release Release
	// Installed is what is on disk, nil when nothing is.
	Installed *Installed
	Phase     Phase
	// Done and Total are the package's bytes while Fetching.
	Done, Total int64
	Decision    Decision
	// Err is why the last install, update or check failed; nil after a
	// success or a cancellation.
	Err error
	// Users counts the runs using the component now.
	Users int
	// RemoveWhenIdle: removal waits for the runs using it; no new run
	// may start.
	RemoveWhenIdle bool
}

// UpdateAvailable reports an installed version other than the approved.
func (s Status) UpdateAvailable() bool {
	return s.Installed != nil && s.Installed.Version != s.Release.Version
}

// Config is what a manager needs.
type Config struct {
	// Dir is the data folder (%LOCALAPPDATA%\Keepin); components go to
	// bin\, downloads to staging\, their record to components.json.
	Dir    string
	HTTP   *http.Client
	Runner tool.Runner
	// Releases are the approved versions; nil uses the embedded manifest.
	Releases  []Release
	Decisions Decisions
	// Replace moves a file over another in one step; os.Rename when nil.
	Replace func(src, dst string) error
	// Keys overrides the embedded publisher keys, by file name (tests).
	Keys map[string][]byte
	Now  func() time.Time
	// Every throttles download progress (PRD 8.1: four a second).
	Every time.Duration
}

// Manager installs, checks, updates and removes components. Its methods
// are safe for concurrent use; listeners are called outside its lock.
type Manager struct {
	cfg       Config
	mu        sync.Mutex
	items     map[Name]*item
	order     []Name
	listeners []func(Status)
}

type item struct {
	rel     Release
	inst    *Installed
	phase   Phase
	done    int64
	err     error
	cancel  context.CancelFunc
	users   int
	remove  bool
	checked bool // the installed files' hashes were checked this session
	// prev is the phase before the running transaction, restored when it
	// fails or is canceled.
	prev   Phase
	lastAt time.Time
}

const stateFile = "components.json"

// New returns a manager over cfg.Dir, reading what is installed. Files
// left by an interrupted install or an old version are cleared.
func New(cfg Config) (*Manager, error) {
	if cfg.Releases == nil {
		rs, err := Manifest()
		if err != nil {
			return nil, err
		}
		cfg.Releases = rs
	}
	if cfg.HTTP == nil {
		// No overall timeout: a large package takes as long as it takes.
		// Stalls are bounded by the transport.
		cfg.HTTP = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		}}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Every == 0 {
		cfg.Every = 250 * time.Millisecond
	}
	m := &Manager{cfg: cfg, items: map[Name]*item{}}
	for _, r := range cfg.Releases {
		if err := r.validate(); err != nil {
			return nil, err
		}
		m.items[r.Name] = &item{rel: r, phase: Absent}
		m.order = append(m.order, r.Name)
	}
	state, err := m.readState()
	if err != nil {
		return nil, err
	}
	for name, inst := range state {
		it, ok := m.items[name]
		if !ok {
			continue // a component this Keepin no longer knows stays untouched
		}
		it.inst = inst
		it.phase = Ready
		for f := range inst.Files {
			if _, err := os.Stat(filepath.Join(m.abs(inst.Dir), filepath.FromSlash(f))); err != nil {
				it.phase = Broken
				it.err = apperr.New(apperr.ToolIntegrity, "%s is missing a file", name)
				break
			}
		}
	}
	m.sweep()
	return m, nil
}

func (m *Manager) abs(rel string) string { return filepath.Join(m.cfg.Dir, filepath.FromSlash(rel)) }

// sweep removes staging leftovers and version folders not in use.
func (m *Manager) sweep() {
	os.RemoveAll(filepath.Join(m.cfg.Dir, "staging"))
	for name, it := range m.items {
		dir := filepath.Join(m.cfg.Dir, "bin", string(name))
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if it.inst != nil && filepath.Join(dir, e.Name()) == m.abs(it.inst.Dir) {
				continue
			}
			os.RemoveAll(filepath.Join(dir, e.Name())) // a version still running stays until the next start
		}
	}
}

func (m *Manager) readState() (map[Name]*Installed, error) {
	raw, err := os.ReadFile(filepath.Join(m.cfg.Dir, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.Wrap(apperr.StateWriteFailed, err, "reading components.json")
	}
	var st struct {
		SchemaVersion int                 `json:"schemaVersion"`
		Components    map[Name]*Installed `json:"components"`
	}
	if err := json.Unmarshal(raw, &st); err != nil || st.SchemaVersion != 1 {
		// Nothing recorded can be trusted: every component counts as
		// absent, and installing again replaces the record.
		return nil, nil
	}
	return st.Components, nil
}

func (m *Manager) writeStateLocked() error {
	st := struct {
		SchemaVersion int                 `json:"schemaVersion"`
		Components    map[Name]*Installed `json:"components"`
	}{1, map[Name]*Installed{}}
	for name, it := range m.items {
		if it.inst != nil {
			st.Components[name] = it.inst
		}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteAtomic(filepath.Join(m.cfg.Dir, stateFile), append(data, '\n'), m.cfg.Replace); err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "writing components.json")
	}
	return nil
}

// OnChange adds a listener of status changes.
func (m *Manager) OnChange(fn func(Status)) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

func (m *Manager) notify(name Name) {
	s := m.Status(name)
	m.mu.Lock()
	ls := slices.Clone(m.listeners)
	m.mu.Unlock()
	for _, fn := range ls {
		fn(s)
	}
}

// Status returns one component's status.
func (m *Manager) Status(name Name) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[name]
	if !ok {
		return Status{Name: name, Phase: Absent, Err: errNotFound}
	}
	return m.statusLocked(name, it)
}

// All returns every component's status, in the manifest's order.
func (m *Manager) All() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Status
	for _, name := range m.order {
		out = append(out, m.statusLocked(name, m.items[name]))
	}
	return out
}

func (m *Manager) statusLocked(name Name, it *item) Status {
	s := Status{Name: name, Release: it.rel, Phase: it.phase, Err: it.err, Users: it.users, RemoveWhenIdle: it.remove}
	if it.inst != nil {
		c := *it.inst
		s.Installed = &c
	}
	if it.phase == Fetching {
		s.Done, s.Total = it.done, it.rel.Size
	}
	if m.cfg.Decisions != nil {
		d, pub := m.cfg.Decisions.Decision(name)
		if pub == it.rel.Publisher {
			s.Decision = d
		}
	}
	return s
}

// Later records the user's Nanti: no install, and no asking again by itself.
func (m *Manager) Later(name Name) error {
	m.mu.Lock()
	it, ok := m.items[name]
	m.mu.Unlock()
	if !ok {
		return errNotFound
	}
	if err := m.setDecision(name, Later, it.rel.Publisher); err != nil {
		return err
	}
	m.notify(name)
	return nil
}

func (m *Manager) setDecision(name Name, d Decision, publisher string) error {
	if m.cfg.Decisions == nil {
		return nil
	}
	return m.cfg.Decisions.SetDecision(name, d, publisher)
}

// Install is the user's Pasang (or Perbarui): it records consent for this
// component only and starts its install transaction. A transaction already
// running is joined, not repeated: every task needing the component waits
// on the same one (PRD 9.2.3). An installed approved version is kept.
func (m *Manager) Install(name Name) error {
	m.mu.Lock()
	it, ok := m.items[name]
	if !ok {
		m.mu.Unlock()
		return errNotFound
	}
	pub := it.rel.Publisher
	m.mu.Unlock()
	if err := m.setDecision(name, Granted, pub); err != nil {
		return err
	}
	m.mu.Lock()
	switch {
	case it.phase == Fetching || it.phase == Checking:
		m.mu.Unlock()
		return nil
	case it.phase == Ready && it.inst.Version == it.rel.Version:
		m.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	it.cancel = cancel
	it.prev = it.phase
	it.phase, it.done, it.err, it.remove = Fetching, 0, nil, false
	m.mu.Unlock()
	m.notify(name)
	go m.transact(ctx, name, it)
	return nil
}

// Cancel stops an install or update. Whatever it fetched goes; what was
// installed before stays as it was; tasks waiting for the component keep
// waiting, and nothing starts by itself (PRD 9.2.6).
func (m *Manager) Cancel(name Name) {
	m.mu.Lock()
	it, ok := m.items[name]
	if ok && it.cancel != nil {
		it.cancel()
	}
	m.mu.Unlock()
}

// Remove deletes Keepin's copy of a component and withdraws the consent,
// so it is not installed again without a new decision (PRD 9.3). While a
// run uses it, removal waits, and no new run may start. The user's media
// are never touched.
func (m *Manager) Remove(name Name) error {
	m.Cancel(name)
	m.mu.Lock()
	it, ok := m.items[name]
	if !ok {
		m.mu.Unlock()
		return errNotFound
	}
	pub := it.rel.Publisher
	m.mu.Unlock()
	if err := m.setDecision(name, Undecided, pub); err != nil {
		return err
	}
	m.mu.Lock()
	if it.users > 0 {
		it.remove = true
		m.mu.Unlock()
		m.notify(name)
		return nil
	}
	err := m.deleteLocked(name, it)
	m.mu.Unlock()
	m.notify(name)
	return err
}

func (m *Manager) deleteLocked(name Name, it *item) error {
	it.remove, it.checked, it.err = false, false, nil
	if it.phase == Fetching || it.phase == Checking {
		return nil // the canceled transaction cleans up after itself
	}
	it.phase = Absent
	if it.inst == nil {
		return nil
	}
	dir := m.abs(it.inst.Dir)
	it.inst = nil
	if err := m.writeStateLocked(); err != nil {
		return err
	}
	os.RemoveAll(dir) // what Windows keeps open goes at the next start
	return nil
}

// Lease is a component in use. Release must be called when the run ends.
type Lease struct {
	// Exe is the executable's absolute path; Dir its folder.
	Exe, Dir string
	Version  string
	release  func()
}

// Release ends the use.
func (l *Lease) Release() {
	if l != nil && l.release != nil {
		l.release()
		l.release = nil
	}
}

// Acquire returns a component ready to run. The first use in a session
// checks every installed file against its recorded hash; a mismatch marks
// the component broken and it is not run. An absent, broken or departing
// component fails with tool_required naming it.
func (m *Manager) Acquire(name Name) (*Lease, error) {
	m.mu.Lock()
	it, ok := m.items[name]
	if !ok {
		m.mu.Unlock()
		return nil, errNotFound
	}
	if it.phase != Ready || it.remove || it.inst == nil {
		m.mu.Unlock()
		return nil, apperr.NeedTool(string(name), "%s is not installed", name)
	}
	inst, checked := *it.inst, it.checked
	it.users++
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		it.users--
		removing := it.users == 0 && it.remove
		if removing {
			m.deleteLocked(name, it)
		}
		m.mu.Unlock()
		if removing {
			m.notify(name)
		}
	}
	if !checked {
		if err := m.checkFiles(&inst); err != nil {
			release()
			m.mu.Lock()
			if it.inst != nil && it.inst.Dir == inst.Dir {
				it.phase, it.err = Broken, err
			}
			m.mu.Unlock()
			m.notify(name)
			return nil, err
		}
		m.mu.Lock()
		it.checked = true
		m.mu.Unlock()
	}
	dir := m.abs(inst.Dir)
	return &Lease{Exe: filepath.Join(dir, filepath.FromSlash(it.rel.Exe)), Dir: dir, Version: inst.Version, release: release}, nil
}

// checkFiles compares every installed file with its recorded hash.
func (m *Manager) checkFiles(inst *Installed) error {
	for f, want := range inst.Files {
		got, _, err := hashFile(filepath.Join(m.abs(inst.Dir), filepath.FromSlash(f)))
		if err != nil || got != want {
			return apperr.New(apperr.ToolIntegrity, "an installed file of the component changed or is missing (%s)", f)
		}
	}
	return nil
}

// transact runs one install or update. On any failure or cancellation,
// what it fetched is removed and the installed version, if any, is kept.
func (m *Manager) transact(ctx context.Context, name Name, it *item) {
	rel := it.rel
	err := m.install(ctx, rel, it)
	m.mu.Lock()
	it.cancel = nil
	switch {
	case err == nil:
		it.phase, it.err, it.checked = Ready, nil, true
	default:
		if errors.Is(err, context.Canceled) {
			err = nil
		}
		// What was there before stays as it was.
		it.err, it.phase = err, it.prev
		if it.inst == nil {
			it.phase = Absent
		}
	}
	m.mu.Unlock()
	m.notify(name)
}

func (m *Manager) install(ctx context.Context, rel Release, it *item) error {
	stage := filepath.Join(m.cfg.Dir, "staging", string(rel.Name)+"-"+randID())
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "creating the staging folder")
	}
	defer os.RemoveAll(stage)

	// 1. The publisher's checksum list, and its signature where there is
	// one, must name exactly the approved hash before the package moves.
	list, err := m.get(ctx, rel.Sums.URL, 1<<16)
	if err != nil {
		return err
	}
	if rel.Sums.Signature != "" {
		sig, err := m.get(ctx, rel.Sums.Signature, 1<<14)
		if err != nil {
			return err
		}
		k, ok := m.cfg.Keys[rel.Sums.Key]
		if !ok {
			if k, err = key(rel.Sums.Key); err != nil {
				return apperr.Wrap(apperr.ToolIntegrity, err, "the publisher's key")
			}
		}
		if err := checkSignature(list, sig, k); err != nil {
			return err
		}
	}
	official, err := officialHash(list, rel.Sums.Format, rel.Asset)
	if err != nil {
		return err
	}
	if official != rel.SHA256 {
		return apperr.New(apperr.ToolIntegrity, "the publisher's checksum differs from the approved one")
	}

	// 2. The package, to its exact size, hashed on the way.
	pkg := filepath.Join(stage, rel.Asset)
	if err := m.download(ctx, rel, it, pkg); err != nil {
		return err
	}
	got, n, err := hashFile(pkg)
	if err != nil {
		return apperr.Wrap(apperr.ToolIntegrity, err, "reading the package")
	}
	if n != rel.Size || got != rel.SHA256 {
		return apperr.New(apperr.ToolIntegrity, "the package does not match its checksum (%d bytes, %s)", n, short(got))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.setPhase(rel.Name, it, Checking)

	// 3. Only the listed files, into a new folder.
	place := filepath.Join(stage, "files")
	if rel.Archive == "zip" {
		var limit int64 = 1 << 30
		if err := extract(pkg, rel.Files, place, limit); err != nil {
			return err
		}
	} else {
		if err := os.MkdirAll(place, 0o755); err != nil {
			return apperr.Wrap(apperr.FolderDenied, err, "creating the component folder")
		}
		if err := os.Rename(pkg, filepath.Join(place, filepath.FromSlash(rel.Files[0].To))); err != nil {
			return apperr.Wrap(apperr.FolderDenied, err, "placing the component")
		}
	}
	inst := &Installed{Version: rel.Version, Publisher: rel.Publisher, Asset: rel.Asset,
		Dir: "bin/" + string(rel.Name) + "/" + rel.Version, Files: map[string]string{}, At: m.cfg.Now().UTC()}
	for _, f := range rel.Files {
		h, n, err := hashFile(filepath.Join(place, filepath.FromSlash(f.To)))
		if err != nil {
			return apperr.Wrap(apperr.ToolIntegrity, err, "reading %s", f.To)
		}
		inst.Files[f.To], inst.Size = h, inst.Size+n
	}

	// 4. The executable must state the approved version (and FFmpeg its
	// MP3 encoder) before it is activated.
	for _, p := range rel.Probes {
		if err := m.probe(ctx, filepath.Join(place, filepath.FromSlash(rel.Exe)), p); err != nil {
			return err
		}
	}

	// 5. Activate: move the folder into place, then record it. The old
	// version, if any, stays usable until then and is removed after.
	final := m.abs(inst.Dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if it.inst != nil && it.inst.Dir == inst.Dir {
		if it.users > 0 {
			return apperr.New(apperr.ToolIntegrity, "the component is in use; try again when it is done")
		}
	}
	os.RemoveAll(final)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "creating the component folder")
	}
	if err := os.Rename(place, final); err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "activating the component")
	}
	old := it.inst
	it.inst = inst
	if err := m.writeStateLocked(); err != nil {
		it.inst = old
		os.RemoveAll(final)
		return err
	}
	if old != nil && old.Dir != inst.Dir && it.users == 0 {
		os.RemoveAll(m.abs(old.Dir))
	}
	return nil
}

func (m *Manager) setPhase(name Name, it *item, p Phase) {
	m.mu.Lock()
	it.phase = p
	m.mu.Unlock()
	m.notify(name)
}

// probe runs the new executable once and looks for want in its output.
func (m *Manager) probe(ctx context.Context, exe string, p Probe) error {
	if m.cfg.Runner == nil {
		return apperr.New(apperr.ToolIntegrity, "no runner to check the component")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out := &tool.Limited{Max: 1 << 20}
	err := m.cfg.Runner.Run(ctx, tool.Command{Path: exe, Args: p.Args, Stdout: out, Stderr: io.Discard})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		return apperr.Wrap(apperr.ToolIntegrity, err, "running the component's check")
	}
	if !strings.Contains(string(out.Bytes()), p.Want) {
		return apperr.New(apperr.ToolIntegrity, "the component does not report %q", p.Want)
	}
	return nil
}

// get fetches a small file over HTTPS.
func (m *Manager) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	res, err := m.fetch(ctx, u)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if int64(len(b)) > limit {
		return nil, apperr.New(apperr.ToolIntegrity, "the checksum file is too large")
	}
	return b, nil
}

func (m *Manager) fetch(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Keepin-Desktop")
	client := *m.cfg.HTTP
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" {
			return apperr.New(apperr.ToolIntegrity, "a redirect left HTTPS")
		}
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			return nil, ae
		}
		return nil, netErr(ctx, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			// A missing checksum list or package: never install without it.
			return nil, apperr.New(apperr.ToolIntegrity, "the publisher no longer serves %s", baseOf(u))
		}
		return nil, apperr.New(apperr.Offline, "the publisher answered %d", res.StatusCode)
	}
	return res, nil
}

func baseOf(u string) string { return u[strings.LastIndex(u, "/")+1:] }

func netErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return apperr.Wrap(apperr.Offline, err, "downloading the component")
}

// download writes the package to dst, at most its approved size, with
// throttled progress.
func (m *Manager) download(ctx context.Context, rel Release, it *item, dst string) error {
	// A transfer that stalls ends as offline rather than hanging.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(stallTimeout, func() { cancel(errStalled) })
	defer stall.Stop()
	res, err := m.fetch(ctx, rel.URL)
	if err != nil {
		return stalled(ctx, err)
	}
	defer res.Body.Close()
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "creating the download")
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	var done int64
	for {
		n, rerr := res.Body.Read(buf)
		stall.Reset(stallTimeout)
		if n > 0 {
			if done+int64(n) > rel.Size {
				return apperr.New(apperr.ToolIntegrity, "the package is larger than approved")
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return apperr.Wrap(apperr.DiskFull, err, "writing the download")
			}
			done += int64(n)
			m.progress(rel.Name, it, done)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return stalled(ctx, netErr(ctx, rerr))
		}
	}
	if done != rel.Size {
		return apperr.New(apperr.ToolIntegrity, "the package ended early (%d of %d bytes)", done, rel.Size)
	}
	m.progress(rel.Name, it, done)
	return f.Sync()
}

func (m *Manager) progress(name Name, it *item, done int64) {
	m.mu.Lock()
	it.done = done
	now := m.cfg.Now()
	send := done == it.rel.Size || now.Sub(it.lastAt) >= m.cfg.Every
	if send {
		it.lastAt = now
	}
	m.mu.Unlock()
	if send {
		m.notify(name)
	}
}

// stallTimeout ends a package download that receives nothing this long.
var stallTimeout = 60 * time.Second

var errStalled = errors.New("components: the download stalled")

// stalled turns the watchdog's cancellation into an offline failure.
func stalled(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), errStalled) {
		return apperr.Wrap(apperr.Offline, errStalled, "downloading the component")
	}
	return err
}

func randID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// String describes a status for diagnostics.
func (s Status) String() string {
	v := "-"
	if s.Installed != nil {
		v = s.Installed.Version
	}
	return fmt.Sprintf("%s %s installed=%s approved=%s decision=%q users=%d", s.Name, s.Phase, v, s.Release.Version, s.Decision, s.Users)
}
