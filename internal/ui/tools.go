package ui

import (
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
)

// toolName names a component for people.
func toolName(l i18n.Lang, n components.Name) string {
	switch n {
	case components.YtDlp:
		return i18n.T(l, "tool.ytdlp")
	case components.FFmpeg:
		return i18n.T(l, "tool.ffmpeg")
	case components.Deno:
		return i18n.T(l, "tool.deno")
	}
	return string(n)
}

// toolPhase says where a component is, in words, with its status kind.
func toolPhase(l i18n.Lang, st components.Status) (string, string) {
	switch {
	case st.Phase == components.Fetching:
		return i18n.F(l, "tool.fetching", i18n.Size(l, st.Done), i18n.Size(l, st.Total)), kindInfo
	case st.Phase == components.Checking:
		return i18n.T(l, "tool.checking"), kindInfo
	case newer(st):
		return i18n.T(l, "tool.newer"), kindWarning
	case st.Phase == components.Broken:
		return i18n.T(l, "tool.broken"), kindError
	case st.RemoveErr != nil:
		return i18n.T(l, "tool.remove.failed"), kindError
	case st.Err != nil:
		return i18n.T(l, "tool.failed"), kindError
	case st.RemoveWhenIdle:
		return i18n.T(l, "tool.removing"), kindWarning
	case st.Phase == components.Ready && st.UpdateAvailable() && st.Installed.Version == st.Release.Version:
		// The same version from another publisher or asset.
		return i18n.F(l, "tool.update.source", st.Release.Version), kindWarning
	case st.Phase == components.Ready && st.UpdateAvailable():
		return i18n.F(l, "tool.update.to", st.Release.Version), kindWarning
	case st.Phase == components.Ready:
		return i18n.T(l, "tool.ready"), kindSuccess
	case st.Decision == components.Later:
		return i18n.T(l, "tool.deferred"), kindNeutral
	}
	return i18n.T(l, "tool.absent"), kindNeutral
}

// newer reports components held because their record belongs to a newer
// Keepin: nothing about them can be changed here (review P3-01).
func newer(st components.Status) bool { return errors.Is(st.Err, components.ErrNewerState) }

// toolErrText is the failure shown on a component, with its code: the
// last install's or removal's, or why the record is held.
func toolErrText(l i18n.Lang, st components.Status) string {
	if newer(st) {
		return i18n.T(l, "tool.newer.note")
	}
	err := st.RemoveErr
	if err == nil {
		err = st.Err
	}
	if err == nil {
		return ""
	}
	code := apperr.CodeOf(err)
	return i18n.Error(l, code) + " " + i18n.F(l, "error.code", code)
}

