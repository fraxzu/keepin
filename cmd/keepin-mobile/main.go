// Command keepin-mobile runs Keepin's native Go downloader on Android.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	kui "keepin.my.id/desktop/internal/ui"
)

func main() {
	mygo.App.WhenReady(func() {
		if err := kui.RegisterFonts(); err != nil {
			log.Print(err)
		}
		root, err := mygo.App.Path(mygo.PathUserData)
		if err != nil || root == "" {
			log.Fatal("Keepin storage unavailable")
		}
		a := newApp(filepath.Join(root, "media"))
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Keepin", Width: 392, Height: 820, Content: ui.View(a.view)})
		w.OnClosed(a.stop)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type app struct {
	dir           string
	engine        *engine.Engine
	post          func(func())
	input, status *ui.Signal[string]
	busy          *ui.Signal[bool]
	progress      *ui.Signal[float64]
	lookup        *ui.Signal[*engine.Lookup]
	selected      *ui.Signal[int]
	files         *ui.Signal[[]os.FileInfo]
	cancel        context.CancelFunc
}

func newApp(dir string) *app {
	a := &app{
		dir: dir, engine: engine.New(hostfs.Local{}),
		input: ui.NewSignal(""), status: ui.NewSignal(""),
		busy: ui.NewSignal(false), progress: ui.NewSignal(-1.0),
		lookup: ui.NewSignal[*engine.Lookup](nil), selected: ui.NewSignal(0),
		files: ui.NewSignalFunc[[]os.FileInfo](nil, func(_, _ []os.FileInfo) bool { return false }),
	}
	a.refresh()
	return a
}

// Work directories, symlinks and empty reservations are not completed files.
func (a *app) refresh() {
	entries, err := os.ReadDir(a.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.status.Set("Penyimpanan Keepin tidak bisa dibuka.")
		return
	}
	var files []os.FileInfo
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if f, err := e.Info(); err == nil && f.Size() > 0 {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].ModTime().After(files[j].ModTime()) })
	a.files.Set(files)
}

func (a *app) stop() {
	if a.cancel != nil {
		a.cancel()
	}
}
func (a *app) start() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.progress.Set(-1)
	a.busy.Set(true)
	return ctx
}
func (a *app) finish(err error) {
	a.stop()
	a.cancel = nil
	a.busy.Set(false)
	a.status.Set(message(err))
}
func message(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled) || apperr.CodeOf(err) == apperr.Canceled:
		return "Dibatalkan."
	case apperr.CodeOf(err) == apperr.ToolRequired:
		return "Video ini perlu komponen tambahan yang belum tersedia di Android."
	default:
		return i18n.Error(i18n.ID, apperr.CodeOf(err))
	}
}
func available(opts []planner.Option) []planner.Option {
	var out []planner.Option
	for _, opt := range opts {
		if opt.Tool == "" && len(opt.Streams) > 0 {
			out = append(out, opt)
		}
	}
	return out
}
func (a *app) check() {
	if a.busy.Peek() {
		return
	}
	a.lookup.Set(nil)
	l, err := link.ParseText(a.input.Peek())
	if err != nil {
		a.status.Set(message(err))
		return
	}
	if l.Platform != link.YouTube {
		a.status.Set("Versi Android ini baru mendukung YouTube.")
		return
	}
	ctx := a.start()
	a.status.Set("Memeriksa tautan…")
	go func() {
		result, err := a.engine.Lookup(ctx, l.URL)
		if err == nil {
			result.Options = available(result.Options)
			if len(result.Options) == 0 {
				err = apperr.New(apperr.NoFormat, "no native formats")
			}
		}
		a.post(func() {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			a.finish(err)
			if err == nil {
				a.selected.Set(0)
				a.lookup.Set(result)
			}
		})
	}()
}
func (a *app) download() {
	r, i := a.lookup.Peek(), a.selected.Peek()
	if a.busy.Peek() || r == nil || i < 0 || i >= len(r.Options) {
		return
	}
	opt := r.Options[i]
	job := engine.Job{Media: r.Media, Option: opt, Dir: a.dir, AllowNoAudio: opt.NoAudio}
	ctx := a.start()
	a.status.Set("Memulai unduhan…")
	release := mygo.Power.KeepRunning("Keepin sedang mengunduh")
	go func() {
		defer release()
		_, err := a.engine.Run(ctx, job, func(p engine.Progress) {
			a.post(func() {
				if ctx.Err() != nil {
					return
				}
				fraction := -1.0
				if p.Stage == engine.StageDownloading && p.Total > 0 {
					fraction = float64(p.Done) / float64(p.Total)
				}
				a.progress.Set(fraction)
				a.status.Set(progressText(p))
			})
		})
		a.post(func() {
			a.finish(err)
			if err == nil {
				a.lookup.Set(nil)
				a.input.Set("")
				a.status.Set("Unduhan selesai. File tersimpan di Keepin.")
				a.refresh()
			}
		})
	}()
}
func progressText(p engine.Progress) string {
	switch p.Stage {
	case engine.StageMuxing:
		return "Menggabungkan video dan audio…"
	case engine.StageVerifying:
		return "Memeriksa file…"
	case engine.StageFinalizing:
		return "Menyimpan file…"
	}
	if p.Total <= 0 {
		return "Mengunduh · " + i18n.Size(i18n.ID, p.Done)
	}
	return fmt.Sprintf("Mengunduh %.0f%% · %s / %s", 100*float64(p.Done)/float64(p.Total), i18n.Size(i18n.ID, p.Done), i18n.Size(i18n.ID, p.Total))
}
