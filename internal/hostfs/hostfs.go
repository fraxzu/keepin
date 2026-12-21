// Package hostfs is the desktop side of storage: the Downloads folder,
// free space, hidden job folders and the atomic move of a verified result
// into its final name. It is OS-specific (build constraints select
// hostfs_windows.go or hostfs_other.go) and is not part of the shared core:
// the engine reaches it only through the engine.Storage interface, so a
// phone can supply its own storage (Phase 6).
package hostfs

import (
	"fmt"
	"net/url"
	"os"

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
