package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/settings"
)

// App is the interface's root.
type App struct {
	m *Model
}

// AskClose shows the question asked when the window closes while jobs run
// (PRD 4.4), on the window's thread.
func (a *App) AskClose() { a.m.askClose.Set(true) }

// Running reports whether jobs run or wait.
func (a *App) Running() bool { return a.m.d.Jobs.Running() }

// View returns the window's view. onReady receives the App once the view
// is made; onQuit runs when the user confirms quitting with jobs running.
func View(d Deps, onReady func(*App), onQuit func()) func() {
	return func() {
		m := newModel(d)
		if onReady != nil {
			onReady(&App{m: m})
		}
		c := ui.Current()
		// The theme follows the setting: the system's light or dark, or
		// one of them (PRD 5.5). Changing it keeps the view as it is.
		ui.Effect(func() {
			theme := m.theme.Get()
			if d.Appearance != nil {
				d.Appearance(theme) // the title bar and menus follow too
			}
			switch theme {
			case settings.ThemeLight:
				c.SetTheme(Theme(false))
			case settings.ThemeDark:
				c.SetTheme(Theme(true))
			default:
				c.SetThemes(Theme(false), Theme(true))
			}
		})
		// The choice follows the tab, and each tab keeps its last choice
		// (review P2-01).
		ui.Effect(func() { m.syncPick(m.tab.Get()) })
		ui.Effect(func() { m.rememberPick(m.pick.Get()) })
		// Keyboard (PRD 5.8). No shortcut works outside the window.
		ui.Shortcut(ui.Cmd, ui.KeyL, m.focusInput)
		ui.Shortcut(ui.Cmd, ui.KeyJ, func() { m.goTo(scrQueue) })
		ui.Shortcut(ui.Cmd, ui.KeyH, func() { m.goTo(scrHistory) })
		ui.Shortcut(ui.Cmd, ui.KeyComma, func() { m.goTo(scrSettings) })
		ui.Shortcut(0, ui.KeyEscape, func() {
			if m.state.Peek() == lkLoading {
				m.stopLookup() // a lookup stops; downloads never do
			}
		})

		root := ui.Row().Style(fill, s.Background(s.Palette.Background))
		root.Children(func() {
			wide := ui.NewMemo(func() bool { return root.Size().Get().Width >= narrowWidth || root.Size().Get().Width == 0 })
			ui.Show(wide, func() { sideNav(m) })
			ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return !wide.Get() }, func() { tabNav(m) })
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Role(ui.RoleMain).
					Label(func() string { return i18n.T(m.lang.Get(), "nav."+m.screen.Get()) }).Children(func() {
					ui.Show(func() bool { return m.screen.Get() == scrDownload }, func() { downloadScreen(m, root) })
					ui.Show(func() bool { return m.screen.Get() == scrQueue }, func() { queueScreen(m) })
					ui.Show(func() bool { return m.screen.Get() == scrHistory }, func() { historyScreen(m) })
					ui.Show(func() bool { return m.screen.Get() == scrSettings }, func() { settingsScreen(m) })
				})
				// The queue summary stays in view, but on the queue screen,
				// whose full list takes its place (PRD 5.1).
				ui.Show(func() bool { return m.screen.Get() != scrQueue }, func() { queueSummary(m, root) })
			})
		})

		ui.AlertDialog(m.askClose, m.t("close.title"), m.t("close.body"),
			ui.AlertButton{Label: m.now("close.stay"), OnClick: func() { m.askClose.Set(false) }},
			ui.AlertButton{Label: m.now("close.quit"), Destructive: true, OnClick: func() {
				m.askClose.Set(false)
				if onQuit != nil {
					onQuit()
				}
			}},
		)
	}
}

type navItem struct {
	screen string
	key    string
	icon   *ui.SVG
	hint   string
}

var navItems = []navItem{
	{scrDownload, "nav.download", iconDownload, "Ctrl+L"},
	{scrQueue, "nav.queue", iconQueue, "Ctrl+J"},
	{scrHistory, "nav.history", iconHistory, "Ctrl+H"},
}

