package ui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
)

// queueScreen is the full queue with its filters (PRD 5.4). Rows keep the
// order the jobs came in as their progress changes, and each row stays,
// with its focus, as its job's numbers move.
func queueScreen(m *Model) {
	ui.Column().Style(fill, s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(contentPad), s.PaddingBottom(12), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(m.t("queue.title")).Style(titleText, s.Grow(1)).Role(ui.RoleHeading).Level(1)
				segmented(ui.Segmented(m.filter,
					i18n.T(m.lang.Peek(), "queue.filter.all"), i18n.T(m.lang.Peek(), "queue.filter.active"),
					i18n.T(m.lang.Peek(), "queue.filter.action"), i18n.T(m.lang.Peek(), "queue.filter.done")), 4).
					Label(m.t("queue.filter"))
			})
			queueActions(m)
		})
		visible := ui.NewMemo(func() string {
			ids := ""
			for _, j := range m.jobs.Get() {
				if inFilter(j, m.filter.Get()) {
					ids += fmt.Sprint(j.ID, ",")
				}
			}
			return ids
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			// The component requests lead the list and scroll with it, so the
			// jobs stay in reach in a short window.
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.Gap(12)).Children(func() { queueToolPanels(m) })
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingBottom(contentPad)).Role(ui.RoleList).
				Label(m.t("queue.title")).Children(func() {
				ui.Show(func() bool { return visible.Get() == "" }, func() {
					ui.Column().Style(s.Width(s.Fill), s.PaddingY(48), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Icon(iconQueue).Style(s.Width(32), s.Height(32), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string {
							if len(m.jobs.Get()) == 0 {
								return i18n.T(m.lang.Get(), "queue.empty")
							}
							return i18n.T(m.lang.Get(), "queue.filter.empty")
						}).Style(subText)
						ui.Show(func() bool { return len(m.jobs.Get()) == 0 }, func() {
							ui.Text(m.t("queue.empty.hint")).Style(mutedText)
						})
					})
				})
				ids := func() []int {
					var ids []int
					for _, j := range m.jobs.Get() {
						if inFilter(j, m.filter.Get()) {
							ids = append(ids, j.ID)
						}
					}
					return ids
				}
				same := func(id int) int { return id }
				ui.Show(func() bool { return m.layout.Get() == settings.LayoutGallery }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(cardWidth))), s.Gap(16), s.Align(s.Start)).
						Children(func() { ui.For(ids, same, func(id int) { jobCard(m, id) }) })
				}, func() {
					ui.For(ids, same, func(id int) {
						ui.Column().Style(s.Width(s.Fill), s.PaddingY(rowPad(m, 14, 6)), s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(hairline)).
							Role(ui.RoleListItem).Children(func() {
							jobRow(m, id, false, func() bool { return false })
							jobDetail(m, id)
						})
					})
				})
			})
		})
		lastPaste(m)
	})
}

// queueActions act on the whole queue, each while it has something to do: a
// single job has its own Jeda and Lanjutkan.
func queueActions(m *Model) {
	count := func(is func(jobs.Job) bool) int {
		n := 0
		for _, j := range m.jobs.Get() {
			if is(j) {
				n++
			}
		}
		return n
	}
	pause := func() bool { return count(jobs.Job.CanPause) > 1 }
	resume := func() bool { return count(func(j jobs.Job) bool { return j.State == jobs.Paused }) > 1 }
	clear := func() bool {
		return count(func(j jobs.Job) bool { return j.State == jobs.Done || j.State == jobs.Canceled }) > 0
	}
	ui.Show(func() bool { return pause() || resume() || clear() }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Show(resume, func() {
				button("secondary", nil, m.t("queue.resumeall"), m.d.Jobs.ResumePaused).Style(smallPill)
			})
			ui.Show(pause, func() {
				button("secondary", nil, m.t("queue.pauseall"), m.d.Jobs.PauseAll).Style(smallPill)
			})
			ui.Show(clear, func() {
				button("ghost", nil, m.t("queue.clear"), m.d.Jobs.ClearFinished).Style(smallPill).Tooltip(m.t("queue.clear.note"))
			})
		})
	})
}

// inFilter places a job under a filter: all, active, needs action, done.
func inFilter(j jobs.Job, f int) bool {
	switch f {
	case 1:
		return j.State.Busy() || j.State == jobs.Waiting || j.State == jobs.Paused || j.State == jobs.WaitingNetwork
	case 2:
		return j.State.Attention()
	case 3:
		return j.State == jobs.Done
	}
	return true
}

// lastPaste is the footer of the queue: the last bulk paste, its counts
// and the action that stops what is left of it (PRD 5.4, 4.2).
func lastPaste(m *Model) {
	ui.Show(func() bool { return m.bulk.Get() != nil }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingX(contentPad), s.PaddingY(12), s.Wrap(true),
			s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(hairline)).Children(func() {
			ui.Text(m.t("bulk.title")).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			ui.Text(func() string {
				b := m.bulk.Get()
				if b == nil {
					return ""
				}
				return i18n.F(m.lang.Get(), "bulk.summary", b.Queued, len(b.Problems))
			}).Style(metaText, s.Grow(1))
			ui.Show(func() bool { return groupOpen(m) }, func() {
				button("ghost", nil, m.t("queue.cancelgroup"), func() {
					if b := m.bulk.Peek(); b != nil {
						m.d.Jobs.CancelGroup(b.Group)
					}
				}).Style(smallPill)
			})
			button("secondary", nil, m.t("bulk.see"), func() {
				m.state.Set(lkBulk)
				m.goTo(scrDownload)
			}).Style(smallPill)
		})
	})
}

func groupOpen(m *Model) bool {
	b := m.bulk.Get()
	if b == nil {
		return false
	}
	return slices.ContainsFunc(m.jobs.Get(), func(j jobs.Job) bool { return j.Group == b.Group && !j.State.Finished() })
}
