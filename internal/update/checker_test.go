package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/owned"
)

// host serves a signed manifest and the app it names over HTTPS.
type host struct {
	srv      *httptest.Server
	mu       sync.Mutex
	manifest []byte
	app      []byte
	served   int
	stall    int // bytes of the app served before the answer stalls; 0 none, -1 no byte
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
			if h.stall != 0 {
				// Part of the body, then nothing until the client goes:
				// a transfer that a stop cuts.
				part, total := h.app[:max(h.stall, 0)], len(h.app)
				h.mu.Unlock()
				w.Header().Set("Content-Length", fmt.Sprint(total))
				w.Write(part)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				h.mu.Lock()
				return
			}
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
	if _, err := c.Download(context.Background(), nil); !errors.Is(err, ErrOff) {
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
	path, err := c.Download(context.Background(), nil)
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
	if p, err := again.Download(context.Background(), nil); err != nil || p != path || h.served != 1 {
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
	if _, err := c.Download(context.Background(), nil); !errors.Is(err, ErrArtifact) {
		t.Fatalf("err = %v", err)
	}
	h.mu.Lock()
	h.app = []byte("Keepin 0.5.X")
	h.mu.Unlock()
	if _, err := c.Download(context.Background(), nil); !errors.Is(err, ErrArtifact) {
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
	c.cfg.Running = "0.4.0"
	h.publish(t, s, 8, c.cfg.Running, []byte("the running one"))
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
	if _, err := c.Download(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	h.publish(t, s, 8, "0.6.0", []byte("Keepin 0.6.0"))
	if a, err := c.Check(context.Background()); err != nil || a.Version != "0.6.0" {
		t.Fatalf("%+v %v", a, err)
	}
	if st := c.State(); st.Ready != "" {
		t.Errorf("0.5.0's download shown as ready for 0.6.0: %+v", st)
	}
	p, err := c.Download(context.Background(), nil)
	if b, _ := os.ReadFile(p); err != nil || string(b) != "Keepin 0.6.0" {
		t.Errorf("%q %v", b, err)
	}
}

// A build's keys and threshold: any doubt turns updates off rather than
// weakening the check (review of Phase 5 groundwork).
func TestParseKeys(t *testing.T) {
	a, b := newSigner(t), newSigner(t)
	ka, kb := b64(a.pub), b64(b.pub)
	if k, err := ParseKeys(ka+","+kb, "2"); err != nil || k.Threshold != 2 || len(k.Public) != 2 {
		t.Fatalf("%+v %v", k, err)
	}
	if k, err := ParseKeys(ka, ""); err != nil || k.Threshold != 1 {
		t.Fatalf("default threshold: %+v %v", k, err)
	}
	for _, tc := range []struct{ keys, th string }{
		{ka, "2 "}, {ka, " 2"}, {ka, "0"}, {ka, "-1"}, {ka, "two"}, {ka, "2"}, {ka + ",AAAA", "1"}, {"", "1"}, {ka + ", " + kb, "1"},
	} {
		if k, err := ParseKeys(tc.keys, tc.th); err == nil {
			t.Errorf("keys %q threshold %q taken: %+v", tc.keys, tc.th, k)
		}
	}
}

func b64(pub []byte) string { return base64.StdEncoding.EncodeToString(pub) }

// The last valid manifest is kept: with update.json damaged, an older
// manifest is still refused (PRD 9.4).
func TestKeptManifestStaysTheFloor(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	if _, err := checker(t, h, s, dir).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "update.json"), []byte("{damaged"), 0o644)
	h.publish(t, s, 5, "0.6.0", []byte("an older manifest"))
	if _, err := checker(t, h, s, dir).Check(context.Background()); !errors.Is(err, ErrRollback) {
		t.Errorf("after update.json was damaged: %v", err)
	}
}

// Downloads report progress, and an older download goes once a newer
// release is found.
func TestProgressAndStaleDownloads(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	var last, total int64
	old, err := c.Download(context.Background(), func(d, tt int64) { last, total = d, tt })
	if err != nil || last != total || total != int64(len("Keepin 0.5.0")) {
		t.Fatalf("progress %d of %d: %v", last, total, err)
	}
	// A part Keepin left (entered in its ledger) goes; a file named alike
	// that Keepin never made stays (Codex review RC2-01).
	c.cfg.Owned.Reserve("Keepin-0123456789abcdef.exe.part")
	os.WriteFile(filepath.Join(dir, "Keepin-0123456789abcdef.exe.part"), []byte("left"), 0o644)
	os.WriteFile(filepath.Join(dir, "Keepin-fedcba9876543210.exe"), []byte("not Keepin's"), 0o644)
	h.publish(t, s, 8, "0.6.0", []byte("Keepin 0.6.0"))
	c.Check(context.Background())
	if _, err := os.Stat(old); err == nil {
		t.Error("the older download stayed")
	}
	if _, err := os.Stat(filepath.Join(dir, "Keepin-0123456789abcdef.exe.part")); err == nil {
		t.Error("a part left by a stop stayed")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Keepin-fedcba9876543210.exe")); string(b) != "not Keepin's" {
		t.Error("a file Keepin never made was removed")
	}
}

// Reviewer finding: a damaged copy of the download, or a file Keepin
// never made under its name, does not block the update: it is moved whole
// into staging\kept and the update is downloaded again.
func TestDamagedDownloadIsFetchedAgain(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("Keepin 0.5.0 rusak"), 0o644)
	again := checker(t, h, s, dir)
	p, err := again.Download(context.Background(), nil)
	if err != nil || p != path || h.served != 2 {
		t.Fatalf("after damage: %s %v, served %d", p, err, h.served)
	}
	if b, _ := os.ReadFile(p); string(b) != "Keepin 0.5.0" {
		t.Errorf("downloaded %q", b)
	}
	kept, _ := filepath.Glob(filepath.Join(dir, "staging", "kept", "*"+filepath.Base(path)))
	if len(kept) != 1 {
		t.Fatalf("the damaged copy was not kept aside: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "Keepin 0.5.0 rusak" {
		t.Errorf("kept aside = %q", b)
	}
}

// Reviewer finding: a ready download the ledger does not know (one an
// earlier Keepin made) is entered once it checks out, so it goes when a
// newer release makes it stale.
func TestReadyDownloadIsEnteredAndGoesWhenStale(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "owned.json")) // as an earlier Keepin left it
	again := checker(t, h, s, dir)
	if p, err := again.Download(context.Background(), nil); err != nil || p != path || h.served != 1 {
		t.Fatalf("ready download: %s %v, served %d", p, err, h.served)
	}
	h.publish(t, s, 8, "0.6.0", []byte("Keepin 0.6.0"))
	again.Check(context.Background())
	if _, err := os.Stat(path); err == nil {
		t.Error("the stale download stayed")
	}
}

