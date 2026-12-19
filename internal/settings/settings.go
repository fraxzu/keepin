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
	"sync"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/fsutil"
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
	// Components holds the user's decision about each optional component
	// (yt-dlp, ffmpeg, deno), with the publisher it was given for (PRD 9.2,
	// 10.1). A missing or unreadable entry is no consent.
	Components map[string]Choice `json:"components,omitempty"`
	// History is whether finished downloads are recorded (PRD 5.5);
	// missing means on. A newer member of schema 1: an older Keepin
	// ignores it.
	History *bool `json:"history,omitempty"`
	// AutoUpdate is whether Keepin checks for updates by itself while open
	// (PRD 9.4); missing means on.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// AutoUpdates reports whether Keepin checks for updates by itself.
func (s Settings) AutoUpdates() bool { return s.AutoUpdate == nil || *s.AutoUpdate }

// KeepHistory reports whether finished downloads are recorded.
func (s Settings) KeepHistory() bool { return s.History == nil || *s.History }

// Choice is a decision about one component: "granted" (Pasang) or "later"
// (Nanti), for one publisher.
type Choice struct {
	Decision  string `json:"decision"`
	Publisher string `json:"publisher"`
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
	clean := map[string]Choice{}
	for name, c := range s.Components {
		if (c.Decision == "granted" || c.Decision == "later") && c.Publisher != "" && name != "" {
			clean[name] = c
		}
	}
	s.Components = nil
	if len(clean) > 0 {
		s.Components = clean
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
	mu       sync.Mutex
	cur      Settings
	loaded   bool
}

// ErrNewer marks a file written by a newer Keepin: it is read as far as
// this one understands it, and never overwritten.
var ErrNewer = errors.New("settings: written by a newer Keepin")

// Load reads the settings. A missing file gives the defaults and no
// error; an unreadable or damaged one gives the defaults and an error to
// show, and is left untouched until the user saves.
func (st *Store) Load() (Settings, error) {
	s, err := st.load()
	st.mu.Lock()
	st.cur, st.loaded = s, true
	st.mu.Unlock()
	return s, err
}

func (st *Store) load() (Settings, error) {
	raw, err := os.ReadFile(st.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), apperr.Wrap(apperr.StateWriteFailed, err, "reading settings")
	}
	// Editors such as Notepad may save the file with a UTF-8 byte order
	// mark, which JSON does not allow: it is not damage.
	raw = fsutil.TrimBOM(raw)
	// The schema is read first, alone: a newer Keepin may have given the
	// other members another shape, and its file must still be recognised
	// and never overwritten (review P3-R1-01). What still reads as this
	// schema's is used; the rest keeps its default.
	if v, err := fsutil.SchemaOf(raw); err == nil && v > SchemaVersion {
		st.readOnly = true
		s := Defaults()
		_ = json.Unmarshal(raw, &s) // a type error skips only that member
		return s.Normalize(), ErrNewer
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return Defaults(), apperr.Wrap(apperr.StateWriteFailed, err, "settings.json is damaged; defaults are used")
	}
	return s.Normalize(), nil
}

// Save writes s atomically: to a temporary file beside the target,
// synced and closed, read back and checked, then moved over the target in
// one step. On any failure the old file stays as it was.
func (st *Store) Save(s Settings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.save(s); err != nil {
		return err
	}
	st.cur, st.loaded = s.Normalize(), true
	return nil
}

// Current returns the settings as last read or saved.
func (st *Store) Current() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.loaded {
		return Defaults()
	}
	return clone(st.cur)
}

// Update changes the settings under one lock and saves them: the one way
// the interface and the component manager both write settings.json, so
// neither loses the other's change (PRD 10.2). On failure nothing changes.
// A store without a path keeps the change in memory only (tests).
func (st *Store) Update(fn func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := Defaults()
	if st.loaded {
		next = clone(st.cur)
	}
	fn(&next)
	next = next.Normalize()
	if st.Path != "" {
		if err := st.save(next); err != nil {
			return clone(st.cur), err
		}
	}
	st.cur, st.loaded = next, true
	return clone(next), nil
}

func clone(s Settings) Settings {
	if s.History != nil {
		h := *s.History
		s.History = &h
	}
	if s.AutoUpdate != nil {
		a := *s.AutoUpdate
		s.AutoUpdate = &a
	}
	if s.Components != nil {
		c := make(map[string]Choice, len(s.Components))
		for k, v := range s.Components {
			c[k] = v
		}
		s.Components = c
	}
	return s
}

func (st *Store) save(s Settings) error {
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
	return fmt.Sprintf("schema=%d lang=%s theme=%s quality=%s active=%d customFolder=%v components=%d",
		s.SchemaVersion, s.Language, s.Theme, s.Quality, s.MaxActive, s.Folder != "", len(s.Components))
}
