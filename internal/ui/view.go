package ui

import (
	"fmt"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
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
			light, dark := Theme(m.shownTint.Get(), false), Theme(m.shownDark.Get(), true)
			if m.backdrop.Get().Kind == settings.BackdropPicture {
				WithPhoto(light)
				WithPhoto(dark)
			}
			if m.glass.Get() {
				WithGlass(light)
				WithGlass(dark)
			}
			light.Font = fontFor(m.font.Get(), m.lang.Get())
			dark.Font = light.Font
			switch theme {
			case settings.ThemeLight:
				c.SetTheme(light)
			case settings.ThemeDark:
				c.SetTheme(dark)
			default:
				c.SetThemes(light, dark)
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

		root := ui.Row().Style(fill, s.Background(s.Palette.Background)).OnPressInside(m.stir.Stir).OnPointerMove(func(_, _ float32) { m.stir.Stir() })
		root.Children(func() {
			ui.Show(m.onboarding, func() { onboardingScreen(m) }, func() { mainLayout(m, root) })
		})

		// Tetap di sini is the default, last, with the focus and Enter: the
		// safe choice (PRD 4.4). Quitting saves the queue, so nothing is
		// lost and it is not shown as destructive.
		m.perLanguage(func() {
			ui.AlertDialog(m.askClose, m.t("close.title"), m.t("close.body"),
				ui.AlertButton{Label: m.now("close.quit"), OnClick: func() {
					m.askClose.Set(false)
					if onQuit != nil {
						onQuit()
					}
				}},
				ui.AlertButton{Label: m.now("close.stay"), OnClick: func() { m.askClose.Set(false) }},
			)
		})
		whatsNewDialog(m)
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
	ui.Column().Style(s.Width(navWidth), s.NoShrink(true), s.Height(s.Fill), s.Background(navBg()),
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
	ui.Row().Style(s.Width(s.Fill), s.Background(navBg()), s.PaddingX(12), s.PaddingY(8), s.Gap(4),
		s.Align(s.Center)).Role(ui.RoleNavigation).Label(m.t("nav.label")).Children(func() {
		ui.Icon(iconLogo).Style(s.Width(22), s.Height(22), s.MarginRight(6), s.TextColor(s.Palette.Text))
		for _, it := range append(append([]navItem{}, navItems...), settingsItem) {
			navButton(m, it, true)
		}
	})
}

// longTabs tells that the names of the tabs, as in German and French, need the
// room of their icons in the narrowest window, most being the letters with room.
func longTabs(lang i18n.Lang, most int) bool {
	n := utf8.RuneCountInString(i18n.T(lang, settingsItem.key))
	for _, it := range navItems {
		n += utf8.RuneCountInString(i18n.T(lang, it.key))
	}
	return n > most
}

func navButton(m *Model, it navItem, compact bool) {
	// The update history is part of Settings.
	selected := func() bool {
		return m.screen.Get() == it.screen || it.screen == scrSettings && m.screen.Get() == scrUpdates
	}
	// The wide typefaces take the room their names need from around them, as do
	// Linux's own, which also stands in for the Cyrillic of the others.
	wide := func() bool {
		f := m.font.Get()
		return f == settings.FontJetBrains || f == settings.FontLora || m.d.Linux && (f == settings.FontSystem || m.lang.Get() == i18n.RU)
	}
	// Selected is a binding, so the button (and its keyboard focus) stays
	// as the screen changes; screen readers hear which one is current.
	b := ui.ButtonBase().OnClick(func() { m.goTo(it.screen) }).
		AccessSelected(selected).
		Tooltip(it.hint).
		Style(pointer, s.Height(controlH), s.Radius(pillRadius), s.PaddingX(12), s.Gap(10), s.Justify(s.Start),
			s.TextColor(s.Palette.TextMuted),
			s.When(selected, s.Of(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold))),
			s.Hover(s.TextColor(s.Palette.Text)))
	if !compact {
		// Beside the side bar, so the tip never covers the item above.
		b.Style(s.Width(s.Fill)).TooltipPlacement(ui.Placement{Side: ui.SideRight, Offset: 6})
	} else {
		b.TooltipPlacement(ui.Placement{Side: ui.SideBottom, Offset: 6})
		b.Style(s.When(wide, s.Of(s.PaddingX(8), s.Gap(6))))
	}
	b.Children(func() {
		icon := func() bool {
			most := 36
			if wide() {
				most = 34
			}
			return !compact || !longTabs(m.lang.Get(), most)
		}
		ui.Show(icon, func() { ui.Icon(it.icon).Style(s.Width(18), s.Height(18)) })
		ui.Text(m.t(it.key)).Style(s.FontSize(sizeBody), s.NoWrap(true), s.Grow(1))
		if it.screen == scrQueue {
			// The count of jobs not finished, as in "Antrean 3" (PRD 5.3).
			ui.Show(func() bool { return openJobs(m) > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(openJobs(m)) }).Style(s.FontSize(sizeMeta), s.FontWeight(s.Semibold),
					s.Background(neutralBg()), s.Radius(pillRadius), s.PaddingX(8), s.PaddingY(1), s.FontFeatures("tnum"))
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
		s.Background(NavFill(func(t *ui.Theme) s.Color { return t.Background })), s.PaddingX(contentPad), s.PaddingY(12), s.Gap(8)).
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
	case j.State == jobs.WaitingNetwork:
		return kindWarning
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
		if !summary {
			thumb(m, func() string { return get().Key }, func() string { return jobName(get()) },
				func() bool { return audioFile(get()) }, rowThumb(m)...)
		}
		ui.Column().Style(s.Grow(1), s.Gap(6), s.MinWidth(220), s.Basis(0)).Children(func() {
			ui.Text(func() string { return jobName(get()) }).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium),
				s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…")).Tooltip(func() string { return jobName(get()) })
			jobProgress(m, get)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				statusDot(func() string { return stateKind(get()) })
				ui.Text(func() string { return m.jobLine(get()) }).Style(numText, s.MaxLines(2))
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			jobActions(m, id, get)
			if !summary {
				jobDetailButton(m, id, get)
				jobRemove(m, id, get)
			}
		})
	})
}

