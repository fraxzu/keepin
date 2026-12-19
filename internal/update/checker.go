package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/fsutil"
)

// Every is how often a check runs while Keepin is open (PRD 9.4: at most
// once a day, never blocking the start).
const Every = 24 * time.Hour

// maxManifest bounds a manifest download.
const maxManifest = 64 << 10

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
}

// State is update.json: the last manifest taken, when it was checked, and
// a verified download waiting to be applied.
type State struct {
	SchemaVersion int       `json:"schemaVersion"`
	Last          Last      `json:"last"`
	CheckedAt     time.Time `json:"checkedAt,omitempty"`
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
		cfg.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	c := &Checker{cfg: cfg, file: fsutil.StateFile{Path: filepath.Join(cfg.Dir, "update.json"), Schema: 1, Replace: cfg.Replace}}
	if cfg.Dir != "" {
		var st State
		if c.file.Load(&st) == nil {
			c.st = st
		}
	}
	return c
}

// On reports whether this build has an update channel.
func (c *Checker) On() bool {
	return c.cfg.URL != "" && len(c.cfg.Keys.Public) > 0 && c.cfg.Keys.Threshold > 0 && c.cfg.Dir != ""
}

// State returns what is known now.
func (c *Checker) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.st
	if st.Available != nil {
		a := *st.Available
		st.Available = &a
	}
	return st
}

// Due reports whether a check is due: none yet, or the last a day ago.
func (c *Checker) Due() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.CheckedAt.IsZero() || c.cfg.Now().Sub(c.st.CheckedAt) >= Every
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
	next.CheckedAt = c.cfg.Now().UTC()
	if err == nil {
		next.Last = Last{Version: m.Version}
		if newer {
			if next.Available == nil || *next.Available != m.App {
				next.Ready = "" // another release: an earlier download is not it
			}
			a := m.App
			next.Available = &a
		} else {
			next.Available, next.Ready = nil, ""
		}
	}
	if serr := c.saveLocked(next); serr != nil && err == nil {
		err = serr
	}
	if err != nil {
		return nil, err
	}
	return next.Available, nil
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
// size and SHA-256. It returns the verified file's path. A download that
// fails or does not match leaves nothing behind.
func (c *Checker) Download(ctx context.Context) (string, error) {
	if !c.On() {
		return "", ErrOff
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	st := c.State()
	if st.Available == nil {
		return "", errors.New("update: nothing to download")
	}
	a := *st.Available
	name := "Keepin-" + a.SHA256[:16] + ".exe"
	final := filepath.Join(c.cfg.Dir, name)
	if st.Ready == name {
		if f, err := os.Open(final); err == nil {
			err = VerifyArtifact(f, a)
			f.Close()
			if err == nil {
				return final, nil // already here and still whole
			}
		}
	}
	if err := os.MkdirAll(c.cfg.Dir, 0o755); err != nil {
		return "", err
	}
	part := final + ".part"
	err := c.downloadTo(ctx, a, part)
	if err == nil {
		err = os.Rename(part, final)
	}
	if err != nil {
		os.Remove(part)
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

func (c *Checker) downloadTo(ctx context.Context, a Artifact, part string) error {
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
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, io.LimitReader(res.Body, a.Size+1)); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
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
