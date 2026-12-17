// Package settings keeps the user's preferences in settings.json (PRD
// 10.1, 10.2): read with defaults for anything missing or wrong, written
// atomically, and never overwritten by an older Keepin when a newer one
// wrote it. It is part of the shared core; the host supplies the path and
// the operation that replaces a file in one step.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/planner"
)

// SchemaVersion is the version of settings.json this Keepin writes.
const SchemaVersion = 1

// Theme choices.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings are the user's preferences.
type Settings struct {
	SchemaVersion int `json:"schemaVersion"`
	// Language is "id" or "en".
	Language string `json:"language"`
	// Theme is system, light or dark.
	Theme string `json:"theme"`
	// Folder is the destination; empty means Downloads\Keepin.
	Folder string `json:"folder,omitempty"`
	// Quality is the queue preference (planner.Preference).
	Quality string `json:"quality"`
	// MaxActive is how many transfers run at once, 1 to 4.
	MaxActive int `json:"maxActive"`
}

// Defaults are the PRD's proposed defaults (5.5): system theme,
// Indonesian, MP4 up to 1080p, two jobs at once.
func Defaults() Settings {
	return Settings{
		SchemaVersion: SchemaVersion,
		Language:      "id",
		Theme:         ThemeSystem,
		Quality:       string(planner.Up1080),
		MaxActive:     2,
	}
}

// Normalize replaces values out of range with the defaults.
func (s Settings) Normalize() Settings {
	d := Defaults()
	if s.Language != "id" && s.Language != "en" {
		s.Language = d.Language
	}
	switch s.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.Theme = d.Theme
	}
	if _, err := planner.ParsePreference(s.Quality); err != nil {
		s.Quality = d.Quality
	}
	if s.MaxActive < 1 || s.MaxActive > 4 {
		s.MaxActive = d.MaxActive
	}
	if s.Folder != "" && !filepath.IsAbs(s.Folder) {
		s.Folder = ""
	}
	s.SchemaVersion = SchemaVersion
	return s
}

// Store reads and writes the settings file.
type Store struct {
	Path string
	// Replace moves src over dst in one step; os.Rename when nil. The
	// Windows host passes MoveFileEx with write-through.
	Replace func(src, dst string) error
	// readOnly is set when the file was written by a newer Keepin.
	readOnly bool
}

// ErrNewer marks a file written by a newer Keepin: it is read as far as
// this one understands it, and never overwritten.
var ErrNewer = errors.New("settings: written by a newer Keepin")

// Load reads the settings. A missing file gives the defaults and no
// error; an unreadable or damaged one gives the defaults and an error to
// show, and is left untouched until the user saves.
func (st *Store) Load() (Settings, error) {
	raw, err := os.ReadFile(st.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), apperr.Wrap(apperr.StateWriteFailed, err, "reading settings")
	}
	// Editors such as Notepad may save the file with a UTF-8 byte order
	// mark, which JSON does not allow: it is not damage.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return Defaults(), apperr.Wrap(apperr.StateWriteFailed, err, "settings.json is damaged; defaults are used")
	}
	if s.SchemaVersion > SchemaVersion {
		st.readOnly = true
		return s.Normalize(), ErrNewer
	}
	return s.Normalize(), nil
}

// Save writes s atomically: to a temporary file beside the target,
// synced and closed, read back and checked, then moved over the target in
// one step. On any failure the old file stays as it was.
func (st *Store) Save(s Settings) error {
	if st.readOnly {
		return apperr.Wrap(apperr.StateWriteFailed, ErrNewer, "settings.json belongs to a newer Keepin")
	}
	s = s.Normalize()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "encoding settings")
	}
	data = append(data, '\n')
	dir := filepath.Dir(st.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "creating the settings folder")
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "creating a temporary settings file")
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // gone after the move; removes a failed copy
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return apperr.Wrap(apperr.StateWriteFailed, err, "writing settings")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return apperr.Wrap(apperr.StateWriteFailed, err, "syncing settings")
	}
	if err := tmp.Close(); err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "closing settings")
	}
	back, err := os.ReadFile(tmpPath)
	if err != nil || !bytes.Equal(back, data) {
		return apperr.New(apperr.StateWriteFailed, "settings did not read back as written")
	}
	replace := st.Replace
	if replace == nil {
		replace = os.Rename
	}
	if err := replace(tmpPath, st.Path); err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "replacing settings.json")
	}
	return nil
}

// String describes the settings for diagnostics, without the folder path,
// which is personal.
func (s Settings) String() string {
	return fmt.Sprintf("schema=%d lang=%s theme=%s quality=%s active=%d customFolder=%v",
		s.SchemaVersion, s.Language, s.Theme, s.Quality, s.MaxActive, s.Folder != "")
}