// jobDetailButton opens a job's details below it.
func jobDetailButton(m *Model, id int, get func() jobs.Job) {
	button("ghost", nil, m.t("job.detail"), func() {
		if m.detail.Peek() == id {
			m.detail.Set(0)
		} else {
			m.detail.Set(id)
		}
	}).Style(smallPill).Label(m.tf("job.detail.of", func() []any { return []any{jobName(get())} })).
		Expanded(func() bool { return m.detail.Get() == id })
}

// jobRemove takes a finished job off the list. One that is not has Batal,
// and only that: two ways to give it up side by side left people guessing.
func jobRemove(m *Model, id int, get func() jobs.Job) {
	ui.Show(func() bool { return get().State.Finished() }, func() {
		removeButton(func() { m.d.Jobs.Remove(id) }).
			Label(m.tf("job.remove.of", func() []any { return []any{jobName(get())} })).Tooltip(m.t("job.remove"))
	})
}

// jobCard is a job of the gallery: its picture large, then the same name,
// stage, numbers and actions as a row.
func jobCard(m *Model, id int) {
	get := func() jobs.Job { j, _ := jobByID(m, id); return j }
	tile().Role(ui.RoleListItem).Label(func() string { return jobName(get()) }).Children(func() {
		thumb(m, func() string { return get().Key }, func() string { return jobName(get()) },
			func() bool { return audioFile(get()) }, cardThumb...)
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.MinHeight(32)).Children(func() {
				ui.Text(func() string { return jobName(get()) }).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium), s.Grow(1), s.Basis(0),
					s.TextColor(s.Palette.Text), s.MaxLines(2), s.Ellipsis("…")).Tooltip(func() string { return jobName(get()) })
				jobRemove(m, id, get)
			})
			jobProgress(m, get)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.PaddingTop(5), s.NoShrink(true)).Children(func() {
					statusDot(func() string { return stateKind(get()) })
				})
				ui.Text(func() string { return m.jobLine(get()) }).Style(numText, s.MaxLines(3), s.Grow(1), s.Basis(0))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true)).Children(func() {
				jobActions(m, id, get)
				jobDetailButton(m, id, get)
			})
			jobDetail(m, id)
		})
	})
}

// jobProgress is the bar of a job at work, and of one that stopped with a
// part saved: where it goes on from.
func jobProgress(m *Model, get func() jobs.Job) {
	ui.Show(func() bool { j := get(); return j.State == jobs.Downloading || j.State.Busy() || stoppedPart(j) }, func() {
		ui.ProgressBar(func() float64 {
			j := get()
			if j.State != jobs.Downloading && !stoppedPart(j) {
				return -1 // joining or checking: activity, no false percentage
			}
			return j.Fraction()
		}).Label(m.tf("queue.progress", func() []any { return []any{jobName(get())} })).
			Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(trackColor()),
				s.When(func() bool { return stoppedPart(get()) }, s.Of(s.Opacity(0.5))))
	})
}