// toolPanel asks for one component, before anything of it is downloaded
// (PRD 4.3, 5.6; Astryx Banner, which stays until the user acts, and
// ProgressBar). It shows why, the publisher, the version, the download and
// installed sizes, that the choice is remembered, and then the transfer
// and the check in the same place; a failure keeps its recovery there.
// required marks a component Keepin needs (yt-dlp, at onboarding): it is
// asked for without Nanti and never offered for removal.
func toolPanel(m *Model, name components.Name, why func() string, required bool) {
	get := func() components.Status { return m.comps.Get()[name] }
	tn := func() string { return toolName(m.lang.Get(), name) }
	title := func() string {
		l := m.lang.Get()
		phase, _ := toolPhase(l, get())
		return i18n.F(l, "tool.title", tn()) + " · " + phase
	}
	ui.Column().Style(card, s.Gap(12)).Role(ui.RoleGroup).Label(title).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Icon(iconDownload).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Text), s.NoShrink(true))
			ui.Text(func() string { return i18n.F(m.lang.Get(), "tool.title", tn()) }).
				Style(subText, s.Grow(1)).Role(ui.RoleHeading).Level(2)
			ui.Dynamic(func() {
				phase, kind := toolPhase(m.lang.Get(), get())
				badge(kind, phase)
			})
		})
		ui.Text(why).Style(bodyText)
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			detail := func(label string, value func() string) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
					ui.Text(m.t(label)).Style(metaText, s.MinWidth(150))
					ui.Text(value).Style(numText, s.Grow(1), s.TextColor(s.Palette.Text))
				})
			}
			detail("tool.publisher", func() string { return get().Release.Publisher })
			detail("tool.version", func() string { return get().Release.Version })
			detail("tool.download", func() string {
				l := m.lang.Get()
				return i18n.Size(l, get().Release.Size) + " · " + i18n.T(l, "tool.platform")
			})
			detail("tool.installed.size", func() string { return i18n.Size(m.lang.Get(), get().Release.InstalledSize) })
		})
		// The transfer and the check, in place (PRD 5.6).
		ui.Show(func() bool { p := get().Phase; return p == components.Fetching || p == components.Checking }, func() {
			ui.ProgressBar(func() float64 {
				st := get()
				if st.Phase != components.Fetching || st.Total <= 0 {
					return -1
				}
				return float64(st.Done) / float64(st.Total)
			}).Label(func() string { return i18n.F(m.lang.Get(), "tool.progress", tn()) }).
				Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(trackColor))
		})
		ui.Show(func() bool { return toolErrText(m.lang.Get(), get()) != "" }, func() {
			ui.Text(func() string { return toolErrText(m.lang.Get(), get()) }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Show(func() bool { return m.toolErr.Get() != "" }, func() {
			ui.Text(func() string { return m.toolErr.Get() }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Text(func() string {
			l := m.lang.Get()
			if required {
				return i18n.F(l, "tool.required.note", tn())
			}
			if get().Decision == components.Later {
				return i18n.F(l, "tool.deferred.note", tn())
			}
			return i18n.F(l, "tool.remember", tn())
		}).Style(metaText)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			ui.Show(func() bool { return installing(get()) }, func() {
				b := button("secondary", nil, m.t("tool.cancel"), func() { m.d.Components.Cancel(name) }).Style(smallPill)
				if required && m.onboardOn.Peek() {
					b.AutoFocus() // the button it replaces had the focus
				}
			}, func() {
				ui.Show(func() bool { return newer(get()) }, func() {}, func() {
					toolActions(m, name, get, tn, required)
				})
			})
		})
	})
}

// toolActions are a panel's actions while nothing installs: Coba lagi and
// Hapus for a broken component, else Nanti and Pasang (Coba lagi after a
// failure).
func toolActions(m *Model, name components.Name, get func() components.Status, tn func() string, required bool) {
	ui.Show(func() bool { return get().Phase == components.Broken }, func() {
		if !required {
			button("ghost", nil, m.t("tool.remove"), func() { m.remove(name) }).Style(smallPill)
		}
		b := button("primary", iconRetry, m.t("tool.retry"), func() { m.install(name) }).Style(smallPill)
		if required && m.onboardOn.Peek() {
			b.AutoFocus()
		}
	}, func() {
		ui.Show(func() bool { return get().Phase != components.Ready }, func() {
			ui.Show(func() bool { return !required && get().Decision != components.Later }, func() {
				button("ghost", nil, m.t("tool.later"), func() { m.later(name) }).Style(smallPill)
			})
			b := button("primary", iconDownload, func() string {
				l := m.lang.Get()
				if get().Err != nil {
					return i18n.T(l, "tool.retry")
				}
				return i18n.F(l, "tool.install", tn())
			}, func() { m.install(name) }).Style(smallPill)
			if required && m.onboardOn.Peek() {
				b.AutoFocus() // the set-up's one action, and after Batal
			}
		})
	})
}

// toolState is the result area of a link that needs a component first.
func toolState(m *Model) {
	ui.DynamicOn(func() components.Name { return m.need.Get() }, func(name components.Name) {
		toolPanel(m, name, func() string {
			l := m.lang.Get()
			switch name {
			case components.FFmpeg:
				return i18n.T(l, "tool.why.ffmpeg")
			case components.Deno:
				return i18n.T(l, "tool.why.deno")
			}
			p := link.Platform(m.recognized())
			if p == link.YouTube {
				return i18n.F(l, "tool.why.ytdlp", i18n.T(l, "tool.for.fallback"))
			}
			return i18n.F(l, "tool.why.ytdlp", p.Name())
		}, name == components.YtDlp)
	})
}

// waitingFor lists the components queued jobs wait for, each once, with
// how many wait (PRD 4.2: one request per component).
func waitingFor(js []jobs.Job) ([]components.Name, map[components.Name]int) {
	var order []components.Name
	n := map[components.Name]int{}
	for _, j := range js {
		if j.State != jobs.WaitingTool || j.Tool == "" {
			continue
		}
		t := components.Name(j.Tool)
		if n[t] == 0 {
			order = append(order, t)
		}
		n[t]++
	}
	return order, n
}

// queueToolPanels asks, at the top of the queue, for each component that
// jobs wait for: one request per component, separate decisions.
func queueToolPanels(m *Model) {
	if m.d.Components == nil {
		return
	}
	ui.DynamicOn(func() string {
		order, _ := waitingFor(m.jobs.Get())
		key := ""
		for _, t := range order {
			key += string(t) + ","
		}
		return key
	}, func(string) {
		order, _ := waitingFor(m.jobs.Peek())
		for _, name := range order {
			toolPanel(m, name, func() string {
				l := m.lang.Get()
				_, n := waitingFor(m.jobs.Get())
				return i18n.F(l, "tool.why.waiting", n[name], toolName(l, name))
			}, name == components.YtDlp)
		}
	})
}

// componentsGroup is Settings' component list (PRD 9.3; Astryx Item with
// a status badge and its actions): what each is for, its version, size and
// publisher, and Pasang, Batal, Perbarui, Hapus or Coba lagi as its state
// allows.
func componentsGroup(m *Model) {
	ui.Text(m.t("settings.components.note")).Style(mutedText)
	if m.d.Components == nil {
		return
	}
	// A record this Keepin could not use as it is: what that means and
	// what to do (review P3-01). Read again whenever a component changes.
	problem := func() string {
		_ = m.comps.Get()
		err := m.d.Components.Problem()
		switch {
		case errors.Is(err, components.ErrNewerState):
			return i18n.T(m.lang.Get(), "tool.newer.note")
		case errors.Is(err, components.ErrDamagedState):
			return i18n.T(m.lang.Get(), "tool.damaged.note")
		}
		return ""
	}
	ui.Show(func() bool { return problem() != "" }, func() {
		ui.Text(problem).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
	})
	ui.For(func() []components.Name {
		return []components.Name{components.YtDlp, components.FFmpeg, components.Deno}
	}, func(n components.Name) components.Name { return n }, func(name components.Name) {
		get := func() components.Status { return m.comps.Get()[name] }
		tn := func() string { return toolName(m.lang.Get(), name) }
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true), s.PaddingY(12),
			s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(hairline)).Group().Label(func() string {
			phase, _ := toolPhase(m.lang.Get(), get())
			return tn() + " · " + phase
		}).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(240), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(tn).Style(bodyText, s.FontWeight(s.Semibold))
					ui.Dynamic(func() {
						phase, kind := toolPhase(m.lang.Get(), get())
						badge(kind, phase)
					})
				})
				ui.Text(m.t("tool.purpose." + map[components.Name]string{components.YtDlp: "ytdlp", components.FFmpeg: "ffmpeg", components.Deno: "deno"}[name])).Style(metaText)
				ui.Text(func() string {
					l := m.lang.Get()
					st := get()
					out := st.Release.Publisher + " · " + i18n.T(l, "tool.version") + " " + st.Release.Version +
						" · " + i18n.Size(l, st.Release.Size)
					if st.Installed != nil {
						out += " · " + i18n.F(l, "tool.installed.v", st.Installed.Version)
					}
					if st.Users > 0 {
						out += " · " + i18n.F(l, "tool.inuse", st.Users)
					}
					return out
				}).Style(numText, s.MaxLines(2))
				ui.Show(func() bool { return get().Phase == components.Fetching || get().Phase == components.Checking }, func() {
					ui.ProgressBar(func() float64 {
						st := get()
						if st.Phase != components.Fetching || st.Total <= 0 {
							return -1
						}
						return float64(st.Done) / float64(st.Total)
					}).Label(func() string { return i18n.F(m.lang.Get(), "tool.progress", tn()) }).
						Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(trackColor))
				})
				// The last install's or removal's failure, with its code; a
				// newer Keepin's record is explained once above the list.
				ui.Show(func() bool { return !newer(get()) && toolErrText(m.lang.Get(), get()) != "" }, func() {
					ui.Text(func() string { return toolErrText(m.lang.Get(), get()) }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				st := func() components.Status { return get() }
				busy := func() bool { return installing(st()) }
				// Nothing is offered for a record of a newer Keepin.
				idle := func() bool { return !busy() && !newer(st()) }
				ui.Show(busy, func() {
					button("secondary", nil, m.t("tool.cancel"), func() { m.d.Components.Cancel(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.cancel") + " " + tn() })
				})
				ui.Show(func() bool { return idle() && st().Installed == nil && st().Phase != components.Broken }, func() {
					button("primary", iconDownload, m.t("tool.install.short"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return i18n.F(m.lang.Get(), "tool.install", tn()) })
				})
				ui.Show(func() bool { return idle() && st().UpdateAvailable() }, func() {
					button("primary", iconRetry, m.t("tool.update"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.update") + " " + tn() })
				})
				ui.Show(func() bool { return idle() && st().Phase == components.Broken }, func() {
					button("primary", iconRetry, m.t("tool.retry"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.retry") + " " + tn() })
				})
				// Hapus, Hapus setelah selesai, or Coba lagi after a removal
				// that could not be saved (review P3-03). yt-dlp, which Keepin
				// needs (owner, 2026-12-19), is never offered for removal.
				ui.Show(func() bool {
					return name != components.YtDlp && idle() && (st().Installed != nil || st().Phase == components.Broken) && !st().RemoveWhenIdle
				}, func() {
					button("ghost", nil, func() string {
						l := m.lang.Get()
						switch {
						case st().RemoveErr != nil:
							return i18n.T(l, "tool.retry")
						case st().Users > 0:
							return i18n.T(l, "tool.remove.after")
						}
						return i18n.T(l, "tool.remove")
					}, func() { m.remove(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.remove") + " " + tn() })
				})
			})
		})
	})
}

// needsSetUp reports whether yt-dlp, which Keepin needs, is not in place:
// never installed, or broken.
func needsSetUp(st components.Status) bool {
	return !newer(st) && (st.Installed == nil || st.Phase == components.Broken)
}

// onboarding reports whether the set-up shows. Whether it does is decided
// when Keepin opens (yt-dlp not in place, owner 2026-12-19), and it stays
// until yt-dlp is ready, a repair included; a component breaking later
// goes through the usual requests and banners, not over the whole window
// (review of the set-up). Pakai YouTube dulu ends it until the next start.
func (m *Model) onboarding() bool {
	return m.onboardOn.Get() && !m.onboardLater.Get()
}

// onboardingScreen is the first start's set-up, in place of the screens:
// what Keepin needs and why, the language, then the same request as any
// component's, without Nanti (PRD 5.6; K02: the size and publisher before
// anything is downloaded, one consent). After an attempt that did not end
// in place (a failure, Batal), YouTube can be used meanwhile.
func onboardingScreen(m *Model) {
	stopped := func() bool {
		st := m.comps.Get()[components.YtDlp]
		return !installing(st) && (m.onboardTried.Get() || st.Err != nil || st.Phase == components.Broken || m.toolErr.Get() != "")
	}
	problem := func() string {
		_ = m.comps.Get()
		if errors.Is(m.d.Components.Problem(), components.ErrDamagedState) {
			return i18n.T(m.lang.Get(), "tool.damaged.note")
		}
		return ""
	}
	ui.ScrollView().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Padding(contentPad), s.Gap(20)).Role(ui.RoleMain).
			Label(m.t("onboard.title")).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				LogoMark(s.Palette.Text, 32)
				ui.Text(m.t("onboard.title")).Style(titleText, s.Grow(1)).Role(ui.RoleHeading).Level(1)
				// The language, before the one consent is asked (each named
				// in itself, as in Settings).
				idx := ui.NewSignal(0)
				if m.lang.Peek() == i18n.EN {
					idx.Set(1)
				}
				segmented(ui.Segmented(idx, "Indonesia", "English"), 2).Label(m.t("settings.language")).OnChange(func() {
					if idx.Peek() == 1 {
						m.lang.Set(i18n.EN)
					} else {
						m.lang.Set(i18n.ID)
					}
					m.save()
				})
			})
			ui.Text(m.t("onboard.body")).Style(bodyText)
			ui.Show(func() bool { return problem() != "" }, func() {
				ui.Text(problem).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
			})
			toolPanel(m, components.YtDlp, m.t("onboard.why"), true)
			ui.Show(stopped, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(m.t("onboard.later.note")).Style(metaText, s.Grow(1), s.Basis(0), s.MinWidth(200))
					button("ghost", nil, m.t("onboard.later"), m.onboardDone).Style(smallPill)
				})
			})
		})
	})
}

// onboardDone ends the set-up for this run: Pakai YouTube dulu.
func (m *Model) onboardDone() {
	m.onboardLater.Set(true)
	m.toolErr.Set("")
}
