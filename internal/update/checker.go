package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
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

// retryAfter is how soon a failed check or download is tried again: at the
// host's next hourly look, though it was tried a moment after the last one.
const retryAfter = 55 * time.Minute

// maxRetries is how often a release's failed download is tried again by
// itself; from then on only the day's check tries it. A slow line, or bytes
// that never match, would else fetch the whole release every hour for good.
const maxRetries = 2

// ErrOff marks a Keepin built without an update channel: no address or
// no keys. Nothing is fetched.
var ErrOff = errors.New("update: no update channel in this build")

// The release channels. Stable offers final versions, and is what a final
// version follows; Beta offers pre-releases as well, and is what one follows.
const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
)

// errNoRelease is the answer for a channel nothing was published on.
var errNoRelease = errors.New("update: no release on this channel")

// ValidChannel reports whether ch is a release channel.
func ValidChannel(ch string) bool { return ch == ChannelStable || ch == ChannelBeta }

// Android is the Product of Keepin for Android.
const Android = "android"

// Served is the name a manifest of product's channel ch carries and is
// published under. The keys sign for every product, so the name inside the
// signed bytes is what keeps one product from taking another's release.
func Served(product, ch string) string {
	if product == "" {
		return ch
	}
	return product + "-" + ch
}

// channelOf is the channel in a served name.
func channelOf(served string) string { return strings.TrimPrefix(served, Android+"-") }

// DefaultChannel is the channel a version follows: Beta for a pre-release
// such as 0.6.0-beta.1, Stable otherwise.
func DefaultChannel(running string) string {
	if v, err := parseVersion(running); err == nil && len(v.pre) > 0 {
		return ChannelBeta
	}
	return ChannelStable
}

// Official is the address of the signed manifests in Keepin's repository,
// one per channel: {channel} is replaced by its name. The apps they offer
// are assets of the repository's GitHub Releases.
const Official = "https://raw.githubusercontent.com/fraxzu/keepin/main/updates/{channel}.json"

// Config is the channel a build checks: its manifest address and keys,
// set at build time. An empty URL or no keys turns updates off.
type Config struct {
	// URL is the manifest's address; "{channel}" in it is replaced by the
	// channel's served name.
	URL  string
	Keys Keys
	// Product is what the build is: "" for Windows, or Android.
	Product string
	// Channel is the channel followed; empty or unknown, the running
	// version's DefaultChannel. Keepin leaves it empty. Up to 0.5.1 the user
	// could choose one, which tests of the way from there set here.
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
	SchemaVersion int `json:"schemaVersion"`
	// Last is the Stable channel's floor: the last manifest version taken.
	Last Last `json:"last"`
	// Floors are the other channels' floors, by channel.
	Floors map[string]Last `json:"floors,omitempty"`
	// Channel is the channel the check, the offer and the download below
	// come from; empty is Stable (Keepin 0.5.0-beta.1 and before).
	Channel string `json:"channel,omitempty"`
	// CheckedAt is the last check that succeeded; FailedAt and Failure the
	// last that did not, when it came after: "offline", "refused", or
	// "none" for a channel without a release.
	CheckedAt time.Time `json:"checkedAt,omitempty"`
	FailedAt  time.Time `json:"failedAt,omitempty"`
	Failure   string    `json:"failure,omitempty"`
	// Available is the newer app the last manifest offered, if any.
	Available *Artifact `json:"available,omitempty"`
	// Ready names the verified download of Available, in Dir.
	Ready string `json:"ready,omitempty"`
	// TriedAt is when a download of Available began that did not finish:
	// it failed, or Keepin closed or was ended meanwhile.
	TriedAt time.Time `json:"triedAt,omitempty"`
	// Tries is how many downloads of Available began since the last that
	// finished.
	Tries int `json:"tries,omitempty"`
}

