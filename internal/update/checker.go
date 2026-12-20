package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/owned"
)

// Every is how often a check runs while Keepin is open (PRD 9.4: at most
// once a day, never blocking the start).
const Every = 24 * time.Hour

// maxManifest bounds a manifest download.
const maxManifest = 64 << 10

// retryAfter is how soon a failed check is tried again.
const retryAfter = time.Hour

// ErrOff marks a Keepin built without an update channel: no address or
// no keys. Nothing is fetched.
var ErrOff = errors.New("update: no update channel in this build")

// Config is the channel a build checks: its manifest address and keys,
// set at build time. An empty URL or no keys turns updates off.
type Config struct {
	URL     string
	Keys    Keys
	Channel string
	Running string
	// Dir is where the state and downloads are kept (the data folder's
	// updates\).
	Dir     string
	HTTP    *http.Client
	Replace func(src, dst string) error
	Now     func() time.Time
	// Skip names releases never offered: one taken back after it did not
	// start here (PRD 9.4). Optional.
	Skip func(Artifact) bool
	// Owned is the data folder's ledger of Keepin's own files; nil opens
	// one in Dir. Downloads are entered in it before they exist, and only
	// what it proves is Keepin's is ever removed (Codex review RC2-01).
	Owned *owned.Ledger
}

// State is update.json: the last manifest taken, when it was checked, and
// a verified download waiting to be applied.
type State struct {
	SchemaVersion int  `json:"schemaVersion"`
	Last          Last `json:"last"`
	// CheckedAt is the last check that succeeded; FailedAt and Failure the
	// last that did not, when it came after ("offline", "refused").
	CheckedAt time.Time `json:"checkedAt,omitempty"`
	FailedAt  time.Time `json:"failedAt,omitempty"`
	Failure   string    `json:"failure,omitempty"`
	// Available is the newer app the last manifest offered, if any.
	Available *Artifact `json:"available,omitempty"`
	// Ready names the verified download of Available, in Dir.
	Ready string `json:"ready,omitempty"`
}

// Checker checks for and downloads updates. Its methods are safe for
// concurrent use; one Checker is the single writer of update.json.
type Checker struct {
	cfg  Config
	file fsutil.StateFile
	mu   sync.Mutex
	st   State
	// busy keeps one check or download at a time.
	busy sync.Mutex
}

// New returns a checker of cfg, reading what an earlier run kept. A
// damaged or newer update.json is kept as it is and the checker starts
// from nothing; a newer one is never written.
func New(cfg Config) *Checker {
	if cfg.HTTP == nil {
		// No overall timeout: it would cut a download of any real size.
		// Each step is bounded; the caller's context bounds the whole.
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
	if cfg.Owned == nil && cfg.Dir != "" {
		cfg.Owned = owned.Open(cfg.Dir, cfg.Replace)
	}
	c := &Checker{cfg: cfg, file: fsutil.StateFile{Path: filepath.Join(cfg.Dir, "update.json"), Schema: 1, Replace: cfg.Replace}}
	if cfg.Dir != "" {
		var st State
		if c.file.Load(&st) == nil {
			c.st = st
		}
		// What was read from disk is checked again: a download offered
		// must still be well formed.
		if c.st.Available != nil && c.st.Available.valid() != nil {
			c.st.Available, c.st.Ready = nil, ""
		}
		// An offer no longer newer (it is the version now running) or
		// skipped is withdrawn, and its download removed.
		if c.st.Available != nil && !c.offered(*c.st.Available) {
			c.adoptReadyLocked(c.st)
			c.st.Available, c.st.Ready = nil, ""
			c.removeStaleLocked()
		}
		// The last valid manifest kept stays the floor of what is taken,
		// should update.json be lost or damaged (PRD 9.4).
		if v := c.keptVersion(); v > c.st.Last.Version {
			c.st.Last.Version = v
		}
	}
	return c
}

// On reports whether this build has an update channel: an HTTPS address
// and keys.
func (c *Checker) On() bool {
	u, err := url.Parse(c.cfg.URL)
	return err == nil && u.Scheme == "https" && u.Host != "" &&
		len(c.cfg.Keys.Public) > 0 && c.cfg.Keys.Threshold > 0 && c.cfg.Dir != ""
}

// State returns what is known now. A release not newer than the running
// one is never offered (PRD 9.4), whatever an earlier check kept.
func (c *Checker) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.st
	if st.Available != nil {
		a := *st.Available
		st.Available = &a
		if !c.offered(a) {
			st.Available, st.Ready = nil, ""
		}
	}
	return st
}

