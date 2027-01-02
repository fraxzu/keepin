package ui

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/clip"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/netroute"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

// Looker reads a link's media and its thumbnail: the engine.
type Looker interface {
	Lookup(ctx context.Context, text string) (*engine.Lookup, error)
	Thumbnail(ctx context.Context, m *platform.Media) ([]byte, error)
}

// Jobs is the job manager the UI drives.
type Jobs interface {
	OnChange(fn func([]jobs.Job))
	Snapshot() []jobs.Job
	AddChosen(m *platform.Media, opt planner.Option, dir string) (jobs.Job, error)
	// AddPart is AddChosen for a part of the media, the zero Range all of it.
	AddPart(m *platform.Media, opt planner.Option, part clip.Range, dir string) (jobs.Job, error)
	AddLines(lines []link.Line, pref planner.Preference, dir string) jobs.Summary
	Cancel(id int)
	CancelGroup(group int)
	Retry(id int)
	Confirm(id int)
	Choose(id int, optionID string) error
	AllowNoAudio(id int) error
	Remove(id int)
	SetMaxActive(n int)
	Running() bool
	// Phase 4: pause and go on, a new start, another folder, and the
	// queue kept between runs (PRD 4.4, 8).
	Pause(id int)
	Resume(id int)
	ResumeAll()
	// PauseAll, ResumePaused and ClearFinished act on the whole queue.
	PauseAll()
	ResumePaused()
	ClearFinished()
	StartOver(id int)
	ChangeDir(id int, dir string)
	SaveErr() error
}

// History is the record of finished downloads (PRD 5.5): history.Store.
type History interface {
	Entries() []history.Entry
	Remove(key string) error
	Clear() error
	// OnChange sets what runs after each change, from any goroutine.
	OnChange(fn func())
}

// Components manages the optional components (PRD 9): the component
// manager.
type Components interface {
	All() []components.Status
	OnChange(fn func(components.Status))
	Install(name components.Name) error
	Later(name components.Name) error
	Cancel(name components.Name)
	Remove(name components.Name) error
	// Problem is why the component record could not be used as it is
	// (written by a newer Keepin, or damaged), nil when it could.
	Problem() error
}

// Deps are what the host gives the interface.
type Deps struct {
	// Components is nil where none are managed (tests of other parts).
	Components Components
	Looker     Looker
	Jobs       Jobs
	Settings   *settings.Store
	// Initial are the settings read at start, and LoadErr why they could
	// not be read, to show once.
	Initial settings.Settings
	LoadErr error
	// DefaultDir is the default destination (Downloads\Keepin).
	DefaultDir string
	// ChooseFolder shows the system's folder dialog; it blocks, from any
	// goroutine, and returns "" when canceled.
	ChooseFolder func(current string) (string, error)
	// ChoosePicture shows the system's dialog for a picture, as ChooseFolder
	// does; nil offers no picture of the user's own as the background.
	// Backdrop keeps that picture.
	ChoosePicture func() (string, error)
	Backdrop      BackdropPicture
	// Reveal selects a file in File Explorer.
	Reveal func(path string) error
	// Play opens a saved file in the user's player; nil offers no Putar.
	Play func(path string) error
	// Playback opens a saved file to play inside Keepin; nil offers only
	// Play. FullScreen has the window fill the screen, or not; Awake keeps
	// the screen on while a video plays. Either may be nil.
	Playback func(path string) (Playback, error)
	// ReadPicture reads a saved picture to show it large, off the window's
	// thread; nil shows none.
	ReadPicture func(path string) ([]byte, error)
	// Stream readies a video at its address, to watch before it is saved;
	// nil offers none. It may use the network and runs off the window's
	// thread, where open then starts it.
	Stream     func(ctx context.Context, address string) (open func() (Playback, error), err error)
	FullScreen func(on bool)
	Awake      func(on bool)
	// Working is told as the first job starts to work and as none does any
	// more, for the host to keep the computer awake meanwhile; nil is not told.
	Working func(on bool)
	// Pictures keeps the videos' pictures; nil shows none.
	Pictures Pictures
	// Notify shows a notification of the system with the picture of key,
	// if any; Focused reports whether Keepin's window is the one in use.
	// Progress shows how much of the running downloads is done on the
	// taskbar: active while any runs, share -1 while unknown. Each may be
	// nil.
	Notify   func(title, body, key string)
	Focused  func() bool
	Progress func(active bool, share float64)
	// Writable checks that a folder takes files.
	Writable func(dir string) error
	// Appearance gives the window's own parts, which the view does not
	// draw (the title bar, menus), the theme setting: system, light or dark.
	Appearance func(theme string)
	Version    string
	// History is nil where none is kept (tests of other parts); HistoryErr
	// is why it could not be read, to show.
	History    History
	HistoryErr error
	// QueueErr is why the saved queue could not be read, to show.
	QueueErr error
	// Exists reports whether a file is still where the history says; nil
	// takes every file as there.
	Exists func(path string) bool
	// Clock reads the time for the history's days; nil is time.Now.
	Clock func() time.Time
	// Diag keeps local diagnostics (PRD 10.3); nil keeps none. SaveFile
	// asks where to save a copy, from any goroutine; "" when canceled.
	Diag     Diag
	SaveFile func(name string) (string, error)
	// Updates is nil where none are checked (tests of other parts).
	Updates Updates
	// Restart closes Keepin to put the downloaded update in place and
	// starts it again; nil where updates are not applied.
	Restart func()
	// RolledBack names an update taken back at this start because it did
	// not start (PRD 9.4), to tell once: the failed version and the one
	// running again.
	RolledBack [2]string
	// NoOnboarding leaves out the first start's yt-dlp set-up (tests of
	// other parts).
	NoOnboarding bool
	// ComponentsErr is why no component manager could be made (no data
	// folder, components.json unreadable): yt-dlp cannot be set up, so
	// search and downloads stay held.
	ComponentsErr error
	// ApplyFailed is why the last update could not be put in place
	// ("write", "start", "other") and its version, to show in Settings.
	ApplyFailed [2]string
	// WhatsNew are the notes of the versions since the one that ran
	// before, newest first, shown once at this start; none after a new
	// install or the same version.
	WhatsNew []releasenotes.Release
	// OpenURL opens an HTTPS address in the browser (release notes); nil
	// offers no link.
	OpenURL func(url string) error
	// Network is the way out of every request; nil shows no choice of it.
	// NetworkChanged runs once the user chose another.
	Network        *netroute.Route
	NetworkChanged func()
	// Linux is Keepin for Linux: updates are told of, not downloaded, and
	// GStreamer plays the videos.
	Linux bool
}

// Updates checks for and downloads new versions: update.Checker.
type Updates interface {
	On() bool
	State() update.State
	Check(ctx context.Context) (*update.Artifact, error)
	Download(ctx context.Context, progress func(done, total int64)) (string, error)
	// DownloadDue reports that a download that did not finish may be tried
	// again by itself.
	DownloadDue() bool
}

// Diag is the local diagnostics log: diag.Log.
type Diag interface {
	Record(e diag.Event) error
	Events() ([]diag.Event, error)
	Export(path string) error
	Clear() error
}

// Screens.
const (
	scrDownload = "download"
	scrQueue    = "queue"
	scrHistory  = "history"
	scrSettings = "settings"
	// scrUpdates is Settings > Riwayat pembaruan.
	scrUpdates = "updates"
)

// Lookup states of the download screen.
const (
	lkIdle = iota
	lkLoading
	lkResult
	lkError
	lkBulk
	// lkTool: the link needs a component (need) before it can be read.
	lkTool
)

// failure is an error as the interface shows it.
type failure struct {
	Code       apperr.Code
	Detail     string
	RetryAfter int
	// Several is a line that holds more than one link.
	Several bool
}

func failureOf(err error) failure {
	f := failure{Code: apperr.CodeOf(err), Detail: err.Error()}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		f.RetryAfter = ae.RetryAfter
	}
	return f
}

