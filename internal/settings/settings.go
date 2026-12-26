// Package settings keeps the user's preferences in settings.json (PRD
// 10.1, 10.2): read with defaults for anything missing or wrong, written
// atomically, and never overwritten by an older Keepin when a newer one
// wrote it. It is part of the shared core; the host supplies the path and
// the operation that replaces a file in one step.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/i18n"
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

// Layout choices.
const (
	LayoutCalm    = ""
	LayoutCompact = "compact"
	LayoutGallery = "gallery"
)

// Tint choices: the colors of the interface, each in light and dark.
const (
	TintKeepin = ""
	TintSea    = "sea"
	TintForest = "forest"
	TintDusk   = "dusk"
	TintOrchid = "orchid"
)

// Tints are the tints in the order they are offered.
func Tints() []string { return []string{TintKeepin, TintSea, TintForest, TintDusk, TintOrchid} }

// Font choices: the typeface of the interface.
const (
	FontFigtree   = ""
	FontNunito    = "nunito"
	FontLora      = "lora"
	FontAtkinson  = "atkinson"
	FontJetBrains = "jetbrains"
	FontComic     = "comic"
	FontSystem    = "system" // the device's own
)

// Fonts are the fonts in the order they are offered.
func Fonts() []string {
	return []string{FontFigtree, FontNunito, FontLora, FontAtkinson, FontJetBrains, FontComic, FontSystem}
}

// Settings are the user's preferences.
type Settings struct {
	SchemaVersion int `json:"schemaVersion"`
	// Language is the code of one of i18n.Languages.
	Language string `json:"language"`
	// Theme is system, light or dark.
	Theme string `json:"theme"`
	// Tint is one of Tints, "" for Keepin's own colors. A newer member of
	// schema 1.
	Tint string `json:"tint,omitempty"`
	// FollowPicture is whether the colors follow the picture of the video
	// opened or downloading, and Tint shows without one. A newer member of
	// schema 1.
	FollowPicture bool `json:"followPicture,omitempty"`
	// Font is one of Fonts, "" for Figtree. A newer member of schema 1.
	Font string `json:"font,omitempty"`
	// Layout is how the queue and the history are laid out: "" for the calm
	// rows, "compact" or "gallery". A newer member of schema 1.
	Layout string `json:"layout,omitempty"`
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
	// Notify is whether Keepin tells that its queue ended while another
	// window is in use; missing means on. A newer member of schema 1.
	Notify *bool `json:"notify,omitempty"`
	// AutoUpdate is whether Keepin checks for updates by itself, while open
	// (PRD 9.4); missing means on.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
	// UpdateDismissed is the newest version whose update banner the user
	// closed: the banner comes back only for a newer one. Settings >
	// Pembaruan offers the update all the same. A newer member of schema 1.
	UpdateDismissed string `json:"updateDismissed,omitempty"`
	// Gallery is whether a phone also puts each finished file into its
	// shared gallery, and CopyTo a folder of the user's, as Android names
	// it ("content://…"), that gets a copy; CopyToName is how it reads.
	// Newer members of schema 1, which Windows leaves alone.
	Gallery    bool   `json:"gallery,omitempty"`
	CopyTo     string `json:"copyTo,omitempty"`
	CopyToName string `json:"copyToName,omitempty"`
	// SeenVersion is the Keepin version whose start was last recorded: a
	// newer one shows What's New once. Missing in a profile of Keepin
	// 0.5.0-beta.1 and before.
	SeenVersion string `json:"seenVersion,omitempty"`
	// Versions are the version changes this profile saw, oldest first, at
	// most MaxVersions (Settings > Riwayat pembaruan).
	Versions []VersionChange `json:"versions,omitempty"`
}