// stoppedPart reports a job that stopped with a known part of its file.
func stoppedPart(j jobs.Job) bool {
	return (j.State == jobs.Paused || j.State == jobs.WaitingNetwork || j.State == jobs.NeedsAction) && (j.Done > 0 && j.Total > 0 || j.FilesDone > 0 && j.FilesAll > 1)
}

// jobActions are the buttons a job's state allows. Jeda shows only where
// pausing keeps what was saved; joining, converting and checking cannot be
// paused (PRD 8.1).
func jobActions(m *Model, id int, get func() jobs.Job) {
	name := func() []any { return []any{jobName(get())} }
	ui.Show(func() bool { return get().CanPause() }, func() {
		button("secondary", nil, m.t("job.pause"), func() { m.d.Jobs.Pause(id) }).Style(smallPill).
			Label(m.tf("job.pause.of", name))
	})
	ui.Show(func() bool { return get().State == jobs.Paused }, func() {
		button("primary", nil, m.t("job.resume"), func() { m.d.Jobs.Resume(id) }).Style(smallPill).
			Label(m.tf("job.resume.of", name))
	})
	ui.Show(func() bool { return get().State == jobs.WaitingNetwork }, func() {
		button("secondary", iconRetry, m.t("job.trynow"), func() { m.d.Jobs.Resume(id) }).Style(smallPill)
	})
	ui.Show(func() bool { j := get(); return j.State == jobs.NeedsAction && j.Err == apperr.RestartNeeded }, func() {
		// The user's decision: the saved part goes only now (PRD 8.2.4).
		button("secondary", iconRetry, m.t("job.startover"), func() { m.d.Jobs.StartOver(id) }).Style(smallPill).
			Label(m.tf("job.startover.of", name))
	})
	ui.Show(func() bool {
		j := get()
		return (j.State == jobs.NeedsAction && j.Err == apperr.DiskFull) || (j.State == jobs.Failed && j.Err == apperr.FolderDenied)
	}, func() {
		button("secondary", iconFolder, m.t("job.changedir"), func() { m.changeJobDir(id) }).Style(smallPill).
			Label(m.tf("job.changedir.of", name))
	})
	ui.Show(func() bool { j := get(); return j.State == jobs.NeedsAction && j.Err == apperr.DiskFull }, func() {
		button("ghost", iconRetry, m.t("job.retry"), func() { m.d.Jobs.Resume(id) }).Style(smallPill).
			Label(m.tf("job.retry.of", name))
	})
	ui.Show(func() bool { st := get().State; return st == jobs.Done && get().Path != "" }, func() {
		button("secondary", iconFolder, m.t("job.open"), func() { m.reveal(m.firstThere(get().Files())) }).Style(smallPill).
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
		selectNamed(choice, func() []string {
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

// stateBanners are the notices above every screen: the jobs put back
// after Keepin closed, waiting for Lanjutkan before any network use
// (PRD 4.4), and a queue that could not be saved or read. After Astryx's
// Banner: they stay until acted on.
func stateBanners(m *Model) {
	ytBanner(m)
	ui.Show(func() bool { return m.pending() > 0 && !m.pendingSeen.Get() }, func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
			banner(kindInfo, func() string { return i18n.F(m.lang.Get(), "pending.title", m.pending()) },
				m.t("pending.body"), func() {
					button("primary", nil, m.t("pending.resume"), func() {
						m.pendingSeen.Set(true)
						m.d.Jobs.ResumeAll()
					}).Style(smallPill)
					button("ghost", nil, m.t("pending.see"), func() {
						m.pendingSeen.Set(true)
						m.goTo(scrQueue)
					}).Style(smallPill)
				})
		})
	})
	ui.Show(func() bool { return m.dirErr.Get() != "" }, func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
			banner(kindError, func() string { return i18n.T(m.lang.Get(), m.dirErr.Get()) }, nil, nil)
		})
	})
	ui.Show(func() bool { return m.rolledBack.Get()[0] != "" }, func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
			banner(kindWarning, func() string {
				v := m.rolledBack.Get()
				return i18n.F(m.lang.Get(), "update.rolledback", v[0], v[1])
			}, m.t("update.rolledback.body"), func() {
				button("ghost", nil, m.t("update.rolledback.ok"), func() { m.rolledBack.Set([2]string{}) }).Style(smallPill)
			})
		})
	})
	ui.Show(func() bool { return m.queueErr.Get() != "" }, func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
			banner(kindWarning, func() string { return i18n.T(m.lang.Get(), m.queueErr.Get()) }, nil, nil)
		})
	})
}

