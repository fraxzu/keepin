// Package jobs runs Keepin's download jobs (PRD 8.1): the order they came
// in, a limit of transfers at once, lookups for links pasted in bulk,
// progress with speed and time left, cancellation and retries. One mutex
// owns every change of state, and listeners get copies, throttled to four
// a second while only bytes move and at once when a state changes.
//
// It is part of the shared core and knows no UI: the Windows UI and a
// later Android UI read the same snapshots. With a Store, the unfinished
// jobs and their resume points are kept in queue.json between runs, and
// put back with Restore (PRD 4.4, 8.2, 10.1).
package jobs

import (
	"context"
	"errors"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// Engine is what the manager needs of the download engine.
type Engine interface {
	Lookup(ctx context.Context, text string) (*engine.Lookup, error)
	Run(ctx context.Context, job engine.Job, progress func(engine.Progress)) (*engine.Result, error)
}

// State is a job's step, as the user sees it.
type State string

const (
	Waiting     State = "waiting"  // accepted, waiting for its turn
	Looking     State = "looking"  // reading the link's media
	WaitingTool State = "tool"     // waits for a component (Job.Tool)
	NeedsAction State = "action"   // a choice is the user's
	Downloading State = "download" // bytes moving
	Muxing      State = "mux"
	Converting  State = "convert" // FFmpeg's MP3 conversion
	Verifying   State = "verify"
	Finalizing  State = "finalize"
	// Paused waits for Resume: paused by the user, or put back after
	// Keepin closed (Job.Interrupted). What it saved stays.
	Paused State = "paused"
	// WaitingNetwork waits for the connection to come back, trying again
	// by itself at Job.RetryAt; what it saved stays (PRD 4.4).
	WaitingNetwork State = "network"
	Done           State = "done"
	Failed         State = "failed"
	Canceled       State = "canceled"
)

// Finished reports a final state.
func (s State) Finished() bool { return s == Done || s == Failed || s == Canceled }

// Busy reports a state whose work runs now.
func (s State) Busy() bool {
	switch s {
	case Looking, Downloading, Muxing, Converting, Verifying, Finalizing:
		return true
	}
	return false
}

// Attention reports a state that waits on the user.
func (s State) Attention() bool { return s == WaitingTool || s == NeedsAction || s == Failed }

// CanPause reports a job that pausing stops without losing what it saved.
// A yt-dlp transfer would start over (PRD 8.2.4).
func (j Job) CanPause() bool {
	switch j.State {
	case Downloading:
		for _, st := range j.Option.Streams {
			if st.Fetcher != "" {
				return false
			}
		}
		return j.Pausable
	case Waiting, Looking, WaitingNetwork, WaitingTool:
		return true
	}
	return false
}

// Job is a snapshot of one job, safe to keep and read anywhere.
type Job struct {
	ID int
	// Group is the bulk paste the job came from, 0 for a single link, and
	// Line its line number in that paste.
	Group, Line int
	Title       string
	// Author and Duration are what the platform said of the media, "" and
	// 0 when it did not or the job is from an older Keepin.
	Author   string
	Duration time.Duration
	Platform string
	PageURL  string
	MediaID  string
	OptionID string
	// Option describes the chosen format; Container is its extension's.
	Option    planner.Option
	HasOption bool
	Dir       string
	State     State
	// Done and Total are bytes; Total is 0 while unknown.
	Done, Total int64
	// Converted is the share done of an MP3 conversion while Converting,
	// from 0 to 1.
	Converted float64
	// Speed is bytes per second while downloading, 0 when not known.
	Speed float64
	// ETA is the time left, -1 when not known.
	ETA time.Duration
	// Err is the failure's code, ErrDetail its diagnostic, RetryAfter a
	// wait the platform asked for, in seconds.
	Err        apperr.Code
	Refusal    apperr.Refusal
	ErrDetail  string
	RetryAfter int
	// Path and Size describe the finished file.
	Path string
	Size int64
	// Attempt counts the runs, from 1.
	Attempt int
	// Duplicate marks a link already in the queue, unfinished.
	Duplicate bool
	// Silent marks a job waiting in NeedsAction because its video's source
	// has no sound: it runs only once the user agrees to save it without
	// audio (AllowNoAudio), or is canceled (PRD 6.2).
	Silent bool
	// Options are the choices of a job whose preferred quality was not
	// offered, for the user to pick one.
	Options []planner.Option
	// Tool is the component a WaitingTool job waits for: "yt-dlp",
	// "ffmpeg" or "deno".
	Tool string
	// Key names the job's temporary folder, the same across runs.
	Key string
	// Pausable tells that Pause keeps what was saved: a transfer of
	// Keepin's own. yt-dlp's transfers (TikTok) start over (PRD 8.2.4).
	Pausable bool
	// Interrupted marks a job put back after Keepin closed while it was
	// unfinished; it waits for the user before using the network again.
	Interrupted bool
	// RetryAt is when a job waiting for the network tries again.
	RetryAt time.Time
}

// Fraction returns the share done, or -1 while the total is unknown.
func (j Job) Fraction() float64 {
	if j.Total <= 0 {
		return -1
	}
	return min(1, float64(j.Done)/float64(j.Total))
}

// Summary describes a bulk paste once queued.
type Summary struct {
	Group    int
	Queued   int
	Problems []link.Line
}

// ErrDuplicate is returned when the same choice is already queued and
// unfinished: one action makes one job (PRD 4.1).
var ErrDuplicate = errors.New("jobs: already queued")

func (j *Job) describe(m *platform.Media) {
	j.Title, j.Author, j.Duration = m.Title, m.Author, m.Duration
}

type entry struct {
	job  Job
	text string // the link, for a lookup
	pref planner.Preference
	// ask leaves the format to the user whatever pref says: the one chosen
	// before is no longer offered.
	ask    bool
	media  *platform.Media
	cancel context.CancelCauseFunc
	// cp is where the job's last run stopped; nil starts anew.
	cp *engine.Checkpoint
	// pausing and stopping tell a run being stopped to go on later: paused
	// by the user, or Keepin closing; canceling a run the user canceled,
	// whatever it ends with.
	pausing, stopping, canceling bool
	// again is a job resumed while its run was still being paused: it goes
	// on as soon as that run has stopped.
	again bool
	// netTries counts the waits for the network in a row; netTimer is the
	// next try.
	netTries int
	netTimer *time.Timer
	// gen tells this run's events from an older run's, after a retry.
	gen  int
	busy bool
	// quietOK is the option ID the user agreed to save without audio;
	// only that job, with that option, runs with AllowNoAudio.
	quietOK string
	lastAt  time.Time
	lastNow int64
	// still takes the speed off a transfer whose bytes stopped coming.
	still *time.Timer
	// began is when the last run started, by the wall clock.
	began time.Time
}

// finished reports a job whose verified file only has to move into place:
// its run needs nothing read or downloaded.
func (e *entry) finished() bool {
	return e.cp != nil && e.cp.Out != "" && e.job.HasOption && e.cp.OptionID == e.job.OptionID
}

// Manager runs jobs. Its methods are safe for concurrent use.
type Manager struct {
	eng        Engine
	mu         sync.Mutex
	entries    []*entry
	nextID     int
	nextGroup  int
	maxActive  int
	maxLookups int
	closed     bool
	wg         sync.WaitGroup

	listener   func([]Job)
	notifyMu   sync.Mutex
	lastNotify time.Time
	pending    bool
	// Every limits progress notifications (PRD 8.1: four a second).
	Every time.Duration
	// Still is how long a transfer may bring nothing before its speed and
	// time left, measured on earlier bytes, are no longer told.
	Still time.Duration
	// Now reads the clock; tests replace it.
	Now func() time.Time
	// Missing reports a component that is not ready to run ("yt-dlp",
	// "ffmpeg", "deno"); nil knows of none. A job that needs one waits for
	// it before the step that needs it, lookups included (PRD 7.1, 8.1),
	// and takes no transfer slot meanwhile.
	Missing func(tool string) bool
	// Required is the component every lookup and transfer waits for, on
	// every platform and for restored jobs too ("yt-dlp", PRD 4.3); ""
	// for none. The engine itself does not know it.
	Required string
	// Store keeps the unfinished jobs between runs; nil keeps them in
	// memory only.
	Store Store
	// OnDone is called once for each job that saved its file, outside the
	// lock: the history's entry (PRD 10.2).
	OnDone func(Job)
	// Found is called, outside the lock, when a job's media was read: by the
	// choice that made it, or by its own lookup. Its picture is kept then.
	Found func(Job, *platform.Media)
	// NetWaits are the waits before each new try of a job waiting for the
	// network, the last repeating.
	NetWaits []time.Duration

	saveOnce sync.Once
	saveCh   chan struct{}
	saveMu   sync.Mutex
	saved    bool // for good: every run ended and Shutdown saved the queue
	saveErr  error
}

// New returns a manager running at most maxActive transfers at once.
func New(eng Engine, maxActive int) *Manager {
	return &Manager{eng: eng, maxActive: clampActive(maxActive), maxLookups: 2, Every: 250 * time.Millisecond, Now: time.Now,
		Still:    5 * time.Second,
		NetWaits: []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}}
}