var settingsItem = navItem{scrSettings, "nav.settings", iconSettings, "Ctrl+,"}

// sideNav is the navigation rail of a wide window (Astryx SideNav in an
// AppShell): Download, Queue, History, and Settings at its foot.
func sideNav(m *Model) {
	ui.Column().Style(s.Width(navWidth), s.NoShrink(true), s.Height(s.Fill), s.Background(navBg),
		s.PaddingX(12), s.PaddingY(16), s.Gap(4)).Role(ui.RoleNavigation).Label(m.t("nav.label")).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.PaddingX(10), s.Height(44), s.MarginBottom(12)).Children(func() {
			ui.Icon(iconLogo).Style(s.Width(26), s.Height(26), s.TextColor(s.Palette.Text))
			ui.Text("Keepin").Style(s.FontSize(20), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		})
		for _, it := range navItems {
			navButton(m, it, false)
		}
		ui.Spacer()
		navButton(m, settingsItem, false)
	})
}

// tabNav replaces the rail below 820 DIPs: a row of labeled tabs.
func tabNav(m *Model) {
	ui.Row().Style(s.Width(s.Fill), s.Background(navBg), s.PaddingX(12), s.PaddingY(8), s.Gap(4),
		s.Align(s.Center)).Role(ui.RoleNavigation).Label(m.t("nav.label")).Children(func() {
		ui.Icon(iconLogo).Style(s.Width(22), s.Height(22), s.MarginRight(6), s.TextColor(s.Palette.Text))
		for _, it := range append(append([]navItem{}, navItems...), settingsItem) {
			navButton(m, it, true)
		}
	})
}

func navButton(m *Model, it navItem, compact bool) {
	selected := func() bool { return m.screen.Get() == it.screen }
	// Selected is a binding, so the button (and its keyboard focus) stays
	// as the screen changes; screen readers hear which one is current.
	b := ui.ButtonBase().OnClick(func() { m.goTo(it.screen) }).
		AccessSelected(selected).
		Tooltip(it.hint).
		Style(s.Height(controlH), s.Radius(pillRadius), s.PaddingX(12), s.Gap(10), s.Justify(s.Start),
			s.TextColor(s.Palette.TextMuted),
			s.When(selected, s.Of(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold))),
			s.Hover(s.TextColor(s.Palette.Text)))
	if !compact {
		// Beside the side bar, so the tip never covers the item above.
		b.Style(s.Width(s.Fill)).TooltipPlacement(ui.Placement{Side: ui.SideRight, Offset: 6})
	} else {
		b.TooltipPlacement(ui.Placement{Side: ui.SideBottom, Offset: 6})
	}
	b.Children(func() {
		ui.Icon(it.icon).Style(s.Width(18), s.Height(18))
		ui.Text(m.t(it.key)).Style(s.FontSize(sizeBody), s.NoWrap(true), s.Grow(1))
		if it.screen == scrQueue {
			// The count of jobs not finished, as in "Antrean 3" (PRD 5.3).
			ui.Show(func() bool { return openJobs(m) > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(openJobs(m)) }).Style(s.FontSize(sizeMeta), s.FontWeight(s.Semibold),
					s.Background(neutralBg), s.Radius(pillRadius), s.PaddingX(8), s.PaddingY(1), s.FontFeatures("tnum"))
			})
		}
	})
}

func openJobs(m *Model) int {
	n := 0
	for _, j := range m.jobs.Get() {
		if !j.State.Finished() {
			n++
		}
	}
	return n
}