// offered reports whether a is offered: newer than the running app, and
// not skipped.
func (c *Checker) offered(a Artifact) bool {
	return c.newer(a) && (c.cfg.Skip == nil || !c.cfg.Skip(a))
}

// newer reports whether a is newer than the running app.
func (c *Checker) newer(a Artifact) bool {
	cmp, err := CompareVersions(a.Version, c.cfg.Running)
	return err == nil && cmp > 0
}

// ReadyToApply returns the verified download to put in place and what it
// is. It is ready only in a build with the channel, and only while the
// kept manifest, signed by this build's keys for its channel, still offers
// exactly it: update.json alone is not believed (review of Phase 5).
func (c *Checker) ReadyToApply() (string, *Artifact, bool) {
	if !c.On() {
		return "", nil, false
	}
	st := c.State()
	if st.Available == nil || st.Ready == "" {
		return "", nil, false
	}
	raw, err := os.ReadFile(c.manifestCopy())
	if err != nil {
		return "", nil, false
	}
	m, newer, err := Verify(raw, Check{Keys: c.cfg.Keys, Channel: c.cfg.Channel, Running: c.cfg.Running, Now: c.cfg.Now()})
	if err != nil || !newer || m.App != *st.Available {
		return "", nil, false
	}
	a := m.App
	return filepath.Join(c.cfg.Dir, st.Ready), &a, true
}

// Due reports whether a check is due: none yet, the last a day ago, and
// no failed one within the hour.
func (c *Checker) Due() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.cfg.Now()
	if !c.st.FailedAt.IsZero() && c.st.FailedAt.After(c.st.CheckedAt) && now.Sub(c.st.FailedAt) < retryAfter {
		return false
	}
	return c.st.CheckedAt.IsZero() || now.Sub(c.st.CheckedAt) >= Every
}

// manifestCopy is the last valid manifest kept, in Dir.
func (c *Checker) manifestCopy() string { return filepath.Join(c.cfg.Dir, "manifest.json") }

// keptVersion is the version of the manifest copy, if its signatures
// still hold; its expiry does not matter for a floor.
func (c *Checker) keptVersion() int64 {
	raw, err := os.ReadFile(c.manifestCopy())
	if err != nil {
		return 0
	}
	var env Envelope
	if strictUnmarshal(raw, &env) != nil || checkSignatures(env, c.cfg.Keys) != nil {
		return 0
	}
	var m Manifest
	if strictUnmarshal(env.Signed, &m) != nil {
		return 0
	}
	return m.Version
}

