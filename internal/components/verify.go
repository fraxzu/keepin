package components

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/owned"
)

// officialHash finds asset's SHA-256 in a release's checksum list. "gnu"
// is the "<hex>  <name>" list of sha256sum; "powershell" is the output of
// Get-FileHash, with the hash and the file's path on their own lines. The
// name must match exactly; a list that names it twice, or not at all, is
// refused.
func officialHash(list []byte, format, asset string) (string, error) {
	var found []string
	switch format {
	case "gnu":
		sc := bufio.NewScanner(bytes.NewReader(list))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
				found = append(found, f[0])
			}
		}
	case "powershell":
		var hash string
		sc := bufio.NewScanner(bytes.NewReader(list))
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			switch k {
			case "Algorithm":
				if v != "SHA256" {
					return "", apperr.New(apperr.ToolIntegrity, "checksum list uses %s", v)
				}
			case "Hash":
				hash = v
			case "Path":
				// The publisher's build path; only its last element counts.
				if base := v[strings.LastIndexAny(v, `\/`)+1:]; base == asset && hash != "" {
					found = append(found, hash)
				}
				hash = ""
			}
		}
	default:
		return "", apperr.New(apperr.ToolIntegrity, "unknown checksum list format %q", format)
	}
	if len(found) != 1 {
		return "", apperr.New(apperr.ToolIntegrity, "the official checksum list names %s %d times", asset, len(found))
	}
	h := strings.ToLower(found[0])
	if b, err := hex.DecodeString(h); err != nil || len(b) != sha256.Size {
		return "", apperr.New(apperr.ToolIntegrity, "the official checksum of %s is malformed", asset)
	}
	return h, nil
}

// checkSignature verifies a detached OpenPGP signature over the checksum
// list with the publisher's key, embedded in Keepin.
func checkSignature(list, sig []byte, armoredKey []byte) error {
	ring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armoredKey))
	if err != nil {
		return apperr.Wrap(apperr.ToolIntegrity, err, "reading the publisher's key")
	}
	if _, err := openpgp.CheckDetachedSignature(ring, bytes.NewReader(list), bytes.NewReader(sig), nil); err != nil {
		return apperr.Wrap(apperr.ToolIntegrity, err, "the checksum list's signature does not verify")
	}
	return nil
}

// hashFile returns a file's SHA-256 in hex.
func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// extract copies the listed files out of a verified zip into dir, and
// nothing else (PRD 9.2.5). An entry whose name escapes the archive, a
// link, a name listed twice, or a listed file that is missing or not a
// regular file fails the whole extraction.
// reserve, when set, enters each file in the ledger before it is created,
// and gives what ends the trust its time gave it once it is closed, told
// whether the write failed (RC4-01); prove, when set, starts the proof of each file as it is written, so its
// bytes are confirmed as they are synced; seal, when set, records each
// one's SHA-256 and size once it is whole. A stop during the extraction
// leaves every byte written so far proven (independent reviews of RC3-01).
func extract(archive string, files []File, dir string, limit int64, reserve func(path string) (closed func(failed bool), err error),
	prove func(path string, f *os.File) (*owned.Proof, error), seal func(path, sum string, n int64) error) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return apperr.Wrap(apperr.ToolIntegrity, err, "opening the archive")
	}
	defer zr.Close()
	want := map[string]string{}
	for _, f := range files {
		want[f.From] = f.To
	}
	seen := map[string]bool{}
	for _, zf := range zr.File {
		name := zf.Name
		if strings.Contains(name, `\`) || path.IsAbs(name) || strings.Contains(name, ":") || !fs.ValidPath(strings.TrimSuffix(name, "/")) {
			return apperr.New(apperr.ToolIntegrity, "the archive holds an unsafe name")
		}
		to, ok := want[name]
		if !ok {
			continue
		}
		if seen[name] {
			return apperr.New(apperr.ToolIntegrity, "the archive lists %s twice", name)
		}
		seen[name] = true
		if !zf.Mode().IsRegular() {
			return apperr.New(apperr.ToolIntegrity, "%s is not a regular file", name)
		}
		if int64(zf.UncompressedSize64) > limit {
			return apperr.New(apperr.ToolIntegrity, "%s is larger than expected", name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(to))
		closed := func(bool) {}
		if reserve != nil {
			c, err := reserve(dst)
			if c != nil {
				closed = c
			}
			if err != nil {
				closed(false) // not written: whatever is there stays
				return apperr.Wrap(apperr.FolderDenied, err, "staging %s", to)
			}
		}
		sum, n, err := copyEntry(zf, dst, limit, prove)
		closed(err != nil)
		if err != nil {
			return err
		}
		if seal != nil {
			if err := seal(dst, sum, n); err != nil {
				return apperr.Wrap(apperr.StateWriteFailed, err, "recording %s", to)
			}
		}
	}
	for _, f := range files {
		if !seen[f.From] {
			return apperr.New(apperr.ToolIntegrity, "the archive lacks %s", f.From)
		}
	}
	return nil
}

// copyEntry writes one entry to dst, a new file, synced; it returns the
// SHA-256 and size of what it wrote.
func copyEntry(zf *zip.File, dst string, limit int64, prove func(path string, f *os.File) (*owned.Proof, error)) (string, int64, error) {
	r, err := zf.Open()
	if err != nil {
		return "", 0, apperr.Wrap(apperr.ToolIntegrity, err, "reading %s", zf.Name)
	}
	defer r.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", 0, apperr.Wrap(apperr.FolderDenied, err, "creating the component folder")
	}
	w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return "", 0, apperr.Wrap(apperr.FolderDenied, err, "writing the component")
	}
	var out io.Writer = w
	var pw *owned.Writer
	if prove != nil {
		proof, err := prove(dst, w)
		if err != nil {
			w.Close()
			return "", 0, apperr.Wrap(apperr.StateWriteFailed, err, "recording %s", zf.Name)
		}
		pw = proof.Writer(w)
		out = pw
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(r, limit+1))
	switch {
	case pw != nil:
		// Confirmed before it closes, even when the copy failed: from
		// then on only these bytes prove it (RC4-01).
		if cerr := pw.Confirm(); err == nil {
			err = cerr
		}
	case err == nil:
		err = w.Sync()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, owned.ErrNotRecorded) {
		return "", 0, apperr.Wrap(apperr.StateWriteFailed, err, "recording %s", zf.Name)
	}
	if err != nil {
		return "", 0, apperr.Wrap(apperr.ToolIntegrity, err, "extracting %s", zf.Name)
	}
	if n > limit || n != int64(zf.UncompressedSize64) {
		return "", 0, apperr.New(apperr.ToolIntegrity, "%s has an unexpected size", zf.Name)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

var errNotFound = errors.New("components: no such component")

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