// queueSummary is the strip at the bottom: the active job and the counts,
// one click from the full queue (PRD 5.3).
func queueSummary(m *Model, root ui.Element) {
	compact := func() bool { return root.Size().Get().Width > 0 && root.Size().Get().Width < compactWidth }
	ui.Column().Style(s.Width(s.Fill), s.BorderColor(hairline), s.BorderWidth(s.Pad(1, 0, 0, 0)),
		s.Background(s.Palette.Background), s.PaddingX(contentPad), s.PaddingY(12), s.Gap(8)).
		Role(ui.RoleRegion).Label(m.t("nav.queue")).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				l := m.lang.Get()
				if len(m.jobs.Get()) == 0 {
					return i18n.T(l, "queue.empty")
				}
				a, w, att, done := m.counts()
				out := i18n.F(l, "queue.counts", a, w)
				if att > 0 {
					out += " · " + i18n.F(l, "queue.attention", att)
				}
				if done > 0 && !compact() {
					out += " · " + i18n.F(l, "queue.done.count", done)
				}
				return out
			}).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
			ui.Show(func() bool { return len(m.jobs.Get()) == 0 && !compact() }, func() {
				ui.Text(m.t("queue.empty.hint")).Style(metaText, s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1))
			})
			button("ghost", nil, func() string {
				if compact() {
					return i18n.T(m.lang.Get(), "queue.see.short")
				}
				return i18n.T(m.lang.Get(), "queue.see")
			}, func() { m.goTo(scrQueue) }).Style(smallPill).KeyShortcuts(ui.Cmd, ui.KeyJ)
		})
		// The job to show: the first one waiting on a decision, which stays
		// in view (PRD 5.3; a silent source asks here, review P2-02), else
		// the first one working, else the latest finished or failed one.
		focus := ui.NewMemo(func() int {
			js := m.jobs.Get()
			for _, j := range js {
				// A job waiting for a component is a decision too, unless
				// the component is being installed right now: consent alone
				// does not install it after a failure (review P3-02).
				if j.State == jobs.NeedsAction || (j.State == jobs.WaitingTool && m.d.Components != nil &&
					!installing(m.comps.Get()[components.Name(j.Tool)])) {
					return j.ID
				}
			}
			for _, j := range js {
				if j.State.Busy() {
					return j.ID
				}
			}
			for i := len(js) - 1; i >= 0; i-- {
				if js[i].State == jobs.Done || js[i].State == jobs.Failed {
					return js[i].ID
				}
			}
			return 0
		})
		ui.DynamicOn(func() int { return focus.Get() }, func(id int) {
			if id == 0 {
				return
			}
			jobRow(m, id, true, compact)
		})
	})
}

// jobByID reads a job from the latest snapshot.
func jobByID(m *Model, id int) (jobs.Job, bool) {
	for _, j := range m.jobs.Get() {
		if j.ID == id {
			return j, true
		}
	}
	return jobs.Job{}, false
}

func stateKind(j jobs.Job) string {
	switch {
	case j.State == jobs.Done:
		return kindSuccess
	case j.State == jobs.Failed:
		return kindError
	case j.State.Attention():
		return kindWarning
	case j.State.Busy():
		return kindInfo
	}
	return kindNeutral
}

// jobRow shows one job: its name, stage and numbers, its progress, and
// the actions that its state allows. It reads the job by ID, so the row
// stays (with its focus) while the job's numbers change.
func jobRow(m *Model, id int, summary bool, compact func() bool) {
	get := func() jobs.Job { j, _ := jobByID(m, id); return j }
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Group().
		Label(func() string { return jobName(get()) }).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(6), s.MinWidth(220), s.Basis(0)).Children(func() {
			ui.Text(func() string { return jobName(get()) }).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium),
				s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…")).Tooltip(func() string { return jobName(get()) })
			ui.Show(func() bool { return get().State == jobs.Downloading || get().State.Busy() }, func() {
				ui.ProgressBar(func() float64 {
					j := get()
					if j.State != jobs.Downloading {
						return -1 // joining or checking: activity, no false percentage
					}
					return j.Fraction()
				}).Label(m.tf("queue.progress", func() []any { return []any{jobName(get())} })).
					Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(trackColor))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				statusDot(func() string { return stateKind(get()) })
				ui.Text(func() string { return m.jobLine(get()) }).Style(numText, s.MaxLines(2))
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			jobActions(m, id, get)
			if !summary {
				// Off the list: a finished job, or one waiting on the user.
				ui.Show(func() bool { st := get().State; return st.Finished() || st.Attention() }, func() {
					button("ghost", iconClose, m.t("job.remove"), func() { m.d.Jobs.Remove(id) }).Style(smallPill, s.PaddingX(10)).
						Label(m.tf("job.remove.of", func() []any { return []any{jobName(get())} })).Tooltip(m.t("job.remove"))
				})
			}
		})
	})
}