// Model is the interface's state: signals of the main thread.
type Model struct {
	d   Deps
	ctx *ui.Context

	lang      *ui.Signal[i18n.Lang]
	theme     *ui.Signal[string]
	folder    *ui.Signal[string] // as saved; "" is the default
	quality   *ui.Signal[string]
	maxActive *ui.Signal[int]
	saveErr   *ui.Signal[string]
	loadErr   *ui.Signal[string]
	// unread is settings.json not read yet: the view shows the defaults.
	unread bool
	// network is Settings > Network as last shown, nil before.
	network *NetworkForm
	// saved are the settings the view last showed as saved.
	saved settings.Settings

	screen   *ui.Signal[string]
	input    *ui.Signal[string]
	state    *ui.Signal[int]
	result   *ui.Signal[*engine.Lookup]
	fail     *ui.Signal[failure]
	thumb    *ui.Signal[*ui.Bitmap]
	thumbErr *ui.Signal[bool]
	// photos are the pictures of a post found, nil for a video.
	photos *ui.Signal[*Photos]
	tab    *ui.Signal[int]
	// pick is the option ID chosen for the video on screen: the queue
	// preference applied to its own formats, "" when none fits (PRD 6.2,
	// v1.3). Choosing another never changes the preference.
	pick *ui.Signal[string]
	// lastPick keeps the last choice of each tab for the video on
	// screen, "" for none, so going back to a tab restores it.
	lastPick map[planner.Kind]string
	// part is the part of the video on screen to keep, off by default.
	part     *Part
	bulk     *ui.Signal[*jobs.Summary]
	jobs     *ui.Signal[[]jobs.Job]
	filter   *ui.Signal[int]
	askClose *ui.Signal[bool]
	// comps holds each component's status; need is the component the
	// lookup on screen waits for.
	comps   *ui.Signal[map[components.Name]components.Status]
	need    *ui.Signal[components.Name]
	toolErr *ui.Signal[string]
	// Phase 4: the history shown and its filters, whether it is kept, why
	// the queue or the history could not be saved, and whether the banner
	// of jobs put back after a restart was put aside.
	hist       *ui.Signal[[]history.Entry]
	histQuery  *ui.Signal[string]
	histPlat   *ui.Signal[string]
	histErr    *ui.Signal[string]
	askClear   *ui.Signal[bool]
	keepHist   *ui.Signal[bool]
	queueErr   *ui.Signal[string]
	rolledBack *ui.Signal[[2]string]
	// onboardOn is the set-up showing (decided at start).
	onboardOn   *ui.Signal[bool]
	pendingSeen *ui.Signal[bool]
	detail      *ui.Signal[int]
	// missing holds the history's files not found, checked off the
	// window's thread (a network drive may be slow); dirErr is a folder
	// chosen for a job that takes no files.
	missing *ui.Signal[map[string]bool]
	dirErr  *ui.Signal[string]
	// diagEvents are the diagnostics shown in Settings, diagOpen whether
	// their preview is open, diagNote the result of the last action.
	// upd is the update state shown, updBusy a check or download under
	// way, updErr why the last failed, autoUpd the setting.
	upd     *ui.Signal[update.State]
	updDone *ui.Signal[float64] // share of the download, -1 unknown
	updBusy *ui.Signal[string]
	updErr  *ui.Signal[string]
	autoUpd *ui.Signal[bool]
	// updClosed is the version whose update banner was closed, "" for
	// none; updBanner is that banner while it shows, and toUpdates asks
	// Settings to open at Pembaruan. updTold is the version last announced.
	updClosed *ui.Signal[string]
	updTold   string
	updBanner ui.Element
	toUpdates bool
	// whatsNew is whether What's New shows, and whatsNewOf the notes it
	// shows.
	whatsNew   *ui.Signal[bool]
	whatsNewOf []releasenotes.Release
	diagEvents *ui.Signal[[]diag.Event]
	diagOpen   *ui.Signal[bool]
	diagNote   *ui.Signal[string]
	checks     int // the missing-file checks started, on the window's thread

	// layout is how the queue and the history are laid out, preview the key
	// of the video shown large ("" for none), playErr whether its file
	// could not be opened. pics holds the pictures in memory, oldest first
	// in picOrder, picUses how many show each, and picKeys what the queue
	// and the history name.
	layout *ui.Signal[string]
	tint   *ui.Signal[string] // the colors, one of settings.Tints
	// tintDark is another tint for the dark, as settings.TintDark; backdrop
	// what shows behind the pages, and backVersion changes with its picture.
	tintDark    *ui.Signal[string]
	backdrop    *ui.Signal[settings.Backdrop]
	glass       *ui.Signal[bool]
	stir        Stirrer // of the backdrop
	backVersion *ui.Signal[int]
	font        *ui.Signal[string] // the typeface, one of settings.Fonts
	// follow is whether the colors follow the video's picture instead:
	// foundTint is what that of the video found asks for, "" for none, and
	// jobTints those of the running jobs. shownTint is what shows.
	follow    *ui.Signal[bool]
	foundTint *ui.Signal[string]
	jobTints  *PictureTints
	shownTint *ui.Memo[string]
	shownDark *ui.Memo[string] // in the dark
	preview   *ui.Signal[string]
	playErr   *ui.Signal[bool]
	// page is which file of a post of pictures the preview shows, still that
	// file when it is a picture, and stillErr whether it cannot be shown.
	page     *ui.Signal[int]
	still    *ui.Signal[still]
	stills   Latest
	stillErr *ui.Signal[bool]
	// playing is what plays in the preview, nil for nothing, and whole
	// whether it fills the window.
	playing *ui.Signal[Playback]
	// watching is the title of the found video streamed large, "" for none.
	watching *ui.Signal[string]
	unwatch  context.CancelFunc // of a stream being readied
	whole    *ui.Signal[bool]
	pics     map[string]*ui.Signal[*ui.Bitmap]
	picOrder []string
	picUses  map[string]int
	picKeys  map[string]bool

	// notify is whether the end of the queue is told while another window
	// is in use; ended are the jobs that ended since the last telling, and
	// taskbar what the taskbar shows.
	notify  *ui.Signal[bool]
	ended   []jobs.Job
	taskbar [2]int

	inputEl  ui.Element
	hasInput bool
	gen      int
	cancel   context.CancelFunc
	// asked is the link text of the result on screen; another text in
	// the field clears that result.
	asked string
	// known keeps the states announced, to announce each change once.
	known map[int]jobs.State
	// seconds moves each second while a job counts down to its next try.
	seconds *ui.Signal[int]
	// starting holds the components whose install the model asked for and
	// whose status does not show it yet, so one need asks once.
	starting map[components.Name]bool
	// held holds the components whose install failed or was canceled this
	// session: nothing installs them again by itself until the user acts
	// (PRD 9.2.6; review P3-02).
	held map[components.Name]bool
}

