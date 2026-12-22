// Package update verifies Keepin's signed update manifest (PRD 9.4): a
// list of the latest release of the app, signed with keys whose public
// halves ship inside Keepin.exe. A manifest is taken only when enough of
// those keys signed exactly its bytes, it has not expired, it is not older
// than the last one taken (no rollback or freeze), and it offers no older
// app than the one running. Downloaded artifacts are then checked against
// its size and SHA-256. The rules follow The Update Framework's principles
// in a small form (https://theupdateframework.io/docs/overview/).
//
// It is part of the shared core: it knows no file system layout, network
// or OS; the host fetches the bytes and keeps the last version taken.
package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Schema is the manifest schema this Keepin reads.
const Schema = 1

// Errors of a manifest that is not taken; each is wrapped with detail.
var (
	ErrFormat     = errors.New("update: the manifest is not well formed")
	ErrSignature  = errors.New("update: the manifest is not signed by enough known keys")
	ErrExpired    = errors.New("update: the manifest has expired")
	ErrRollback   = errors.New("update: the manifest is older than one already taken")
	ErrDowngrade  = errors.New("update: the manifest offers an older app")
	ErrChannel    = errors.New("update: the manifest is for another channel")
	ErrNewer      = errors.New("update: the manifest needs a newer Keepin")
	ErrArtifact   = errors.New("update: the download does not match the manifest")
	ErrUnsafeAddr = errors.New("update: an address is not HTTPS")
)

// Envelope is the manifest as served: the signed bytes, kept exactly as
// they came, and the signatures over them.
type Envelope struct {
	Signed     json.RawMessage `json:"signed"`
	Signatures []Signature     `json:"signatures"`
}

// Signature is one key's Ed25519 signature over Envelope.Signed.
type Signature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"` // standard base64
}

// Manifest is the signed content.
type Manifest struct {
	SchemaVersion int `json:"schemaVersion"`
	// Channel is the release channel as Served names it: "stable" or
	// "beta" for Windows, "android-stable" or "android-beta" for Android.
	Channel string `json:"channel"`
	// Version counts manifests up: a lower one than the last taken is a
	// rollback or a replay, and is refused.
	Version int64 `json:"version"`
	// Expires bounds how long a manifest is believed, so that an attacker
	// cannot freeze a client on an old one.
	Expires time.Time `json:"expires"`
	App     Artifact  `json:"app"`
}

