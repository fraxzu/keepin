package main

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/update"
)

var now = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func fixedNow() time.Time { return now }

// The fake Keepin.exe answers the version in probeAnswer.
var probeAnswer = map[string]string{}

func init() {
	probe = func(app string) (string, error) {
		if v, ok := probeAnswer[app]; ok {
			return v, nil
		}
		return "", errors.New("not a Keepin build")
	}
}

// release writes a fake Keepin.exe and a key pair into a temporary folder.
func release(t *testing.T) (dir, app string, k keyPair) {
	t.Helper()
	dir = t.TempDir()
	app = filepath.Join(dir, "Keepin.exe")
	if err := os.WriteFile(app, bytes.Repeat([]byte("MZ keepin "), 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	probeAnswer[app] = "0.5.0"
	t.Cleanup(func() { delete(probeAnswer, app) })
	k, err := keygen(filepath.Join(dir, "keys"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, app, k
}

func TestKeygenWritesAPairTheBuildReads(t *testing.T) {
	_, _, k := release(t)
	keys, err := update.ParseKeys(k.Public, "1")
	if err != nil {
		t.Fatalf("ParseKeys(keygen's public key) = %v", err)
	}
	if _, ok := keys.Public[k.ID]; !ok {
		t.Fatalf("key id %s not the public key's", k.ID)
	}
	pub, err := os.ReadFile(k.PublicFile)
	if err != nil || strings.TrimSpace(string(pub)) != k.Public {
		t.Fatalf(".pub = %q, %v; want %q", pub, err, k.Public)
	}
	priv, err := readKey(k.Private)
	if err != nil {
		t.Fatal(err)
	}
	if update.KeyID(priv.Public().(ed25519.PublicKey)) != k.ID {
		t.Fatal("the private key is not the public key's pair")
	}
	if b, _ := os.ReadFile(k.Private); !bytes.HasPrefix(b, []byte("-----BEGIN PRIVATE KEY-----")) {
		t.Fatalf("private key file is not PEM PKCS #8: %.40q", b)
	}
}

func TestWriteNewNeverReplacesAFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "keepin-update.pem")
	if err := writeNew(p, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(p, []byte("second")); err == nil {
		t.Fatal("writeNew replaced an existing file")
	}
	if b, _ := os.ReadFile(p); string(b) != "first" {
		t.Fatalf("file now %q", b)
	}
}

func TestSignedManifestIsTakenByKeepin(t *testing.T) {
	dir, app, k := release(t)
	out := filepath.Join(dir, "manifest.json")
	var log bytes.Buffer
	// An address with & and a query: json escapes & as \u0026 in the signed
	// bytes, which must still verify.
	url := "https://github.com/example/keepin-releases/releases/download/v0.5.0/Keepin.exe?a=1&b=2"
	err := run([]string{"sign", "-key", k.Private, "-app", app, "-version", "0.5.0", "-url", url, "-out", out}, &log, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := update.ParseKeys(k.Public, "")
	m, newer, err := update.Verify(raw, update.Check{Keys: keys, Channel: "stable", Running: "0.4.0", Now: now.Add(time.Hour)})
	if err != nil || !newer {
		t.Fatalf("Keepin 0.4.0 takes the manifest: newer=%v err=%v", newer, err)
	}
	fi, _ := os.Stat(app)
	if m.App.URL != url || m.App.Size != fi.Size() || m.Version != now.Unix() || !m.Expires.Equal(now.Add(90*24*time.Hour)) {
		t.Fatalf("manifest = %+v", m)
	}
	f, _ := os.Open(app)
	defer f.Close()
	if err := update.VerifyArtifact(f, m.App); err != nil {
		t.Fatalf("the file does not match its own manifest: %v", err)
	}
	if err := run([]string{"verify", "-manifest", out, "-keys", k.Public, "-app", app}, &log, fixedNow); err != nil {
		t.Fatalf("verify: %v", err)
	}
	// The manifest is written once: signing again into it is refused.
	if err := run([]string{"sign", "-key", k.Private, "-app", app, "-version", "0.5.0", "-url", url, "-out", out}, &log, fixedNow); err == nil {
		t.Fatal("sign replaced an existing manifest")
	}
}

func TestVerifyFindsAChangedFileOrAnotherKey(t *testing.T) {
	dir, app, k := release(t)
	out := filepath.Join(dir, "manifest.json")
	url := "https://example.com/Keepin.exe"
	if err := run([]string{"sign", "-key", k.Private, "-app", app, "-version", "0.5.0", "-url", url, "-out", out}, new(bytes.Buffer), fixedNow); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(app)
	b[0] ^= 1
	_ = os.WriteFile(app, b, 0o600)
	err := run([]string{"verify", "-manifest", out, "-keys", k.Public, "-app", app}, new(bytes.Buffer), fixedNow)
	if !errors.Is(err, update.ErrArtifact) {
		t.Fatalf("changed file: err = %v, want ErrArtifact", err)
	}
	other, err := keygen(filepath.Join(dir, "other"))
	if err != nil {
		t.Fatal(err)
	}
	err = run([]string{"verify", "-manifest", out, "-keys", other.Public}, new(bytes.Buffer), fixedNow)
	if !errors.Is(err, update.ErrSignature) {
		t.Fatalf("another key: err = %v, want ErrSignature", err)
	}
	err = run([]string{"verify", "-manifest", out, "-keys", k.Public}, new(bytes.Buffer), func() time.Time { return now.Add(91 * 24 * time.Hour) })
	if !errors.Is(err, update.ErrExpired) {
		t.Fatalf("after expiry: err = %v, want ErrExpired", err)
	}
}

func TestSignWithTwoKeysMeetsAThresholdOfTwo(t *testing.T) {
	dir, app, k := release(t)
	k2, err := keygen(filepath.Join(dir, "second"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "manifest.json")
	probeAnswer[app] = "1.0.0"
	if err := run([]string{"sign", "-key", k.Private + "," + k2.Private, "-app", app, "-version", "1.0.0",
		"-url", "https://example.com/Keepin.exe", "-serial", "7", "-out", out}, new(bytes.Buffer), fixedNow); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify", "-manifest", out, "-keys", k.Public + "," + k2.Public, "-threshold", "2"}, new(bytes.Buffer), fixedNow); err != nil {
		t.Fatalf("threshold 2: %v", err)
	}
	if err := run([]string{"sign", "-key", k.Private + "," + k.Private, "-app", app, "-version", "1.0.0",
		"-url", "https://example.com/Keepin.exe", "-out", filepath.Join(dir, "twice.json")}, new(bytes.Buffer), fixedNow); err == nil {
		t.Fatal("one key given twice was taken as two signatures")
	}
}

func TestSignRefusesWhatKeepinWouldRefuse(t *testing.T) {
	dir, app, k := release(t)
	for name, args := range map[string][]string{
		"plain HTTP":  {"-version", "0.5.0", "-url", "http://example.com/Keepin.exe"},
		"no version":  {"-url", "https://example.com/Keepin.exe"},
		"bad version": {"-version", "05.0", "-url", "https://example.com/Keepin.exe"},
	} {
		out := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
		a := append([]string{"sign", "-key", k.Private, "-app", app, "-out", out}, args...)
		if err := run(a, new(bytes.Buffer), fixedNow); err == nil {
			t.Errorf("%s: signed", name)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a refused manifest was written", name)
		}
	}
}

func TestReadKeyRefusesWhatIsNotAnEd25519Key(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.pem")
	_ = os.WriteFile(p, []byte("not a key"), 0o600)
	if _, err := readKey(p); err == nil {
		t.Fatal("readKey took a file that is not a key")
	}
}

// A manifest is signed only for the version the build itself answers:
// any other would be refused by every Keepin (review of Phase 5).
func TestSignAsksTheBuildItsVersion(t *testing.T) {
	dir, app, k := release(t)
	url := "https://example.com/Keepin.exe"
	err := run([]string{"sign", "-key", k.Private, "-app", app, "-version", "0.5.1", "-url", url, "-out", filepath.Join(dir, "m1.json")}, new(bytes.Buffer), fixedNow)
	if err == nil || !strings.Contains(err.Error(), `"0.5.0"`) {
		t.Fatalf("another version: %v", err)
	}
	delete(probeAnswer, app)
	if err := run([]string{"sign", "-key", k.Private, "-app", app, "-version", "0.5.0", "-url", url, "-out", filepath.Join(dir, "m2.json")}, new(bytes.Buffer), fixedNow); err == nil {
		t.Fatal("signed a file that does not answer the probe")
	}
	for _, f := range []string{"m1.json", "m2.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Fatalf("%s written", f)
		}
	}
}

func TestKeysChecksWhatABuildReads(t *testing.T) {
	_, _, k := release(t)
	var out bytes.Buffer
	if err := run([]string{"keys", "-keys", k.Public}, &out, fixedNow); err != nil || !strings.Contains(out.String(), k.ID) {
		t.Fatalf("keys: %v %q", err, out.String())
	}
	for name, args := range map[string][]string{
		"not base64":        {"-keys", "not-a-key"},
		"threshold above":   {"-keys", k.Public, "-threshold", "2"},
		"threshold not int": {"-keys", k.Public, "-threshold", "one"},
		"none":              {"-keys", ""},
	} {
		if err := run(append([]string{"keys"}, args...), new(bytes.Buffer), fixedNow); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}
