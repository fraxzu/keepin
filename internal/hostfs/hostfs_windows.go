//go:build windows

package hostfs

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// DownloadsDir returns the user's Downloads folder as Windows knows it,
// also after the user moved it.
func DownloadsDir() (string, error) {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err == nil && p != "" {
		return p, nil
	}
	home, herr := os.UserHomeDir()
	if herr != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads"), nil
}

// FreeSpace returns the bytes available to the user on dir's volume.
func FreeSpace(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return free, nil
}

// Hide marks a path hidden, as the job's temporary folder is.
func Hide(path string) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return
	}
	_ = windows.SetFileAttributes(p, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
}

// Replace moves src over dst, replacing it, as one operation on the same
// volume (MoveFileEx with MOVEFILE_REPLACE_EXISTING and write-through).
func Replace(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