// Artifact is one downloadable file of a release.
type Artifact struct {
	// Version is the release version, as main.version stamps it
	// ("1.0.0", "0.5.0-phase5").
	Version string `json:"version"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	// Notes is the release notes' address, optional.
	Notes string `json:"notes,omitempty"`
}

// Keys are the trusted public keys by ID, and how many must sign.
type Keys struct {
	Public    map[string]ed25519.PublicKey
	Threshold int
}

// KeyID names a public key: the hex SHA-256 of its bytes, so an ID cannot
// be given to another key.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// Last is what the client keeps of the last manifest taken.
type Last struct {
	Version int64 `json:"version"`
}

// Check is what Verify is asked to hold the manifest to.
type Check struct {
	Keys Keys
	// Channel is the one asked for, as Served names it.
	Channel string
	// Running is the app version running now.
	Running string
	Last    Last
	Now     time.Time
}

// Verify takes a served manifest. It returns it with whether its app is
// newer than the running one, or the reason it is refused. A manifest
// refused only because it offers an older app is returned with
// ErrDowngrade: it is signed and current, and says this channel has
// nothing newer.
func Verify(raw []byte, c Check) (*Manifest, bool, error) {
	var env Envelope
	if err := strictUnmarshal(raw, &env); err != nil || len(env.Signed) == 0 {
		return nil, false, fmt.Errorf("%w: envelope", ErrFormat)
	}
	if err := checkSignatures(env, c.Keys); err != nil {
		return nil, false, err
	}
	// Only signed bytes are read from here on.
	var m Manifest
	if err := strictUnmarshal(env.Signed, &m); err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	switch {
	case m.SchemaVersion > Schema:
		return nil, false, fmt.Errorf("%w: schema %d", ErrNewer, m.SchemaVersion)
	case m.SchemaVersion < 1 || m.Version < 1 || m.Expires.IsZero():
		return nil, false, fmt.Errorf("%w: schema, version or expiry missing", ErrFormat)
	case !ValidChannel(channelOf(m.Channel)) || m.Channel != c.Channel:
		return nil, false, fmt.Errorf("%w: %q", ErrChannel, m.Channel)
	case !c.Now.Before(m.Expires):
		return nil, false, fmt.Errorf("%w: on %s", ErrExpired, m.Expires.UTC().Format(time.RFC3339))
	case m.Version < c.Last.Version:
		return nil, false, fmt.Errorf("%w: %d after %d", ErrRollback, m.Version, c.Last.Version)
	}
	if err := m.App.valid(); err != nil {
		return nil, false, err
	}
	cmp, err := CompareVersions(m.App.Version, c.Running)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if cmp < 0 {
		return &m, false, fmt.Errorf("%w: %s while %s runs", ErrDowngrade, m.App.Version, c.Running)
	}
	if channelOf(m.Channel) == ChannelStable && DefaultChannel(m.App.Version) == ChannelBeta {
		return nil, false, fmt.Errorf("%w: pre-release on Stable", ErrChannel)
	}
	return &m, cmp > 0, nil
}

func checkSignatures(env Envelope, keys Keys) error {
	if keys.Threshold < 1 {
		return fmt.Errorf("%w: no threshold", ErrSignature)
	}
	valid := map[string]bool{}
	for _, s := range env.Signatures {
		pub, ok := keys.Public[s.KeyID]
		if !ok || valid[s.KeyID] {
			continue // unknown keys count for nothing, and a key counts once
		}
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil || len(sig) != ed25519.SignatureSize {
			continue
		}
		if ed25519.Verify(pub, env.Signed, sig) {
			valid[s.KeyID] = true
		}
	}
	if len(valid) < keys.Threshold {
		return fmt.Errorf("%w: %d of %d", ErrSignature, len(valid), keys.Threshold)
	}
	return nil
}

func (a Artifact) valid() error {
	u, err := url.Parse(a.URL)
	switch {
	case err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil:
		return fmt.Errorf("%w: %q", ErrUnsafeAddr, a.URL)
	case a.Notes != "":
		if n, err := url.Parse(a.Notes); err != nil || n.Scheme != "https" || n.Host == "" || n.User != nil {
			return fmt.Errorf("%w: notes", ErrUnsafeAddr)
		}
	}
	if a.Version == "" || a.Size <= 0 || len(a.SHA256) != 64 || strings.Trim(a.SHA256, "0123456789abcdef") != "" {
		return fmt.Errorf("%w: app version, size and lowercase SHA-256 are required", ErrFormat)
	}
	return nil
}

// strictUnmarshal decodes one JSON value with no unknown members, no
// member named twice in any letter case, and nothing after it. Go matches
// member names ignoring case, the last one winning: two names a reader
// could take for one, of which a tool that reads the first would show
// another address, are refused (review of Phase 5 groundwork).
func strictUnmarshal(b []byte, v any) error {
	if err := uniqueNames(b); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("data after the value")
	}
	return nil
}

// uniqueNames refuses an object, at any depth, with two members whose
// names are equal ignoring case.
func uniqueNames(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func() error
	walk = func() error {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				name := strings.ToLower(k.(string))
				if seen[name] {
					return fmt.Errorf("member %q named twice", k)
				}
				seen[name] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case json.Delim('['):
			for d.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	return walk()
}

// VerifyArtifact reads r to its end and checks it against a: its exact
// size and SHA-256. It reads at most a.Size+1 bytes.
func VerifyArtifact(r io.Reader, a Artifact) error {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, a.Size+1))
	if err != nil {
		return err
	}
	if n != a.Size {
		return fmt.Errorf("%w: %d bytes, %d expected", ErrArtifact, n, a.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != a.SHA256 {
		return fmt.Errorf("%w: SHA-256 %s", ErrArtifact, got[:12])
	}
	return nil
}

// CompareVersions orders two versions as SemVer 2.0 orders them, the
// build metadata ignored: -1, 0 or 1. "0.4.0-phase4" < "0.4.0" < "1.0.0".
func CompareVersions(a, b string) (int, error) {
	pa, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] != pb.core[i] {
			return sign(pa.core[i] - pb.core[i]), nil
		}
	}
	switch {
	case len(pa.pre) == 0 && len(pb.pre) == 0:
		return 0, nil
	case len(pa.pre) == 0:
		return 1, nil // a release follows its pre-releases
	case len(pb.pre) == 0:
		return -1, nil
	}
	for i := 0; i < len(pa.pre) && i < len(pb.pre); i++ {
		x, y := pa.pre[i], pb.pre[i]
		nx, ny := numeric(x), numeric(y)
		switch {
		case nx && ny && x != y:
			// Digits of any length, with no leading zero: the longer is
			// the larger, else they compare as text.
			if len(x) != len(y) {
				return sign(int64(len(x) - len(y))), nil
			}
			return sign(int64(strings.Compare(x, y))), nil
		case nx && !ny:
			return -1, nil // numeric identifiers sort first
		case !nx && ny:
			return 1, nil
		case x != y:
			return sign(int64(strings.Compare(x, y))), nil
		}
	}
	return sign(int64(len(pa.pre) - len(pb.pre))), nil
}

type version struct {
	core [3]int64
	pre  []string
}

func parseVersion(s string) (version, error) {
	var v version
	s, build, hasBuild := strings.Cut(s, "+")
	if hasBuild && (build == "" || strings.Contains(build, "..") || strings.HasPrefix(build, ".") || strings.HasSuffix(build, ".")) {
		return v, errors.New("empty build metadata")
	}
	s, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("version %q is not major.minor.patch", s)
	}
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 || (len(p) > 1 && p[0] == '0') {
			return v, fmt.Errorf("version part %q", p)
		}
		v.core[i] = n
	}
	if hasPre {
		if pre == "" {
			return v, errors.New("empty pre-release")
		}
		v.pre = strings.Split(pre, ".")
		for _, id := range v.pre {
			if id == "" || strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" ||
				numeric(id) && len(id) > 1 && id[0] == '0' {
				return v, fmt.Errorf("pre-release %q", pre)
			}
		}
	}
	return v, nil
}

// numeric reports a pre-release identifier of digits only.
func numeric(id string) bool { return id != "" && strings.Trim(id, "0123456789") == "" }

// ParseKeys reads a build's update keys (standard base64 Ed25519 public
// keys, separated by commas) and threshold. Any doubt turns updates off:
// a key that does not read, a threshold that is not a plain number, or
// one above the keys given returns an error and no keys, never a
// weaker check (review of Phase 5 groundwork). An empty threshold is 1.
func ParseKeys(keys, threshold string) (Keys, error) {
	k := Keys{Public: map[string]ed25519.PublicKey{}, Threshold: 1}
	if strings.TrimSpace(keys) == "" {
		return Keys{}, errors.New("update: no keys")
	}
	if threshold != "" {
		n, err := strconv.Atoi(threshold)
		if err != nil || n < 1 {
			return Keys{}, fmt.Errorf("update: threshold %q", threshold)
		}
		k.Threshold = n
	}
	for _, raw := range strings.Split(keys, ",") {
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return Keys{}, fmt.Errorf("update: key %q does not read", raw)
		}
		pub := ed25519.PublicKey(b)
		k.Public[KeyID(pub)] = pub
	}
	if k.Threshold > len(k.Public) {
		return Keys{}, fmt.Errorf("update: threshold %d above %d keys", k.Threshold, len(k.Public))
	}
	return k, nil
}

func sign(n int64) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