// Checker checks for and downloads updates. Its methods are safe for
// concurrent use; one Checker is the single writer of update.json.
type Checker struct {
	cfg  Config
	file fsutil.StateFile
	mu   sync.Mutex
	st   State
	// channel is the channel followed.
	channel string
	// busy keeps one check or download at a time.
	busy sync.Mutex
	// open is done once Keepin closes (Shutdown).
	open  context.Context
	close context.CancelFunc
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
	c := &Checker{cfg: cfg, file: fsutil.StateFile{Path: filepath.Join(cfg.Dir, "update.json"), Schema: 1, Replace: cfg.Replace},
		channel: cfg.Channel}
	c.open, c.close = context.WithCancel(context.Background())
	if !ValidChannel(c.channel) {
		c.channel = DefaultChannel(cfg.Running)
	}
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
		// What another channel checked, offered or downloaded is not this
		// one's (its floor stays): the choice of Keepin 0.5.1 and before, or
		// a final version after a pre-release.
		switched := stateChannel(c.st) != c.channel
		if switched {
			c.adoptReadyLocked(c.st) // so that it goes below
			c.st.CheckedAt, c.st.FailedAt, c.st.Failure = time.Time{}, time.Time{}, ""
			c.st.Available, c.st.Ready, c.st.TriedAt, c.st.Tries = nil, "", time.Time{}, 0
			c.st.Channel = c.channel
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
		for _, ch := range []string{ChannelStable, ChannelBeta} {
			if v := c.keptVersion(ch); v > floorOf(c.st, ch).Version {
				c.st = withFloor(c.st, ch, Last{Version: v})
			}
		}
		// Only expose signed offers and notes to the UI. A stale copy
		// needs a fresh check even if the previous one was recent.
		if a := c.st.Available; a != nil && c.On() {
			if err := c.verifyOffer(c.st); err != nil {
				c.st.Available, c.st.Ready = nil, ""
				c.st.CheckedAt = time.Time{}
			} else if c.st.Ready != "" {
				name := c.downloadName(*a)
				if fi, err := os.Lstat(filepath.Join(cfg.Dir, name)); c.st.Ready != name || err != nil || !fi.Mode().IsRegular() || fi.Size() != a.Size {
					c.st.Ready = ""
				}
			}
		}
		if switched {
			c.removeStaleLocked()
		}
	}
	return c
}

// stateChannel is the channel st belongs to.
func stateChannel(st State) string {
	if st.Channel == "" {
		return ChannelStable
	}
	return st.Channel
}

// floorOf is ch's floor in st.
func floorOf(st State, ch string) Last {
	if ch == ChannelStable {
		return st.Last
	}
	return st.Floors[ch]
}

// withFloor returns st with ch's floor set to l.
func withFloor(st State, ch string, l Last) State {
	if ch == ChannelStable {
		st.Last = l
		return st
	}
	floors := make(map[string]Last, len(st.Floors)+1)
	for k, v := range st.Floors {
		floors[k] = v
	}
	floors[ch] = l
	st.Floors = floors
	return st
}

// Channel is the channel followed.
func (c *Checker) Channel() string { return c.channel }

// served is ch's name for this product.
func (c *Checker) served(ch string) string { return Served(c.cfg.Product, ch) }

// url is the manifest's address for ch.
func (c *Checker) url(ch string) string {
	return strings.ReplaceAll(c.cfg.URL, "{channel}", c.served(ch))
}

// On reports whether this build has an update channel: an HTTPS address
// and keys.
func (c *Checker) On() bool {
	u, err := url.Parse(c.url(ChannelStable))
	return err == nil && u.Scheme == "https" && u.Host != "" &&
		len(c.cfg.Keys.Public) > 0 && c.cfg.Keys.Threshold > 0 && c.cfg.Dir != ""
}

// State returns what is known now. A release not newer than the running
// one is never offered (PRD 9.4), whatever an earlier check kept.
func (c *Checker) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.st
	st.Floors = maps.Clone(st.Floors)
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
	// Closing must not wait for an in-flight network transfer.
	if !c.busy.TryLock() {
		return "", nil, false
	}
	defer c.busy.Unlock()
	st := c.State()
	if st.Available == nil || st.Ready != c.downloadName(*st.Available) || c.verifyOffer(st) != nil {
		return "", nil, false
	}
	return filepath.Join(c.cfg.Dir, st.Ready), st.Available, true
}