// newModel makes the model; it must run while the view is made.
func newModel(d Deps) *Model {
	st := d.Initial.Normalize()
	m := &Model{
		d:           d,
		ctx:         ui.Current(),
		saved:       st,
		lang:        ui.NewSignal(i18n.Parse(st.Language)),
		theme:       ui.NewSignal(st.Theme),
		folder:      ui.NewSignal(st.Folder),
		quality:     ui.NewSignal(st.Quality),
		maxActive:   ui.NewSignal(st.MaxActive),
		saveErr:     ui.NewSignal(""),
		loadErr:     ui.NewSignal(""),
		screen:      ui.NewSignal(scrDownload),
		input:       ui.NewSignal(""),
		state:       ui.NewSignal(lkIdle),
		result:      ui.NewSignal[*engine.Lookup](nil),
		fail:        ui.NewSignal(failure{}),
		thumb:       ui.NewSignal[*ui.Bitmap](nil),
		thumbErr:    ui.NewSignal(false),
		pick:        ui.NewSignal(""),
		part:        NewPart(),
		tab:         ui.NewSignal(0),
		bulk:        ui.NewSignal[*jobs.Summary](nil),
		jobs:        ui.NewSignalFunc([]jobs.Job(nil), nil),
		filter:      ui.NewSignal(0),
		askClose:    ui.NewSignal(false),
		comps:       ui.NewSignalFunc(map[components.Name]components.Status{}, nil),
		need:        ui.NewSignal[components.Name](""),
		toolErr:     ui.NewSignal(""),
		known:       map[int]jobs.State{},
		seconds:     ui.NewSignal(0),
		hist:        ui.NewSignalFunc([]history.Entry(nil), nil),
		histQuery:   ui.NewSignal(""),
		histPlat:    ui.NewSignal(""),
		histErr:     ui.NewSignal(""),
		askClear:    ui.NewSignal(false),
		keepHist:    ui.NewSignal(st.KeepHistory()),
		queueErr:    ui.NewSignal(""),
		rolledBack:  ui.NewSignal(d.RolledBack),
		onboardOn:   ui.NewSignal(false),
		pendingSeen: ui.NewSignal(false),
		detail:      ui.NewSignal(0),
		missing:     ui.NewSignalFunc(map[string]bool{}, nil),
		upd:         ui.NewSignalFunc(update.State{}, nil),
		updDone:     ui.NewSignal(-1.0),
		updBusy:     ui.NewSignal(""),
		updErr:      ui.NewSignal(""),
		autoUpd:     ui.NewSignal(st.AutoUpdates()),
		updClosed:   ui.NewSignal(st.UpdateDismissed),
		whatsNew:    ui.NewSignal(len(d.WhatsNew) > 0),
		whatsNewOf:  d.WhatsNew,
		diagEvents:  ui.NewSignalFunc([]diag.Event(nil), nil),
		diagOpen:    ui.NewSignal(false),
		diagNote:    ui.NewSignal(""),
		dirErr:      ui.NewSignal(""),
		starting:    map[components.Name]bool{},
		held:        map[components.Name]bool{},
		layout:      ui.NewSignal(st.Layout),
		tint:        ui.NewSignal(st.Tint),
		tintDark:    ui.NewSignal(st.TintDark),
		backdrop:    ui.NewSignal(st.Backdrop),
		glass:       ui.NewSignal(st.Glass),
		backVersion: ui.NewSignal(0),
		follow:      ui.NewSignal(st.FollowPicture),
		foundTint:   ui.NewSignal(""),
		font:        ui.NewSignal(st.Font),
		notify:      ui.NewSignal(st.Notifies()),
		preview:     ui.NewSignal(""),
		playErr:     ui.NewSignal(false),
		photos:      ui.NewSignalFunc[*Photos](nil, nil),
		page:        ui.NewSignal(0),
		still:       ui.NewSignal(still{}),
		stillErr:    ui.NewSignal(false),
		playing:     ui.NewSignal[Playback](nil),
		watching:    ui.NewSignal(""),
		whole:       ui.NewSignal(false),
		pics:        map[string]*ui.Signal[*ui.Bitmap]{},
		picUses:     map[string]int{},
	}
	if d.LoadErr != nil {
		m.loadErr.Set(d.LoadErr.Error())
	}
	m.unread = d.Settings != nil && d.Settings.Unread()
	if d.Updates != nil && d.Updates.On() {
		m.upd.Set(d.Updates.State()) // what an earlier run found; in memory
	}
	m.jobs.Set(d.Jobs.Snapshot())
	m.queueErr.Set(queueErrText(cmp.Or(d.Jobs.SaveErr(), d.QueueErr)))
	m.reloadHistory()
	m.histErr.Set(histErrText(d.HistoryErr))
	for _, j := range m.jobs.Peek() {
		m.known[j.ID] = j.State // put back: not new
	}
	m.watchPictures()
	m.followPictures()
	m.followCountdown()
	m.followWork()
	c := m.ctx
	if d.History != nil {
		// Read again after each change, whoever made it (second review of
		// Phase 4: a finished job could show before its entry).
		d.History.OnChange(func() { c.Post(m.reloadHistory) })
	}
	d.Jobs.OnChange(func(js []jobs.Job) {
		c.Post(func() { m.jobsChanged(js) })
	})
	if d.Components != nil {
		// Listen first, then read: a change between the two (the start-up
		// check ending) is not lost.
		d.Components.OnChange(func(st components.Status) {
			c.Post(func() { m.compChanged(st) })
		})
		all := map[components.Name]components.Status{}
		for _, st := range d.Components.All() {
			all[st.Name] = st
		}
		m.comps.Set(all)
		if st, ok := all[components.YtDlp]; ok && !d.NoOnboarding && needsSetUp(st) {
			m.onboardOn.Set(true)
		}
	}
	return m
}

// compChanged takes in a component's status. When the component the
// lookup on screen waits for is ready, the same lookup goes on, without
// pasting again (PRD 4.1, 9.2.6).
func (m *Model) compChanged(st components.Status) {
	// The live status, not the notice's copy: notices taken outside the
	// manager's lock can arrive out of order.
	for _, live := range m.d.Components.All() {
		if live.Name == st.Name {
			st = live
		}
	}
	all := map[components.Name]components.Status{}
	for k, v := range m.comps.Peek() {
		all[k] = v
	}
	prev := all[st.Name]
	all[st.Name] = st
	m.comps.Set(all)
	m.readLate() // a decision may have read the settings
	switch {
	case installing(st) || st.Phase == components.Ready:
		delete(m.starting, st.Name)
		if st.Phase == components.Ready {
			delete(m.held, st.Name)
		}
	case installing(prev):
		// The transaction failed or was canceled: whoever waits keeps
		// waiting, and nothing starts again by itself.
		delete(m.starting, st.Name)
		m.held[st.Name] = true
		m.tellEnded() // the queue rests now
	}
	// yt-dlp's stages are announced, not only drawn (PRD 5.6, 5.8): the
	// transfer starting, the check, ready, and a failure; ready ends the
	// set-up (Pasang & Lanjutkan).
	if st.Name == components.YtDlp && m.d.Components != nil {
		l := m.lang.Peek()
		switch {
		case st.Usable() && !prev.Usable():
			m.onboardOn.Set(false)
			m.toolErr.Set("")
			m.ctx.Announce(m.now("tool.announce.ready", toolName(l, st.Name)))
		case st.Phase == components.Checking && prev.Phase != components.Checking:
			m.ctx.Announce(i18n.T(l, "tool.checking"))
		case st.Phase == components.Fetching && prev.Phase != components.Fetching:
			m.ctx.Announce(i18n.F(l, "tool.announce.fetching", toolName(l, st.Name)))
		case installing(prev) && !installing(st) && (st.Err != nil || st.Phase == components.Broken):
			m.ctx.Announce(toolErrText(l, st))
		}
	}
	// The component a shown result named as finding better (Deno) can be
	// used: the same link is looked up again, once, through search and so
	// through the yt-dlp gate (PR #7 with PRD v1.4).
	if st.Usable() && !prev.Usable() && m.state.Peek() == lkResult {
		if lk := m.result.Peek(); lk != nil && lk.Needs == string(st.Name) {
			m.search()
			return
		}
	}
	// The request that waited for the component goes on, exactly once, as
	// soon as the component can be used (PRD 4.3.4).
	if st.Usable() && !prev.Usable() && m.state.Peek() == lkTool && m.need.Peek() == st.Name {
		if st.Name != components.YtDlp {
			m.ctx.Announce(m.now("tool.announce.ready", toolName(m.lang.Peek(), st.Name)))
		}
		m.search()
	}
}

// installing reports a component's install transaction running.
func installing(st components.Status) bool {
	return st.Phase == components.Fetching || st.Phase == components.Checking
}

