// Package hostfs is the desktop side of storage: the Downloads folder,
// free space, hidden job folders and the atomic move of a verified result
// into its final name. It is OS-specific (build constraints select
// hostfs_windows.go or hostfs_other.go) and is not part of the shared core:
// the engine reaches it only through the engine.Storage interface, so a
// phone can supply its own storage (Phase 6).
package hostfs

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepin.my.id/desktop/internal/fsutil"
)

// Local stores results in the local file system of a desktop.
type Local struct{}

// FreeSpace returns the bytes available to the user on dir's volume.
func (Local) FreeSpace(dir string) (uint64, error) { return FreeSpace(dir) }

// HideWorkDir marks a job's temporary folder hidden.
func (Local) HideWorkDir(path string) { Hide(path) }

// Claim reserves a new name in dir made of base and ext ("base (2)ext"
// when taken) as an empty file.
func (Local) Claim(dir, base, ext string) (string, error) { return fsutil.Claim(dir, base, ext) }

// Move puts src in place of the claimed file dst in one step, written
// through to the disk.
func (Local) Move(src, dst string) error { return Replace(src, dst) }

// Publish moves the verified file src into dir under a new name made of
// base and ext ("base (2)ext" when taken), never replacing a file, and
// returns its path. src must be on dir's volume.
func (Local) Publish(src, dir, base, ext string) (string, error) {
	final, err := fsutil.Claim(dir, base, ext)
	if err != nil {
		return "", err
	}
	if err := Replace(src, final); err != nil {
		os.Remove(final)
		return "", err
	}
	return final, nil
}

// webAddress checks that u is an HTTPS address, the only kind OpenURL
// opens.
func webAddress(u string) error {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host == "" || p.User != nil {
		return fmt.Errorf("hostfs: not an HTTPS address: %q", u)
	}
	return nil
}

// MediaFile reports whether path is a media file as Keepin saves them, still
// there. Nothing else is handed to the system to open: a path of the history
// must never start a program.
func MediaFile(path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4a", ".webm", ".mp3":
	default:
		return errors.New("hostfs: not a media file")
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(path) || !st.Mode().IsRegular() {
		return errors.New("hostfs: not a media file")
	}
	return nil
}
