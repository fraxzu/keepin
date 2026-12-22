package update

import (
	"context"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func androidChecker(h *channels, s signer, dir, channel, running string) *Checker {
	return New(Config{URL: h.srv.URL + "/{channel}.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Product: Android, Channel: channel, Running: running, Dir: dir, HTTP: h.srv.Client(), Now: func() time.Time { return now }})
}

// Android follows manifests of its own, whose download is an APK that goes
// once its version runs.
func TestAndroidFollowsItsOwnManifests(t *testing.T) {
	h, s, dir := newChannels(t), newSigner(t), t.TempDir()
	h.publish(t, s, "stable", 9, "0.9.0") // Windows'
	want := h.publish(t, s, "android-stable", 3, "0.4.1")
	c := androidChecker(h, s, dir, "", "0.4.0")
	a, err := c.Check(context.Background())
	if err != nil || a == nil || *a != want {
		t.Fatalf("offer %+v, %v", a, err)
	}
	path, err := c.Download(context.Background(), nil)
	if err != nil || filepath.Ext(path) != ".apk" {
		t.Fatalf("download %q, %v", path, err)
	}
	// Kept over a restart, as Android ends the app when it is allowed to
	// install, and given again without asking the network.
	h.mu.Lock()
	h.apps = map[string][]byte{}
	h.mu.Unlock()
	again := androidChecker(h, s, dir, "", "0.4.0")
	if st := again.State(); st.Ready == "" {
		t.Fatalf("the download is forgotten: %+v", st)
	}
	if p, err := again.Download(context.Background(), nil); err != nil || p != path {
		t.Fatalf("again %q, %v", p, err)
	}
	if st := androidChecker(h, s, dir, "", "0.4.1").State(); st.Available != nil {
		t.Errorf("the version that runs is offered: %+v", st)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the installed APK is kept")
	}
	for _, p := range h.asked {
		if !strings.HasPrefix(p, "/android-stable") && !strings.HasPrefix(p, "/Keepin-0.4.1") {
			t.Errorf("asked for %s", p)
		}
	}
}

// One set of keys signs for both: neither takes the other's manifest, even
// served in place of its own.
func TestNoProductTakesTheOthersRelease(t *testing.T) {
	h, s := newChannels(t), newSigner(t)
	for _, ch := range []string{ChannelStable, ChannelBeta} {
		h.publish(t, s, ch, 5, "9.0.0")
		h.publish(t, s, Served(Android, ch), 5, "9.0.0")
		win, droid := ch+".json", Served(Android, ch)+".json"
		h.manifests[win], h.manifests[droid] = h.manifests[droid], h.manifests[win]
		if a, err := h.checker(s, t.TempDir(), ch, "0.5.0").Check(context.Background()); a != nil || !errors.Is(err, ErrChannel) {
			t.Errorf("Windows takes Android's %s: %+v, %v", ch, a, err)
		}
		if a, err := androidChecker(h, s, t.TempDir(), ch, "0.4.0").Check(context.Background()); a != nil || !errors.Is(err, ErrChannel) {
			t.Errorf("Android takes Windows' %s: %+v, %v", ch, a, err)
		}
	}
	h.publish(t, s, "android-stable", 6, "9.0.0-beta.1")
	if a, err := androidChecker(h, s, t.TempDir(), "", "0.4.0").Check(context.Background()); a != nil || !errors.Is(err, ErrChannel) {
		t.Errorf("a pre-release on Android's Stable: %+v, %v", a, err)
	}
}