// jobDetail opens below a queue row: the full name, size, failure and
// recovery (PRD 5.4), after Astryx's MetadataList, and why Jeda is not
// offered where pausing would not keep what was saved (PRD 8.2.4).
func jobDetail(m *Model, id int) {
	get := func() jobs.Job { j, _ := jobByID(m, id); return j }
	ui.Show(func() bool { return m.detail.Get() == id }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.PaddingTop(10)).Role(ui.RoleGroup).
			Label(m.tf("job.detail.of", func() []any { return []any{jobName(get())} })).Children(func() {
			row := func(key string, value func() string) {
				ui.Show(func() bool { return value() != "" }, func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Text(m.t(key)).Style(metaText, s.Width(96), s.NoShrink(true))
						ui.Text(value).Style(numText, s.Grow(1), s.Basis(0), s.TextColor(s.Palette.Text))
					})
				})
			}
			row("detail.name", func() string { return jobName(get()) })
			row("detail.platform", func() string { return link.Platform(get().Platform).Name() })
			row("detail.format", func() string {
				if j := get(); j.HasOption {
					return optionName(m.lang.Get(), j.Option)
				}
				return ""
			})
			row("detail.part", func() string { return get().Part.String() })
			row("detail.folder", func() string { return get().Dir })
			row("detail.size", func() string {
				j, l := get(), m.lang.Get()
				switch {
				case j.State == jobs.Done:
					return i18n.Size(l, j.Size)
				case j.Total > 0:
					return i18n.F(l, "state.of", i18n.Size(l, j.Done), i18n.Size(l, j.Total))
				case j.Done > 0:
					return i18n.Size(l, j.Done)
				}
				return ""
			})
			row("detail.attempt", func() string {
				if a := get().Attempt; a > 1 {
					return fmt.Sprint(a)
				}
				return ""
			})
			row("detail.reason", func() string {
				if j := get(); j.Err != "" {
					return i18n.Error(m.lang.Get(), j.Err)
				}
				return ""
			})
			row("detail.code", func() string { return string(get().Err) })
			ui.Show(func() bool { j := get(); return j.HasOption && !jobPausable(j) && j.State == jobs.Downloading }, func() {
				ui.Text(m.t("detail.nopause")).Style(metaText)
			})
			ui.Show(func() bool { j := get(); return j.State == jobs.NeedsAction && j.Err == apperr.RestartNeeded }, func() {
				// The data the new start costs, before the user decides.
				ui.Text(func() string {
					j := get()
					size := j.Total
					if size == 0 {
						size = j.Option.Size
					}
					if size == 0 {
						return ""
					}
					return i18n.F(m.lang.Get(), "detail.restartcost", i18n.Size(m.lang.Get(), size))
				}).Style(metaText)
			})
		})
	})
}

// jobPausable reports a job whose transfer keeps what it saved when
// paused: Keepin's own, not yt-dlp's (TikTok).
func jobPausable(j jobs.Job) bool {
	for _, st := range j.Option.Streams {
		if st.Fetcher != "" {
			return false
		}
	}
	return true
}

// mainLayout is the navigation and the screens.
func mainLayout(m *Model, root ui.Element) {
	previewDialog(m)
	watchDialog(m)
	m.followPlayback()
	wide := ui.NewMemo(func() bool { return root.Size().Get().Width >= narrowWidth || root.Size().Get().Width == 0 })
	BackdropLayer(BackdropOptions{Stir: &m.stir, Kind: m.backdrop.Get, Version: m.backVersion.Get, Tint: func(dark bool) string {
		if dark {
			return m.shownDark.Get()
		}
		return m.shownTint.Get()
	}, Picture: func() []byte {
		if m.d.Backdrop == nil {
			return nil
		}
		return m.d.Backdrop.Get()
	}})
	ui.Show(wide, func() { sideNav(m) })
	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return !wide.Get() }, func() { tabNav(m) })
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Role(ui.RoleMain).
			Label(func() string { return i18n.T(m.lang.Get(), "nav."+m.screen.Get()) }).Children(func() {
			stateBanners(m)
			ui.Show(func() bool { return m.screen.Get() == scrDownload }, func() { downloadScreen(m, root) })
			ui.Show(func() bool { return m.screen.Get() == scrQueue }, func() { queueScreen(m) })
			ui.Show(func() bool { return m.screen.Get() == scrHistory }, func() { historyScreen(m) })
			ui.Show(func() bool { return m.screen.Get() == scrSettings }, func() { settingsScreen(m) })
			ui.Show(func() bool { return m.screen.Get() == scrUpdates }, func() { updatesScreen(m) })
		})
		// The queue summary stays in view, but on the queue screen,
		// whose full list takes its place (PRD 5.1).
		ui.Show(func() bool { return m.screen.Get() != scrQueue }, func() { queueSummary(m, root) })
	})
}