// A download an earlier Keepin made before the ledger (rc.2), once it is
// applied, goes at the next start: its bytes are the signed release
// recorded for it (found by the end-to-end apply test). A file of
// another content under that name stays.
func TestAppliedEarlierDownloadGoes(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	c.Check(context.Background())
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "owned.json")) // as an earlier Keepin left it
	running := func(dir string) *Checker {
		return New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
			Channel: "stable", Running: "0.5.0", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return now }})
	}
	running(dir)
	if _, err := os.Stat(path); err == nil {
		t.Error("the applied download stayed")
	}

	// Another content under the ready name is not Keepin's download.
	dir2 := t.TempDir()
	c2 := checker(t, h, s, dir2)
	c2.Check(context.Background())
	p2, err := c2.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir2, "owned.json"))
	os.WriteFile(p2, []byte("milik pengguna"), 0o644)
	running(dir2)
	if b, _ := os.ReadFile(p2); string(b) != "milik pengguna" {
		t.Errorf("a file of other content was removed: %q", b)
	}
}

// Checks are Every apart, whether they succeeded or failed.
func TestChecksAreMinutesApart(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	clock := now
	c := New(Config{URL: h.srv.URL + "/nothing.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.4.0", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return clock }})
	if _, err := c.Check(context.Background()); err == nil {
		t.Fatal("a missing manifest was taken")
	}
	// The server answers: there is only nothing on this channel yet.
	if st := c.State(); st.Failure != "none" || c.Due() {
		t.Errorf("%+v due=%v", st, c.Due())
	}
	if clock = now.Add(Every - time.Second); c.Due() {
		t.Error("tried again too soon")
	}
	if clock = now.Add(Every); !c.Due() {
		t.Error("not tried again")
	}
	h.srv.Close()
	if _, err := c.Check(context.Background()); err == nil || c.State().Failure != "offline" {
		t.Errorf("a server that is gone: %v, %+v", err, c.State())
	}
	c.st.FailedAt, c.st.CheckedAt = time.Time{}, now
	if clock = now.Add(Every - time.Second); c.Due() {
		t.Error("due again within minutes of a check")
	}
	if clock = now.Add(Every); !c.Due() {
		t.Error("a start later is not checked")
	}
	// Checks made while the clock was years ahead do not hold up the next.
	clock = now
	c.st.FailedAt, c.st.CheckedAt = now.AddDate(4, 0, 0), time.Time{}
	if !c.Due() {
		t.Error("a failure in the future stops the checks")
	}
	c.st.FailedAt, c.st.CheckedAt = time.Time{}, now.AddDate(4, 0, 0)
	if !c.Due() {
		t.Error("a check in the future stops the checks")
	}
}