// install is the user's Pasang (or Perbarui, Coba lagi) of a component.
// cancelInstall is Batal on a component's transfer: the transaction stops
// and the choice becomes Nanti, so nothing installs again by itself, now
// or at the next start (PRD 4.3.5, 9.2.3); Pasang asks again.
func (m *Model) cancelInstall(name components.Name) {
	if m.d.Components == nil {
		return
	}
	m.d.Components.Cancel(name)
	if err := m.d.Components.Later(name); err != nil {
		m.toolErr.Set(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
	}
}

func (m *Model) install(name components.Name) {
	if m.d.Components == nil {
		return
	}
	delete(m.held, name)
	if err := m.d.Components.Install(name); err != nil {
		m.toolErr.Set(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
		return
	}
	m.toolErr.Set("")
}

// autoInstall starts the install of a component a lookup or a job newly
// needs, when the user already agreed to it (PRD 9.2.3): one transaction
// for every task waiting, as the manager joins a running one and the
// model asks once per need. It does nothing after Nanti or Hapus (no
// consent), while the component is installed, installing, broken or
// failed, or after a failure or Batal this session (held), so it never
// retries by itself (PRD 9.2.6).
func (m *Model) autoInstall(name components.Name) {
	if m.d.Components == nil || name == "" {
		return
	}
	st := m.comps.Peek()[name]
	if st.Decision != components.Granted || st.Phase != components.Absent || st.Err != nil ||
		m.starting[name] || m.held[name] {
		return
	}
	m.starting[name] = true
	if err := m.d.Components.Install(name); err != nil {
		delete(m.starting, name)
		m.held[name] = true
		m.toolErr.Set(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
	}
}

// remove is the user's Hapus (or Coba lagi after a failed removal); a
// failure stays visible on the component as its RemoveErr.
func (m *Model) remove(name components.Name) {
	if m.d.Components == nil {
		return
	}
	if err := m.d.Components.Remove(name); err != nil {
		m.toolErr.Set(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
		return
	}
	m.toolErr.Set("")
}

// later is the user's Nanti: remembered, and the result area goes back to
// the field (PRD 4.3).
func (m *Model) later(name components.Name) {
	if m.d.Components == nil {
		return
	}
	if err := m.d.Components.Later(name); err != nil {
		m.toolErr.Set(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
	}
}

// needTool shows that the lookup on screen needs a component. With the
// user's consent already given, it installs at once (PRD 9.2.3).
func (m *Model) needTool(name components.Name) {
	m.need.Set(name)
	m.state.Set(lkTool)
	m.ctx.Announce(m.now("tool.announce.need", toolName(m.lang.Peek(), name)))
	m.autoInstall(name)
}

// t returns a binding of a catalog string in the current language.
func (m *Model) t(key string) func() string {
	return func() string { return i18n.T(m.lang.Get(), key) }
}

// tf returns a binding of a formatted string.
func (m *Model) tf(key string, args func() []any) func() string {
	return func() string { return i18n.F(m.lang.Get(), key, args()...) }
}

// now reads a catalog string once, for handlers.
func (m *Model) now(key string, args ...any) string {
	return i18n.F(m.lang.Peek(), key, args...)
}

// perLanguage makes fn's elements anew as the language changes: for those
// MyGo gives fixed labels, which fn reads with now.
func (m *Model) perLanguage(fn func()) {
	ui.DynamicOn(m.lang.Get, func(i18n.Lang) { fn() })
}

// dir returns the destination folder in effect.
func (m *Model) dir() string {
	if f := m.folder.Get(); f != "" {
		return f
	}
	return m.d.DefaultDir
}

// recognized returns the platform the input's link belongs to, or "".
func (m *Model) recognized() string {
	l, err := link.ParseText(m.input.Get())
	if err != nil {
		return ""
	}
	return string(l.Platform)
}

// onPaste takes a paste into the link field, before the field flattens
// its line breaks (PRD 4.2): several lines with links go to the queue at
// once; one link fills the field and is looked up.
func (m *Model) onPaste(text string) bool {
	lines := link.Lines(text)
	if link.IsBulk(lines) {
		m.queueBulk(lines)
		return true
	}
	m.input.Set(strings.TrimSpace(strings.Join(strings.Fields(text), " ")))
	m.search()
	return true
}

// pasteButton reads the clipboard once, on the user's press (PRD 10.3).
func (m *Model) pasteButton() {
	m.onPaste(m.ctx.Clipboard().Text())
	if m.hasInput {
		m.inputEl.Focus()
	}
}

func (m *Model) queueBulk(lines []link.Line) {
	m.stopLookup()
	q, err := planner.ParsePreference(m.quality.Peek())
	if err != nil {
		q = planner.Up1080
	}
	sum := m.d.Jobs.AddLines(lines, q, m.dirNow())
	m.bulk.Set(&sum)
	m.input.Set("")
	m.state.Set(lkBulk)
	m.ctx.Announce(m.now("bulk.summary", sum.Queued, len(sum.Problems)))
}

func (m *Model) dirNow() string {
	if f := m.folder.Peek(); f != "" {
		return f
	}
	return m.d.DefaultDir
}

// search looks the field's link up. A newer search, a changed field or
// Escape cancels it, and a late answer never replaces a newer one.
func (m *Model) search() {
	text := strings.TrimSpace(m.input.Peek())
	m.stopLookup()
	if text == "" {
		m.state.Set(lkIdle)
		return
	}
	lines := link.Lines(text)
	if link.IsBulk(lines) {
		m.queueBulk(lines) // the jobs wait for yt-dlp in the queue
		return
	}
	if len(lines) == 1 && lines[0].Several {
		m.gen++
		m.asked = text
		m.fail.Set(failure{Code: apperr.InvalidLink, Several: true})
		m.state.Set(lkError)
		m.ctx.Announce(m.now("line.several"))
		return
	}
	// No platform is contacted, YouTube included, while yt-dlp is not
	// ready: the link stays, with Menunggu yt-dlp and Pasang, and the
	// search goes on once it is (PRD 4.1.2, 4.3).
	if !m.ytReady() {
		m.gen++
		m.result.Set(nil)
		m.thumb.Set(nil)
		m.foundTint.Set("")
		m.pick.Set("")
		m.setPhotos(nil)
		m.asked = text
		m.needTool(components.YtDlp)
		return
	}
	m.gen++
	gen := m.gen
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state.Set(lkLoading)
	m.result.Set(nil)
	m.thumb.Set(nil)
	m.foundTint.Set("")
	m.thumbErr.Set(false)
	m.pick.Set("")
	m.setPhotos(nil)
	m.asked = text
	c := m.ctx
	go func() {
		lk, err := m.d.Looker.Lookup(ctx, text)
		c.Post(func() {
			if gen != m.gen {
				return // a newer search took over
			}
			m.cancel = nil
			if err != nil {
				if apperr.CodeOf(err) == apperr.Canceled {
					m.state.Set(lkIdle)
					return
				}
				if tool := apperr.ToolOf(err); tool != "" && m.d.Components != nil {
					m.needTool(components.Name(tool))
					return
				}
				m.fail.Set(failureOf(err))
				m.state.Set(lkError)
				m.ctx.Announce(i18n.Error(m.lang.Peek(), apperr.CodeOf(err)))
				return
			}
			m.result.Set(lk)
			pref, _ := planner.ParsePreference(m.quality.Peek())
			picked, perr := planner.Choose(lk.Options, pref)
			kind := planner.Video
			if !hasKind(lk.Options, planner.Video) || (perr == nil && picked.Kind == planner.Audio) {
				kind = planner.Audio
			}
			// The preference as it applies to this video; "" asks the user
			// (none fits), and is kept for its tab, never replaced silently.
			m.lastPick = map[planner.Kind]string{kind: picked.ID}
			m.pick.Set(picked.ID)
			m.part.Reset(lk.Media.Duration, lk.Link.Part)
			m.tab.Set(tabOf(kind))
			m.setPhotos(lk)
			m.state.Set(lkResult)
			m.ctx.Announce(m.now("announce.found", lk.Media.Title))
			m.loadThumb(gen, lk.Media)
		})
	}()
}

func hasKind(opts []planner.Option, k planner.Kind) bool {
	for _, o := range opts {
		if o.Kind == k {
			return true
		}
	}
	return false
}

// loadThumb fetches the preview image; a failure never blocks the result
// (PRD 5.3). It keeps no more pixels than the preview shows.
func (m *Model) loadThumb(gen int, media *platform.Media) {
	c := m.ctx
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		data, err := m.d.Looker.Thumbnail(ctx, media)
		var bm *ui.Bitmap
		if err == nil {
			bm, err = ui.DecodeBitmapScaled(data, 640)
		}
		tint := ""
		if err == nil {
			tint = tintOfData(data)
		}
		c.Post(func() {
			if gen != m.gen {
				return
			}
			if err != nil {
				m.thumbErr.Set(true)
				return
			}
			m.thumb.Set(bm)
			m.foundTint.Set(tint)
		})
	}()
}

// stopLookup cancels a lookup under way (Escape, a new search).
func (m *Model) stopLookup() {
	m.gen++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.state.Peek() == lkLoading {
		m.state.Set(lkIdle)
	}
}

// linkChanged follows edits of the link field: a lookup under way stops,
// and a result or failure of another link goes at once, with its
// resolutions, so nothing of the old video shows beside the new link
// (PRD 5.3, v1.3).
func (m *Model) linkChanged() {
	if m.state.Peek() == lkLoading {
		m.stopLookup()
		return
	}
	st := m.state.Peek()
	if (st == lkResult || st == lkError || st == lkTool) && strings.TrimSpace(m.input.Peek()) != m.asked {
		m.dropResult()
	}
}

// dropResult forgets the result on screen; a late thumbnail of it is
// ignored.
func (m *Model) dropResult() {
	m.stopLookup()
	m.state.Set(lkIdle)
	m.result.Set(nil)
	m.thumb.Set(nil)
	m.foundTint.Set("")
	m.thumbErr.Set(false)
	m.pick.Set("")
	m.setPhotos(nil)
	m.lastPick = nil
	m.asked = ""
}

func tabOf(k planner.Kind) int {
	if k == planner.Audio {
		return 1
	}
	return 0
}

func kindOfTab(tab int) planner.Kind {
	if tab == 1 {
		return planner.Audio
	}
	return planner.Video
}

func isAudioPref(p planner.Preference) bool {
	return p == planner.PrefM4A || p == planner.PrefOpus || p == planner.PrefMP3
}

// syncPick keeps the choice on the tab shown (review P2-01): the main
// Download never acts on a format of the other tab. Coming to a tab
// restores its last choice, or else the preference as it applies to this
// video (Audio: the preferred audio or the first offered; Video: the
// largest within the preference); none leaves Download off, with a reason.
func (m *Model) syncPick(tab int) {
	lk := m.result.Peek()
	if lk == nil || m.photos.Peek() != nil { // pictures have no tabs
		return
	}
	kind := kindOfTab(tab)
	if o, ok := planner.Find(lk.Options, m.pick.Peek()); ok && o.Kind == kind {
		return
	}
	if m.lastPick == nil {
		m.lastPick = map[planner.Kind]string{}
	}
	if id, ok := m.lastPick[kind]; ok {
		if o, found := planner.Find(lk.Options, id); id == "" || (found && o.Kind == kind) {
			m.pick.Set(id)
			return
		}
	}
	m.pick.Set(defaultPick(lk.Options, m.quality.Peek(), kind))
}

// defaultPick is the option of kind a preference gives a video, "" for
// none.
func defaultPick(opts []planner.Option, quality string, kind planner.Kind) string {
	pref, _ := planner.ParsePreference(quality)
	if kind == planner.Audio {
		if isAudioPref(pref) {
			if o, err := planner.Choose(opts, pref); err == nil {
				return o.ID
			}
		}
		for _, o := range opts {
			if o.Kind == planner.Audio {
				return o.ID
			}
		}
		return ""
	}
	if isAudioPref(pref) {
		pref = planner.Auto
	}
	if o, err := planner.Choose(opts, pref); err == nil {
		return o.ID
	}
	return ""
}

// rememberPick keeps the choice for its tab.
func (m *Model) rememberPick(id string) {
	lk := m.result.Peek()
	if lk == nil || id == "" {
		return
	}
	if o, ok := planner.Find(lk.Options, id); ok {
		if m.lastPick == nil {
			m.lastPick = map[planner.Kind]string{}
		}
		m.lastPick[o.Kind] = id
	}
}

// picked returns the option chosen for the video on screen.
func (m *Model) picked() (planner.Option, bool) {
	lk := m.result.Get()
	if lk == nil || m.pick.Get() == "" {
		return planner.Option{}, false
	}
	return planner.Find(lk.Options, m.pick.Get())
}

// clear empties the field and the result.
func (m *Model) clear() {
	m.input.Set("")
	m.dropResult()
	if m.hasInput {
		m.inputEl.Focus()
	}
}

// download queues the chosen option, or the part of it asked for: one
// press, one job (PRD 4.1).
func (m *Model) download(opt planner.Option) {
	lk := m.result.Peek()
	if lk == nil {
		return
	}
	part, problem := m.part.Range()
	if problem != "" {
		return // Download is off, and says why
	}
	j, err := m.d.Jobs.AddPart(lk.Media, opt, part, m.dirNow())
	if err == nil {
		m.ctx.Announce(m.now("announce.start", j.Title))
	}
	if m.hasInput {
		m.inputEl.Focus()
	}
}

// inQueue reports whether an unfinished job saves option opt, and the same
// part, of the media on screen: its button then says so, and says "Download" again once the
// job ends.
func (m *Model) inQueue(opt planner.Option) bool {
	lk := m.result.Get()
	if lk == nil {
		return false
	}
	part, _ := m.part.Range()
	for _, j := range m.jobs.Get() {
		if j.MediaID == lk.Media.ID && j.OptionID == opt.ID && j.Part == part && !j.State.Finished() {
			return true
		}
	}
	return false
}

// jobsChanged takes a snapshot of the jobs, and announces each job's
// arrival at done or failed once, never every byte (PRD 5.8).
func (m *Model) jobsChanged(js []jobs.Job) {
	left := len(js) != len(m.jobs.Peek())
	m.jobs.Set(js)
	m.jobTints.Keep(js)
	m.queueErr.Set(queueErrText(cmp.Or(m.d.Jobs.SaveErr(), m.d.QueueErr))) // a load notice stays
	if !slices.ContainsFunc(js, func(j jobs.Job) bool {
		return j.Err == apperr.DiskFull && j.State == jobs.NeedsAction || j.Err == apperr.FolderDenied && j.State == jobs.Failed
	}) {
		m.dirErr.Set("") // no job asks for another folder any more
	}
	for _, j := range js {
		if prev, seen := m.known[j.ID]; j.State == jobs.Done && (!seen || prev != jobs.Done) {
			m.reloadHistory() // a new entry, unless history is off
			left = false      // tidied with it
			break
		}
	}
	if left {
		m.tidyPictures()
	}
	m.closePreview()
	// Jobs that start waiting for a component now are a new need: with
	// consent given, it installs once for all of them (review P3-02).
	var need []components.Name
	for _, j := range js {
		prev, seen := m.known[j.ID]
		if j.State == jobs.WaitingTool && (!seen || prev != jobs.WaitingTool) && !slices.Contains(need, components.Name(j.Tool)) {
			need = append(need, components.Name(j.Tool))
		}
	}
	for _, name := range need {
		m.autoInstall(name)
	}
	for _, j := range js {
		prev, seen := m.known[j.ID]
		m.known[j.ID] = j.State
		if seen && prev == j.State {
			continue
		}
		m.recordJob(j, prev)
		if j.State == jobs.Done || j.State.Attention() {
			m.ended = append(slices.DeleteFunc(m.ended, func(o jobs.Job) bool { return o.ID == j.ID }), j) // told once
		}
		switch j.State {
		case jobs.Done:
			m.ctx.Announce(m.now("announce.done", j.Title))
		case jobs.Failed:
			m.ctx.Announce(m.now("announce.fail", j.Title, i18n.Error(m.lang.Peek(), j.Err)))
		}
	}
	m.tellEnded()
	m.showProgress()
}

// counts returns the queue's active, waiting, attention and done jobs.
func (m *Model) counts() (active, waiting, attention, done int) {
	for _, j := range m.jobs.Get() {
		switch {
		case j.State.Busy():
			active++
		case j.State == jobs.Waiting || j.State == jobs.Paused || j.State == jobs.WaitingNetwork:
			waiting++ // to go on: in turn, paused, or for the network
		case j.State.Attention():
			attention++
		case j.State == jobs.Done:
			done++
		}
	}
	return
}

// save writes what the settings screen changed. A failed write shows the
// error and puts the view back to what is saved (PRD 5.5).
func (m *Model) save() {
	if m.d.Settings == nil {
		return
	}
	// Only the interface's own fields change: the component decisions in
	// the same file stay as the component manager wrote them. Of its own,
	// only those the user changed: a file that could not be read at start
	// may hold others than the view shows.
	if m.update(func(s *settings.Settings) {
		put(&s.Language, m.saved.Language, string(m.lang.Peek()))
		put(&s.Theme, m.saved.Theme, m.theme.Peek())
		put(&s.Tint, m.saved.Tint, m.tint.Peek())
		put(&s.TintDark, m.saved.TintDark, m.tintDark.Peek())
		put(&s.Backdrop, m.saved.Backdrop, m.backdrop.Peek())
		put(&s.Glass, m.saved.Glass, m.glass.Peek())
		put(&s.FollowPicture, m.saved.FollowPicture, m.follow.Peek())
		put(&s.Font, m.saved.Font, m.font.Peek())
		put(&s.Layout, m.saved.Layout, m.layout.Peek())
		put(&s.Folder, m.saved.Folder, m.folder.Peek())
		put(&s.Quality, m.saved.Quality, m.quality.Peek())
		put(&s.MaxActive, m.saved.MaxActive, m.maxActive.Peek())
	}) == nil {
		m.d.Jobs.SetMaxActive(m.maxActive.Peek())
	}
}

// update saves what fn changes, and shows the settings then in use: after a
// failure the ones last read or saved.
func (m *Model) update(fn func(*settings.Settings)) error {
	st, err := m.d.Settings.Update(fn)
	m.showSettings(st)
	m.readLate()
	if err != nil {
		// Said after going back, in the language now shown.
		m.saveErr.Set(m.now("settings.savefailed"))
		return err
	}
	m.saveErr.Set("")
	return nil
}

// readLate puts the settings in use once a file that could not be read at
// start has been, by whichever change: until then the defaults are.
func (m *Model) readLate() {
	if !m.unread || m.d.Settings.Unread() {
		return
	}
	m.unread = false
	m.loadErr.Set("")
	st := m.d.Settings.Current()
	m.showSettings(st)
	if m.updClosed.Peek() == "" {
		m.updClosed.Set(st.UpdateDismissed)
	}
	m.d.Jobs.SetMaxActive(st.MaxActive)
	if m.d.Network != nil {
		m.d.Network.Use(st.Network)
		if m.network != nil {
			m.network.Refresh()
		}
		m.networkChanged()
	}
}

// put sets a field the user changed from was to now.
func put[T comparable](field *T, was, now T) {
	if now != was {
		*field = now
	}
}

// showSettings shows st, as it is saved.
func (m *Model) showSettings(st settings.Settings) {
	m.saved = st
	m.lang.Set(i18n.Parse(st.Language))
	m.theme.Set(st.Theme)
	m.tint.Set(st.Tint)
	m.tintDark.Set(st.TintDark)
	m.backdrop.Set(st.Backdrop)
	m.glass.Set(st.Glass)
	m.follow.Set(st.FollowPicture)
	m.font.Set(st.Font)
	m.layout.Set(st.Layout)
	m.folder.Set(st.Folder)
	m.quality.Set(st.Quality)
	m.maxActive.Set(st.MaxActive)
	m.keepHist.Set(st.KeepHistory())
	m.notify.Set(st.Notifies())
	m.autoUpd.Set(st.AutoUpdates())
}

// BackdropPicture keeps the user's picture for the background. Its methods run
// off the window's thread.
type BackdropPicture interface {
	Get() []byte
	Put(data []byte) error
}

// look is what of the settings the choosers of the colors and the background
// follow.
func (m *Model) look() settings.Settings {
	return settings.Settings{Tint: m.tint.Get(), TintDark: m.tintDark.Get(), Backdrop: m.backdrop.Get(), Glass: m.glass.Get()}
}

// chooser gives them what they need.
func (m *Model) chooser(columns func() int) Look {
	l := Look{Lang: m.lang.Get, Settings: m.look, Columns: columns, Version: m.backVersion.Get, Tint: func(dark bool) string {
		if dark {
			return m.shownDark.Get()
		}
		return m.shownTint.Get()
	}, Change: func(fn func(*settings.Settings)) {
		st := ui.Untrack(m.look)
		fn(&st)
		m.tint.Set(st.Tint)
		m.tintDark.Set(st.TintDark)
		m.backdrop.Set(st.Backdrop)
		m.glass.Set(st.Glass)
		m.save()
	}}
	if m.d.ChoosePicture != nil && m.d.Backdrop != nil {
		l.HasPicture = func() bool { return len(m.d.Backdrop.Get()) > 0 }
		l.Picture = m.d.Backdrop.Get
		l.ChoosePicture = func() { m.choosePicture(l) }
	}
	return l
}

// maxPicture bounds the file of a picture chosen for the background.
const maxPicture = 60 << 20

// choosePicture asks for a picture off the main thread, and shows it behind
// the pages.
func (m *Model) choosePicture(l Look) {
	c := m.ctx
	go func() {
		path, err := m.d.ChoosePicture()
		if err == nil && path == "" {
			return
		}
		var data []byte
		if err == nil {
			if fi, serr := os.Stat(path); serr != nil || fi.Size() > maxPicture {
				err = errors.New("no picture of a bearable size")
			} else {
				data, err = os.ReadFile(path)
			}
		}
		if err == nil {
			data, err = KeepBackdrop(data)
		}
		if err == nil {
			err = m.d.Backdrop.Put(data)
		}
		c.Post(func() {
			if err != nil {
				m.saveErr.Set(m.now("settings.backdrop.failed"))
				m.ctx.Announce(m.saveErr.Peek())
				return
			}
			m.backVersion.Set(m.backVersion.Peek() + 1)
			l.Change(ShowPicture)
		})
	}()
}

// chooseFolder shows the folder dialog off the main thread.
func (m *Model) chooseFolder() {
	if m.d.ChooseFolder == nil {
		return
	}
	c := m.ctx
	current := m.dirNow()
	go func() {
		dir, err := m.d.ChooseFolder(current)
		if err != nil || dir == "" {
			return
		}
		if m.d.Writable != nil {
			err = m.d.Writable(dir)
		}
		c.Post(func() {
			if err != nil {
				m.saveErr.Set(m.now("settings.folder.denied"))
				m.ctx.Announce(m.saveErr.Peek())
				return
			}
			m.folder.Set(dir)
			m.save()
		})
	}()
}

// reveal selects a finished file in Explorer.
func (m *Model) reveal(path string) {
	if m.d.Reveal != nil && path != "" {
		_ = m.d.Reveal(path)
	}
}

// go navigates.
func (m *Model) goTo(screen string) {
	m.screen.Set(screen)
}

// focusInput shows the download screen and selects the field (Ctrl+L).
func (m *Model) focusInput() {
	m.screen.Set(scrDownload)
	if m.hasInput {
		m.inputEl.Focus()
	}
}

// fmtSize returns an option's size as the format rows show it: that of the part
// chosen, where one is.
func (m *Model) fmtSize(o planner.Option) string {
	l := m.lang.Get()
	o = m.part.Of(o)
	var out string
	switch {
	case o.Size <= 0:
		return i18n.T(l, "format.unknownsize")
	case o.SizeEstimated:
		out = "≈" + i18n.Size(l, o.Size)
	default:
		out = i18n.Size(l, o.Size)
	}
	if o.Container == planner.MP3 {
		// What is downloaded, not the MP3's own size (PRD 6.2).
		return i18n.F(l, "format.dlsize", out)
	}
	return out
}

// jobLine describes a job's progress for its row: stage, amount, speed and
// time left, with no percentage or time when the total is unknown
// (PRD 5.3).
func (m *Model) jobLine(j jobs.Job) string {
	l := m.lang.Get()
	parts := []string{stateText(l, j)}
	// The quality the item resolved to on its own, as "MP4 · 2160p (4K)";
	// nothing before it is known (PRD 6.2, v1.3).
	if j.HasOption {
		parts = append(parts, optionName(l, j.Option))
	}
	if j.Part.Set() {
		parts = append(parts, j.Part.String())
		if j.Whole && j.State == jobs.Downloading {
			parts = append(parts, i18n.T(l, "state.whole"))
		}
	}
	if j.State == jobs.Downloading {
		if j.Total > 0 {
			parts = append(parts, i18n.Percent(j.Done, j.Total))
			parts = append(parts, i18n.F(l, "state.of", i18n.Size(l, j.Done), i18n.Size(l, j.Total)))
		} else if j.Done > 0 {
			parts = append(parts, i18n.F(l, "state.received", i18n.Size(l, j.Done)))
		}
		if j.FilesAll > 1 {
			parts = append(parts, i18n.F(l, "state.files", j.FilesDone, j.FilesAll))
		}
		if j.Speed > 0 {
			parts = append(parts, i18n.Speed(l, j.Speed))
		}
		if j.ETA >= 0 {
			parts = append(parts, i18n.F(l, "state.remaining", i18n.Clock(j.ETA)))
		}
	}
	if (j.State == jobs.Paused || j.State == jobs.WaitingNetwork || j.State == jobs.NeedsAction) && (j.Done > 0 || j.FilesDone > 0) {
		// The last position, kept (PRD 4.4).
		if j.FilesAll > 1 {
			parts = append(parts, i18n.F(l, "state.saved", i18n.F(l, "state.files", j.FilesDone, j.FilesAll)))
		} else if j.Total > 0 {
			parts = append(parts, i18n.F(l, "state.saved", i18n.F(l, "state.of", i18n.Size(l, j.Done), i18n.Size(l, j.Total))))
		} else {
			parts = append(parts, i18n.F(l, "state.saved", i18n.Size(l, j.Done)))
		}
	}
	if countsDown(j) {
		m.seconds.Get()
		parts = append(parts, i18n.F(l, "state.network.retry", i18n.Clock(max(0, j.RetryAt.Sub(m.clock())).Round(time.Second))))
	}
	if j.State == jobs.Failed {
		parts = append(parts, i18n.Error(l, j.Err))
		if j.RetryAfter > 0 {
			parts = append(parts, i18n.F(l, "error.retryin", j.RetryAfter))
		}
	}
	return strings.Join(parts, " · ")
}

// countsDown reports a job that waits for the network until a known time.
func countsDown(j jobs.Job) bool {
	return j.State == jobs.WaitingNetwork && !j.RetryAt.IsZero()
}

// followCountdown moves the time left of the jobs that count down, for
// which the queue sends no snapshot. A window that is away needs none.
func (m *Model) followCountdown() {
	hidden := m.ctx.WindowHidden()
	ui.Effect(func() {
		m.seconds.Get()
		if !hidden.Get() && slices.ContainsFunc(m.jobs.Get(), countsDown) {
			ui.OnCleanup(m.ctx.After(time.Second, func() { m.seconds.Set(m.seconds.Peek() + 1) }))
		}
	})
}

// followWork tells the host whether any job works. One that is paused, or
// waits for its turn, the network or the user, does not.
func (m *Model) followWork() {
	if m.d.Working == nil {
		return
	}
	ui.Watch(func() bool {
		return slices.ContainsFunc(m.jobs.Get(), func(j jobs.Job) bool { return j.State.Busy() })
	}, func(on, _ bool) { m.d.Working(on) })
}

func stateText(l i18n.Lang, j jobs.Job) string {
	switch j.State {
	case jobs.Waiting:
		return i18n.T(l, "state.waiting")
	case jobs.Paused:
		if j.Interrupted {
			return i18n.T(l, "state.interrupted")
		}
		return i18n.T(l, "state.paused")
	case jobs.WaitingNetwork:
		if j.Err == apperr.ProxyFailed || j.Err == apperr.NameFailed {
			return i18n.Error(l, j.Err) // the user's own setting is what fails
		}
		return i18n.T(l, "state.network")
	case jobs.Looking:
		return i18n.T(l, "state.looking")
	case jobs.WaitingTool:
		return i18n.F(l, "state.tool.of", toolName(l, components.Name(cmp.Or(j.Tool, "yt-dlp"))))
	case jobs.Converting:
		return i18n.T(l, "state.convert")
	case jobs.NeedsAction:
		if j.Duplicate {
			return i18n.T(l, "job.duplicate")
		}
		if j.Silent {
			return i18n.T(l, "job.silent")
		}
		if j.Err == apperr.NoFormat || j.Err == apperr.RestartNeeded || j.Err == apperr.DiskFull {
			return i18n.Error(l, j.Err)
		}
		return i18n.T(l, "state.action")
	case jobs.Downloading:
		return i18n.T(l, "state.download")
	case jobs.Muxing:
		return i18n.T(l, "state.mux")
	case jobs.Verifying:
		return i18n.T(l, "state.verify")
	case jobs.Finalizing:
		return i18n.T(l, "state.finalize")
	case jobs.Done:
		return i18n.T(l, "state.done")
	case jobs.Failed:
		return i18n.T(l, "state.failed")
	case jobs.Canceled:
		return i18n.T(l, "state.canceled")
	}
	return string(j.State)
}

// jobName is a job's display name: its title, with the output's extension
// once known.
func jobName(j jobs.Job) string {
	if j.Path != "" {
		// Once saved, name the file as it is on disk (titles are cleaned
		// up for the file system).
		if len(j.Paths) < 2 {
			return filepath.Base(j.Path)
		}
		return j.Title // several files, each with its number
	}
	if photosJob(j) {
		return j.Title // each file has its own type
	}
	if j.HasOption && j.Title != "" && j.Title != j.PageURL {
		return j.Title + j.Option.Container.Ext()
	}
	return j.Title
}

// queueErrText is the key of why the queue was not saved, "" when it was.
func queueErrText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, fsutil.ErrNewerFile):
		return "queue.newer"
	case errors.Is(err, fsutil.ErrDamagedFile):
		return "queue.damaged"
	case errors.Is(err, fsutil.ErrUnreadableFile):
		return "queue.unread"
	}
	return "queue.savefailed"
}

// reloadHistory reads the history kept, then checks which of its files
// are gone, off the window's thread.
func (m *Model) reloadHistory() {
	if m.d.History == nil {
		return
	}
	entries := m.d.History.Entries()
	m.hist.Set(entries)
	m.tidyPictures()
	m.closePreview()
	if m.d.Exists == nil {
		return
	}
	c := m.ctx
	m.checks++
	gen := m.checks
	go func() {
		gone := map[string]bool{}
		for _, e := range entries {
			for _, p := range e.Paths() {
				if !m.d.Exists(p) {
					gone[p] = true
				}
			}
		}
		c.Post(func() {
			if gen == m.checks { // only the latest check counts
				m.missing.Set(gone)
			}
		})
	}()
}

// pending counts the jobs put back after Keepin closed that wait to go on.
func (m *Model) pending() int {
	n := 0
	for _, j := range m.jobs.Get() {
		if j.State == jobs.Paused && j.Interrupted {
			n++
		}
	}
	return n
}

// clock reads the time.
func (m *Model) clock() time.Time {
	if m.d.Clock != nil {
		return m.d.Clock()
	}
	return time.Now()
}

// exists reports whether a file the history names is still there, as
// last checked.
func (m *Model) exists(path string) bool { return !m.missing.Get()[path] }

// setKeepHistory saves whether finished downloads are recorded.
func (m *Model) setKeepHistory(on bool) {
	m.keepHist.Set(on)
	if m.d.Settings == nil {
		return
	}
	_ = m.update(func(s *settings.Settings) { s.History = &on })
}

// forget removes one history entry, never its file.
func (m *Model) forget(key string) {
	if m.d.History == nil {
		return
	}
	if err := m.d.History.Remove(key); err != nil {
		m.histErr.Set(histErrText(err))
	} else {
		m.histErr.Set("")
	}
	m.reloadHistory()
}

// clearHistory removes every entry; the media stay.
func (m *Model) clearHistory() {
	if m.d.History == nil {
		return
	}
	if err := m.d.History.Clear(); err != nil {
		m.histErr.Set(histErrText(err))
	} else {
		m.histErr.Set("")
	}
	m.reloadHistory()
}

func histErrText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, fsutil.ErrNewerFile):
		return "history.newer"
	case errors.Is(err, fsutil.ErrDamagedFile):
		return "history.damaged"
	case errors.Is(err, fsutil.ErrUnreadableFile):
		return "history.unread"
	}
	return "history.failed"
}

