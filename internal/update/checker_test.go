package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// host serves a signed manifest and the app it names over HTTPS.
type host struct {
	srv      *httptest.Server
	mu       sync.Mutex
	manifest []byte
	app      []byte
	served   int
}

func newHost(t *testing.T) *host {
	h := &host{}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		switch r.URL.Path {
		case "/manifest.json":
			w.Write(h.manifest)
		case "/Keepin.exe":
			h.served++
			w.Write(h.app)
		case "/plain":
			http.Redirect(w, r, "http://example.invalid/manifest.json", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

// publish signs a manifest of version v offering app at appVersion.
func (h *host) publish(t *testing.T, s signer, v int64, appVersion string, app []byte) Manifest {
	sum := sha256.Sum256(app)
	m := Manifest{SchemaVersion: 1, Channel: "stable", Version: v, Expires: now.Add(7 * 24 * time.Hour),
		App: Artifact{Version: appVersion, URL: h.srv.URL + "/Keepin.exe", Size: int64(len(app)), SHA256: hex.EncodeToString(sum[:])}}
	raw := envelope(t, marshal(t, m), s)
	h.mu.Lock()
	h.manifest, h.app = raw, app
	h.mu.Unlock()
	return m
}

func checker(t *testing.T, h *host, s signer, dir string) *Checker {
	t.Helper()
	clock := now
	return New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.4.0-phase4", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return clock }})
}

func TestNoChannelNoNetwork(t *testing.T) {
	c := New(Config{Dir: t.TempDir(), Running: "0.4.0"})
	if c.On() {
		t.Fatal("on without an address or keys")
	}
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrOff) {
		t.Errorf("check: %v", err)
	}
	if _, err := c.Download(context.Background()); !errors.Is(err, ErrOff) {
		t.Errorf("download: %v", err)
	}
}

func TestCheckDownloadAndRemember(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	if !c.Due() {
		t.Fatal("a first check is not due")
	}
	a, err := c.Check(context.Background())
	if err != nil || a == nil || a.Version != "0.5.0" {
		t.Fatalf("check: %+v %v", a, err)
	}
	if c.Due() {
		t.Error("due again right after a check")
	}
	path, err := c.Download(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "Keepin 0.5.0" {
		t.Errorf("downloaded %q", b)
	}
	// Kept across a restart: the same download is not fetched again.
	again := checker(t, h, s, dir)
	if st := again.State(); st.Last.Version != 7 || st.Available == nil || st.Ready == "" {
		t.Fatalf("state after restart: %+v", st)
	}
	if p, err := again.Download(context.Background()); err != nil || p != path || h.served != 1 {
		t.Errorf("second download: %s %v, served %d", p, err, h.served)
	}
}

// Once a manifest of version 7 was taken, one of version 5 is refused,
// also after a restart: no rollback, no replay (PRD 9.4).
func TestOlderManifestRefusedAfterARestart(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	if _, err := checker(t, h, s, dir).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.publish(t, s, 5, "0.6.0", []byte("an old manifest with a tempting app"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrRollback) {
		t.Fatalf("err = %v", err)
	}
	if st := c.State(); st.Last.Version != 7 || st.Available == nil || st.Available.Version != "0.5.0" {
		t.Errorf("a refused manifest changed what is kept: %+v", st)
	}
}

func TestRefusedOrBrokenDownloadsLeaveNothing(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.app = []byte("Keepin 0.5.0 with a byte more")
	h.mu.Unlock()
	if _, err := c.Download(context.Background()); !errors.Is(err, ErrArtifact) {
		t.Fatalf("err = %v", err)
	}
	h.mu.Lock()
	h.app = []byte("Keepin 0.5.X")
	h.mu.Unlock()
	if _, err := c.Download(context.Background()); !errors.Is(err, ErrArtifact) {
		t.Fatalf("err = %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".exe") || strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("left %s", e.Name())
		}
	}
	if c.State().Ready != "" {
		t.Error("a refused download is marked ready")
	}
}

// A manifest signed by another key, or the current version offered, makes
// nothing available.
func TestCurrentOrForeignManifest(t *testing.T) {
	h, s, other := newHost(t), newSigner(t), newSigner(t)
	dir := t.TempDir()
	h.publish(t, other, 7, "0.5.0", []byte("Keepin from elsewhere"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrSignature) {
		t.Fatalf("foreign: %v", err)
	}
	if c.State().Available != nil {
		t.Error("a foreign manifest offered an app")
	}
	h.publish(t, s, 8, "0.4.0-phase4", []byte("the running one"))
	if a, err := c.Check(context.Background()); err != nil || a != nil {
		t.Errorf("current: %+v %v", a, err)
	}
}

func TestManifestAddressRules(t *testing.T) {
	h, s := newHost(t), newSigner(t)
	c := checker(t, h, s, t.TempDir())
	c.cfg.URL = h.srv.URL + "/plain" // redirects to plain HTTP
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrUnsafeAddr) {
		t.Errorf("redirect to HTTP: %v", err)
	}
	// A well-formed, signed manifest padded past the limit is refused
	// before it is read whole.
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	h.mu.Lock()
	h.manifest = append(h.manifest[:len(h.manifest)-1], append([]byte(strings.Repeat(" ", maxManifest)), '}')...)
	h.mu.Unlock()
	c.cfg.URL = h.srv.URL + "/manifest.json"
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrFormat) {
		t.Errorf("oversized: %v", err)
	}
}

func TestNewerStateFileIsKept(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	newer := `{"schemaVersion":2,"last":"elsewhere"}`
	os.WriteFile(filepath.Join(dir, "update.json"), []byte(newer), 0o644)
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	if b, _ := os.ReadFile(filepath.Join(dir, "update.json")); string(b) != newer {
		t.Error("a newer Keepin's update.json was written over")
	}
}

// A newer release than the one downloaded makes that download stale: it
// is not shown as ready for the new version.
func TestNewReleaseMakesTheDownloadStale(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	if _, err := c.Download(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.publish(t, s, 8, "0.6.0", []byte("Keepin 0.6.0"))
	if a, err := c.Check(context.Background()); err != nil || a.Version != "0.6.0" {
		t.Fatalf("%+v %v", a, err)
	}
	if st := c.State(); st.Ready != "" {
		t.Errorf("0.5.0's download shown as ready for 0.6.0: %+v", st)
	}
	p, err := c.Download(context.Background())
	if b, _ := os.ReadFile(p); err != nil || string(b) != "Keepin 0.6.0" {
		t.Errorf("%q %v", b, err)
	}
}
