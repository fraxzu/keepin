package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/selfupdate"
	"keepin.my.id/desktop/internal/update"
)

// keyPair names what keygen wrote.
type keyPair struct {
	Private, PublicFile string
	Public              string // standard base64, as -X main.updateKeys takes it
	ID                  string
}

// keygen writes a new Ed25519 key pair into dir. It never replaces a file.
func keygen(dir string) (keyPair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return keyPair{}, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return keyPair{}, err
	}
	id := update.KeyID(pub)
	k := keyPair{
		Private:    filepath.Join(dir, "keepin-update-"+id[:12]+".pem"),
		PublicFile: filepath.Join(dir, "keepin-update-"+id[:12]+".pub"),
		Public:     base64.StdEncoding.EncodeToString(pub),
		ID:         id,
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return keyPair{}, err
	}
	if err := writeNew(k.Private, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		return keyPair{}, err
	}
	if err := writeNew(k.PublicFile, []byte(k.Public+"\n")); err != nil {
		return keyPair{}, err
	}
	return k, nil
}

// readKey reads a private key keygen wrote (PKCS #8, PEM).
func readKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil || blk.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("%s: not a PEM private key", path)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an Ed25519 key", path)
	}
	return priv, nil
}

type signOptions struct {
	Keys                              []string
	App, Version, URL, Notes, Channel string
	Serial                            int64
	Valid                             time.Duration
	Now                               time.Time
	// Probe asks the build its version, as Keepin does before it puts a
	// release in place.
	Probe func(app string) (string, error)
}

// sign builds and signs the manifest of a release, then checks the result
// the way Keepin will, so a manifest that clients would refuse is never
// written.
func sign(o signOptions) ([]byte, *update.Manifest, error) {
	if o.Valid <= 0 {
		return nil, nil, errors.New("sign: -expires must be positive")
	}
	if o.Serial == 0 {
		o.Serial = o.Now.Unix()
	}
	// A manifest naming another version than the build's own would be
	// refused by every Keepin, and that file never offered again.
	if o.Probe == nil {
		return nil, nil, errors.New("sign: no way to ask the build its version")
	}
	answered, err := o.Probe(o.App)
	if err != nil {
		return nil, nil, fmt.Errorf("sign: %s does not answer %s: %v", o.App, selfupdate.ProbeArg, err)
	}
	if answered != o.Version {
		return nil, nil, fmt.Errorf("sign: %s is version %q, not %q", o.App, answered, o.Version)
	}
	size, sum, err := hashFile(o.App)
	if err != nil {
		return nil, nil, err
	}
	m := update.Manifest{
		SchemaVersion: update.Schema,
		Channel:       o.Channel,
		Version:       o.Serial,
		Expires:       o.Now.Add(o.Valid).UTC().Truncate(time.Second),
		App:           update.Artifact{Version: o.Version, URL: o.URL, Size: size, SHA256: sum, Notes: o.Notes},
	}
	signed, err := json.Marshal(m)
	if err != nil {
		return nil, nil, err
	}
	env := update.Envelope{Signed: signed}
	var pubs []string
	seen := map[string]bool{}
	for _, path := range o.Keys {
		priv, err := readKey(strings.TrimSpace(path))
		if err != nil {
			return nil, nil, err
		}
		pub := priv.Public().(ed25519.PublicKey)
		id := update.KeyID(pub)
		if seen[id] {
			return nil, nil, fmt.Errorf("sign: %s is given twice", path)
		}
		seen[id] = true
		env.Signatures = append(env.Signatures, update.Signature{
			KeyID: id,
			Sig:   base64.StdEncoding.EncodeToString(ed25519.Sign(priv, signed)),
		})
		pubs = append(pubs, base64.StdEncoding.EncodeToString(pub))
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, nil, err
	}
	raw = append(raw, '\n')
	got, err := verify(raw, verifyOptions{
		Keys: strings.Join(pubs, ","), Threshold: fmt.Sprint(len(pubs)),
		App: o.App, Channel: o.Channel, Now: o.Now,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("sign: Keepin would refuse this manifest: %w", err)
	}
	return raw, got, nil
}

type verifyOptions struct {
	Keys, Threshold, App, Running, Channel string
	Now                                    time.Time
}

// verify checks a manifest with update.Verify, as Keepin does, and the file
// it names when one is given.
func verify(raw []byte, o verifyOptions) (*update.Manifest, error) {
	keys, err := update.ParseKeys(o.Keys, o.Threshold)
	if err != nil {
		return nil, err
	}
	running := o.Running
	if running == "" {
		// The manifest's own version: it is then neither newer nor older.
		var env update.Envelope
		var m update.Manifest
		if json.Unmarshal(raw, &env) != nil || json.Unmarshal(env.Signed, &m) != nil {
			return nil, update.ErrFormat
		}
		running = m.App.Version
	}
	m, _, err := update.Verify(raw, update.Check{Keys: keys, Channel: o.Channel, Running: running, Now: o.Now})
	if err != nil {
		return nil, err
	}
	if o.App != "" {
		f, err := os.Open(o.App)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if err := update.VerifyArtifact(f, m.App); err != nil {
			return nil, fmt.Errorf("%s: %w", o.App, err)
		}
	}
	return m, nil
}

func hashFile(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// writeNew writes a file that must not exist yet, readable by its owner.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}
