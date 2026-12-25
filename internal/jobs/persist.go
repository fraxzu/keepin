package jobs

import (
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// QueueSchema is the version of queue.json this Keepin writes.
const QueueSchema = 1

// Saved is queue.json: the unfinished jobs and their resume points
// (PRD 10.1). Finished jobs leave it: a saved one goes to the history, a
// canceled one with its temporary files.
type Saved struct {
	SchemaVersion int      `json:"schemaVersion"`
	NextID        int      `json:"nextId"`
	NextGroup     int      `json:"nextGroup"`
	Jobs          []Record `json:"jobs"`
}

// Record is one saved job: the public page link and what is needed to
// read it again and go on, never a media URL, header or diagnostic text
// (PRD 10.1, 10.3).
type Record struct {
	ID       int    `json:"id"`
	Key      string `json:"key"`
	Group    int    `json:"group,omitempty"`
	Line     int    `json:"line,omitempty"`
	Title    string `json:"title"`
	Author   string `json:"author,omitempty"`
	Seconds  int    `json:"seconds,omitempty"`
	Platform string `json:"platform"`
	PageURL  string `json:"pageUrl"`
	MediaID  string `json:"mediaId,omitempty"`
	// Pref is the quality preference a pasted link was queued with.
	Pref string `json:"pref,omitempty"`
	// Ask leaves the format to the user: the one chosen before is no longer
	// offered.
	Ask bool `json:"ask,omitempty"`
	// Option is the chosen format, its streams without URLs or headers.
	Option    *planner.Option `json:"option,omitempty"`
	Dir       string          `json:"dir"`
	State     State           `json:"state"`
	Attempt   int             `json:"attempt"`
	Err       apperr.Code     `json:"err,omitempty"`
	Refusal   apperr.Refusal  `json:"refusal,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
	// Interrupted marks a job that stopped because Keepin closed, not
	// because the user paused it.
	Interrupted bool               `json:"interrupted,omitempty"`
	QuietOK     string             `json:"quietOk,omitempty"`
	Done        int64              `json:"done,omitempty"`
	Total       int64              `json:"total,omitempty"`
	Resume      *engine.Checkpoint `json:"resume,omitempty"`
}

// Store keeps the queue between runs.
type Store interface {
	Save(Saved) error
}

// FileStore keeps the queue in queue.json, written atomically and never
// over a newer Keepin's file (PRD 10.2).
type FileStore struct{ f fsutil.StateFile }

// NewFileStore returns the store of path, replacing files with replace
// (os.Rename when nil).
func NewFileStore(path string, replace func(src, dst string) error) *FileStore {
	return &FileStore{f: fsutil.StateFile{Path: path, Schema: QueueSchema, Replace: replace}}
}

// Load reads the saved queue. A missing file is an empty queue; a newer
// one returns fsutil.ErrNewerFile and is never written; a damaged one
// returns fsutil.ErrDamagedFile and is kept as queue.json.damaged by the
// first save.
func (s *FileStore) Load() (Saved, error) {
	var q Saved
	err := s.f.Load(&q)
	if err != nil {
		return Saved{}, err
	}
	return q, nil
}

// Save writes the queue.
func (s *FileStore) Save(q Saved) error { return s.f.Save(q) }

// Settler settles a job cut off while finalizing; the engine is one.
type Settler interface {
	Settle(dir, key string, cp engine.Checkpoint) (*engine.Result, error)
}

// recordLocked describes e for queue.json, or false for a job that is not
// kept there.
func (m *Manager) recordLocked(e *entry) (Record, bool) {
	j := e.job
	if j.State == Done || j.State == Canceled {
		return Record{}, false
	}
	r := Record{ID: j.ID, Key: j.Key, Group: j.Group, Line: j.Line, Title: j.Title, Author: j.Author,
		Seconds: int(j.Duration.Seconds()), Platform: j.Platform,
		PageURL: j.PageURL, MediaID: j.MediaID, Pref: string(e.pref), Ask: e.ask, Dir: j.Dir, State: j.State,
		Attempt: j.Attempt, Err: j.Err, Refusal: j.Refusal, Duplicate: j.Duplicate, QuietOK: e.quietOK, Done: j.Done, Total: j.Total,
		Interrupted: j.State != Paused || j.Interrupted}
	if j.HasOption {
		opt := stripped(j.Option)
		r.Option = &opt
	}
	if e.cp != nil {
		cp := *e.cp
		cp.Tracks = append([]engine.Track(nil), e.cp.Tracks...)
		r.Resume = &cp
	}
	return r, true
}

// stripped returns opt with its streams' URLs and headers removed: they
// are temporary and live in memory only (PRD 10.3).
func stripped(opt planner.Option) planner.Option {
	opt.Streams = append([]platform.Stream(nil), opt.Streams...)
	for i := range opt.Streams {
		opt.Streams[i].URL, opt.Streams[i].Header = "", nil
	}
	return opt
}

// savedLocked is the queue as queue.json holds it.
func (m *Manager) savedLocked() Saved {
	q := Saved{SchemaVersion: QueueSchema, NextID: m.nextID, NextGroup: m.nextGroup}
	for _, e := range m.entries {
		if r, ok := m.recordLocked(e); ok {
			q.Jobs = append(q.Jobs, r)
		}
	}
	return q
}

// Restore puts back the jobs of an earlier run, before any is added. They
// wait for the user (Resume, ResumeAll) before using the network again
// (PRD 4.4): each unfinished one is Paused and marked Interrupted, a
// failed one stays Failed, a link queued twice still asks. A job cut off
// while finalizing is settled now, without a second copy (PRD 10.2), and
// counted once in the history by OnDone.
func (m *Manager) Restore(q Saved) {
	var done []Job
	m.mu.Lock()
	m.nextID, m.nextGroup = max(m.nextID, q.NextID), max(m.nextGroup, q.NextGroup)
	for _, r := range q.Jobs {
		if r.ID <= 0 || engine.WorkDir(r.Dir, r.Key) == "" || m.find(r.ID) != nil {
			continue
		}
		m.nextID = max(m.nextID, r.ID)
		e := &entry{pref: planner.Preference(r.Pref), quietOK: r.QuietOK, text: r.PageURL, cp: r.Resume}
		// A single link is queued with its format: without one, or a
		// preference, an older Keepin was asking for another.
		e.ask = r.Ask || r.Option == nil && r.Pref == ""
		e.job = Job{ID: r.ID, Key: r.Key, Group: r.Group, Line: r.Line, Title: r.Title, Author: r.Author,
			Duration: time.Duration(r.Seconds) * time.Second, Platform: r.Platform,
			PageURL: r.PageURL, MediaID: r.MediaID, Dir: r.Dir, Attempt: max(r.Attempt, 1), ETA: -1,
			Done: r.Done, Total: r.Total, Duplicate: r.Duplicate}
		if r.Option != nil {
			e.job.Option, e.job.HasOption, e.job.OptionID = *r.Option, true, r.Option.ID
			if o := &e.job.Option; o.Width > 0 && o.Height > 0 {
				o.Class = platform.ClassOf(o.Width, o.Height) // an older Keepin's short side
			}
		}
		switch {
		case r.Resume != nil && r.Resume.Final != "":
			if s, ok := m.eng.(Settler); ok {
				res, err := s.Settle(r.Dir, r.Key, *r.Resume)
				if err == nil {
					e.cp = nil
					e.job.State, e.job.Path, e.job.Size = Done, res.Path, res.Size
					done = append(done, e.job)
					break
				}
				if apperr.Is(err, apperr.FolderDenied) {
					// Still there, its name released: Retry moves it.
					cp := *r.Resume
					cp.Final = ""
					e.cp = &cp
					e.job.State, e.job.Err = Failed, apperr.FolderDenied
					break
				}
			}
			e.cp = nil
			e.job.State, e.job.Err = NeedsAction, apperr.RestartNeeded
		case r.State == Failed:
			e.job.State, e.job.Err = Failed, r.Err
			if r.Err == apperr.SourceRefused {
				// Older versions could retain a progress counter but lose
				// the checkpoint. Never offer that counter as a resume point.
				e.job.Refusal, e.job.Done = r.Refusal, stored(e.cp)
			}
		case r.State == NeedsAction && r.Duplicate:
			e.job.State = NeedsAction
		case r.State == NeedsAction && (r.Err == apperr.RestartNeeded || r.Err == apperr.DiskFull):
			e.job.State, e.job.Err = NeedsAction, r.Err
		case r.State == Paused && !r.Interrupted:
			// Paused by the user: it stays so (PRD 4.4).
			e.job.State = Paused
		default:
			e.job.State, e.job.Interrupted = Paused, true
		}
		m.entries = append(m.entries, e)
	}
	m.mu.Unlock()
	for _, j := range done {
		if m.OnDone != nil {
			m.OnDone(j)
		}
	}
	m.notify(true)
}

// Pending counts the jobs put back by Restore that wait to go on.
func (m *Manager) Pending() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, e := range m.entries {
		if e.job.State == Paused && e.job.Interrupted {
			n++
		}
	}
	return n
}

// dirty asks the writer to save the queue soon. Saves are coalesced, at
// most one every saveEvery, the last change always written.
func (m *Manager) dirty() {
	if m.Store == nil {
		return
	}
	m.saveOnce.Do(func() {
		m.saveCh = make(chan struct{}, 1)
		go m.writer()
	})
	select {
	case m.saveCh <- struct{}{}:
	default:
	}
}

const saveEvery = 500 * time.Millisecond

func (m *Manager) writer() {
	for range m.saveCh {
		m.saveMu.Lock()
		if !m.saved { // else Shutdown wrote the last of it
			m.saveHeld()
		}
		m.saveMu.Unlock()
		time.Sleep(saveEvery)
	}
}

// saveNow writes the queue as it is now.
func (m *Manager) saveNow() {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	m.saveHeld()
}

// saveHeld is saveNow for a caller that holds saveMu.
func (m *Manager) saveHeld() {
	if m.Store == nil {
		return
	}
	m.mu.Lock()
	q := m.savedLocked()
	m.mu.Unlock()
	err := m.Store.Save(q)
	m.mu.Lock()
	changed := (err == nil) != (m.saveErr == nil) || (err != nil && err.Error() != m.saveErr.Error())
	m.saveErr = err
	m.mu.Unlock()
	if changed {
		m.emit(true) // a change of what the UI shows, not of the queue
	}
}

// SaveErr is why the queue could not be saved the last time, nil when it
// was.
func (m *Manager) SaveErr() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saveErr
}
