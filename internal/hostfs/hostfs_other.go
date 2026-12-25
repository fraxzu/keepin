//go:build !windows

package hostfs

import (
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// DownloadsDir returns ~/Downloads. Keepin targets Windows; this keeps the
// engine buildable and testable elsewhere.
func DownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads"), nil
}

// FreeSpace returns the bytes available to the user on dir's volume.
func FreeSpace(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// Hide does nothing outside Windows.
func Hide(string) {}

// Replace moves src over dst.
func Replace(src, dst string) error { return os.Rename(src, dst) }

// DataDir returns the user's data folder for Keepin.
func DataDir() (string, error) {
	p, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "Keepin"), nil
}

// Reveal opens the folder holding path.
func Reveal(path string) error {
	dir := path
	if st, err := os.Stat(path); err != nil {
		return err
	} else if !st.IsDir() {
		dir = filepath.Dir(path)
	}
	return exec.Command("xdg-open", dir).Start()
}

// Play is Windows-only; Android plays through its own part.
func Play(path string) error {
	if err := mediaFile(path); err != nil {
		return err
	}
	return errors.New("hostfs: playing a file is not supported here")
}

// OpenURL is Windows-only; elsewhere it opens nothing.
func OpenURL(u string) error {
	if err := webAddress(u); err != nil {
		return err
	}
	return errors.New("hostfs: opening a browser is not supported here")
}

// Thumbnail is Windows-only; Android draws a frame through its own part.
func Thumbnail(context.Context, string, int) (image.Image, error) {
	return nil, errors.New("hostfs: thumbnails are not supported here")
}

// PlaysH265 reports true: only Windows sells that decoder apart.
func PlaysH265() bool { return true }
