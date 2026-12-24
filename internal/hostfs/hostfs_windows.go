//go:build windows

package hostfs

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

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

// DataDir returns %LOCALAPPDATA%\Keepin, where settings and, from Phase 4,
// the queue and history live (PRD 10.1), never beside the EXE.
func DataDir() (string, error) {
	p, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || p == "" {
		if p, err = os.UserCacheDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(p, "Keepin"), nil
}

// Reveal opens File Explorer with path selected (PRD 4.1), or the folder
// itself when path is a folder. Explorer reports no useful exit status.
func Reveal(path string) error {
	if st, err := os.Stat(path); err != nil {
		return err
	} else if st.IsDir() {
		return exec.Command("explorer.exe", path).Start()
	}
	cmd := exec.Command("explorer.exe")
	// explorer parses its own command line: /select,"path" must reach it
	// as written, which the default quoting of exec would change.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd.Start()
}

// Play opens a finished media file in the user's player for it.
func Play(path string) error {
	if err := mediaFile(path); err != nil {
		return err
	}
	return shellOpen(path)
}

// OpenURL opens an HTTPS address in the user's browser, as release notes
// are; nothing else is opened.
func OpenURL(u string) error {
	if err := webAddress(u); err != nil {
		return err
	}
	return shellOpen(u)
}

func shellOpen(what string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(what)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}