// changeJobDir asks for another folder for a job that cannot write where
// it is, off the window's thread as the dialog blocks.
func (m *Model) changeJobDir(id int) {
	if m.d.ChooseFolder == nil {
		return
	}
	j, _ := jobByID(m, id)
	c := m.ctx
	go func() {
		dir, err := m.d.ChooseFolder(j.Dir)
		if err != nil || dir == "" {
			return
		}
		if m.d.Writable != nil {
			err = m.d.Writable(dir) // the same check as the destination's
		}
		c.Post(func() {
			if err != nil {
				m.dirErr.Set("settings.folder.denied")
				return
			}
			m.dirErr.Set("")
			m.d.Jobs.ChangeDir(id, dir)
		})
	}()
}

// recordJob keeps a diagnostic of a job that failed, waits for the
// network or needs a decision: its code, platform and the step it was in,
// nothing else (PRD 10.3).
func (m *Model) recordJob(j jobs.Job, prev jobs.State) {
	if m.d.Diag == nil || j.Err == "" {
		return
	}
	switch j.State {
	case jobs.Failed, jobs.WaitingNetwork, jobs.NeedsAction:
	default:
		return
	}
	_ = m.d.Diag.Record(diag.Event{Kind: "job", Code: string(j.Err), Platform: j.Platform, Stage: string(prev), Version: m.d.Version})
}

