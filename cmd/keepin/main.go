// Command keepin is Keepin Desktop: the native MyGo interface over the
// shared engine. It is a host (ARCHITECTURE.md): it picks the storage, the
// settings file, the system dialogs and the window, and wires them to the
// core and the UI.
package main

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/dataclean"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/hostexec"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/netroute"
	"keepin.my.id/desktop/internal/owned"
	"keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/selfupdate"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
	"keepin.my.id/desktop/internal/update"
	"keepin.my.id/desktop/internal/watch"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.5.0-phase5-dev"

// The update channel, set at build time (PRD 9.4, 15): the keys whose
// public halves verify the signed manifests, and optionally another
// address for them ({channel} is replaced by stable, or by beta in a
// pre-release):
//
//	-X main.updateKeys=<base64 Ed25519 public key>[,…]
//	-X main.updateThreshold=1
//	-X main.updateURL=https://…/{channel}.json
//
// Without keys the build checks nothing and fetches nothing for updates.
// Without an address it reads the manifests in Keepin's repository
// (update.Official); their apps are its GitHub Releases' assets.
var updateURL, updateKeys, updateThreshold string

func main() {
	// A Keepin that is about to replace this one asks it only to start and
	// tell its version; nothing is read or written (PRD 9.4).
	if len(os.Args) == 2 && os.Args[1] == selfupdate.ProbeArg {
		fmt.Println(version)
		return
	}
	// The uninstaller's clean-up, asked for by the user: only the files
	// Keepin manages in its data folder go (PRD 9.4, U18).
	if len(os.Args) == 3 && os.Args[1] == removeDataArg {
		os.Exit(removeData(os.Args[2]))
	}
	// Started by a Keepin that is closing (after an update, or taking one
	// back): it holds the single-instance lock until it ends.
	if len(os.Args) == 3 && os.Args[1] == selfupdate.WaitArg {
		if pid, err := strconv.Atoi(os.Args[2]); err == nil {
			selfupdate.WaitFor(pid, 15*time.Second)
		}
	}
	// One instance controls the queue of a profile (PRD 10.2): a second
	// launch brings the first window forward and exits.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	store := &settings.Store{Replace: hostfs.Replace, Language: func() string { return string(i18n.Best(mygo.App.PreferredLanguages())) }}
	// KEEPIN_DATA_DIR gives a test or benchmark its own profile (PRD 12.2),
	// so it never reads or writes the user's.
	dataDir := os.Getenv("KEEPIN_DATA_DIR")
	if dataDir == "" {
		dataDir, _ = hostfs.DataDir()
	}
	if dataDir != "" {
		// Made here, for the user alone: what is saved is nobody else's. One
		// that is there stays as it is, and a failure shows as it is written to.
		_ = os.MkdirAll(dataDir, 0o700)
		store.Path = filepath.Join(dataDir, "settings.json")
	}

	// A new version is put in place when Keepin closes and taken back if
	// it does not start (PRD 9.4). That is settled first: a version taken
	// back ends here, before it reads anything. apply is nil where Keepin
	// does not replace itself.
	var apply *selfupdate.Updater
	var notice *selfupdate.Notice
	if dataDir != "" && replacesItself {
		exe, err := os.Executable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			exe = ""
		}
		apply = selfupdate.New(selfupdate.Config{Exe: exe, Dir: filepath.Join(dataDir, "updates"), Running: version,
			Replace: hostfs.Replace, Probe: selfupdate.RunProbe, Launch: selfupdate.Launch})
		var exit bool
		if exit, notice = apply.Begin(); exit {
			return // the earlier version is starting in this one's place
		}
	}
	if err := kui.RegisterFonts(); err != nil {
		log.Printf("keepin: Figtree not registered (%v); the system font is used", err)
	}
	initial, loadErr := settings.Defaults(), error(nil)
	// What's New: the notes of the versions after the one that ran here
	// before, shown once; none for a new profile. Recorded once per
	// version, so a normal start writes nothing.
	var whatsNew []releasenotes.Release
	if store.Path != "" {
		initial, loadErr = store.Load()
		if loadErr == nil {
			if prev, fresh, err := store.NoteVersion(version, time.Now()); err == nil && !fresh {
				whatsNew = releasenotes.Since(prev, version)
			}
			initial = store.Current()
		}
	}
	downloads, err := hostfs.DownloadsDir()
	if err != nil {
		downloads, _ = os.UserHomeDir()
	}
	defaultDir := filepath.Join(downloads, "Keepin")

	eng := engine.New(hostfs.Local{})
	eng.PlaysH265 = hostfs.PlaysH265
	readyRoute(eng.Net, dataDir, initial.Network)
	mgr := jobs.New(eng, initial.MaxActive)

	// Local diagnostics: codes, platforms, stages and versions only
	// (PRD 10.1, 10.3).
	var diagLog *diag.Log
	if dataDir != "" {
		diagLog = &diag.Log{Dir: filepath.Join(dataDir, "logs")}
		_ = diagLog.Record(diag.Event{Kind: "start", Version: version})
	}

	// The queue and the history kept between runs (PRD 10.1). A newer
	// Keepin's file is never written; a damaged one is kept beside the
	// first save.
	var hist *history.Store
	var histErr, queueErr error
	var saved jobs.Saved
	if dataDir != "" {
		hist = history.New(filepath.Join(dataDir, "history.json"), hostfs.Replace)
		histErr = hist.Load()
		queue := jobs.NewFileStore(filepath.Join(dataDir, "queue.json"), hostfs.Replace)
		saved, queueErr = queue.Load()
		mgr.Store = queue
	}
	mgr.OnDone = func(j jobs.Job) {
		// Once per job, and only while history is on (PRD 5.5, 10.2).
		if hist == nil || !store.Current().KeepHistory() {
			return
		}
		if err := hist.Add(historyEntry(j, time.Now().UTC())); err != nil {
			log.Printf("keepin: history: %v", err)
		}
	}

	// The optional components live in the data folder; nothing of them is
	// installed or fetched at start (PRD 9.1).
	// The data folder's one ledger of Keepin's own files, shared by every
	// writer there: only what it proves is Keepin's is ever removed
	// (Codex review RC2-01, RC2-02).
	var ledger *owned.Ledger
	if dataDir != "" {
		ledger = owned.Open(dataDir, hostfs.Replace)
	}
	// The pictures of the queue and the history, kept beside them.
	var pics *pictures.Store
	if ledger != nil {
		pics = pictures.New(ledger, hostfs.Replace)
		mgr.Found = func(j jobs.Job, media *platform.Media) {
			pics.Fetch(j.Key, func(ctx context.Context, accept func([]byte) error) ([]byte, error) {
				return eng.Picture(ctx, media, accept)
			})
		}
	}
	var comps *components.Manager
	// Why yt-dlp cannot be set up, when no component manager can be made:
	// search and downloads then stay held (PRD 4.3).
	compsErr := error(apperr.New(apperr.StateWriteFailed, "no data folder"))
	var compMu sync.Mutex
	lastComp := map[components.Name]string{}
	if dataDir != "" {
		runner := hostexec.Runner{}
		c, err := components.New(components.Config{Dir: dataDir, HTTP: eng.Net.Client(), Runner: runner,
			Decisions: decisions{store}, Replace: hostfs.Replace, Owned: ledger})
		if err != nil {
			log.Printf("keepin: components unavailable: %v", err)
			compsErr = err
			if apperr.CodeOf(err) == "" || apperr.CodeOf(err) == apperr.Internal {
				compsErr = apperr.Wrap(apperr.StateWriteFailed, err, "opening the component record")
			}
		} else {
			compsErr = nil
			comps = c
			eng.Tools, eng.Runner = comps, runner
			eng.YtDlp = &ytdlp.Client{Runner: runner, Tools: comps, HTTP: eng.HTTP, Net: eng.Net, RetryIPFamilies: true}
			mgr.Missing = func(tool string) bool {
				return !comps.Status(components.Name(tool)).Usable()
			}
			// yt-dlp is required for every search and download, YouTube's
			// included (PRD 4.3, owner 2026-12-19): the queue waits for it.
			mgr.Required = string(components.YtDlp)
			comps.OnChange(func(st components.Status) {
				if diagLog != nil {
					// Each failure once, not at every notice it stays in.
					seen := ""
					if st.Err != nil {
						seen = string(apperr.CodeOf(st.Err)) + "/" + string(st.Phase)
					}
					compMu.Lock()
					fresh := seen != "" && lastComp[st.Name] != seen
					lastComp[st.Name] = seen
					compMu.Unlock()
					if fresh {
						_ = diagLog.Record(diag.Event{Kind: "component", Code: string(apperr.CodeOf(st.Err)), Platform: string(st.Name), Stage: string(st.Phase), Version: version})
					}
				}
				if st.Usable() {
					mgr.ToolReady(string(st.Name))
				}
			})
			// yt-dlp's files are checked against their hashes before search
			// opens, off the window's thread and running no process
			// (PRD 4.3, U26).
			comps.Verify(components.YtDlp)
		}
	}

	if comps == nil {
		// Without a component manager yt-dlp cannot be set up: nothing is
		// looked up or transferred (PRD 4.3).
		mgr.Required = string(components.YtDlp)
		mgr.Missing = func(string) bool { return true }
	}

	// Put back what an earlier run left, before the window shows it: it
	// waits for the user before using the network (PRD 4.4).
	mgr.Restore(saved)

	var win *mygo.Window
	var app *kui.App
	quit := func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = mgr.Shutdown(ctx) // each job stops to go on at the next start
			win.Update(func() { win.Destroy() })
		}()
	}

	// While a job works the computer stays awake; the screen may turn off.
	downloading := &awake{ask: func() func() { return mygo.Power.KeepAwake("Downloading", false) }}
	mygo.App.OnQuit(downloading.close)

	var letSleep func() // while a video plays
	deps := kui.Deps{
		Network: eng.Net,
		NetworkChanged: func() {
			go func() {
				eng.NetworkChanged()
				mgr.NetworkBack() // what waited may go on by the new way
			}()
		},
		ComponentsErr: compsErr,
		Looker:        eng,
		Components:    uiComponents(comps),
		Jobs:          mgr,
		Settings:      store,
		Initial:       initial,
		LoadErr:       loadErr,
		DefaultDir:    defaultDir,
		ChooseFolder: func(current string) (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: win, DefaultPath: current, Directory: true,
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		ChoosePicture: func() (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: win, Filters: []mygo.FileFilter{{Name: "JPEG, PNG, WebP", Extensions: []string{"jpg", "jpeg", "png", "webp"}}},
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		Reveal:      reveal,
		Play:        play,
		ReadPicture: hostfs.ReadPicture,
		Playback: func(path string) (kui.Playback, error) {
			// The player would call a file that is gone one it cannot decode.
			if err := hostfs.MediaFile(path); err != nil {
				return nil, err
			}
			v, err := video.Open(path)
			if err != nil {
				return nil, err
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".m4a", ".mp3", ".webm": // which Keepin saves for Opus alone
				return kui.SystemSound(v, win.Update), nil
			}
			return kui.SystemPlayback(v), nil
		},
		Stream: func(ctx context.Context, address string) (func() (kui.Playback, error), error) {
			stop := func() {}
			if strings.Contains(address, ".m3u8") || strings.Contains(address, "/manifest/hls") {
				// Windows' player stalls on YouTube's own playlist.
				relay, err := watch.Open(ctx, eng.HTTP, address)
				if err != nil {
					return nil, err
				}
				address, stop = relay.URL(), relay.Close
			}
			return func() (kui.Playback, error) {
				v, err := video.OpenURL(address)
				if err != nil {
					stop()
					return nil, err
				}
				return streamed{kui.SystemPlayback(v), stop}, nil
			}, nil
		},
		FullScreen: func(on bool) {
			if win != nil {
				win.SetFullScreen(on)
			}
		},
		Awake: func(on bool) {
			release := letSleep
			letSleep = nil
			if on {
				letSleep = mygo.Power.KeepAwake("Playing a video", true)
			}
			if release != nil {
				release()
			}
		},
		Working: downloading.set,
		Focused: func() bool { return win != nil && win.IsFocused() },
		Notify: func(title, body, key string) {
			go func() {
				opts := mygo.NotificationOptions{ID: "queue", Title: title, Body: noticeBody(body)}
				if pics != nil && key != "" {
					opts.Image = pics.Get(key)
				}
				n := mygo.NewNotification(opts)
				n.OnClick(func() {
					win.Show()
					win.Focus()
					if app != nil {
						win.Update(app.ShowQueue)
					}
				})
				_ = n.Show() // a system without them shows none
			}()
		},
		Progress: func(active bool, share float64) {
			if win == nil {
				return
			}
			p := mygo.ProgressBar{}
			if active {
				p.State, p.Value = mygo.ProgressIndeterminate, 0
				if share >= 0 {
					p.State, p.Value = mygo.ProgressNormal, share
				}
			}
			win.SetProgressBar(p)
		},
		Writable:   writable,
		Appearance: appearance,
		Version:    version,
		WhatsNew:   whatsNew,
		OpenURL:    openURL,
		Linux:      product == update.Linux,
		HistoryErr: histErr,
		QueueErr:   queueErr,
		SaveFile: func(name string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: name})
		},
		Exists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
	}
	if hist != nil {
		deps.History = hist
	}
	if pics != nil {
		deps.Pictures = pics
		deps.Backdrop = pictures.NewBackdrop(ledger, hostfs.Replace)
	}
	if diagLog != nil {
		deps.Diag = diagLog
	}
	var updates *update.Checker
	// restart is Mulai ulang sekarang; shown, that the window came up;
	// ending, that Windows ends the session (nothing is started then).
	var restart, shown, ending atomic.Bool
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding {
			ending.Store(true)
		}
	})
	if dataDir != "" {
		keys, kerr := update.ParseKeys(updateKeys, updateThreshold)
		if kerr != nil && (updateURL != "" || updateKeys != "") {
			log.Printf("keepin: updates off: %v", kerr) // a doubtful build checks nothing
		}
		updDir := filepath.Join(dataDir, "updates")
		var skip func(update.Artifact) bool
		if apply != nil {
			if r := apply.Record(); r.Failed != "" {
				deps.ApplyFailed = [2]string{r.Failed, r.FailedVersion}
			}
			skip = func(a update.Artifact) bool { return apply.Refused(a.SHA256) }
		}
		if notice != nil {
			deps.RolledBack = [2]string{notice.Failed, notice.Back}
			if diagLog != nil {
				_ = diagLog.Record(diag.Event{Kind: "update", Code: string(apperr.Internal), Stage: "apply", Version: notice.Failed})
			}
		}
		manifests := updateURL
		if manifests == "" {
			manifests = update.Official
		}
		updates = update.New(update.Config{URL: manifests, Keys: keys, Product: product, Running: version, HTTP: eng.Net.Client(),
			Dir: updDir, Replace: hostfs.Replace, Skip: skip, Owned: ledger})
		deps.Updates = updates
		// An update being downloaded stops with nothing left of it, also as
		// Windows ends the session, when Run may not return.
		mygo.App.OnQuit(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = updates.Shutdown(ctx)
		})
		if updates.On() && apply != nil && apply.Exe() != "" {
			deps.Restart = func() {
				restart.Store(true)
				win.Close()
			}
		}
	}
	appearance(initial.Theme) // the first frame already in it

	// drawing ends when Keepin closes, and drawn once the last picture made
	// from a saved file is written.
	drawing, stopDrawing := context.WithCancel(context.Background())
	var drawn sync.WaitGroup

	// The window comes back as it was last closed. Without a data folder
	// nothing of it is kept.
	var place *windowStore
	stateKey := ""
	if dataDir != "" {
		place, stateKey = newWindowStore(filepath.Join(dataDir, "window.json"), hostfs.Replace), windowKey
		mygo.App.SetWindowStateStore(place)
		// Also as Windows ends the session, when Run may not return.
		mygo.App.OnQuit(func() { place.wait(time.Second) })
	}

	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Keepin",
			Width:     windowWidth,
			Height:    windowHeight,
			MinWidth:  windowMinWidth,
			MinHeight: windowMinHeight,
			StateKey:  stateKey,
			Content:   ui.View(kui.View(deps, func(a *kui.App) { app = a }, quit)),
		})
		if place != nil {
			place.watch(win)
		}
		if icon := appIcon(); icon != nil {
			_ = win.SetIcon(icon)
		}
		// A new version that showed its window, and still answers on its
		// window's thread 10 s later, came up.
		shown.Store(true)
		if apply != nil {
			time.AfterFunc(10*time.Second, func() { win.Update(apply.MarkHealthy) })
		}
		// Closing with jobs running asks first, the safe choice focused
		// (PRD 4.4).
		win.OnClose(func(e *mygo.CloseEvent) {
			if app != nil && app.Running() {
				// A restart is only for a close with no job running.
				restart.Store(false)
				askClose(win, e, app.AskClose)
			}
		})
		// An update check at each start, once the window shows: it never
		// holds up the start. Then hourly while open (PRD 9.4).
		if updates != nil && updates.On() {
			check := func() {
				due := updates.Due()
				win.Update(func() {
					if app != nil {
						app.AutoCheck(due)
					}
				})
			}
			check()
			go func() {
				for range time.Tick(time.Hour) {
					check()
				}
			}()
		}
		// Videos saved without a picture get one made from the file, on this
		// computer alone, once the window has settled.
		if hist != nil && pics != nil {
			drawn.Go(func() {
				select {
				case <-drawing.Done():
				case <-time.After(3 * time.Second):
					if draw := drawer(comps, hostexec.Runner{}); draw != nil {
						drawMissing(drawing, pics, hist, store, draw)
					}
				}
			})
		}
		mygo.App.OnSecondInstance(func(args []string, workingDir string) {
			win.Update(func() {
				win.Show()
				win.Focus()
			})
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	stopDrawing()
	// The window is gone: the queue is written once more, so its last
	// change is kept whatever closed the window.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// A component download stops as the jobs do, its confirmed bytes kept
	// to go on at the next start (Codex review B1-01). Both stop at once,
	// so neither takes the other's time.
	compsDone := make(chan struct{})
	go func() {
		defer close(compsDone)
		if comps != nil {
			_ = comps.Shutdown(ctx)
		}
	}()
	stopped := mgr.Shutdown(ctx) == nil
	<-compsDone
	drawn.Wait() // at most the one picture being written
	if apply == nil {
		return
	}
	if shown.Load() {
		apply.MarkHealthy() // closed normally, after its window came up
	}
	// A verified download is put in place once the queue is done and every
	// job stopped (PRD 9.4: downloads left keep it for a later close), and
	// never while Windows ends the session.
	if ready, a, ok := updates.ReadyToApply(); ok && stopped && !ending.Load() && queueDone(mgr.Snapshot()) {
		actx, acancel := context.WithTimeout(context.Background(), time.Minute)
		err := apply.Apply(actx, ready, *a)
		acancel()
		if err != nil {
			log.Printf("keepin: update not applied: %v", err)
			if diagLog != nil {
				_ = diagLog.Record(diag.Event{Kind: "update", Code: string(apperr.Internal), Stage: "apply", Version: a.Version})
			}
		}
	}
	// Mulai ulang sekarang starts Keepin again: the new version, or this
	// one when the update could not be put in place.
	if restart.Load() && !ending.Load() {
		_ = apply.Restart()
	}
}

// drawMissing gives the videos of the history that have no picture one made
// from the saved file. With the history off nothing is added to what is kept.
func drawMissing(ctx context.Context, pics *pictures.Store, hist *history.Store, store *settings.Store, draw pictures.Draw) {
	var files []pictures.Saved
	for _, e := range hist.Entries() {
		files = append(files, pictures.Saved{Key: e.Key, Path: e.Path})
	}
	pics.Fill(ctx, files, func(key string) bool { return store.Current().KeepHistory() && hist.Has(key) }, draw)
}

// removeDataArg asks Keepin to remove its managed data and exit.
const removeDataArg = "-keepin-remove-data"

// removeData removes the files Keepin manages in dir, refusing a path
// that cannot be a data folder (empty, relative, a drive's root).
func removeData(dir string) int {
	clean := filepath.Clean(dir)
	if dir == "" || !filepath.IsAbs(clean) || filepath.Dir(clean) == clean {
		fmt.Fprintln(os.Stderr, "keepin: not a data folder:", dir)
		return 2
	}
	rep, err := dataclean.Remove(clean)
	_ = netroute.Clear(secrets(clean))
	fmt.Printf("removed %d files, kept %d\n", len(rep.Removed), len(rep.Kept))
	if err != nil {
		fmt.Fprintln(os.Stderr, "keepin:", err)
		return 1
	}
	return 0
}

// queueDone reports whether no job is left to finish.
func queueDone(js []jobs.Job) bool {
	for _, j := range js {
		if !j.State.Finished() {
			return false
		}
	}
	return true
}

// historyEntry is what the history keeps of a job finished at the time given.
func historyEntry(j jobs.Job, at time.Time) history.Entry {
	return history.Entry{Key: j.Key, Title: j.Title, Platform: j.Platform, Format: formatName(j),
		Ext: filepath.Ext(j.Path), Size: j.Size, Path: j.Path, Files: history.Names(j.Paths), At: at,
		Author: j.Author, Seconds: int(j.Lasts().Round(time.Second).Seconds()), Part: j.Part}
}

// formatName describes a result for the history, the same in every
// language: "MP4 · 1080p", "MP3".
func formatName(j jobs.Job) string {
	if j.Option.Kind == planner.Photo {
		return history.Types(j.Paths)
	}
	name := strings.ToUpper(strings.TrimPrefix(filepath.Ext(j.Path), "."))
	if j.Option.Kind == planner.Video && j.Option.Class > 0 {
		name += fmt.Sprintf(" · %dp", j.Option.Class)
	}
	return name
}

// writable checks that a folder takes new files.
func writable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".keepin-write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// appIcon is Keepin's icon for the title bar and taskbar.
func appIcon() []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, kui.AppIcon(64)); err != nil {
		return nil
	}
	return buf.Bytes()
}

// appearance sets the app's light or dark appearance from the theme
// setting, which Windows also uses for the title bar.
func appearance(theme string) {
	switch theme {
	case settings.ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case settings.ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// decisions keeps the component decisions in settings.json, through the
// store's single writer (PRD 10.1, 10.2).
type decisions struct{ st *settings.Store }

func (d decisions) Decision(n components.Name) (components.Decision, string) {
	c := d.st.Current().Components[string(n)]
	return components.Decision(c.Decision), c.Publisher
}

func (d decisions) SetDecision(n components.Name, dec components.Decision, publisher string) error {
	_, err := d.st.Update(func(s *settings.Settings) {
		if s.Components == nil {
			s.Components = map[string]settings.Choice{}
		}
		if dec == components.Undecided {
			delete(s.Components, string(n))
			return
		}
		s.Components[string(n)] = settings.Choice{Decision: string(dec), Publisher: publisher}
	})
	return err
}

// uiComponents gives the interface the manager, or none.
func uiComponents(c *components.Manager) kui.Components {
	if c == nil {
		return nil
	}
	return c
}

// streamed is a video that something else serves while it plays.
type streamed struct {
	kui.Playback
	stop func()
}

func (s streamed) Close() {
	s.Playback.Close()
	s.stop()
}
