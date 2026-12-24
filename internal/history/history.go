// Package history keeps the downloads that finished, in history.json
// (PRD 5.5, 10.1): at most Limit entries, the newest first, one per job
// whatever happens on the way (PRD 10.2), cleared by entry or all at
// once. It holds no media: removing an entry or the whole history leaves
// every file where it is.
//
// It is part of the shared core; the host supplies the path and the
// operation that replaces a file in one step.
package history

import (
	"errors"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/fsutil"
)

// Schema is the version of history.json this Keepin writes.
const Schema = 1

// Limit is how many entries are kept (PRD 15: 500).
const Limit = 500

// Entry is one finished download.
type Entry struct {
	// Key is the job's key: an entry is added once per job.
	Key      string `json:"key"`
	Title    string `json:"title"`
	Platform string `json:"platform"`
	// Format is the result's description ("MP4 · 1080p", "MP3").
	Format string `json:"format"`
	// Ext is the result's extension, ".mp4".
	Ext  string    `json:"ext"`
	Size int64     `json:"size"`
	Path string    `json:"path"`
	At   time.Time `json:"at"`
	// Author and Seconds are the creator and length, when known. Newer
	// members of schema 1: an older Keepin ignores them.
	Author  string `json:"author,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
}

type file struct {
	SchemaVersion int     `json:"schemaVersion"`
	Entries       []Entry `json:"entries"`
}

// Store is history.json's single writer. Its methods are safe for
// concurrent use. A store without a path keeps entries in memory only.
type Store struct {
	f        fsutil.StateFile
	mu       sync.Mutex
	entries  []Entry
	loaded   bool
	listener func()
}

// OnChange sets the function called, outside the lock, after each change
// of the history: a view reads it again then, whatever told it a job
// finished (second review of Phase 4).
func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.listener = fn
	s.mu.Unlock()
}

func (s *Store) changed() {
	s.mu.Lock()
	fn := s.listener
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// New returns the store of path, replacing files with replace (os.Rename
// when nil).
func New(path string, replace func(src, dst string) error) *Store {
	return &Store{f: fsutil.StateFile{Path: path, Schema: Schema, Replace: replace}}
}

// Load reads the history. A missing file is an empty history; a newer or
// damaged one returns its error, with an empty history meanwhile: a newer
// one is never written, a damaged one is kept as history.json.damaged by
// the first change.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = true
	if s.f.Path == "" {
		return nil
	}
	var f file
	if err := s.f.Load(&f); err != nil {
		s.entries = nil
		return err
	}
	seen := map[string]bool{}
	s.entries = s.entries[:0]
	for _, e := range f.Entries {
		if e.Key == "" || seen[e.Key] {
			continue
		}
		seen[e.Key] = true
		s.entries = append(s.entries, e)
	}
	if len(s.entries) > Limit {
		s.entries = s.entries[:Limit]
	}
	return nil
}

// Entries returns the history, the newest first.
func (s *Store) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.entries...)
}

// Len returns the number of entries.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// Has reports whether the history holds an entry of key.
func (s *Store) Has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.Key == key {
			return true
		}
	}
	return false
}

// Add records a finished download once: a job already recorded changes
// nothing. The oldest entries beyond Limit go.
func (s *Store) Add(e Entry) error {
	if e.Key == "" {
		return errors.New("history: an entry needs its job's key")
	}
	didChange := false
	defer func() {
		if didChange {
			s.changed() // after the lock is let go
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, old := range s.entries {
		if old.Key == e.Key {
			return nil
		}
	}
	next := append([]Entry{e}, s.entries...)
	if len(next) > Limit {
		next = next[:Limit]
	}
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.entries = next
	didChange = true
	return nil
}

// Change edits the entry of key, if there is one, and saves it. Its key
// stays.
func (s *Store) Change(key string, edit func(*Entry)) error {
	didChange := false
	defer func() {
		if didChange {
			s.changed() // after the lock is let go
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].Key != key {
			continue
		}
		e := s.entries[i]
		edit(&e)
		e.Key = key
		if e == s.entries[i] {
			return nil
		}
		next := append([]Entry(nil), s.entries...)
		next[i] = e
		if err := s.saveLocked(next); err != nil {
			return err
		}
		s.entries = next
		didChange = true
		return nil
	}
	return nil
}

// Remove deletes the entry of key, never its file.
func (s *Store) Remove(key string) error {
	didChange := false
	defer func() {
		if didChange {
			s.changed() // after the lock is let go
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		if e.Key != key {
			next = append(next, e)
		}
	}
	if len(next) == len(s.entries) {
		return nil
	}
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.entries = next
	didChange = true
	return nil
}

// Clear deletes every entry, and the copy of a damaged history too
// (PRD 10.3); the media stay.
func (s *Store) Clear() error {
	didChange := false
	defer func() {
		if didChange {
			s.changed() // after the lock is let go
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.Path != "" {
		if err := s.f.Remove(); err != nil {
			return err
		}
	}
	s.entries = nil
	didChange = true
	return nil
}

func (s *Store) saveLocked(entries []Entry) error {
	if s.f.Path == "" {
		return nil
	}
	return s.f.Save(file{SchemaVersion: Schema, Entries: entries})
}

// Match reports whether an entry's title holds query, ignoring case, and
// it is of platform ("" for any). The creator's name counts as the title.
func (e Entry) Match(query, platform string) bool {
	if platform != "" && e.Platform != platform {
		return false
	}
	return query == "" || strings.Contains(strings.ToLower(e.Title+"\n"+e.Author), strings.ToLower(strings.TrimSpace(query)))
}