// Only HTTPS manifest addresses turn the channel on.
func TestChannelNeedsHTTPS(t *testing.T) {
	s := newSigner(t)
	c := New(Config{URL: "http://example.invalid/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1}, Dir: t.TempDir()})
	if c.On() {
		t.Error("a plain HTTP channel is on")
	}
}

// Codex review RC3-01: a download cut by a stop goes at the next check
// only while it still holds the bytes Keepin confirmed writing; another
// file put at its name while Keepin was stopped stays, however recent.
func TestCutDownloadGoesOnlyWhileItIsKeepins(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprint("replaced ", replaced), func(t *testing.T) {
			h, s, dir := newHost(t), newSigner(t), t.TempDir()
			h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
			const rel = "Keepin-0123456789abcdef.exe.part"
			l := owned.Open(dir, nil)
			if err := l.Reserve(rel); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(dir, rel)
			f, err := os.Create(p)
			if err != nil {
				t.Fatal(err)
			}
			proof, _ := l.Prove(rel, f, 0)
			f.Write([]byte("Keepin 0.4"))
			proof.Write([]byte("Keepin 0.4"))
			f.Sync()
			proof.Confirm()
			f.Close()
			if replaced {
				os.WriteFile(p, []byte("milik pengguna"), 0o644)
			}
			checker(t, h, s, dir).Check(context.Background())
			b, err := os.ReadFile(p)
			switch {
			case replaced && (err != nil || string(b) != "milik pengguna"):
				t.Error("the file put there while Keepin was stopped was removed or changed")
			case !replaced && err == nil:
				t.Error("Keepin's cut download stayed")
			}
		})
	}
}

// Independent review of RC3-01: a download stopped hard (the process
// killed mid-transfer) leaves its confirmed bytes in the ledger, so the
// next run removes it rather than leaving it in updates\ for good.
func TestHardStopDuringADownloadLeavesItProven(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte(strings.Repeat("Keepin 0.5.0 ", 80000)))
	h.stall = 600 << 10
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := *c.State().Available
	part := filepath.Join(dir, "Keepin-"+a.SHA256[:16]+".exe.part")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// downloadTo itself leaves the part, as a kill does; Download would
	// remove it in this run.
	err := c.downloadTo(ctx, a, part, func(done, total int64) {
		if done >= 600<<10 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("the stopped download finished")
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatal("no part left to test with")
	}
	checker(t, h, s, dir).Check(context.Background())
	if _, err := os.Stat(part); err == nil {
		t.Error("Keepin's stopped download stayed after the next check")
	}
}

// Codex review RC4-01: once a download stopped, in the same run, only the
// bytes it confirmed prove the part is Keepin's: confirmed even when it
// stopped before the first early confirm, and a file put in its place is
// not Keepin's whatever its time.
func TestStoppedDownloadIsProvenByContentInTheSameRun(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprint("replaced ", replaced), func(t *testing.T) {
			h, s, dir := newHost(t), newSigner(t), t.TempDir()
			h.publish(t, s, 7, "0.5.0", []byte(strings.Repeat("Keepin 0.5.0 ", 80000)))
			// The host stalls after 100 KiB, well before the first early
			// confirm (256 KiB); the download is stopped there.
			h.stall = 100 << 10
			c := checker(t, h, s, dir)
			if _, err := c.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			a := *c.State().Available
			part := filepath.Join(dir, "Keepin-"+a.SHA256[:16]+".exe.part")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := c.downloadTo(ctx, a, part, func(done, total int64) {
				if done >= 100<<10 {
					cancel()
				}
			}); err == nil {
				t.Fatal("the stopped download finished")
			}
			if replaced {
				if err := os.WriteFile(part, []byte("milik pengguna"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rel := filepath.Base(part)
			if got := c.cfg.Owned.Owns(rel); got == replaced {
				t.Fatalf("Owns = %v with replaced %v", got, replaced)
			}
			c.cfg.Owned.Remove(rel)
			b, err := os.ReadFile(part)
			switch {
			case replaced && (err != nil || string(b) != "milik pengguna"):
				t.Error("the file put in place of the download was removed or changed")
			case !replaced && err == nil:
				t.Error("Keepin's stopped download stayed")
			}
		})
	}
}

// Independent review of the RC4-01 fix: a download stopped before its
// first byte leaves no file, rather than an empty one nothing proves.
func TestDownloadStoppedBeforeAnyByteLeavesNothing(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte(strings.Repeat("Keepin 0.5.0 ", 80000)))
	h.stall = -1
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := *c.State().Available
	part := filepath.Join(dir, "Keepin-"+a.SHA256[:16]+".exe.part")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		// Stopped once the file exists: the answer's headers came, no byte.
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Lstat(part); err == nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if err := c.downloadTo(ctx, a, part, nil); err == nil {
		t.Fatal("the stopped download finished")
	}
	if _, err := os.Lstat(part); err == nil {
		t.Error("an empty download stayed")
	}
}
