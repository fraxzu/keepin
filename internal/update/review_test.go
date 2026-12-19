package update

// Written by the independent review of the Phase 5 groundwork; kept as
// regression tests once the findings were fixed.

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A1: encoding/json matches member names case-insensitively and keeps the
// last duplicate. A signed object carrying both "url" and "URL" is taken,
// and Go uses the second: a reviewer or another-language signer tool that
// reads the first sees a different address than Keepin downloads.
func TestCaseVariantMembersRefused(t *testing.T) {
	s := newSigner(t)
	m := goodManifest()
	signed := string(marshal(t, m))
	signed = strings.Replace(signed, `"url":"https://example.invalid/Keepin-0.5.0.exe"`,
		`"url":"https://example.invalid/Keepin-0.5.0.exe","URL":"https://evil.invalid/x.exe"`, 1)
	got, _, err := Verify(envelope(t, []byte(signed), s), check(s))
	if !errors.Is(err, ErrFormat) {
		t.Errorf("duplicate case-variant member: %v (URL %v)", err, got)
	}
}

// A2: after the running app is newer than what the last manifest offered,
// a check is refused as a downgrade and leaves Available (older than the
// running app) in place; Download then fetches the older app.
func TestNoOlderAppOfferedAfterAnUpgrade(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	if _, err := checker(t, h, s, dir).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock := now.Add(25 * time.Hour)
	c := New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.6.0", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return clock }})
	if st := c.State(); st.Available != nil {
		t.Errorf("before any check, running 0.6.0, State offers %s", st.Available.Version)
	}
	_, err := c.Check(context.Background())
	t.Logf("check: %v", err)
	if st := c.State(); st.Available != nil {
		t.Errorf("after check, running 0.6.0, State still offers %s (ready %q)", st.Available.Version, st.Ready)
	}
	if p, err := c.Download(context.Background(), nil); err == nil {
		t.Errorf("Download of an older app than running succeeded: %s", p)
	}
}

// A3: the default client's 30 s Timeout covers the whole body, so it
// bounds Download, whatever the 30 min context the UI gives.
func TestLongDownloadIsNotCut(t *testing.T) {
	if d := New(Config{}).cfg.HTTP.Timeout; d != 0 {
		t.Fatalf("the default client cuts downloads at %v", d)
	}
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	body := []byte("0123456789")
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range body {
			w.Write(body[i : i+1])
			w.(http.Flusher).Flush()
			time.Sleep(300 * time.Millisecond)
		}
	}))
	defer slow.Close()
	h.publish(t, s, 7, "0.5.0", body)
	h.mu.Lock()
	h.manifest = nil
	h.mu.Unlock()
	m := h.publish(t, s, 7, "0.5.0", body)
	_ = m
	// Re-sign with the slow URL.
	mm := goodManifest()
	mm.Version = 7
	mm.App = Artifact{Version: "0.5.0", URL: slow.URL + "/Keepin.exe", Size: int64(len(body)), SHA256: m.App.SHA256}
	h.mu.Lock()
	h.manifest = envelope(t, marshal(t, mm), s)
	h.mu.Unlock()
	cl := slow.Client() // as the default: no overall timeout
	// Both servers' certificates: use one transport trusting the slow one; the manifest host differs.
	c := New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.4.0", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return now }})
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.cfg.HTTP = cl
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if _, err := c.Download(ctx, nil); err != nil {
		t.Errorf("download within a 30 min context failed by the client timeout: %v", err)
	}
}

// A4: a refused (e.g. forged) manifest still sets CheckedAt: Due is false
// for 24 h, and the UI's status (Available nil, CheckedAt set) reads
// "Keepin is up to date" after a restart.
func TestRefusedCheckIsNotCurrent(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	other := newSigner(t)
	h.publish(t, other, 7, "0.5.0", []byte("forged"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrSignature) {
		t.Fatalf("err %v", err)
	}
	st := checker(t, h, s, dir).State()
	if !st.CheckedAt.IsZero() || st.FailedAt.IsZero() || st.Failure != "refused" {
		t.Errorf("after a refused manifest: %+v", st)
	}
	if c.Due() {
		t.Error("a failed check is due again at once")
	}
}

// A5: Available read back from update.json is not validated before its
// SHA256 is sliced: a short value panics Download.
func TestDamagedStateDoesNotCrashDownload(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	os.WriteFile(filepath.Join(dir, "update.json"), []byte(`{"schemaVersion":1,"last":{"version":1},"available":{"version":"9.9.9","url":"https://x.invalid/a","size":1,"sha256":"ab"}}`), 0o644)
	c := checker(t, h, s, dir)
	if st := c.State(); st.Available != nil {
		t.Errorf("a damaged offer is shown: %+v", st.Available)
	}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Download panicked: %v", r)
		}
	}()
	_, err := c.Download(context.Background(), nil)
	t.Logf("download: %v", err)
}

// A6: SemVer numeric pre-release identifiers beyond uint64 are compared as
// strings.
func TestHugeNumericPrerelease(t *testing.T) {
	c, err := CompareVersions("1.0.0-100000000000000000000", "1.0.0-99999999999999999999")
	if err != nil || c != 1 {
		t.Errorf("cmp = %d %v, want 1", c, err)
	}
}
