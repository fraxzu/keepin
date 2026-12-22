package main

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	kui "keepin.my.id/desktop/internal/ui"
)

func (a *app) queuePage() {
	scroll(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(touch), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			title(tr("Antrean", "Queue"))
			ui.Show(func() bool { return a.over() > 0 }, func() {
				button("ghost", nil, tr("Bersihkan selesai", "Clear finished"), a.clearFinished)
			})
		})
		ui.Show(func() bool { return len(a.jobs.Get()) > 0 }, func() {
			// Keyed by job, so that progress moves inside a card and never
			// takes a button from under a finger.
			ui.For(func() []int {
				var ids []int
				for _, j := range a.jobs.Get() {
					ids = append(ids, j.ID)
				}
				return ids
			}, func(id int) int { return id }, a.jobCard)
		}, func() {
			empty(kui.IconQueue, tr("Antrean kosong", "The queue is empty"), tr("Unduhan yang berjalan dan menunggu akan muncul di sini.", "Downloads under way and waiting show here."))
			button("secondary", kui.IconDownload, tr("Unduh dari tautan", "Download from a link"), func() { a.page.Set(pageDownload) }).Style(s.AlignSelf(s.Center))
		})
	})
}

func (a *app) over() int {
	n := 0
	for _, j := range a.jobs.Get() {
		if j.State == jobs.Done {
			n++
		}
	}
	return n
}

func (a *app) clearFinished() {
	for _, j := range a.queue.Snapshot() {
		if j.State == jobs.Done {
			a.queue.Remove(j.ID)
		}
	}
}

// job returns the queue's state of a job, zero once it left.
func (a *app) job(id int) jobs.Job {
	for _, j := range a.jobs.Get() {
		if j.ID == id {
			return j
		}
	}
	return jobs.Job{}
}

// stateBadge names the state a job is in, and the status color it has.
func stateBadge(j jobs.Job) (text, kind string) {
	switch j.State {
	case jobs.Waiting:
		return tr("Menunggu", "Waiting"), ""
	case jobs.Looking:
		return tr("Menyiapkan", "Preparing"), "info"
	case jobs.Downloading:
		return tr("Mengunduh", "Downloading"), "info"
	case jobs.Converting:
		return tr("Mengonversi", "Converting"), "info"
	case jobs.Muxing, jobs.Verifying, jobs.Finalizing:
		return tr("Memproses", "Processing"), "info"
	case jobs.Paused:
		return tr("Dijeda", "Paused"), "warning"
	case jobs.WaitingNetwork:
		return tr("Menunggu jaringan", "Waiting for network"), "warning"
	case jobs.Done:
		return tr("Berhasil", "Done"), "success"
	case jobs.Failed:
		return tr("Gagal", "Failed"), "error"
	case jobs.Canceled:
		return tr("Dibatalkan", "Canceled"), ""
	}
	return tr("Perlu tindakan", "Needs you"), "warning"
}

// about names the platform and the format chosen: "TikTok · 1080p · MP4".
func about(j jobs.Job) string {
	parts := []string{link.Platform(j.Platform).Name()}
	if j.HasOption {
		if j.Option.Kind == planner.Video && j.Option.Class > 0 {
			parts = append(parts, planner.ClassLabel(j.Option.Class))
		}
		parts = append(parts, strings.ToUpper(string(j.Option.Container)))
	}
	return strings.Join(parts, " · ")
}

// figures are the numbers of a transfer: bytes on the left, and the speed
// and time left on the right.
func figures(j jobs.Job) (bytes, pace string) {
	if j.State == jobs.Converting {
		return "", "" // the bytes are all here
	}
	bytes = size(j.Done)
	if j.Total > 0 {
		bytes += " / " + size(j.Total)
	}
	if j.State != jobs.Downloading {
		return bytes, ""
	}
	var parts []string
	if j.Speed > 0 {
		parts = append(parts, i18n.Speed(lang(), j.Speed))
	}
	if j.ETA > 0 {
		parts = append(parts, i18n.F(lang(), "state.remaining", i18n.Clock(j.ETA)))
	}
	return bytes, strings.Join(parts, " · ")
}