// VersionChange is one start of another Keepin version than before: an
// update, a manual install, or one taken back.
type VersionChange struct {
	// From is the version before, empty for the first start recorded.
	From string    `json:"from,omitempty"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// MaxVersions is how many version changes are kept.
const MaxVersions = 20

// AutoUpdates reports whether Keepin checks for updates by itself.
func (s Settings) AutoUpdates() bool { return s.AutoUpdate == nil || *s.AutoUpdate }

// Notifies reports whether the end of the queue is told.
func (s Settings) Notifies() bool { return s.Notify == nil || *s.Notify }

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
	s.Language = string(i18n.Parse(s.Language)) // Indonesian when unknown
	switch s.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.Theme = d.Theme
	}
	if !slices.Contains(Tints(), s.Tint) {
		s.Tint = TintKeepin
	}
	if !slices.Contains(Fonts(), s.Font) {
		s.Font = FontFigtree
	}
	if s.Layout != LayoutCompact && s.Layout != LayoutGallery {
		s.Layout = LayoutCalm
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
	if !strings.HasPrefix(s.CopyTo, "content://") {
		s.CopyTo, s.CopyToName = "", ""
	}
	var versions []VersionChange
	for _, v := range s.Versions {
		if v.To != "" {
			versions = append(versions, v)
		}
	}
	if len(versions) > MaxVersions {
		versions = versions[len(versions)-MaxVersions:]
	}
	s.Versions = versions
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
	// unread is why the file could not be read; nil once it was.
	unread error
	// damaged is what a damaged file held, kept beside it on the first save.
	damaged []byte
	// existed is whether the file was there when it was read: a profile
	// that ran Keepin before.
	existed bool
	mu      sync.Mutex
	cur     Settings
	loaded  bool
}

// ErrNewer marks a file written by a newer Keepin: it is read as far as
// this one understands it, and never overwritten.
var ErrNewer = errors.New("settings: written by a newer Keepin")

// ErrUnreadable marks a file that is there but could not be read (held by
// another program, access refused): it is never written over before it is.
var ErrUnreadable = errors.New("settings: the file could not be read")

// Load reads the settings. A missing file gives the defaults and no
// error; an unreadable or damaged one gives the defaults and an error to
// show, and is left untouched until the user saves. A damaged one is then
// kept as settings.json.damaged, and one that can still not be read stays as
// it is (Update).
func (st *Store) Load() (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, err := st.load(3)
	st.cur, st.loaded = s, true
	return s, err
}

// load reads the file, trying again up to tries times: a scanner or a backup
// may hold it a moment.
func (st *Store) load(tries int) (Settings, error) {
	st.unread, st.damaged = nil, nil
	raw, err := os.ReadFile(st.Path)
	for ; err != nil && !errors.Is(err, fs.ErrNotExist) && tries > 1; tries-- {
		time.Sleep(200 * time.Millisecond)
		raw, err = os.ReadFile(st.Path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	st.existed = true
	if err != nil {
		st.unread = apperr.Wrap(apperr.StateWriteFailed, fmt.Errorf("%w: %w", ErrUnreadable, err), "reading settings")
		return Defaults(), st.unread
	}
	file := raw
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
		st.damaged = file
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

// NoteVersion records that version starts, once per version: it returns
// the version that started before, and whether this is a new profile (no
// settings file was read: Keepin never ran here). A profile kept by
// Keepin 0.5.0-beta.1 or before has no record, and gives "" and false.
func (st *Store) NoteVersion(version string, now time.Time) (prev string, fresh bool, err error) {
	st.mu.Lock()
	prev, fresh = st.cur.SeenVersion, !st.existed
	st.mu.Unlock()
	if prev == version {
		return prev, fresh, nil
	}
	_, err = st.Update(func(s *Settings) {
		s.SeenVersion = version
		s.Versions = append(s.Versions, VersionChange{From: prev, To: version, At: now.UTC()})
	})
	return prev, fresh, err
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

// Unread reports whether the file could not be read when the settings were
// loaded, and has not been since: Current gives the defaults.
func (st *Store) Unread() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.unread != nil
}

// Update changes the settings under one lock and saves them: the one way
// the interface and the component manager both write settings.json, so
// neither loses the other's change (PRD 10.2). On failure nothing changes.
// A file that could not be read before is read now, and fn changes what it
// holds, so fn must set only what the user changed.
// A store without a path keeps the change in memory only (tests).
func (st *Store) Update(fn func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.unread != nil {
		if s, _ := st.load(1); st.unread == nil {
			st.cur, st.loaded = s, true
		}
	}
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
	if s.Versions != nil {
		s.Versions = append([]VersionChange(nil), s.Versions...)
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
	if st.unread != nil {
		return st.unread
	}
	s = s.Normalize()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "encoding settings")
	}
	data = append(data, '\n')
	if st.damaged != nil {
		if err := fsutil.WriteAtomic(st.Path+".damaged", st.damaged, st.Replace); err != nil {
			return apperr.Wrap(apperr.StateWriteFailed, err, "keeping the damaged settings.json")
		}
		st.damaged = nil
	}
	// One step, through a copy whose name carries its content's hash: a
	// copy a stop leaves behind is told from a file of the user's by its
	// content, never by a name alike (Codex review RC3-02).
	if err := fsutil.WriteAtomic(st.Path, data, st.Replace); err != nil {
		return apperr.Wrap(apperr.StateWriteFailed, err, "writing settings.json")
	}
	return nil
}

// String describes the settings for diagnostics, without the folder path,
// which is personal.
func (s Settings) String() string {
	return fmt.Sprintf("schema=%d lang=%s theme=%s quality=%s active=%d customFolder=%v components=%d",
		s.SchemaVersion, s.Language, s.Theme, s.Quality, s.MaxActive, s.Folder != "", len(s.Components))
}