// reloadDiag reads the diagnostics kept.
func (m *Model) reloadDiag() {
	if m.d.Diag == nil {
		return
	}
	ev, _ := m.d.Diag.Events()
	m.diagEvents.Set(ev)
}

// saveDiag saves a copy of the diagnostics where the user chooses, after
// they saw them (PRD 10.3).
func (m *Model) saveDiag() {
	if m.d.Diag == nil || m.d.SaveFile == nil {
		return
	}
	c := m.ctx
	go func() {
		path, err := m.d.SaveFile("keepin-diagnostik.txt")
		if err != nil || path == "" {
			return
		}
		err = m.d.Diag.Export(path)
		c.Post(func() {
			if err != nil {
				m.diagNote.Set("settings.diag.savefailed")
				return
			}
			m.diagNote.Set("settings.diag.saved")
		})
	}()
}

// clearDiag removes the diagnostics.
func (m *Model) clearDiag() {
	if m.d.Diag == nil {
		return
	}
	if err := m.d.Diag.Clear(); err != nil {
		m.diagNote.Set("settings.diag.clearfailed")
	} else {
		m.diagNote.Set("")
	}
	m.reloadDiag()
}

// diagLine is one diagnostic as the preview shows it.
func diagLine(e diag.Event) string {
	parts := []string{e.At.Local().Format("2006-01-02 15:04"), e.Kind}
	for _, f := range []string{e.Code, e.Platform, e.Stage, e.Version} {
		if f != "" {
			parts = append(parts, f)
		}
	}
	return strings.Join(parts, " · ")
}