func jobMedia(j jobs.Job) string {
	if j.State == jobs.Done {
		return j.Path
	}
	return ""
}

func jobIcon(j jobs.Job) *ui.SVG {
	if j.HasOption && j.Option.Kind == planner.Audio {
		return iconMusic
	}
	return iconVideo
}

func (a *app) progress(id int) {
	ui.ProgressBar(func() float64 {
		switch j := a.job(id); {
		case j.State == jobs.Downloading, j.State == jobs.Converting, !j.State.Busy():
			return share(j)
		}
		return -1
	}).Style(s.Width(s.Fill), s.Height(6)).Label(tr("Progres unduhan", "Download progress"))
}

// moved tells that there is something to show of a transfer.
func moved(j jobs.Job) bool {
	return j.State.Busy() || j.Total > 0 && j.Done > 0 && !j.State.Finished()
}

// share is what is done of the step a job is at, or -1 while unknown.
func share(j jobs.Job) float64 {
	if j.State == jobs.Converting {
		return j.Converted
	}
	return j.Fraction()
}

func percent(j jobs.Job) string {
	if f := share(j); f >= 0 {
		return number(int(100*f)) + "%"
	}
	return ""
}

// jobLine is a job in short, for the first page.
func (a *app) jobLine(id int) {
	at := ui.Untrack(func() jobs.Job { return a.job(id) })
	ui.ButtonBase().Style(cardStyle(), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Pressed(s.Background(s.Palette.SurfaceHover))).
		OnClick(func() { a.page.Set(pageQueue) }).Label(func() string { j := a.job(id); return j.Title + ". " + jobText(j) }).Children(func() {
		a.thumbnail(at.Key, "", jobIcon(at), 52)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(6)).Children(func() {
			ui.Text(func() string { return a.job(id).Title }).Style(font(14), s.FontWeight(s.Semibold), s.MaxLines(1), s.Ellipsis("…"))
			a.progress(id)
			ui.Text(func() string { return jobText(a.job(id)) }).Style(mutedText(), s.MaxLines(1), s.Ellipsis("…"))
		})
	})
}

func (a *app) jobCard(id int) {
	at := ui.Untrack(func() jobs.Job { return a.job(id) })
	ui.Column().Style(cardStyle()).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.DynamicOn(func() string { return jobMedia(a.job(id)) }, func(media string) { a.thumbnail(at.Key, media, jobIcon(at), 72) })
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(5)).Children(func() {
				ui.Text(func() string { return a.job(id).Title }).Style(font(sizeBody), s.FontWeight(s.Semibold), s.LineHeight(1.3), s.MaxLines(2), s.Ellipsis("…"))
				ui.Text(func() string { return about(a.job(id)) }).Style(mutedText())
				ui.DynamicOn(func() [2]string { text, kind := stateBadge(a.job(id)); return [2]string{text, kind} },
					func(b [2]string) { badge(b[1], b[0]).Style(s.AlignSelf(s.Start)) })
			})
		})
		ui.Show(func() bool { return moved(a.job(id)) }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1), s.Shrink(1), s.Basis(0)).Children(func() { a.progress(id) })
					ui.Text(func() string { return percent(a.job(id)) }).Style(font(sizeMeta), s.FontWeight(s.Semibold))
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(func() string { b, _ := figures(a.job(id)); return b }).Style(mutedText())
					ui.Text(func() string { _, p := figures(a.job(id)); return p }).Style(mutedText())
				})
			})
		})
		// What the numbers above do not say: why it waits or failed, and what
		// can be done.
		ui.Show(func() bool {
			j := a.job(id)
			name, _ := stateBadge(j)
			text := jobText(j)
			return j.State != jobs.Downloading && text != "" && text != name
		}, func() {
			ui.Text(func() string { return jobText(a.job(id)) }).Style(mutedText())
		})
		type face struct {
			state    jobs.State
			err      apperr.Code
			pausable bool
			choices  int
			restart  bool
		}
		ui.DynamicOn(func() face {
			j := a.job(id)
			return face{j.State, j.Err, j.Pausable, len(j.Options), j.State == jobs.Failed && j.Err == apperr.SourceRefused && j.Done == 0}
		}, func(face) { a.jobActions(ui.Untrack(func() jobs.Job { return a.job(id) })) })
	})
}

