// Package jobs runs Keepin's download jobs (PRD 8.1): the order they came
// in, a limit of transfers at once, lookups for links pasted in bulk,
// progress with speed and time left, cancellation and retries. One mutex
// owns every change of state, and listeners get copies, throttled to four
// a second while only bytes move and at once when a state changes.
//
// It is part of the shared core and knows no UI: the Windows UI and a
// later Android UI read the same snapshots. Jobs live in memory; keeping
// them across runs is Phase 4's.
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
	Done        State = "done"
	Failed      State = "failed"
	Canceled    State = "canceled"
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

// Job is a snapshot of one job, safe to keep and read anywhere.
type Job struct {
	ID int
	// Group is the bulk paste the job came from, 0 for a single link, and
	// Line its line number in that paste.
	Group, Line int
	Title       string
	Platform    string
	PageURL     string
	MediaID     string
	OptionID    string
	// Option describes the chosen format; Container is its extension's.
	Option    planner.Option
	HasOption bool
	Dir       string
	State     State
	// Done and Total are bytes; Total is 0 while unknown.
	Done, Total int64
	// Speed is bytes per second while downloading, 0 when not known.
	Speed float64
	// ETA is the time left, -1 when not known.
	ETA time.Duration
	// Err is the failure's code, ErrDetail its diagnostic, RetryAfter a
	// wait the platform asked for, in seconds.
	Err        apperr.Code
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

type entry struct {
	job    Job
	text   string // the link, for a lookup
	pref   planner.Preference
	media  *platform.Media
	cancel context.CancelFunc
	// gen tells this run's events from an older run's, after a retry.
	gen  int
	busy bool
	// quietOK is the option ID the user agreed to save without audio;
	// only that job, with that option, runs with AllowNoAudio.
	quietOK string
	lastAt  time.Time
	lastNow int64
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
	// Now reads the clock; tests replace it.
	Now func() time.Time
	// Missing reports a component that is not ready to run ("yt-dlp",
	// "ffmpeg", "deno"); nil knows of none. A job that needs one waits for
	// it before the step that needs it, lookups included (PRD 7.1, 8.1),
	// and takes no transfer slot meanwhile.
	Missing func(tool string) bool
}

// New returns a manager running at most maxActive transfers at once.
func New(eng Engine, maxActive int) *Manager {
	return &Manager{eng: eng, maxActive: clampActive(maxActive), maxLookups: 2, Every: 250 * time.Millisecond, Now: time.Now}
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
	e.job.Title = media.Title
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
	m.mu.Unlock()
	m.notify(true)
	m.schedule()
	return j, nil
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
	e := &entry{job: Job{ID: m.nextID, Group: group, Line: line, State: Waiting, ETA: -1, Attempt: 1}}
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
		e.cancel() // the run ends as Canceled
		m.mu.Unlock()
		return
	}
	e.job.State = Canceled
	e.job.ETA, e.job.Speed = -1, 0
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
	e.job.Done, e.job.Total, e.job.Speed, e.job.ETA = 0, 0, 0, -1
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
	e.job.Option, e.job.HasOption, e.job.OptionID = opt, true, opt.ID
	e.job.Options = nil
	e.job.Err = ""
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
		if e.job.ID == id && !e.busy && (e.job.State.Finished() || e.job.State.Attention()) {
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	m.notify(true)
}

// Shutdown cancels every job and waits, at most until ctx ends, for their
// work to stop.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	for _, e := range m.entries {
		if e.cancel != nil {
			e.cancel()
		}
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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
	for _, e := range m.entries {
		if e.busy || e.job.State != Waiting {
			continue
		}
		if e.media == nil {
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
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.busy = true
	e.gen++
	gen := e.gen
	if lookup {
		e.job.State = Looking
	} else {
		e.job.State = Downloading
		e.lastAt, e.lastNow = time.Time{}, 0
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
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
	text, pref := e.text, e.pref
	m.mu.Unlock()
	lk, err := m.eng.Lookup(ctx, text)
	m.mu.Lock()
	defer func() { m.mu.Unlock(); m.notify(true) }()
	if e.gen != gen {
		return
	}
	e.busy, e.cancel = false, nil
	if err != nil {
		m.failLocked(e, err)
		return
	}
	e.media = lk.Media
	e.job.Title = lk.Media.Title
	opt, cerr := planner.Choose(lk.Options, pref)
	if cerr != nil {
		// The preferred quality is not offered: the user picks (PRD 6.2).
		e.job.State = NeedsAction
		e.job.Err = apperr.NoFormat
		e.job.Options = lk.Options
		return
	}
	e.job.Option, e.job.HasOption, e.job.OptionID = opt, true, opt.ID
	m.resumeLocked(e)
}

func (m *Manager) run(ctx context.Context, e *entry, gen int) {
	m.mu.Lock()
	job := engine.Job{Media: e.media, Option: e.job.Option, Dir: e.job.Dir,
		AllowNoAudio: e.job.Option.NoAudio && e.quietOK == e.job.OptionID}
	m.mu.Unlock()
	res, err := m.eng.Run(ctx, job, func(p engine.Progress) { m.progress(e, gen, p) })
	m.mu.Lock()
	defer func() { m.mu.Unlock(); m.notify(true) }()
	if e.gen != gen {
		return
	}
	e.busy, e.cancel = false, nil
	e.job.Speed, e.job.ETA = 0, -1
	if err != nil {
		m.failLocked(e, err)
		return
	}
	e.job.State = Done
	e.job.Path, e.job.Size = res.Path, res.Size
	e.job.Done = res.Downloaded
	if e.job.Total == 0 {
		e.job.Total = res.Downloaded
	}
}

func (m *Manager) failLocked(e *entry, err error) {
	code := apperr.CodeOf(err)
	if code == apperr.Canceled {
		e.job.State = Canceled
		return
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
	now := m.Now()
	if st == Downloading {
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
	m.mu.Unlock()
	m.notify(changed)
}

// notify sends a snapshot to the listener: at once for a change of
// state, and at most every Every while only bytes move, the last change
// always delivered.
func (m *Manager) notify(immediate bool) {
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
				m.notify(true)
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
