// Package diag keeps Keepin's local diagnostics in logs\ (PRD 10.1, 10.3):
// what failed, where and in which version, and nothing the user did not
// choose to share. Its entries hold only an error code, a platform, a stage
// and the version, as typed fields: no free text, so no URL, token,
// cookie, clipboard, title, personal path or raw tool output can be
// written. The files stay within 5 MB together and 7 days; nothing leaves
// the computer, and an export needs the user's action and shows its
// content first.
//
// It is part of the shared core: plain files through package os.
package diag

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MaxBytes is the most the log files take together; MaxAge the oldest an
// entry is kept (PRD 10.3: 5 MB or 7 days, whichever comes first).
const (
	MaxBytes = 5_000_000
	MaxAge   = 7 * 24 * time.Hour
)

const (
	current  = "keepin.log"
	previous = "keepin.1.log"
)

// Event is one diagnostic entry. Every field is a fixed vocabulary or a
// short machine word; Record refuses anything else.
type Event struct {
	At time.Time `json:"at"`
	// Kind is what happened: "start", "job", "component", "update".
	Kind string `json:"kind"`
	// Code is an apperr code ("offline", "restart_needed"), or "" for none.
	Code string `json:"code,omitempty"`
	// Platform is the link's platform ("youtube"), or a component's name.
	Platform string `json:"platform,omitempty"`
	// Stage is the step it happened in ("download", "mux", "install").
	Stage   string `json:"stage,omitempty"`
	Version string `json:"version,omitempty"`
}

// word is what a field may hold: a short lowercase machine word.
var word = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]{0,39}$`)

// ErrField marks an event with a field that is not a plain word: it is not
// written, so free text never reaches the log.
var ErrField = errors.New("diag: a field is not a plain word")

func (e Event) valid() error {
	if !word.MatchString(e.Kind) {
		return ErrField
	}
	for _, f := range []string{e.Code, e.Platform, e.Stage, e.Version} {
		if f != "" && !word.MatchString(strings.ToLower(f)) {
			return ErrField
		}
		if f != "" && strings.Contains(f, "..") {
			return ErrField
		}
	}
	return nil
}

// Log writes events to Dir. Its methods are safe for concurrent use; a log
// without a Dir writes nothing.
type Log struct {
	Dir string
	// Max is the most the files take together; 0 is MaxBytes.
	Max int64
	// Now reads the clock; tests replace it.
	Now func() time.Time
	mu  sync.Mutex
}

func (l *Log) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Record appends e, with its time set when zero. A field that is not a
// plain word refuses the whole event.
func (l *Log) Record(e Event) error {
	if l == nil || l.Dir == "" {
		return nil
	}
	if e.At.IsZero() {
		e.At = l.now()
	}
	e.At = e.At.UTC().Truncate(time.Second)
	if err := e.valid(); err != nil {
		return err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	l.pruneLocked()
	cur := filepath.Join(l.Dir, current)
	limit := l.Max
	if limit <= 0 {
		limit = MaxBytes
	}
	if st, err := os.Stat(cur); err == nil && st.Size()+int64(len(line))+1 > limit/2 {
		// Two halves: the older goes when the newer is full, so both stay
		// within MaxBytes together.
		if err := os.Rename(cur, filepath.Join(l.Dir, previous)); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(cur, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// pruneLocked removes a file whose newest entry is older than MaxAge.
func (l *Log) pruneLocked() {
	for _, name := range []string{previous, current} {
		p := filepath.Join(l.Dir, name)
		if st, err := os.Stat(p); err == nil && l.now().Sub(st.ModTime()) > MaxAge {
			os.Remove(p)
		}
	}
}

// Events returns the entries kept, the oldest first, those older than
// MaxAge left out: what an export would contain.
func (l *Log) Events() ([]Event, error) {
	if l == nil || l.Dir == "" {
		return nil, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Event
	cutoff := l.now().Add(-MaxAge)
	for _, name := range []string{previous, current} {
		f, err := os.Open(filepath.Join(l.Dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.valid() != nil || e.At.Before(cutoff) {
				continue // what is not a valid entry is never shown or exported
			}
			out = append(out, e)
		}
		f.Close()
	}
	return out, nil
}

// Export writes the entries Events returns, one JSON line each, to w's
// file at path: the user's copy for a report. It never includes anything
// Events would not show.
func (l *Log) Export(path string) error {
	events, err := l.Events()
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range events {
		line, _ := json.Marshal(e)
		b.Write(line)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// Clear removes the log files.
func (l *Log) Clear() error {
	if l == nil || l.Dir == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, name := range []string{previous, current} {
		if err := os.Remove(filepath.Join(l.Dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