func (a *app) jobActions(j jobs.Job) {
	q, id := a.queue, j.ID
	if j.State == jobs.Failed && j.Err == apperr.SourceRefused {
		a.sourceButton(j.PageURL)
	}
	if j.State == jobs.NeedsAction && len(j.Options) > 0 {
		ui.Text(tr("Pilih format lain", "Choose another format")).Style(font(14), s.FontWeight(s.Semibold))
		choices(j.Options, "", func(int) bool { return false }, func(i int) { _ = q.Choose(id, j.Options[i].ID) })
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
		act := func(kind string, ic *ui.SVG, label string, fn func()) {
			button(kind, ic, label, fn).Style(s.Grow(1), s.MinHeight(44), s.PaddingX(12), font(14))
		}
		again := tr("Coba lagi", "Try again")
		switch {
		case j.State == jobs.Done:
			// Its file, unless the user deleted it meanwhile.
			r := row{Name: filepath.Base(j.Path)}
			act("secondary", iconPlay, tr("Putar", "Play"), func() { a.play(r) })
			act("ghost", nil, tr("Hapus dari antrean", "Remove from the queue"), func() { q.Remove(id) })
			return
		case j.State == jobs.Downloading && j.Pausable, j.State == jobs.Waiting, j.State == jobs.Looking:
			act("secondary", iconPause, tr("Jeda", "Pause"), func() { q.Pause(id) })
		case j.State == jobs.Paused:
			act("primary", iconPlay, tr("Lanjutkan", "Resume"), func() { q.Resume(id) })
		case j.State == jobs.WaitingNetwork:
			act("primary", kui.IconRetry, tr("Coba sekarang", "Try now"), func() { q.Resume(id) })
		case j.State == jobs.NeedsAction && j.Silent:
			act("primary", kui.IconDownload, tr("Simpan tanpa suara", "Save without sound"), func() { _ = q.AllowNoAudio(id) })
		case j.State == jobs.NeedsAction && j.Duplicate:
			act("primary", kui.IconDownload, tr("Tetap unduh", "Download anyway"), func() { q.Confirm(id) })
		case j.State == jobs.NeedsAction && j.Err == apperr.DiskFull:
			act("primary", kui.IconRetry, again, func() { q.Resume(id) })
		case j.State == jobs.NeedsAction && j.Err == apperr.RestartNeeded:
			act("primary", kui.IconRetry, tr("Unduh dari awal", "Start over"), func() { q.StartOver(id) })
		case j.State == jobs.Failed && j.Err == apperr.SourceRefused && j.Done == 0:
			act("primary", kui.IconRetry, tr("Unduh ulang", "Download again"), func() { q.Retry(id) })
		case j.State == jobs.Failed:
			act("primary", kui.IconRetry, again, func() { q.Retry(id) })
		}
		if j.State == jobs.Failed || j.State == jobs.WaitingTool {
			act("ghost", nil, tr("Hapus dari antrean", "Remove from the queue"), func() {
				q.Remove(id)
				a.pictures.remove(j.Key)
			})
			return
		}
		act("ghost", kui.IconClose, tr("Batalkan", "Cancel"), func() { q.Cancel(id) })
	})
}
