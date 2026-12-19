package update

import (
	"context"
	"crypto/ed25519"
	"os"
	"testing"
	"time"
)

// After the release is applied, the version that runs is the one offered:
// its offer is withdrawn and its download removed at the start (PRD 9.4).
func TestTheAppliedReleaseIsNoLongerOfferedOrKept(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	after := New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.5.0", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return now }})
	if st := after.State(); st.Available != nil || st.Ready != "" {
		t.Fatalf("state = %+v, want no offer", st)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the applied download is still kept")
	}
}

// A release taken back is skipped: no offer from a check, none kept from
// before, and its download removed.
func TestASkippedReleaseIsNotOffered(t *testing.T) {
	h, s, dir := newHost(t), newSigner(t), t.TempDir()
	m := h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	c := checker(t, h, s, dir)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	skip := func(a Artifact) bool { return a.SHA256 == m.App.SHA256 }
	cfg := Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: "stable", Running: "0.4.0-phase4", Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return now }, Skip: skip}
	sk := New(cfg)
	if st := sk.State(); st.Available != nil {
		t.Fatalf("kept offer of a skipped release: %+v", st.Available)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the skipped download is still kept")
	}
	a, err := sk.Check(context.Background())
	if err != nil || a != nil {
		t.Fatalf("check offers %+v, %v", a, err)
	}
	// A later release is offered again.
	h.publish(t, s, 8, "0.5.1", []byte("Keepin 0.5.1"))
	if a, err := sk.Check(context.Background()); err != nil || a == nil || a.Version != "0.5.1" {
		t.Fatalf("next release: %+v, %v", a, err)
	}
}