// checkUpdate checks for a newer Keepin now (Periksa sekarang), off the
// window's thread; with download, a newer one is downloaded and verified too,
// unless its download failed or was taken away and waits to be tried again.
// One already here is only verified.
func (m *Model) checkUpdate(download bool) {
	if m.d.Updates == nil || !m.d.Updates.On() || m.updBusy.Peek() != "" {
		return
	}
	m.updBusy.Set("settings.update.checking")
	m.updErr.Set("")
	c := m.ctx
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		a, err := m.d.Updates.Check(ctx)
		stage := "check"
		st := m.d.Updates.State()
		if err == nil && a != nil && download && !m.d.Linux && (st.Ready != "" || st.TriedAt.IsZero() || m.d.Updates.DownloadDue()) {
			stage = "fetch"
			// Shown as found at once, not only once it is downloaded.
			c.Post(func() {
				m.setUpd(st)
				m.updBusy.Set("settings.update.downloading")
			})
			dctx, dcancel := context.WithTimeout(context.Background(), 30*time.Minute)
			_, err = m.d.Updates.Download(dctx, m.updProgress)
			dcancel()
		}
		c.Post(func() { m.updEnded(err, stage) })
	}()
}

// downloadUpdate downloads the newer Keepin found, off the window's thread.
func (m *Model) downloadUpdate() {
	if m.d.Updates == nil || m.updBusy.Peek() != "" {
		return
	}
	m.updBusy.Set("settings.update.downloading")
	m.updErr.Set("")
	c := m.ctx
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		_, err := m.d.Updates.Download(ctx, m.updProgress)
		c.Post(func() { m.updEnded(err, "fetch") })
	}()
}

