package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// Keys made here live only in the test: no key of Keepin's is created.

var now = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

type signer struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

func newSigner(t *testing.T) signer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return signer{pub, priv}
}

func goodManifest() Manifest {
	body := []byte("the new Keepin")
	sum := sha256.Sum256(body)
	return Manifest{SchemaVersion: 1, Channel: "stable", Version: 7, Expires: now.Add(7 * 24 * time.Hour),
		App: Artifact{Version: "0.5.0", URL: "https://example.invalid/Keepin-0.5.0.exe", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}}
}

// envelope signs the exact bytes of signed with each signer.
func envelope(t *testing.T, signed []byte, by ...signer) []byte {
	t.Helper()
	env := Envelope{Signed: signed}
	for _, s := range by {
		env.Signatures = append(env.Signatures, Signature{KeyID: KeyID(s.pub), Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, signed))})
	}
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func marshal(t *testing.T, m Manifest) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func check(signers ...signer) Check {
	k := Keys{Public: map[string]ed25519.PublicKey{}, Threshold: 1}
	for _, s := range signers {
		k.Public[KeyID(s.pub)] = s.pub
	}
	return Check{Keys: k, Channel: "stable", Running: "0.4.0-phase4", Last: Last{Version: 6}, Now: now}
}

func TestAGoodManifestIsTaken(t *testing.T) {
	s := newSigner(t)
	m, newer, err := Verify(envelope(t, marshal(t, goodManifest()), s), check(s))
	if err != nil || !newer || m.App.Version != "0.5.0" {
		t.Fatalf("%+v %v %v", m, newer, err)
	}
	// The same manifest again, or the running version offered: taken,
	// nothing newer.
	c := check(s)
	c.Last, c.Running = Last{Version: 7}, "0.5.0"
	if _, newer, err := Verify(envelope(t, marshal(t, goodManifest()), s), c); err != nil || newer {
		t.Fatalf("same again: %v %v", newer, err)
	}
}

func TestRefusals(t *testing.T) {
	s, other := newSigner(t), newSigner(t)
	mod := func(f func(*Manifest)) []byte {
		m := goodManifest()
		f(&m)
		return envelope(t, marshal(t, m), s)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		c    func(*Check)
		want error
	}{
		{"signed by an unknown key", envelope(t, marshal(t, goodManifest()), other), nil, ErrSignature},
		{"no signature", envelope(t, marshal(t, goodManifest())), nil, ErrSignature},
		{"expired", mod(func(m *Manifest) { m.Expires = now }), nil, ErrExpired},
		{"older than the last taken", mod(func(m *Manifest) { m.Version = 5 }), nil, ErrRollback},
		{"an older app", mod(func(m *Manifest) { m.App.Version = "0.3.0" }), nil, ErrDowngrade},
		{"the pre-release before the running one", mod(func(m *Manifest) { m.App.Version = "0.4.0-phase3" }), nil, ErrDowngrade},
		{"another channel", mod(func(m *Manifest) { m.Channel = "beta" }), nil, ErrChannel},
		{"a newer schema", mod(func(m *Manifest) { m.SchemaVersion = 2 }), nil, ErrNewer},
		{"plain HTTP", mod(func(m *Manifest) { m.App.URL = "http://example.invalid/k.exe" }), nil, ErrUnsafeAddr},
		{"credentials in the address", mod(func(m *Manifest) { m.App.URL = "https://u:p@example.invalid/k.exe" }), nil, ErrUnsafeAddr},
		{"uppercase hash", mod(func(m *Manifest) { m.App.SHA256 = strings.ToUpper(m.App.SHA256) }), nil, ErrFormat},
		{"no size", mod(func(m *Manifest) { m.App.Size = 0 }), nil, ErrFormat},
		{"no expiry", mod(func(m *Manifest) { m.Expires = time.Time{} }), nil, ErrFormat},
		{"threshold of two, one signer", envelope(t, marshal(t, goodManifest()), s), func(c *Check) { c.Keys.Threshold = 2 }, ErrSignature},
		{"one key twice for a threshold of two", envelope(t, marshal(t, goodManifest()), s, s), func(c *Check) { c.Keys.Threshold = 2 }, ErrSignature},
		{"not JSON", []byte("{"), nil, ErrFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := check(s)
			if tc.c != nil {
				tc.c(&c)
			}
			if _, _, err := Verify(tc.raw, c); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// A byte changed after signing, even whitespace, breaks the signature: the
// signed bytes are checked exactly as served, never re-encoded.
func TestSignedBytesAreTakenExactly(t *testing.T) {
	s := newSigner(t)
	signed := marshal(t, goodManifest())
	raw := envelope(t, signed, s)
	changed := bytes.Replace(raw, []byte(`"version":"0.5.0"`), []byte(`"version":"9.9.9"`), 1)
	if bytes.Equal(changed, raw) {
		t.Fatal("test did not change the manifest")
	}
	if _, _, err := Verify(changed, check(s)); !errors.Is(err, ErrSignature) {
		t.Errorf("changed version: %v", err)
	}
	spaced := bytes.Replace(raw, []byte(`"channel":"stable"`), []byte(`"channel": "stable"`), 1)
	if _, _, err := Verify(spaced, check(s)); !errors.Is(err, ErrSignature) {
		t.Errorf("changed spacing: %v", err)
	}
	// A member the signer did not write cannot be smuggled in either.
	var env map[string]json.RawMessage
	json.Unmarshal(raw, &env)
	env["extra"] = json.RawMessage(`1`)
	b, _ := json.Marshal(env)
	if _, _, err := Verify(b, check(s)); !errors.Is(err, ErrFormat) {
		t.Errorf("extra member: %v", err)
	}
}

// Two of three keys meet a threshold of two; unknown signatures beside
// them change nothing.
func TestThreshold(t *testing.T) {
	a, b, c3, stranger := newSigner(t), newSigner(t), newSigner(t), newSigner(t)
	c := check(a, b, c3)
	c.Keys.Threshold = 2
	if _, _, err := Verify(envelope(t, marshal(t, goodManifest()), a, stranger, c3), c); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyArtifact(t *testing.T) {
	m := goodManifest()
	if err := VerifyArtifact(strings.NewReader("the new Keepin"), m.App); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"the new Keepin!", "the new Keepi", "the new keepin"} {
		if err := VerifyArtifact(strings.NewReader(body), m.App); !errors.Is(err, ErrArtifact) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	ordered := []string{"0.3.0-phase3", "0.4.0-phase3", "0.4.0-phase4", "0.4.0-rc.1", "0.4.0-rc.2", "0.4.0-rc.10", "0.4.0", "0.4.1", "0.10.0", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta", "1.0.0"}
	for i := range ordered {
		for j := range ordered {
			got, err := CompareVersions(ordered[i], ordered[j])
			want := sign(int64(i - j))
			if err != nil || got != want {
				t.Errorf("Compare(%s, %s) = %d %v, want %d", ordered[i], ordered[j], got, err, want)
			}
		}
	}
	if c, err := CompareVersions("1.0.0+build.5", "1.0.0"); err != nil || c != 0 {
		t.Errorf("build metadata: %d %v", c, err)
	}
	for _, bad := range []string{"", "1.0", "1.0.0.0", "01.0.0", "1.0.0-", "1.0.0-a..b", "v1.0.0", "1.0.x", "1.0.0-01", "1.0.0+", "1.0.0+a..b"} {
		if _, err := CompareVersions(bad, "1.0.0"); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}