func clampActive(n int) int { return min(max(n, 1), 4) }

// OnChange sets the listener of the job list. It is called from any
// goroutine, never under the manager's lock.
func (m *Manager) OnChange(fn func([]Job)) {
	m.mu.Lock()
	m.listener = fn
	m.mu.Unlock()
}

// SetMaxActive changes the transfers at once; running jobs keep running.
func (m *Manager) SetMaxActive(n int) {
	m.mu.Lock()
	m.maxActive = clampActive(n)
	m.mu.Unlock()
	m.schedule()
}

// Snapshot returns the jobs, in the order they came in.
func (m *Manager) Snapshot() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *Manager) snapshotLocked() []Job {
	out := make([]Job, len(m.entries))
	for i, e := range m.entries {
		out[i] = e.job
		out[i].Options = append([]planner.Option(nil), e.job.Options...)
	}
	return out
}

// Running reports whether work is under way or waiting to run.
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		if e.busy || e.job.State == Waiting {
			return true
		}
	}
	return false
}

// AddChosen queues one download the user chose. The same choice already
// queued and unfinished returns that job with ErrDuplicate.
func (m *Manager) AddChosen(media *platform.Media, opt planner.Option, dir string) (Job, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Job{}, errors.New("jobs: closed")
	}
	for _, e := range m.entries {
		if !e.job.State.Finished() && e.job.MediaID == media.ID && e.job.OptionID == opt.ID && e.job.Dir == dir {
			j := e.job
			m.mu.Unlock()
			return j, ErrDuplicate
		}
	}
	e := m.newEntryLocked(0, 0)
	e.media = media
	e.text = media.PageURL // to read it again (a new start, a restart)
	e.job.describe(media)
	e.job.Platform = media.Platform
	e.job.PageURL = media.PageURL
	e.job.MediaID = media.ID
	e.job.OptionID = opt.ID
	e.job.Option = opt
	e.job.HasOption = true
	e.job.Dir = dir
	m.holdSilentLocked(e)
	if e.job.State == Waiting {
		m.waitToolLocked(e)
	}
	j := e.job
	m.foundLocked(e, media)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
	return j, nil
}

