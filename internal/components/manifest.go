// Package components manages Keepin's optional components, yt-dlp, FFmpeg
// and Deno (PRD 9): none ships with Keepin, each is installed only after
// the user agrees to that component, from the version Keepin approves, and
// is run only after its size, official SHA-256 and identity check out.
//
// The approved versions are a manifest embedded in Keepin.exe (owner's
// decision for Phase 3; Phase 5 adds a signed online manifest). Each names
// the publisher's repository, the release asset, its size in bytes and its
// SHA-256 as the publisher's own checksum list states it. Installing reads
// that list again over HTTPS, and for yt-dlp checks its OpenPGP signature
// with the publisher's key, also embedded; the asset must match all of it
// before anything is extracted or run.
//
// It is part of the shared core: it runs tools only through tool.Runner,
// and the host supplies the data folder, the file replacement and where
// the user's decisions are kept.
package components

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// Name identifies a component.
type Name string

const (
	YtDlp  Name = "yt-dlp"
	FFmpeg Name = "ffmpeg"
	Deno   Name = "deno"
)

// Release is one approved version of a component.
type Release struct {
	Name Name `json:"name"`
	// Publisher is the repository that publishes the release; a change of
	// publisher needs the user's decision again (PRD 9.3).
	Publisher string `json:"publisher"`
	Version   string `json:"version"`
	// URL is the asset's download address and Asset its file name.
	URL   string `json:"url"`
	Asset string `json:"asset"`
	// Size is the asset's exact size in bytes and SHA256 its hash.
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Sums   Sums   `json:"sums"`
	// Archive is "zip" for an archive, empty for a plain executable.
	Archive string `json:"archive,omitempty"`
	// Files are what is kept: archive entries (or the asset itself) and
	// their names in the component's folder. Nothing else is extracted.
	Files []File `json:"files"`
	// Exe is the executable, a name from Files.
	Exe string `json:"exe"`
	// Probes run the installed executable; each output must contain want,
	// proving the version (and for FFmpeg, its MP3 encoder).
	Probes []Probe `json:"probes"`
	// InstalledSize is the bytes the kept files take.
	InstalledSize int64  `json:"installedSize"`
	License       string `json:"license"`
}

// Sums names the publisher's checksum list of the release.
type Sums struct {
	URL string `json:"url"`
	// Format is "gnu" (sha256sum) or "powershell" (Get-FileHash).
	Format string `json:"format"`
	// Signature, when set, is a detached OpenPGP signature over the list,
	// checked with Key, a key file embedded in Keepin.
	Signature string `json:"signature,omitempty"`
	Key       string `json:"key,omitempty"`
}

// File maps an archive entry to its installed name.
type File struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Probe is one check run on the installed executable.
type Probe struct {
	Args []string `json:"args"`
	Want string   `json:"want"`
}

//go:embed manifest.json keys/*.asc
var embedded embed.FS

// Manifest returns the approved releases embedded in Keepin.
func Manifest() ([]Release, error) {
	raw, err := embedded.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	var m struct {
		SchemaVersion int       `json:"schemaVersion"`
		Releases      []Release `json:"releases"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("components: manifest: %w", err)
	}
	if m.SchemaVersion != 1 {
		return nil, fmt.Errorf("components: manifest schema %d", m.SchemaVersion)
	}
	for _, r := range m.Releases {
		if err := r.validate(); err != nil {
			return nil, err
		}
	}
	return m.Releases, nil
}

// key returns an embedded publisher key.
func key(name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return nil, fmt.Errorf("components: bad key name %q", name)
	}
	return embedded.ReadFile("keys/" + name)
}

// validate rejects a release Keepin could not install safely.
func (r Release) validate() error {
	bad := func(what string) error { return fmt.Errorf("components: %s release: %s", r.Name, what) }
	switch {
	case r.Name == "" || r.Publisher == "" || r.Version == "":
		return bad("name, publisher and version are required")
	case !safeSegment(r.Version):
		return bad("the version must be a plain folder name")
	case !httpsURL(r.URL) || !httpsURL(r.Sums.URL) || (r.Sums.Signature != "" && !httpsURL(r.Sums.Signature)):
		return bad("every address must be HTTPS")
	case path.Base(r.URL) != r.Asset:
		return bad("the URL does not end in the asset's name")
	case r.Size <= 0 || len(r.SHA256) != 64 || strings.ToLower(r.SHA256) != r.SHA256:
		return bad("size and lowercase SHA-256 are required")
	case r.Archive != "" && r.Archive != "zip":
		return bad("unknown archive type")
	case len(r.Files) == 0 || len(r.Probes) == 0:
		return bad("files and probes are required")
	case (r.Sums.Signature == "") != (r.Sums.Key == ""):
		return bad("a signature needs its key and a key its signature")
	}
	exe := false
	for _, f := range r.Files {
		if !safeRel(f.To) || f.From == "" {
			return bad("unsafe file name " + f.To)
		}
		if r.Archive == "" && (len(r.Files) != 1 || f.From != r.Asset) {
			return bad("a plain executable keeps only the asset")
		}
		exe = exe || f.To == r.Exe
	}
	if !exe || !strings.HasSuffix(strings.ToLower(r.Exe), ".exe") {
		return bad("the executable must be one of the files")
	}
	return nil
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// safeRel accepts a plain relative slash path inside the component folder.
func safeRel(p string) bool {
	return p != "" && !path.IsAbs(p) && !strings.ContainsAny(p, `\:`) && path.Clean(p) == p && !strings.HasPrefix(p, "../") && p != ".."
}
