// Command keepin is Keepin Desktop: the native MyGo interface over the
// shared engine. It is a host (ARCHITECTURE.md): it picks the storage, the
// settings file, the system dialogs and the window, and wires them to the
// core and the UI.
package main

import (
	"bytes"
	"context"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.2.0-phase2-dev"

func main() {
	// One instance controls the queue of a profile (PRD 10.2): a second
	// launch brings the first window forward and exits.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := kui.RegisterFonts(); err != nil {
		log.Printf("keepin: Figtree not registered (%v); the system font is used", err)
	}

	store := &settings.Store{Replace: hostfs.Replace}
	// KEEPIN_DATA_DIR gives a test or benchmark its own profile (PRD 12.2),
	// so it never reads or writes the user's.
	dataDir := os.Getenv("KEEPIN_DATA_DIR")
	if dataDir == "" {
		dataDir, _ = hostfs.DataDir()
	}
	if dataDir != "" {
		store.Path = filepath.Join(dataDir, "settings.json")
	}
	initial, loadErr := settings.Defaults(), error(nil)
	if store.Path != "" {
		initial, loadErr = store.Load()
	}
	downloads, err := hostfs.DownloadsDir()
	if err != nil {
		downloads, _ = os.UserHomeDir()
	}
	defaultDir := filepath.Join(downloads, "Keepin")

	eng := engine.New(hostfs.Local{})
	mgr := jobs.New(eng, initial.MaxActive)

	var win *mygo.Window
	var app *kui.App
	quit := func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = mgr.Shutdown(ctx) // temporary files of each job go with it
			win.Update(func() { win.Destroy() })
		}()
	}

	deps := kui.Deps{
		Looker:     eng,
		Jobs:       mgr,
		Settings:   store,
		Initial:    initial,
		LoadErr:    loadErr,
		DefaultDir: defaultDir,
		ChooseFolder: func(current string) (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: win, DefaultPath: current, Directory: true,
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		Reveal:     hostfs.Reveal,
		Writable:   writable,
		Appearance: appearance,
		Version:    version,
	}
	appearance(initial.Theme) // the first frame already in it

	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Keepin",
			Width:     960,
			Height:    680,
			MinWidth:  560,
			MinHeight: 420,
			Content:   ui.View(kui.View(deps, func(a *kui.App) { app = a }, quit)),
		})
		if icon := appIcon(); icon != nil {
			_ = win.SetIcon(icon)
		}
		// Closing with jobs running asks first, the safe choice focused
		// (PRD 4.4).
		win.OnClose(func(e *mygo.CloseEvent) {
			if app != nil && app.Running() {
				e.PreventDefault()
				win.Update(app.AskClose)
			}
		})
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

// appIcon draws Keepin's mark for the title bar and taskbar.
func appIcon() []byte {
	img := ui.Render(func() {
		ui.Column().Style(s.Width(64), s.Height(64), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Hex("#15110C")), s.Radius(16)).Children(func() {
			kui.LogoMark(s.Hex("#FFFFFF"), 44)
		})
	}, 64, 64, 1)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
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