// Shutdown stops the check or download under way because Keepin closes, and
// starts no other. It waits for it to end, at most until ctx is done: a
// download cut by the end of the process would leave a file whose last bytes
// nothing proves are Keepin's, and that nothing would then remove.
func (c *Checker) Shutdown(ctx context.Context) error {
	c.close()
	ended := make(chan struct{})
	go func() {
		c.busy.Lock()
		c.busy.Unlock()
		close(ended)
	}()
	select {
	case <-ended:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// untilClosed returns ctx, done as well once Keepin closes.
func (c *Checker) untilClosed(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.open, cancel)
	return ctx, func() { stop(); cancel() }
}

// ext is what the product's releases are.
func (c *Checker) ext() string {
	if c.cfg.Product == Android {
		return ".apk"
	}
	return ".exe"
}

func (c *Checker) downloadName(a Artifact) string { return "Keepin-" + a.SHA256[:16] + c.ext() }

// verifyOffer binds cached metadata to the channel followed and its
// latest accepted serial. Call during construction or while holding busy.
func (c *Checker) verifyOffer(st State) error {
	ch := c.channel
	if stateChannel(st) != ch {
		return ErrChannel
	}
	raw, err := os.ReadFile(c.manifestCopy(ch))
	if err != nil {
		return err
	}
	m, newer, err := Verify(raw, Check{Keys: c.cfg.Keys, Channel: c.served(ch), Running: c.cfg.Running, Now: c.cfg.Now(), Last: floorOf(st, ch)})
	if err != nil {
		return err
	}
	if !newer || st.Available == nil || m.App != *st.Available {
		return ErrArtifact
	}
	return nil
}

// Due reports whether a check is due: none yet, the last a day ago, and
// no failed one within the hour, nor a failed download, which the host may
// try again after it.
func (c *Checker) Due() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.cfg.Now()
	if withinRetry(c.st.TriedAt, now) || c.st.FailedAt.After(c.st.CheckedAt) && withinRetry(c.st.FailedAt, now) {
		return false
	}
	return c.st.CheckedAt.IsZero() || c.st.CheckedAt.After(now) || now.Sub(c.st.CheckedAt) >= Every
}

// DownloadDue reports whether a download that did not finish is due again,
// an hour after it began and at most maxRetries times. One never begun is
// not: the user may have only asked whether there is a newer version.
func (c *Checker) DownloadDue() bool {
	st := c.State()
	return c.On() && st.Available != nil && st.Ready == "" && !st.TriedAt.IsZero() && st.Tries <= maxRetries && !withinRetry(st.TriedAt, c.cfg.Now())
}

// withinRetry reports whether what failed at t waits before it is tried
// again. A time still to come was written while the clock was wrong.
func withinRetry(t, now time.Time) bool {
	return !t.IsZero() && !t.After(now) && now.Sub(t) < retryAfter
}

// manifestCopy is ch's last valid manifest kept, in Dir: manifest.json
// for Stable, as Keepin 0.5.0-beta.1 kept it, and manifest-<ch>.json.
func (c *Checker) manifestCopy(ch string) string {
	if ch == ChannelStable {
		return filepath.Join(c.cfg.Dir, "manifest.json")
	}
	return filepath.Join(c.cfg.Dir, "manifest-"+ch+".json")
}

