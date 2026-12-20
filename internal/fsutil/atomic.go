package fsutil

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WriteAtomic writes data to path in one step (PRD 10.2): to a temporary
// file beside it, synced and closed, read back and compared, then moved
// over path by replace (os.Rename when nil; the Windows host passes
// MoveFileEx with write-through). On any failure the old file stays.
//
// The temporary copy is named .<name>-<random>-<SHA-256 of data>.tmp: a
// copy a stop leaves behind proves itself Keepin's by its content, and
// only such a copy is ever removed by its name (see OwnTemp; Codex review
// RC3-02).
func WriteAtomic(path string, data []byte, replace func(src, dst string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	var tmp *os.File
	var err error
	for try := 0; try < 8; try++ {
		var r [8]byte
		_, _ = rand.Read(r[:])
		name := "." + filepath.Base(path) + "-" + hex.EncodeToString(r[:]) + "-" + hex.EncodeToString(sum[:]) + tempExt
		// A new file only: whatever is there already is never opened.
		tmp, err = os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // gone after the move; removes a failed copy
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	back, err := os.ReadFile(tmpPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(back, data) {
		return fmt.Errorf("fsutil: %s did not read back as written", filepath.Base(path))
	}
	return Replace(replace, tmpPath, path)
}

// Replace moves src over dst with replace (os.Rename when nil). A scanner,
// indexer or backup may hold dst a moment: the move is tried again a few
// times before it fails; src stays until then, so trying again is safe.
func Replace(replace func(src, dst string) error, src, dst string) error {
	if replace == nil {
		replace = os.Rename
	}
	for try := 0; ; try++ {
		err := replace(src, dst)
		if err == nil || try == len(replaceWaits) {
			return err
		}
		time.Sleep(replaceWaits[try])
	}
}

// replaceWaits are the pauses before each further try of a move.
var replaceWaits = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}

const tempExt = ".tmp"

// maxTemp bounds the copies OwnTemp reads: Keepin's state files are small.
const maxTemp = 64 << 20

// OwnTemp reports whether name, in dir, is a copy WriteAtomic made of the
// file base and never moved into place: named .<base>-<16 hex>-<64 hex>.tmp,
// a plain file (no link), whose content still has the SHA-256 its name
// gives. A name alike alone proves nothing (Codex review RC3-02).
func OwnTemp(dir, name, base string) bool {
	rest, ok := strings.CutPrefix(name, "."+base+"-")
	if !ok {
		return false
	}
	rest, ok = strings.CutSuffix(rest, tempExt)
	if !ok || len(rest) != 16+1+64 || rest[16] != '-' || !isHex(rest[:16]) || !isHex(rest[17:]) {
		return false
	}
	p := filepath.Join(dir, name)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxTemp {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxTemp+1)); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == rest[17:]
}

// RemoveOwnTemps removes, in dir, the copies of base OwnTemp proves a stop
// left behind; any other file stays, whatever its name. It returns the
// names removed.
func RemoveOwnTemps(dir, base string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var removed []string
	for _, e := range entries {
		if !e.Type().IsRegular() || !OwnTemp(dir, e.Name(), base) {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			removed = append(removed, e.Name())
		}
	}
	return removed
}

func isHex(s string) bool {
	for _, c := range s {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return s != ""
}
