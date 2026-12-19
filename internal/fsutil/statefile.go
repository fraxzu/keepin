package fsutil

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// ErrNewerFile marks a state file a newer Keepin wrote: it is not read,
// and never written, cleaned or backed up over (PRD 10.2).
var ErrNewerFile = errors.New("fsutil: written by a newer Keepin")

// ErrDamagedFile marks a state file that cannot be read: it stays as it
// is until the first save, which keeps a copy of it beside it as
// <name>.damaged for recovery by hand (PRD 10.2).
var ErrDamagedFile = errors.New("fsutil: the file is damaged")

// StateFile is one JSON file of Keepin's state with a schemaVersion
// (queue.json, history.json): read with its schema first, written
// atomically, never over a newer Keepin's file. It is safe for concurrent
// use; one StateFile is the single writer of its path.
type StateFile struct {
	Path string
	// Schema is the version this Keepin writes.
	Schema int
	// Replace moves a file over another in one step; os.Rename when nil.
	Replace func(src, dst string) error

	mu      sync.Mutex
	newer   bool
	damaged []byte // the unreadable content, kept on the first save
}

// Load reads the file into v, which must decode schema-Schema content. A
// missing file leaves v as it is and returns nil. A newer file returns
// ErrNewerFile and a damaged one ErrDamagedFile, v as it is in both.
func (f *StateFile) Load(v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	// A copy WriteAtomic made but never moved into place, left by a stop
	// in between: the file itself is whole, old or new (PRD 10.2).
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(f.Path), "."+filepath.Base(f.Path)+"-*")); len(leftovers) > 0 {
		for _, l := range leftovers {
			os.Remove(l)
		}
	}
	raw, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	schema, err := SchemaOf(raw)
	switch {
	case err == nil && schema > f.Schema:
		f.newer = true
		return ErrNewerFile
	case err != nil || schema < 1:
		f.damaged = raw
		return ErrDamagedFile
	}
	if err := json.Unmarshal(TrimBOM(raw), v); err != nil {
		f.damaged = raw
		return ErrDamagedFile
	}
	return nil
}

// Save writes v, whose schemaVersion field must be Schema, in one step.
// It refuses a newer Keepin's file.
func (f *StateFile) Save(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.newer {
		return ErrNewerFile
	}
	if f.damaged != nil {
		if err := WriteAtomic(f.Path+".damaged", f.damaged, f.Replace); err != nil {
			return err
		}
		f.damaged = nil
	}
	return WriteAtomic(f.Path, append(data, '\n'), f.Replace)
}

// Remove deletes the file and its copy of a damaged one, unless a newer
// Keepin wrote it.
func (f *StateFile) Remove() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.newer {
		return ErrNewerFile
	}
	f.damaged = nil
	os.Remove(f.Path + ".damaged")
	if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Newer reports whether a newer Keepin wrote the file.
func (f *StateFile) Newer() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.newer
}