// keptVersion is the version of ch's manifest copy, if its signatures
// still hold and it is ch's; its expiry does not matter for a floor.
func (c *Checker) keptVersion(ch string) int64 {
	raw, err := os.ReadFile(c.manifestCopy(ch))
	if err != nil {
		return 0
	}
	var env Envelope
	if strictUnmarshal(raw, &env) != nil || checkSignatures(env, c.cfg.Keys) != nil {
		return 0
	}
	var m Manifest
	if strictUnmarshal(env.Signed, &m) != nil || m.Channel != c.served(ch) {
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
	ctx, cancel := c.untilClosed(ctx)
	defer cancel()
	ch := c.channel
	c.mu.Lock()
	last := floorOf(c.st, ch)
	c.mu.Unlock()
	raw, err := c.fetch(ctx, ch)
	var m *Manifest
	var newer bool
	if err == nil {
		m, newer, err = Verify(raw, Check{Keys: c.cfg.Keys, Channel: c.served(ch), Running: c.cfg.Running, Last: last, Now: c.cfg.Now()})
	}
	// The running app is ahead of its channel: a pre-release after moving
	// from Beta to Stable, or a release installed by hand before the
	// manifest names it. The signed manifest says nothing newer is there.
	if errors.Is(err, ErrDowngrade) && m != nil {
		err, newer = nil, false
	}
	if err != nil && c.open.Err() != nil {
		return nil, err // cut by closing: no failure to keep
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.st
	next.SchemaVersion = 1
	next.Channel = ch
	if err != nil {
		// Not taken: never "up to date" for it.
		next.FailedAt, next.Failure = c.cfg.Now().UTC(), "offline"
		if errors.Is(err, ErrSignature) || errors.Is(err, ErrExpired) || errors.Is(err, ErrRollback) ||
			errors.Is(err, ErrFormat) || errors.Is(err, ErrChannel) ||
			errors.Is(err, ErrNewer) || errors.Is(err, ErrUnsafeAddr) {
			next.Failure = "refused"
		}
		if errors.Is(err, errNoRelease) {
			next.Failure = "none"
		}
		c.saveLocked(next)
		return nil, err
	}
	next.CheckedAt, next.FailedAt, next.Failure = c.cfg.Now().UTC(), time.Time{}, ""
	next = withFloor(next, ch, Last{Version: m.Version})
	c.adoptReadyLocked(next) // before it may stop being the one ready
	if newer && c.offered(m.App) {
		if next.Available == nil || *next.Available != m.App {
			next.Ready, next.TriedAt, next.Tries = "", time.Time{}, 0 // another release: an earlier download is not it
		}
		a := m.App
		next.Available = &a
	} else {
		next.Available, next.Ready, next.TriedAt, next.Tries = nil, "", time.Time{}, 0
	}
	// Keep the signed proof before advertising the offer. If saving
	// update.json fails, the copy still protects the floor on restart.
	if err := fsutil.WriteAtomic(c.manifestCopy(ch), raw, c.cfg.Replace); err != nil {
		return nil, err
	}
	if err := c.saveLocked(next); err != nil {
		c.st = next
		return nil, err
	}
	c.removeStaleLocked()
	if next.Available == nil {
		return nil, nil
	}
	offer := *next.Available
	return &offer, nil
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
		if (strings.HasPrefix(n, "Keepin-") && (strings.HasSuffix(n, c.ext()) || strings.HasSuffix(n, c.ext()+".part"))) && n != c.st.Ready {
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
		st.Ready != "Keepin-"+st.Available.SHA256[:min(16, len(st.Available.SHA256))]+c.ext() {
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

func (c *Checker) fetch(ctx context.Context, ch string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url(ch), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Keepin-Desktop")
	res, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNoRelease
	}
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
	ctx, cancel := c.untilClosed(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	st := c.State() // an older or current app is not offered here
	if st.Available == nil {
		return "", errors.New("update: nothing newer to download")
	}
	a := *st.Available
	if err := a.valid(); err != nil {
		return "", err
	}
	if err := c.verifyOffer(st); err != nil {
		return "", err
	}
	name := c.downloadName(a)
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
	// Recorded before the server is asked, so that the end of the process
	// counts too, and what cannot be recorded is not fetched in vain.
	c.mu.Lock()
	next := c.st
	next.TriedAt, next.Tries = c.cfg.Now().UTC(), next.Tries+1
	err := c.saveLocked(next)
	c.st.TriedAt, c.st.Tries = next.TriedAt, next.Tries
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	err = c.downloadTo(ctx, a, part, progress)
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
	next = c.st
	if next.Available != nil && *next.Available == a {
		next.Ready, next.TriedAt, next.Tries = name, time.Time{}, 0
	}
	err = c.saveLocked(next)
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	c.removeCut(name)
	return final, nil
}

// removeCut removes what a Keepin ended by force left of the download name:
// set aside whole, as its last bytes were not confirmed, it is Keepin's now
// that the verified release starts with exactly them. Another file stays.
func (c *Checker) removeCut(name string) {
	kept := filepath.Join(c.cfg.Owned.Dir(), "staging", "kept")
	entries, _ := os.ReadDir(kept)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), "-"+name+".part") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		f, err := os.Open(filepath.Join(c.cfg.Dir, name))
		if err != nil {
			return
		}
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(f, fi.Size()))
		f.Close()
		rel := c.rel(filepath.Join(kept, e.Name()))
		if err == nil && n == fi.Size() && c.cfg.Owned.SealIf(rel, hex.EncodeToString(h.Sum(nil)), n) {
			_, _ = c.cfg.Owned.Remove(rel)
		}
	}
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
	// Once closed, only the bytes confirmed prove it is Keepin's, in this
	// run too (Codex review RC4-01).
	defer c.cfg.Owned.Closed(c.rel(part))
	// A file that got no byte goes, closed, while its time still proves
	// it: nothing else could (independent review of RC4-01).
	var wrote int64
	defer func() {
		if wrote == 0 {
			_, _ = c.cfg.Owned.Remove(c.rel(part))
		}
	}()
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
	w := proof.Writer(f)
	if wrote, err = io.Copy(w, body); err != nil {
		_ = w.Confirm() // what came stays proven, so it can go
		return err
	}
	if err := w.Confirm(); err != nil {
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
