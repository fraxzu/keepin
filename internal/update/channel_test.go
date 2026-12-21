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

// channels serves one signed manifest per channel, at /{channel}.json, and
// the apps they name, as Keepin's repository and its releases do.
type channels struct {
	srv       *httptest.Server
	mu        sync.Mutex
	manifests map[string][]byte
	apps      map[string][]byte
	asked     []string
}

func newChannels(t *testing.T) *channels {
	h := &channels{manifests: map[string][]byte{}, apps: map[string][]byte{}}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.asked = append(h.asked, r.URL.Path)
		if m, ok := h.manifests[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			w.Write(m)
			return
		}
		if a, ok := h.apps[r.URL.Path]; ok {
			w.Write(a)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

// publish signs ch's manifest number v, offering appVersion.
func (h *channels) publish(t *testing.T, s signer, ch string, v int64, appVersion string) Artifact {
	t.Helper()
	app := []byte("Keepin " + appVersion)
	sum := sha256.Sum256(app)
	path := "/Keepin-" + appVersion + ".exe"
	a := Artifact{Version: appVersion, URL: h.srv.URL + path, Size: int64(len(app)), SHA256: hex.EncodeToString(sum[:])}
	m := Manifest{SchemaVersion: 1, Channel: ch, Version: v, Expires: now.Add(7 * 24 * time.Hour), App: a}
	raw := envelope(t, marshal(t, m), s)
	h.mu.Lock()
	h.manifests[ch+".json"], h.apps[path] = raw, app
	h.mu.Unlock()
	return a
}

func (h *channels) checker(s signer, dir, channel, running string) *Checker {
	clock := now
	return New(Config{URL: h.srv.URL + "/{channel}.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Channel: channel, Running: running, Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return clock }})
}

func TestDefaultChannel(t *testing.T) {
	for running, want := range map[string]string{
		"0.5.0-beta.1": ChannelBeta, "1.0.0-rc.2": ChannelBeta, "0.5.0-phase5-dev": ChannelBeta,
		"1.0.0": ChannelStable, "0.5.1+build.7": ChannelStable, "not a version": ChannelStable,
	} {
		if got := DefaultChannel(running); got != want {
			t.Errorf("DefaultChannel(%q) = %q, want %q", running, got, want)
		}
	}
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	if c := h.checker(s, dir, "", "0.6.0-beta.1"); c.Channel() != ChannelBeta {
		t.Errorf("a beta build follows %q", c.Channel())
	}
	if c := h.checker(s, t.TempDir(), "nightly", "1.0.0"); c.Channel() != ChannelStable {
		t.Errorf("an unknown channel gives %q", c.Channel())
	}
	if err := h.checker(s, dir, "", "1.0.0").SetChannel("nightly"); !errors.Is(err, ErrNoChannel) {
		t.Errorf("SetChannel(nightly): %v", err)
	}
}

// Each channel reads its own manifest, keeps its own copy and its own
// floor: Beta's numbers never hold Stable's manifests back, nor the
// reverse, and what one channel offered is never another's.
func TestChannelsKeepTheirOwnFloorAndOffer(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, ChannelStable, 3, "0.6.0")
	h.publish(t, s, ChannelBeta, 900, "0.7.0-beta.1")
	c := h.checker(s, dir, ChannelStable, "0.5.0")
	if a, err := c.Check(context.Background()); err != nil || a == nil || a.Version != "0.6.0" {
		t.Fatalf("stable: %+v %v", a, err)
	}
	if err := c.SetChannel(ChannelBeta); err != nil {
		t.Fatal(err)
	}
	if st := c.State(); st.Available != nil || !st.CheckedAt.IsZero() || st.Channel != ChannelBeta {
		t.Fatalf("after the switch: %+v", st)
	}
	if a, err := c.Check(context.Background()); err != nil || a == nil || a.Version != "0.7.0-beta.1" {
		t.Fatalf("beta: %+v %v", a, err)
	}
	// Back to Stable: its manifest number 3 is far below Beta's 900, and
	// is still taken.
	if err := c.SetChannel(ChannelStable); err != nil {
		t.Fatal(err)
	}
	if a, err := c.Check(context.Background()); err != nil || a == nil || a.Version != "0.6.0" {
		t.Fatalf("stable again: %+v %v", a, err)
	}
	for ch, name := range map[string]string{ChannelStable: "manifest.json", ChannelBeta: "manifest-beta.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(raw), "signed") {
			t.Errorf("%s copy %s: %v", ch, name, err)
		}
	}
	// A replay of an older Beta manifest is still refused on Beta.
	h.publish(t, s, ChannelBeta, 899, "0.7.0-beta.1")
	if err := c.SetChannel(ChannelBeta); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Check(context.Background()); !errors.Is(err, ErrRollback) {
		t.Errorf("an older beta manifest: %v", err)
	}
	// The floors outlive a restart.
	c2 := h.checker(s, dir, ChannelBeta, "0.5.0")
	if _, err := c2.Check(context.Background()); !errors.Is(err, ErrRollback) {
		t.Errorf("after a restart, an older beta manifest: %v", err)
	}
	h.mu.Lock()
	asked := strings.Join(h.asked, " ")
	h.mu.Unlock()
	if !strings.Contains(asked, "/stable.json") || !strings.Contains(asked, "/beta.json") {
		t.Errorf("asked %s", asked)
	}
}

// A Beta download is never put in place once Stable is followed, and goes.
func TestSwitchDropsTheOtherChannelsDownload(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, ChannelBeta, 10, "0.7.0-beta.1")
	h.publish(t, s, ChannelStable, 5, "0.6.0")
	c := h.checker(s, dir, ChannelBeta, "0.5.0")
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.ReadyToApply(); !ok {
		t.Fatal("the beta download is not ready on Beta")
	}
	if err := c.SetChannel(ChannelStable); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.ReadyToApply(); ok {
		t.Error("a beta download is ready on Stable")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the beta download stayed")
	}
	// Started again on Stable, with update.json still from Beta: nothing
	// of Beta is offered.
	c.mu.Lock()
	st := c.st
	c.mu.Unlock()
	if st.Available != nil || st.Ready != "" {
		t.Fatalf("state after the switch: %+v", st)
	}
	if c3 := h.checker(s, dir, ChannelStable, "0.5.0"); c3.State().Available != nil {
		t.Error("offered after a restart on the other channel")
	}
}

// update.json written while following another channel offers nothing on
// this one at start, and its download goes.
func TestStateOfAnotherChannelAtStart(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, ChannelBeta, 10, "0.7.0-beta.1")
	c := h.checker(s, dir, ChannelBeta, "0.5.0")
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := c.Download(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c2 := h.checker(s, dir, ChannelStable, "0.5.0")
	if st := c2.State(); st.Available != nil || st.Ready != "" || !st.CheckedAt.IsZero() {
		t.Fatalf("stable start: %+v", st)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the other channel's download stayed")
	}
	if !c2.Due() {
		t.Error("the new channel is not due a check")
	}
}

// A pre-release ahead of Stable's release, as after moving from Beta to
// Stable, is current there; a release offered an older one still refuses
// it, as before.
func TestPreReleaseAheadOfStableIsCurrent(t *testing.T) {
	h, s := newChannels(t), newSigner(t)
	h.publish(t, s, ChannelStable, 4, "0.5.0")
	c := h.checker(s, t.TempDir(), ChannelStable, "0.6.0-beta.2")
	if a, err := c.Check(context.Background()); err != nil || a != nil {
		t.Fatalf("beta build on stable: %+v %v", a, err)
	}
	if st := c.State(); st.CheckedAt.IsZero() || st.Failure != "" {
		t.Errorf("not current: %+v", st)
	}
	r := h.checker(s, t.TempDir(), ChannelStable, "0.6.0")
	if _, err := r.Check(context.Background()); !errors.Is(err, ErrDowngrade) {
		t.Errorf("release offered an older one: %v", err)
	}
	if st := r.State(); st.Failure != "refused" {
		t.Errorf("release offered an older one: %+v", st)
	}
}

// The official address names each channel's manifest in Keepin's
// repository, over HTTPS.
func TestOfficialAddress(t *testing.T) {
	c := New(Config{URL: Official, Running: "1.0.0", Dir: t.TempDir()})
	for ch, want := range map[string]string{
		ChannelStable: "https://raw.githubusercontent.com/fraxzu/keepin/main/updates/stable.json",
		ChannelBeta:   "https://raw.githubusercontent.com/fraxzu/keepin/main/updates/beta.json",
	} {
		if got := c.url(ch); got != want {
			t.Errorf("%s: %s", ch, got)
		}
	}
	if c.On() {
		t.Error("on without keys")
	}
}

func TestCachedOfferNeedsCurrentSignedManifest(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, ChannelBeta, 7, "1.1.0-beta.1")
	c := h.checker(s, dir, ChannelBeta, "1.0.0")
	if _, err := c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Download(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	// A renewed manifest may offer the same bytes under a new serial.
	path := c.manifestCopy(ChannelBeta)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h.publish(t, s, ChannelBeta, 8, "1.1.0-beta.1")
	if _, err := c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.ReadyToApply(); !ok {
		t.Fatal("renewed offer missing")
	}
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := c.ReadyToApply(); ok {
		t.Error("older manifest accepted at close")
	}
	if _, err := c.Download(t.Context(), nil); !errors.Is(err, ErrRollback) {
		t.Errorf("download: %v", err)
	}
	after := h.checker(s, dir, ChannelBeta, "1.0.0")
	if st := after.State(); st.Available != nil || st.Ready != "" || !after.Due() {
		t.Error("stale offer presented on restart")
	}
}

func TestSnapshotAndReadyFilename(t *testing.T) {
	h, s := newChannels(t), newSigner(t)
	h.publish(t, s, ChannelBeta, 9, "1.1.0")
	c := h.checker(s, t.TempDir(), ChannelBeta, "1.0.0")
	offer, err := c.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	offer.Size++
	st := c.State()
	st.Floors[ChannelBeta] = Last{}
	if c.State().Floors[ChannelBeta].Version != 9 || c.State().Available.Size == offer.Size {
		t.Fatal("snapshot changed checker state")
	}
	if _, err := c.Download(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	c.st.Ready = "../other.exe"
	if _, _, ok := c.ReadyToApply(); ok {
		t.Fatal("noncanonical file accepted")
	}
}

func TestStableExcludesPrereleases(t *testing.T) {
	h, s := newChannels(t), newSigner(t)
	h.publish(t, s, ChannelStable, 4, "1.1.0-beta.1")
	c := h.checker(s, t.TempDir(), ChannelStable, "1.0.0")
	if a, err := c.Check(t.Context()); a != nil || !errors.Is(err, ErrChannel) {
		t.Errorf("stable: %+v %v", a, err)
	}
}

func TestLegacyStableOffer(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, ChannelStable, 4, "1.1.0")
	c := h.checker(s, dir, ChannelStable, "1.0.0")
	if _, err := c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Download(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	st := c.State()
	st.Channel = ""
	if err := c.file.Save(st); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := h.checker(s, dir, "", "1.0.0").ReadyToApply(); !ok {
		t.Fatal("legacy stable offer lost")
	}
	beta := h.checker(s, dir, "", "1.0.1-beta.1")
	if _, _, ok := beta.ReadyToApply(); ok || beta.State().Available != nil {
		t.Fatal("legacy stable offer on beta")
	}
}