// updOffer is the newer Keepin the update banner tells of: found, and newer
// than the one whose banner was closed; nil for none. A closed version that
// cannot be read counts as none.
func (m *Model) updOffer() *update.Artifact {
	st := m.upd.Get()
	if st.Available == nil {
		return nil
	}
	if d := m.updClosed.Get(); d != "" {
		if c, err := update.CompareVersions(st.Available.Version, d); err == nil && c <= 0 {
			return nil
		}
	}
	return st.Available
}

// updTitle is the update banner's title: the version and its size.
func updTitle(l i18n.Lang, a *update.Artifact) string {
	if a == nil {
		return ""
	}
	return i18n.F(l, "update.banner.title", a.Version, i18n.Size(l, a.Size))
}

// updReady tells that the newer Keepin found is downloaded.
func (m *Model) updReady() bool {
	st := m.upd.Get()
	return st.Available != nil && st.Ready != ""
}

// setUpd shows an update state. An update that became ready is announced as
// such, and takes the button that downloaded it out of the banner: a keyboard
// focus in it moves to the link field, never to the one that restarts Keepin.
func (m *Model) setUpd(st update.State) {
	before, was := m.updOffer(), m.updReady()
	focused := m.updBanner.FocusWithin()
	m.upd.Set(st)
	now := m.updOffer()
	turned := !was && m.updReady()
	if before != nil && focused && (now == nil || turned) {
		m.inputEl.Focus()
	}
	if now == nil {
		return
	}
	if turned && before != nil {
		m.updTold = now.Version
		m.ctx.Announce(m.now("settings.update.ready", now.Version))
		return
	}
	m.tellUpdate()
}

// tellUpdate announces the version the banner tells of, once (PRD 5.8).
// In Settings the status of the check says it already.
func (m *Model) tellUpdate() {
	if a := m.updOffer(); a != nil && a.Version != m.updTold {
		m.updTold = a.Version
		if m.screen.Peek() != scrSettings {
			m.ctx.Announce(m.offerTitle(m.lang.Peek(), a))
		}
	}
}

// dismissUpdate closes the update banner for the version it tells of
// (Tutup), kept in settings.json; not saved, which is announced and told,
// it stays closed for this run.
// A download goes on, and Settings offers the update as before.
func (m *Model) dismissUpdate() {
	a := m.updOffer()
	if a == nil {
		return
	}
	m.updClosed.Set(a.Version)
	if m.hasInput {
		m.inputEl.Focus()
	}
	if m.d.Settings == nil {
		return
	}
	if err := m.update(func(s *settings.Settings) { s.UpdateDismissed = a.Version }); err != nil {
		m.ctx.Announce(m.saveErr.Peek())
	}
}

// seeUpdate opens Settings at Pembaruan, where the download's progress is.
func (m *Model) seeUpdate() {
	m.toUpdates = true
	m.goTo(scrSettings)
}

// openNotes opens a release's notes in the browser.
func (m *Model) openNotes(url string) {
	if m.d.OpenURL == nil || url == "" {
		return
	}
	const failed = "settings.update.notes.failed"
	if err := m.d.OpenURL(url); err != nil {
		m.updErr.Set(failed)
		m.ctx.Announce(m.now(failed))
	} else if m.updErr.Peek() == failed {
		m.updErr.Set("")
	}
}

// showWhatsNew shows the running version's notes again (Apa yang baru).
func (m *Model) showWhatsNew() {
	if r, ok := releasenotes.Get(m.d.Version); ok {
		m.whatsNewOf = []releasenotes.Release{r}
		m.whatsNew.Set(true)
	}
}

// setAutoUpdate saves whether Keepin checks for updates by itself.
func (m *Model) setAutoUpdate(on bool) {
	m.autoUpd.Set(on)
	if m.d.Settings == nil {
		return
	}
	_ = m.update(func(s *settings.Settings) { s.AutoUpdate = &on })
}

// AutoCheck checks for an update when that is due and the user
// lets Keepin check by itself; the host calls it once the window shows,
// so it never holds up the start (PRD 9.4). Between two checks, a download
// that did not finish is tried again.
func (a *App) AutoCheck(due bool) {
	a.m.tellUpdate() // one found by an earlier run
	switch {
	case !a.m.autoUpd.Peek():
	case due:
		a.m.checkUpdate(true)
	case a.m.d.Updates != nil && a.m.d.Updates.DownloadDue():
		a.m.downloadUpdate()
	}
}

// updProgress hears a download's bytes, from its goroutine.
func (m *Model) updProgress(done, total int64) {
	if total <= 0 {
		return
	}
	share := float64(done) / float64(total)
	m.ctx.Post(func() { m.updDone.Set(share) })
}

// updEnded shows where a check or download ended, and keeps a diagnostic
// of a failure (PRD 10.3).
func (m *Model) updEnded(err error, stage string) {
	m.updBusy.Set("")
	m.updDone.Set(-1)
	m.setUpd(m.d.Updates.State())
	if err == nil {
		return
	}
	m.updErr.Set("settings.update.failed")
	if stage == "fetch" && m.updOffer() != nil {
		m.ctx.Announce(m.now("settings.update.failed"))
	}
	if m.d.Diag != nil {
		_ = m.d.Diag.Record(diag.Event{Kind: "update", Code: "update_failed", Platform: "keepin", Stage: stage, Version: m.d.Version})
	}
}
