package fsutil

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// WriteAtomic writes data to path in one step (PRD 10.2): to a temporary
// file beside it, synced and closed, read back and compared, then moved
// over path by replace (os.Rename when nil; the Windows host passes
// MoveFileEx with write-through). On any failure the old file stays.
func WriteAtomic(path string, data []byte, replace func(src, dst string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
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
	if replace == nil {
		replace = os.Rename
	}
	return replace(tmpPath, path)
}