// jobActions are the buttons a job's state allows; Pause is hidden, as no
// source supports it yet (PRD 8.2).
func jobActions(m *Model, id int, get func() jobs.Job) {
	name := func() []any { return []any{jobName(get())} }
	ui.Show(func() bool { st := get().State; return st == jobs.Done && get().Path != "" }, func() {
		button("secondary", iconFolder, m.t("job.open"), func() { m.reveal(get().Path) }).Style(smallPill).
			Label(m.tf("job.open.of", name))
	})
	ui.Show(func() bool { return get().Duplicate && get().State == jobs.NeedsAction }, func() {
		button("secondary", nil, m.t("job.again"), func() { m.d.Jobs.Confirm(id) }).Style(smallPill)
		button("ghost", nil, m.t("job.skip"), func() { m.d.Jobs.Cancel(id) }).Style(smallPill)
	})
	ui.Show(func() bool { return get().State == jobs.NeedsAction && get().Silent }, func() {
		// The user's consent, for this job only (review P2-02).
		button("secondary", iconCheck, m.t("job.allowsilent"), func() { _ = m.d.Jobs.AllowNoAudio(id) }).Style(smallPill).
			Label(m.tf("job.allowsilent.of", name))
	})
	ui.Show(func() bool { j := get(); return j.State == jobs.NeedsAction && !j.Duplicate && len(j.Options) > 0 }, func() {
		// The formats the video really offers, named as on the result.
		choice := ui.NewSignal("")
		ui.SelectNamed(choice, func() []string {
			var ids []string
			for _, o := range get().Options {
				ids = append(ids, o.ID)
			}
			return ids
		}, func(optID string) string {
			if o, ok := planner.Find(get().Options, optID); ok {
				return optionName(m.lang.Get(), o)
			}
			return i18n.T(m.lang.Get(), "pick.none")
		}).Label(m.t("job.pick")).OnChange(func() {
			_ = m.d.Jobs.Choose(id, choice.Peek())
		})
	})
	ui.Show(func() bool { return get().State == jobs.WaitingTool && m.d.Components != nil }, func() {
		// Tinjau: the component's request, at the top of the queue.
		button("secondary", nil, m.t("job.tool.review"), func() { m.goTo(scrQueue) }).Style(smallPill).
			Label(m.tf("job.tool.of", name))
	})
	ui.Show(func() bool { st := get().State; return st == jobs.Failed || st == jobs.Canceled }, func() {
		button("secondary", iconRetry, m.t("job.retry"), func() { m.d.Jobs.Retry(id) }).Style(smallPill).
			Label(m.tf("job.retry.of", name))
	})
	ui.Show(func() bool { st := get().State; return !st.Finished() && !(get().Duplicate && st == jobs.NeedsAction) }, func() {
		button("ghost", nil, m.t("job.cancel"), func() { m.d.Jobs.Cancel(id) }).Style(smallPill).
			Label(m.tf("job.cancel.of", name))
	})
}

// historyScreen: kept history arrives in Phase 4 (PRD 13.1).
func historyScreen(m *Model) {
	ui.Column().Style(fill, s.Padding(contentPad), s.Gap(16)).Children(func() {
		ui.Text(m.t("history.title")).Style(titleText).Role(ui.RoleHeading).Level(1)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(iconHistory).Style(s.Width(36), s.Height(36), s.TextColor(s.Palette.TextMuted))
			ui.Text(m.t("history.empty")).Style(subText)
			ui.Text(m.t("history.phase4")).Style(mutedText, s.MaxWidth(460), s.TextAlign(s.Center))
		})
	})
}