// Check fetches the manifest and verifies it. It returns the newer app it
// offers, or nil when the running one is current. A refused manifest
// changes nothing kept but the time of the check.
func (c *Checker) Check(ctx context.Context) (*Artifact, error) {
	if !c.On() {
		return nil, ErrOff
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	raw, err := c.fetch(ctx)
	c.mu.Lock()
	last := c.st.Last
	c.mu.Unlock()
	var m *Manifest
	var newer bool
	if err == nil {
		m, newer, err = Verify(raw, Check{Keys: c.cfg.Keys, Channel: c.cfg.Channel, Running: c.cfg.Running, Last: last, Now: c.cfg.Now()})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.st
	next.SchemaVersion = 1
	if err != nil {
		// Not taken: never "up to date" for it. A manifest that offers an
		// older app also withdraws any offer kept.
		next.FailedAt, next.Failure = c.cfg.Now().UTC(), "offline"
		if errors.Is(err, ErrSignature) || errors.Is(err, ErrExpired) || errors.Is(err, ErrRollback) ||
			errors.Is(err, ErrDowngrade) || errors.Is(err, ErrFormat) || errors.Is(err, ErrChannel) ||
			errors.Is(err, ErrNewer) || errors.Is(err, ErrUnsafeAddr) {
			next.Failure = "refused"
		}
		if errors.Is(err, ErrDowngrade) {
			next.Available, next.Ready = nil, ""
		}
		c.saveLocked(next)
		return nil, err
	}
	next.CheckedAt, next.FailedAt, next.Failure = c.cfg.Now().UTC(), time.Time{}, ""
	next.Last = Last{Version: m.Version}
	c.adoptReadyLocked(next) // before it may stop being the one ready
	if newer && c.offered(m.App) {
		if next.Available == nil || *next.Available != m.App {
			next.Ready = "" // another release: an earlier download is not it
		}
		a := m.App
		next.Available = &a
	} else {
		next.Available, next.Ready = nil, ""
	}
	if err := c.saveLocked(next); err != nil {
		return nil, err
	}
	// The last valid manifest, kept for the floor it sets.
	_ = fsutil.WriteAtomic(c.manifestCopy(), raw, c.cfg.Replace)
	c.removeStaleLocked()
	return next.Available, nil
}

// removeStaleLocked removes downloads other than the one ready: only the
// ones the ledger proves Keepin made, whatever else is named alike.
func (c *Checker) removeStaleLocked() {
	if c.cfg.Owned == nil {
		return
	}
	entries, _ := os.ReadDir(c.cfg.Dir)
	for _, e := range entries {
		n := e.Name()
		if (strings.HasPrefix(n, "Keepin-") && (strings.HasSuffix(n, ".exe") || strings.HasSuffix(n, ".exe.part"))) && n != c.st.Ready {
			if rel, ok := c.cfg.Owned.Rel(filepath.Join(c.cfg.Dir, n)); ok {
				_, _ = c.cfg.Owned.Remove(rel)
			}
		}
	}
}

// adoptReadyLocked enters st's ready download in the ledger when its
// bytes are the signed release recorded for it: a download an earlier
// Keepin made before the ledger, or while it was held, then goes like
// any other once it is applied or stale.
func (c *Checker) adoptReadyLocked(st State) {
	if c.cfg.Owned == nil || st.Ready == "" || st.Available == nil ||
		st.Ready != "Keepin-"+st.Available.SHA256[:min(16, len(st.Available.SHA256))]+".exe" {
		return
	}
	rel := c.rel(filepath.Join(c.cfg.Dir, st.Ready))
	if rel != "" && !c.cfg.Owned.Owns(rel) {
		_ = c.cfg.Owned.SealIf(rel, st.Available.SHA256, st.Available.Size)
	}
}

// rel is a path's ledger form.
func (c *Checker) rel(abs string) string {
	r, _ := c.cfg.Owned.Rel(abs)
	return r
}

func (c *Checker) fetch(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Keepin-Desktop")
	res, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update: the manifest server answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxManifest+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxManifest {
		return nil, fmt.Errorf("%w: larger than %d bytes", ErrFormat, maxManifest)
	}
	return b, nil
}

// client follows redirects over HTTPS only.
func (c *Checker) client() *http.Client {
	cl := *c.cfg.HTTP
	cl.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" {
			return ErrUnsafeAddr
		}
		if len(via) > 5 {
			return errors.New("update: too many redirects")
		}
		return nil
	}
	return &cl
}