// foundLocked tells Found of a job's media, without holding up the queue.
func (m *Manager) foundLocked(e *entry, media *platform.Media) {
	if m.Found != nil {
		go m.Found(e.job, media)
	}
}

// AddLines queues every usable line of a bulk paste, in order, with the
// preference and folder of the moment (PRD 4.2). Lines of other platforms
// wait for their component; a link already queued and unfinished is
// marked Duplicate and waits for the user.
func (m *Manager) AddLines(lines []link.Line, pref planner.Preference, dir string) Summary {
	m.mu.Lock()
	m.nextGroup++
	sum := Summary{Group: m.nextGroup}
	for _, l := range lines {
		if !l.OK() {
			sum.Problems = append(sum.Problems, l)
			continue
		}
		dup := false
		for _, e := range m.entries {
			if !e.job.State.Finished() && e.job.PageURL == l.Link.URL {
				dup = true
				break
			}
		}
		e := m.newEntryLocked(sum.Group, l.No)
		e.text = l.Link.URL
		e.pref = pref
		e.job.PageURL = l.Link.URL
		e.job.Title = l.Link.URL
		e.job.Platform = string(l.Link.Platform)
		e.job.MediaID = l.Link.ID
		e.job.Dir = dir
		switch {
		case dup:
			e.job.State = NeedsAction
			e.job.Duplicate = true
		default:
			m.waitToolLocked(e)
		}
		sum.Queued++
	}
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
	return sum
}

func (m *Manager) newEntryLocked(group, line int) *entry {
	m.nextID++
	e := &entry{job: Job{ID: m.nextID, Key: engine.NewKey(), Group: group, Line: line, State: Waiting, ETA: -1, Attempt: 1}}
	m.entries = append(m.entries, e)
	return e
}

func (m *Manager) find(id int) *entry {
	for _, e := range m.entries {
		if e.job.ID == id {
			return e
		}
	}
	return nil
}

