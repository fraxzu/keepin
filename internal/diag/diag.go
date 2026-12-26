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

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/fsutil"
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

// Each field takes only its own vocabulary: a host name, a video ID, a
// token or a user name is no member of any, so none can be written
// (review of Phase 5 groundwork: a "plain word" let them through).
var (
	kinds     = set("start", "job", "component", "update")
	platforms = set("youtube", "tiktok", "instagram", "facebook", "x", "douyin", "bilibili", "bstation", "threads", "pinterest",
		"shopee", "rednote", "yt-dlp", "ffmpeg", "deno", "keepin")
	stages = set(
		// job states
		"waiting", "looking", "tool", "action", "download", "mux", "convert", "verify", "finalize", "paused", "network",
		"done", "failed", "canceled",
		// component phases
		"absent", "fetching", "checking", "ready", "broken",
		// update steps
		"check", "fetch", "apply")
	// Version is SemVer as builds stamp it, or a CI build's commit.
	version = regexp.MustCompile(`^(\d{1,4}\.\d{1,4}\.\d{1,4}(-[0-9A-Za-z]{1,16}(\.[0-9A-Za-z]{1,16}){0,3})?|ci-[0-9a-f]{12})$`)
)

func set(words ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words {
		m[w] = true
	}
	return m
}

// ErrField marks an event with a field outside its vocabulary: it is not
// written, so free text never reaches the log.
var ErrField = errors.New("diag: a field is outside its vocabulary")

func (e Event) valid() error {
	switch {
	case !kinds[e.Kind],
		e.Code != "" && !apperr.Known(apperr.Code(e.Code)),
		e.Platform != "" && !platforms[e.Platform],
		e.Stage != "" && !stages[e.Stage],
		e.Version != "" && !version.MatchString(e.Version):
		return ErrField
	}
	return nil
}

// Log writes events to Dir. Its methods are safe for concurrent use; a log
// without a Dir writes nothing.
type Log struct {
	Dir string
	// pruned is when entries past MaxAge were last removed from disk.
	pruned time.Time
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

// pruneLocked keeps no entry older than MaxAge on disk (PRD 10.3): a
// file wholly older goes, and the entries of one partly older are
// rewritten without them. It runs at the first entry and then at most
// hourly, so a log written every few days loses its old entries too.
func (l *Log) pruneLocked() {
	now := l.now()
	if !l.pruned.IsZero() && now.Sub(l.pruned) < time.Hour {
		return
	}
	if l.pruned.IsZero() {
		// Copies a rewrite left at a stop go when their content proves
		// them; a file merely named alike stays (Codex review RC3-02).
		fsutil.RemoveOwnTemps(l.Dir, current)
		fsutil.RemoveOwnTemps(l.Dir, previous)
	}
	l.pruned = now
	cutoff := now.Add(-MaxAge)
	for _, name := range []string{previous, current} {
		p := filepath.Join(l.Dir, name)
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.ModTime().Before(cutoff) {
			os.Remove(p)
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var kept []byte
		dropped := false
		for _, line := range strings.Split(string(raw), "\n") {
			if line == "" {
				continue
			}
			var e Event
			if json.Unmarshal([]byte(line), &e) != nil || e.valid() != nil || e.At.Before(cutoff) {
				dropped = true
				continue
			}
			kept = append(append(kept, line...), '\n')
		}
		if dropped {
			// A new copy, never a file already there, moved in one step.
			_ = fsutil.WriteAtomic(p, kept, nil)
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