// Download fetches the available app into Dir and verifies it: its exact
// size and SHA-256. progress, when set, hears the bytes received of the
// size. It returns the verified file's path. A download that fails or
// does not match leaves nothing behind.
func (c *Checker) Download(ctx context.Context, progress func(done, total int64)) (string, error) {
	if !c.On() {
		return "", ErrOff
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	st := c.State() // an older or current app is not offered here
	if st.Available == nil {
		return "", errors.New("update: nothing newer to download")
	}
	a := *st.Available
	if err := a.valid(); err != nil {
		return "", err
	}
	name := "Keepin-" + a.SHA256[:16] + ".exe"
	final := filepath.Join(c.cfg.Dir, name)
	if st.Ready == name {
		if f, err := os.Open(final); err == nil {
			err = VerifyArtifact(f, a)
			f.Close()
			if err == nil {
				// Proven Keepin's from now on (one an earlier Keepin made,
				// or made while the ledger was held), so it goes when stale.
				if c.cfg.Owned != nil && !c.cfg.Owned.Owns(c.rel(final)) {
					_ = c.cfg.Owned.SealIf(c.rel(final), a.SHA256, a.Size)
				}
				return final, nil // already here and still whole
			}
		}
	}
	if err := os.MkdirAll(c.cfg.Dir, 0o755); err != nil {
		return "", err
	}
	if c.cfg.Owned == nil {
		return "", errors.New("update: no ledger of Keepin's files")
	}
	part := final + ".part"
	// A file of that name Keepin made before (a damaged copy) goes; one
	// that is not Keepin's is never used or written over.
	if _, err := os.Lstat(final); err == nil {
		// Keepin's earlier copy (damaged) goes; a file it cannot prove is
		// its own is moved whole into staging\kept, never removed.
		if c.cfg.Owned.Owns(c.rel(final)) {
			if _, err := c.cfg.Owned.Remove(c.rel(final)); err != nil {
				return "", fmt.Errorf("update: the earlier download %s is in use: %w", name, err)
			}
		} else if _, err := c.cfg.Owned.SetAside(c.rel(final)); err != nil {
			return "", fmt.Errorf("%w: %s", owned.ErrForeign, name)
		}
	}
	err := c.downloadTo(ctx, a, part, progress)
	if err == nil {
		err = c.cfg.Owned.Rename(c.rel(part), c.rel(final))
	}
	if err == nil {
		err = c.cfg.Owned.SealAs(c.rel(final), a.SHA256, a.Size)
	}
	if err != nil {
		_, _ = c.cfg.Owned.Remove(c.rel(part))
		return "", err
	}
	c.mu.Lock()
	next := c.st
	if next.Available != nil && *next.Available == a {
		next.Ready = name
	}
	err = c.saveLocked(next)
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	return final, nil
}

func (c *Checker) downloadTo(ctx context.Context, a Artifact, part string, progress func(done, total int64)) error {
	if err := a.valid(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Keepin-Desktop")
	res, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("update: the download server answered %d", res.StatusCode)
	}
	if err := c.cfg.Owned.Reserve(c.rel(part)); err != nil {
		if !errors.Is(err, owned.ErrForeign) {
			return err
		}
		if _, aerr := c.cfg.Owned.SetAside(c.rel(part)); aerr != nil {
			return err
		}
		if err := c.cfg.Owned.Reserve(c.rel(part)); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	// The SHA-256 of what is written goes in the ledger as it is synced:
	// after a stop the file is removed only while it still holds those
	// bytes (Codex review RC3-01).
	proof, err := c.cfg.Owned.Prove(c.rel(part), f, 0)
	if err != nil {
		return err
	}
	var body io.Reader = io.LimitReader(res.Body, a.Size+1)
	if progress != nil {
		body = &counting{r: body, total: a.Size, fn: progress}
	}
	w := &confirming{f: f, proof: proof}
	if _, err := io.Copy(w, body); err != nil {
		return err
	}
	if err := w.confirm(); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return VerifyArtifact(f, a)
}

func (c *Checker) saveLocked(next State) error {
	if c.cfg.Dir == "" {
		c.st = next
		return nil
	}
	if err := os.MkdirAll(c.cfg.Dir, 0o755); err != nil {
		return err
	}
	if err := c.file.Save(next); err != nil {
		return err
	}
	c.st = next
	return nil
}

// confirming writes to f and records in the ledger, every few megabytes
// and at the end, the bytes synced so far.
type confirming struct {
	f         *os.File
	proof     *owned.Proof
	pending   int64
	confirmed bool
}

// confirmFirst and confirmEvery are when confirming records the bytes: once
// early, so a stop leaves little that nothing proves, then every few MB.
var confirmFirst, confirmEvery int64 = 256 << 10, 4 << 20

func (w *confirming) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	w.proof.Write(p[:n])
	every := confirmEvery
	if !w.confirmed {
		every = confirmFirst
	}
	if w.pending += int64(n); err == nil && w.pending >= every {
		err = w.confirm()
	}
	return n, err
}

func (w *confirming) confirm() error {
	if err := w.f.Sync(); err != nil {
		return err
	}
	w.pending, w.confirmed = 0, true
	return w.proof.Confirm()
}

// counting reports the bytes read through it.
type counting struct {
	r     io.Reader
	done  int64
	total int64
	fn    func(done, total int64)
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.done += int64(n)
		c.fn(c.done, c.total)
	}
	return n, err
}