// Cancel stops a job. Its folder of temporary files goes with it; files
// already finished stay.
func (m *Manager) Cancel(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.job.State.Finished() {
		m.mu.Unlock()
		return
	}
	if e.busy && e.cancel != nil {
		e.pausing, e.canceling = false, true
		e.cancel(nil) // the run ends as Canceled, its files with it
		m.mu.Unlock()
		return
	}
	m.stopNetLocked(e)
	e.job.State = Canceled
	e.job.ETA, e.job.Speed = -1, 0
	m.discardLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// discardLocked removes what the job saved to go on with, and the empty
// name its finished file had claimed.
func (m *Manager) discardLocked(e *entry) {
	if e.cp != nil {
		engine.Release(e.job.Dir, *e.cp)
	}
	e.cp = nil
	engine.Discard(e.job.Dir, e.job.Key)
}

func (m *Manager) stopNetLocked(e *entry) {
	if e.netTimer != nil {
		e.netTimer.Stop()
		e.netTimer = nil
	}
	e.job.RetryAt = time.Time{}
}

// Pause stops a job to go on later: one waiting for its turn, the
// network or a component, one reading its link, or one transferring
// through Keepin's own transfer, whose saved bytes stay. Joining,
// converting and checking cannot be paused (PRD 8.1).
func (m *Manager) Pause(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil {
		m.mu.Unlock()
		return
	}
	switch {
	case e.busy && (e.job.State == Looking || e.job.State == Downloading && e.job.Pausable):
		e.pausing, e.again = true, false
		e.cancel(engine.ErrStopped)
		m.mu.Unlock()
		return
	case !e.busy && (e.job.State == Waiting || e.job.State == WaitingNetwork || e.job.State == WaitingTool):
		m.stopNetLocked(e)
		e.job.State, e.job.Err, e.job.Tool = Paused, "", ""
		e.job.Speed, e.job.ETA = 0, -1
	default:
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// Resume goes on with a paused job, tries a job waiting for the network
// now, or tries again in the same folder after its disk was full, from
// what it saved where that still holds.
func (m *Manager) Resume(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e != nil && e.busy && e.pausing {
		e.again = true
		m.mu.Unlock()
		return
	}
	full := e != nil && e.job.State == NeedsAction && e.job.Err == apperr.DiskFull
	if e == nil || e.busy || (e.job.State != Paused && e.job.State != WaitingNetwork && !full) {
		m.mu.Unlock()
		return
	}
	m.stopNetLocked(e)
	e.job.Interrupted = false
	e.job.Err, e.job.ErrDetail = "", ""
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// NetworkBack tries the jobs waiting for the network now: the device found
// a connection before their next try was due. A job that began less than the
// first wait ago keeps its time: a connection that comes and goes does not
// make it ask faster.
func (m *Manager) NetworkBack() {
	m.mu.Lock()
	n := 0
	for _, e := range m.entries {
		if e.job.State != WaitingNetwork || e.busy ||
			len(m.NetWaits) > 0 && m.Now().Round(0).Sub(e.began) < m.NetWaits[0] {
			continue
		}
		m.stopNetLocked(e)
		e.job.Err, e.job.ErrDetail = "", ""
		m.resumeLocked(e)
		n++
	}
	m.mu.Unlock()
	if n > 0 {
		m.notify(true)
		m.schedule()
	}
}

// ResumeAll goes on with every job put back after Keepin closed
// (Lanjutkan, PRD 4.4). Jobs the user paused stay paused.
func (m *Manager) ResumeAll() {
	for _, j := range m.Snapshot() {
		if j.State == Paused && j.Interrupted {
			m.Resume(j.ID)
		}
	}
}

// PauseAll pauses every job that can be, those waiting first, so that none
// of them starts in the place of one just paused. A job that would lose
// what it saved goes on.
func (m *Manager) PauseAll() {
	js := m.Snapshot()
	for _, busy := range []bool{false, true} {
		for _, j := range js {
			if j.CanPause() && j.State.Busy() == busy {
				m.Pause(j.ID)
			}
		}
	}
}

// ResumePaused goes on with every paused job, whoever paused it, and with
// those whose run is still being paused.
func (m *Manager) ResumePaused() {
	m.mu.Lock()
	var ids []int
	for _, e := range m.entries {
		if e.job.State == Paused || e.busy && e.pausing {
			ids = append(ids, e.job.ID)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Resume(id)
	}
}

// stoppedLocked leaves a job whose run was stopped to go on later paused,
// or has it go on when the user asked for that meanwhile.
func (m *Manager) stoppedLocked(e *entry) {
	again := e.again && !e.stopping
	e.job.State, e.job.Interrupted = Paused, e.stopping
	e.pausing, e.stopping, e.again = false, false, false
	if again {
		m.resumeLocked(e)
	}
}

// ClearFinished takes the jobs that are done or canceled off the queue. The
// saved files stay, and so does a failed job, which can be tried again.
func (m *Manager) ClearFinished() {
	for _, j := range m.Snapshot() {
		if j.State == Done || j.State == Canceled {
			m.Remove(j.ID)
		}
	}
}

// StartOver gives up what a job saved and downloads it anew: Unduh dari
// awal, after the source changed or its saved bytes could not be used
// (PRD 8.2.4).
func (m *Manager) StartOver(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.busy || e.job.State.Finished() && e.job.State != Failed {
		m.mu.Unlock()
		return
	}
	m.stopNetLocked(e)
	m.discardLocked(e)
	e.media = nil // read the link again: its streams may have changed
	e.gen++
	e.job.Attempt++
	e.job.Interrupted = false
	e.job.Err, e.job.ErrDetail, e.job.RetryAfter = "", "", 0
	e.job.Done, e.job.Total, e.job.Speed, e.job.ETA = 0, 0, 0, -1
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// ChangeDir moves a job that cannot write where it is (a full disk, a
// folder refused) to dir; what it saved in the old folder goes.
func (m *Manager) ChangeDir(id int, dir string) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.busy || dir == "" || e.job.State.Finished() && e.job.State != Failed {
		m.mu.Unlock()
		return
	}
	m.stopNetLocked(e)
	m.discardLocked(e)
	e.job.Dir = dir
	e.gen++
	e.job.Attempt++
	e.job.Interrupted = false
	e.job.Err, e.job.ErrDetail = "", ""
	e.job.Done, e.job.Total, e.job.Speed, e.job.ETA = 0, 0, 0, -1
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// CancelGroup cancels the unfinished jobs of a bulk paste and keeps those
// already saved (PRD 4.2).
func (m *Manager) CancelGroup(group int) {
	for _, j := range m.Snapshot() {
		if j.Group == group && group != 0 && !j.State.Finished() {
			m.Cancel(j.ID)
		}
	}
}

// Retry runs a failed or canceled job again, under the same ID with a new
// attempt number (PRD 8.1). A decision the job was still waiting on when
// it stopped (whether to download a link queued twice, which format, or
// whether to save a video without audio) is asked again before anything
// runs: Retry never makes it for the user (review P2-R1-01).
func (m *Manager) Retry(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.busy || (e.job.State != Failed && e.job.State != Canceled) {
		m.mu.Unlock()
		return
	}
	e.gen++
	e.job.Attempt++
	e.job.Err, e.job.ErrDetail, e.job.RetryAfter = "", "", 0
	e.job.Speed, e.job.ETA = 0, -1
	if e.cp == nil {
		e.job.Done, e.job.Total = 0, 0
	}
	e.job.Duplicate = m.duplicateLocked(e)
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// Confirm lets a job marked Duplicate download anyway. A choice it still
// needs is asked next.
func (m *Manager) Confirm(id int) {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.job.State != NeedsAction || !e.job.Duplicate {
		m.mu.Unlock()
		return
	}
	e.job.Duplicate = false
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
}

// resumeLocked puts a job that is not running back at its next step: the
// user's decision it still needs, in the order they are first asked, or
// else its turn. Consent to save without audio holds only for the option
// the user agreed to (quietOK); any other silent option is asked again.
func (m *Manager) resumeLocked(e *entry) {
	e.job.Refusal = 0
	e.job.Silent, e.job.Tool = false, ""
	switch {
	case e.job.Duplicate:
		e.job.State = NeedsAction
	case e.media != nil && !e.job.HasOption && len(e.job.Options) > 0:
		// The preferred quality was not offered and no format was picked.
		e.job.State = NeedsAction
		e.job.Err = apperr.NoFormat
	case e.media != nil && !e.job.HasOption:
		// Nothing to pick from: read the link again.
		e.media = nil
		e.job.State = Waiting
	default:
		e.job.State = Waiting
		m.holdSilentLocked(e)
		if e.job.State == Waiting {
			m.waitToolLocked(e)
		}
	}
}

// waitToolLocked puts a job ready for its next step in WaitingTool when
// that step needs a component that is missing: yt-dlp to read a link of a
// platform other than YouTube, or the chosen option's (FFmpeg for MP3).
func (m *Manager) waitToolLocked(e *entry) {
	if m.Missing == nil {
		return
	}
	need := ""
	switch {
	case m.Required != "" && m.Missing(m.Required):
		need = m.Required
	case e.finished():
	case e.media == nil && e.job.Platform != "" && e.job.Platform != string(link.YouTube):
		need = "yt-dlp"
	case e.job.HasOption && e.job.Option.Tool != "":
		need = e.job.Option.Tool
	}
	if need != "" && m.Missing(need) {
		e.job.State, e.job.Err, e.job.Tool = WaitingTool, apperr.ToolRequired, need
	}
}

// ToolReady resumes the jobs waiting for the component, each at the step
// it stopped before (PRD 9.2.6). A canceled or failed install calls
// nothing: the jobs keep waiting, and nothing restarts by itself.
func (m *Manager) ToolReady(tool string) {
	m.mu.Lock()
	n := 0
	for _, e := range m.entries {
		if e.job.State == WaitingTool && e.job.Tool == tool && !e.busy {
			e.job.Err, e.job.ErrDetail = "", ""
			m.resumeLocked(e)
			n++
		}
	}
	m.mu.Unlock()
	if n > 0 {
		m.notify(true)
		m.schedule()
	}
}

// duplicateLocked reports whether another unfinished job already does what
// e would, by the rules jobs are first queued with: the same choice in the
// same folder for a single link (AddChosen), the same link for a pasted one
// (AddLines). A job itself held as Duplicate does not count.
func (m *Manager) duplicateLocked(e *entry) bool {
	for _, o := range m.entries {
		if o == e || o.job.State.Finished() || (o.job.Duplicate && o.job.State == NeedsAction) {
			continue
		}
		if e.job.Group == 0 {
			if o.job.MediaID == e.job.MediaID && o.job.OptionID == e.job.OptionID && o.job.Dir == e.job.Dir {
				return true
			}
		} else if o.job.PageURL == e.job.PageURL {
			return true
		}
	}
	return false
}

// holdSilentLocked keeps a video without sound from starting until the
// user agrees to it: it waits in NeedsAction, marked Silent.
func (m *Manager) holdSilentLocked(e *entry) {
	if e.job.Option.NoAudio && e.quietOK != e.job.OptionID {
		e.job.State = NeedsAction
		e.job.Silent = true
	}
}

// AllowNoAudio is the user's consent to save a Silent job's video without
// audio. It applies to that job and its option only; the engine still
// refuses any other silent video.
func (m *Manager) AllowNoAudio(id int) error {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.job.State != NeedsAction || !e.job.Silent {
		m.mu.Unlock()
		return apperr.New(apperr.NoFormat, "job %d waits for no consent", id)
	}
	e.quietOK = e.job.OptionID
	e.job.Silent = false
	e.job.State = Waiting
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
	return nil
}

// Choose sets the option of a job waiting for the user to pick one.
func (m *Manager) Choose(id int, optionID string) error {
	m.mu.Lock()
	e := m.find(id)
	if e == nil || e.job.State != NeedsAction || e.media == nil || e.job.Duplicate {
		m.mu.Unlock()
		return apperr.New(apperr.NoFormat, "job %d waits for no choice", id)
	}
	opt, ok := planner.Find(e.job.Options, optionID)
	if !ok {
		m.mu.Unlock()
		return apperr.New(apperr.NoFormat, "option %q is not offered", optionID)
	}
	e.job.Option, e.job.HasOption, e.job.OptionID, e.ask = opt, true, opt.ID, false
	e.job.Options = nil
	e.job.Err = ""
	if e.cp != nil && e.cp.OptionID != opt.ID {
		m.discardLocked(e) // saved for another format
	}
	m.resumeLocked(e)
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
	return nil
}

// Remove takes a finished job, or one waiting on the user, off the list.
func (m *Manager) Remove(id int) {
	m.mu.Lock()
	for i, e := range m.entries {
		if e.job.ID == id && !e.busy && (e.job.State.Finished() || e.job.State.Attention() || e.job.State == Paused || e.job.State == WaitingNetwork) {
			m.stopNetLocked(e)
			if e.job.State != Done {
				m.discardLocked(e) // Hapus dari antrean: its temporary files go
			}
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	m.notify(true)
}

// Shutdown cancels every job and waits, at most until ctx ends, for their
// work to stop.
// Shutdown stops every job to go on at the next start: running ones keep
// what they saved, and the queue is written last. It waits at most until
// ctx ends for the work to stop (PRD 4.4).
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	for _, e := range m.entries {
		m.stopNetLocked(e)
		if e.busy && e.cancel != nil {
			e.stopping = true
			e.cancel(engine.ErrStopped)
		}
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	m.saveHeld()
	m.saved = err == nil
	return err
}

// schedule starts lookups and transfers while there is room, in the order
// the jobs came in.
func (m *Manager) schedule() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	lookups, transfers := 0, 0
	for _, e := range m.entries {
		if !e.busy {
			continue
		}
		if e.job.State == Looking {
			lookups++
		} else {
			transfers++
		}
	}
	// Nothing starts while the required component is not ready: what was
	// waiting waits for it, and goes on once when it is (PRD 4.3).
	gated := m.Required != "" && m.Missing != nil && m.Missing(m.Required)
	for _, e := range m.entries {
		if e.busy || e.job.State != Waiting {
			continue
		}
		if gated {
			e.job.State, e.job.Err, e.job.Tool = WaitingTool, apperr.ToolRequired, m.Required
			continue
		}
		if e.media == nil && !e.finished() {
			if lookups < m.maxLookups {
				lookups++
				m.startLocked(e, true)
			}
			continue
		}
		if transfers < m.maxActive {
			transfers++
			m.startLocked(e, false)
		}
	}
	m.mu.Unlock()
	m.notify(true)
}

func (m *Manager) startLocked(e *entry, lookup bool) {
	ctx, cancel := context.WithCancelCause(context.Background())
	e.cancel = cancel
	e.busy = true
	e.began = m.Now().Round(0)
	e.gen++
	gen := e.gen
	if lookup {
		e.job.State = Looking
	} else {
		e.job.State = Downloading
		e.job.Pausable = pausable(e.job.Option)
		e.lastAt, e.lastNow = time.Time{}, 0
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel(nil)
		if lookup {
			m.lookup(ctx, e, gen)
		} else {
			m.run(ctx, e, gen)
		}
		m.schedule()
	}()
}

func (m *Manager) lookup(ctx context.Context, e *entry, gen int) {
	m.mu.Lock()
	text := e.text
	if text == "" {
		text = e.job.PageURL
	}
	m.mu.Unlock()
	lk, err := m.eng.Lookup(ctx, text)
	m.mu.Lock()
	defer func() { m.mu.Unlock(); m.notify(true) }()
	if e.gen != gen {
		return
	}
	e.busy, e.cancel = false, nil
	if err != nil {
		m.failLocked(e, err, false)
		return
	}
	e.netTries = 0
	if e.canceling || e.pausing || e.stopping {
		// The answer came after the user paused or canceled: nothing
		// starts, and the link is read again when the job goes on, for
		// URLs of the moment (second review of Phase 4).
		e.job.describe(lk.Media)
		if e.canceling {
			e.job.State = Canceled
			m.discardLocked(e)
			e.canceling, e.pausing, e.stopping = false, false, false
			return
		}
		m.stoppedLocked(e)
		return
	}
	e.job.describe(lk.Media)
	m.foundLocked(e, lk.Media)
	m.offeredLocked(e, lk.Media, lk.Options)
}

// offeredLocked goes on with a job whose media was read, in the format
// chosen or preferred.
func (m *Manager) offeredLocked(e *entry, media *platform.Media, options []planner.Option) {
	e.media = media
	if e.job.HasOption {
		// Read again to go on: the format chosen before, if still offered.
		// Bytes saved from another kind of stream do not carry over; the
		// engine asks before it lets go of them.
		if opt, ok := planner.FindAgain(options, e.job.OptionID); ok {
			e.job.Option, e.job.OptionID = opt, opt.ID
			m.resumeLocked(e)
			return
		}
		e.job.HasOption, e.ask = false, true
	}
	if e.ask {
		e.job.State, e.job.Err, e.job.Options = NeedsAction, apperr.NoFormat, options
		return
	}
	opt, cerr := planner.Choose(options, e.pref)
	if cerr != nil {
		// The preferred quality is not offered: the user picks (PRD 6.2).
		e.job.State = NeedsAction
		e.job.Err = apperr.NoFormat
		e.job.Options = options
		return
	}
	e.job.Option, e.job.HasOption, e.job.OptionID = opt, true, opt.ID
	m.resumeLocked(e)
}

func (m *Manager) run(ctx context.Context, e *entry, gen int) {
	m.mu.Lock()
	job := engine.Job{Media: e.media, Option: e.job.Option, Dir: e.job.Dir, Key: e.job.Key, Resume: e.cp,
		AllowNoAudio: e.job.Option.NoAudio && e.quietOK == e.job.OptionID,
		Saved:        func(cp engine.Checkpoint) { m.checkpoint(e, gen, cp) },
		Renewed:      func(media *platform.Media) { m.renewed(e, gen, media) }}
	if job.Media == nil { // finished in an earlier run: only named now
		job.Media = &platform.Media{Platform: e.job.Platform, ID: e.job.MediaID, Title: e.job.Title, PageURL: e.job.PageURL}
	}
	m.mu.Unlock()
	res, err := m.eng.Run(ctx, job, func(p engine.Progress) { m.progress(e, gen, p) })
	var finished *Job
	m.mu.Lock()
	defer func() {
		m.mu.Unlock()
		// The history has the entry before anyone hears the job is done,
		// so a view reading it then finds it (review of Phase 4).
		if finished != nil && m.OnDone != nil {
			m.OnDone(*finished)
		}
		m.notify(true)
	}()
	if e.gen != gen {
		return
	}
	e.busy, e.cancel = false, nil
	e.job.Speed, e.job.ETA = 0, -1
	var other *engine.Rerouted
	if errors.As(err, &other) && !e.canceling && !e.pausing && !e.stopping {
		m.offeredLocked(e, other.Media, planner.Options(other.Media))
		return
	}
	if err != nil {
		m.failLocked(e, err, true)
		return
	}
	e.cp, e.netTries = nil, 0
	e.canceling, e.pausing, e.stopping = false, false, false // saved: done whatever was asked late
	e.job.State = Done
	e.job.Path, e.job.Size = res.Path, res.Size
	e.job.Done = res.Downloaded
	if e.job.Total == 0 {
		e.job.Total = res.Downloaded
	}
	j := e.job
	finished = &j
}

// renewed keeps the URLs a run had to ask for, so that the job's next run
// does not ask again. Only URLs of the same streams are taken over.
func (m *Manager) renewed(e *entry, gen int, fresh *platform.Media) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.gen != gen || e.media == nil {
		return
	}
	media := *e.media // the running job and snapshots read the old ones
	media.Streams = append([]platform.Stream(nil), e.media.Streams...)
	media.FetchedAt, media.Expires = fresh.FetchedAt, fresh.Expires
	opt := e.job.Option
	opt.Streams = append([]platform.Stream(nil), opt.Streams...)
	for _, streams := range [][]platform.Stream{media.Streams, opt.Streams} {
		for i := range streams {
			s := &streams[i]
			for _, f := range fresh.Streams {
				if f.ID == s.ID && f.AudioTrack == s.AudioTrack && f.Identity == s.Identity && f.Size == s.Size {
					s.URL, s.Header, s.DialNetwork = f.URL, f.Header, f.DialNetwork
				}
			}
		}
	}
	e.media, e.job.Option = &media, opt
}

// checkpoint keeps a run's new resume point, for queue.json.
func (m *Manager) checkpoint(e *entry, gen int, cp engine.Checkpoint) {
	m.mu.Lock()
	if e.gen != gen {
		m.mu.Unlock()
		return
	}
	named := cp.Final != "" && (e.cp == nil || e.cp.Final != cp.Final)
	if stored(&cp) > stored(e.cp) {
		e.netTries = 0 // bytes moved: the connection is back
	}
	e.cp = &cp
	m.mu.Unlock()
	if named {
		// The name claimed for the result is on disk before the result
		// moves into it: a stop in between is settled without a second copy
		// (PRD 10.2, U16).
		m.saveNow()
		return
	}
	m.dirty()
}

// failLocked takes in a failure of a run, or of a lookup, which touches no
// saved bytes: they stay for the next try.
func (m *Manager) failLocked(e *entry, err error, ran bool) {
	code := apperr.CodeOf(err)
	defer func() {
		// What shows as kept is what is confirmed on disk: a range under
		// way when the run stopped is not kept (PRD 4.4).
		if e.cp != nil && !e.job.State.Finished() {
			e.job.Done = stored(e.cp)
		}
	}()
	if e.canceling {
		// Canceled by the user, however the run ended: its files go, even
		// when a pause before kept them (review of Phase 4).
		e.canceling, e.pausing, e.stopping = false, false, false
		e.job.State = Canceled
		m.discardLocked(e)
		return
	}
	if e.pausing || e.stopping {
		// Stopped to go on later; what it saved stays.
		m.stoppedLocked(e)
		return
	}
	if code == apperr.Canceled {
		e.job.State = Canceled
		e.cp = nil // the run removed its files
		return
	}
	switch code {
	case apperr.Offline:
		// Cut off: wait for the connection and try again by itself, from
		// what was saved (PRD 4.4, 8.2).
		e.job.State, e.job.Err, e.job.ErrDetail = WaitingNetwork, code, err.Error()
		m.waitNetLocked(e)
		return
	case apperr.DiskFull, apperr.RestartNeeded:
		// The user decides: another folder, or a new start. What was
		// saved stays until then (PRD 8.2.4, 10.2).
		e.job.State, e.job.Err, e.job.ErrDetail = NeedsAction, code, err.Error()
		return
	case apperr.RateLimited, apperr.ServiceDown:
		// Kept to go on once the wait is over.
	case apperr.SourceRefused:
		// A fresh lookup after a restart can be refused before Run even
		// sees the saved tracks. Keep the checkpoint for a manual retry.
		e.job.Refusal = apperr.RefusalOf(err)
		e.job.Done = stored(e.cp)
	case apperr.FolderDenied:
		// The drive or folder may be back when the user tries again.
		e.job.Done = stored(e.cp)
	default:
		if ran {
			e.cp = nil // the run removed its files
		} else if e.cp != nil {
			e.job.Done = stored(e.cp)
		}
	}
	if code == apperr.ToolRequired {
		// The component went missing (removed, or found broken): the job
		// waits for it rather than failing.
		e.job.State, e.job.Err, e.job.Tool = WaitingTool, code, apperr.ToolOf(err)
		e.job.ErrDetail = err.Error()
		return
	}
	e.job.State = Failed
	e.job.Err = code
	e.job.ErrDetail = err.Error()
	var ae *apperr.Error
	if errors.As(err, &ae) {
		e.job.RetryAfter = ae.RetryAfter
	}
}

var stageStates = map[engine.Stage]State{
	engine.StageDownloading: Downloading,
	engine.StageMuxing:      Muxing,
	engine.StageConverting:  Converting,
	engine.StageVerifying:   Verifying,
	engine.StageFinalizing:  Finalizing,
}

// progress takes in an engine event, updating speed and time left with a
// smoothed rate over at least half a second.
func (m *Manager) progress(e *entry, gen int, p engine.Progress) {
	m.mu.Lock()
	if e.gen != gen {
		m.mu.Unlock()
		return
	}
	st := stageStates[p.Stage]
	changed := st != e.job.State
	e.job.State = st
	e.job.Pausable = st == Downloading && pausable(e.job.Option)
	now := m.Now()
	if st == Downloading {
		if e.still == nil {
			e.still = time.AfterFunc(m.Still, func() { m.stoodStill(e) })
		} else if p.Done != e.job.Done {
			e.still.Reset(m.Still)
		}
		e.job.Done, e.job.Total = p.Done, p.Total
		switch {
		case e.lastAt.IsZero():
			e.lastAt, e.lastNow = now, p.Done
		case now.Sub(e.lastAt) >= 500*time.Millisecond:
			rate := float64(p.Done-e.lastNow) / now.Sub(e.lastAt).Seconds()
			if e.job.Speed == 0 {
				e.job.Speed = rate
			} else {
				e.job.Speed = 0.7*e.job.Speed + 0.3*rate
			}
			e.lastAt, e.lastNow = now, p.Done
		}
		e.job.ETA = -1
		if p.Total > 0 && e.job.Speed > 0 {
			e.job.ETA = time.Duration(float64(p.Total-p.Done) / e.job.Speed * float64(time.Second))
		}
	} else {
		e.job.Speed, e.job.ETA = 0, -1
	}
	e.job.Converted = 0
	if st == Converting && p.Total > 0 {
		e.job.Converted = min(1, float64(p.Done)/float64(p.Total))
	}
	m.mu.Unlock()
	m.notify(changed)
}

// stoodStill forgets a transfer's speed; the next bytes begin it anew.
func (m *Manager) stoodStill(e *entry) {
	m.mu.Lock()
	if e.job.State != Downloading || e.job.Speed == 0 {
		m.mu.Unlock()
		return
	}
	e.job.Speed, e.job.ETA = 0, -1
	e.lastAt = time.Time{}
	m.mu.Unlock()
	m.emit(true)
}

// notify sends a snapshot to the listener: at once for a change of
// state, and at most every Every while only bytes move, the last change
// always delivered.
func (m *Manager) notify(immediate bool) {
	m.dirty()
	m.emit(immediate)
}

// waitNetLocked schedules a job waiting for the network to try again.
func (m *Manager) waitNetLocked(e *entry) {
	waits := m.NetWaits
	if len(waits) == 0 {
		return
	}
	wait := waits[min(e.netTries, len(waits)-1)]
	e.netTries++
	e.job.RetryAt = m.Now().Add(wait)
	gen := e.gen
	e.netTimer = time.AfterFunc(wait, func() {
		m.mu.Lock()
		if e.gen != gen || e.busy || e.job.State != WaitingNetwork || m.closed {
			m.mu.Unlock()
			return
		}
		e.netTimer = nil
		e.job.RetryAt = time.Time{}
		m.resumeLocked(e)
		m.mu.Unlock()
		m.notify(true)
		m.schedule()
	})
}

// emit sends a snapshot to the listener; see notify.
func (m *Manager) emit(immediate bool) {
	m.mu.Lock()
	fn := m.listener
	m.mu.Unlock()
	if fn == nil {
		return
	}
	m.notifyMu.Lock()
	now := m.Now()
	if !immediate && now.Sub(m.lastNotify) < m.Every {
		if !m.pending {
			m.pending = true
			wait := m.Every - now.Sub(m.lastNotify)
			time.AfterFunc(wait, func() {
				m.notifyMu.Lock()
				m.pending = false
				m.notifyMu.Unlock()
				m.emit(true)
			})
		}
		m.notifyMu.Unlock()
		return
	}
	m.lastNotify = now
	// Delivered under notifyMu, so listeners see snapshots in the order
	// they were taken; the listener must not block (the UI posts).
	fn(m.Snapshot())
	m.notifyMu.Unlock()
}

// pausable reports an option whose transfer keeps what it saved when
// paused: Keepin's own, not yt-dlp's.
func pausable(opt planner.Option) bool {
	for _, st := range opt.Streams {
		if st.Fetcher != "" {
			return false
		}
	}
	return true
}

// stored counts the bytes a resume point holds on disk.
func stored(cp *engine.Checkpoint) int64 {
	if cp == nil {
		return 0
	}
	var n int64
	for _, t := range cp.Tracks {
		n += t.Stored
	}
	return n
}
