package ui

import (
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
	case st.Phase == components.Broken:
		return i18n.T(l, "tool.broken"), kindError
	case st.Err != nil:
		return i18n.T(l, "tool.failed"), kindError
	case st.RemoveWhenIdle:
		return i18n.T(l, "tool.removing"), kindWarning
	case st.Phase == components.Ready && st.UpdateAvailable():
		return i18n.F(l, "tool.update.to", st.Release.Version), kindWarning
	case st.Phase == components.Ready:
		return i18n.T(l, "tool.ready"), kindSuccess
	case st.Decision == components.Later:
		return i18n.T(l, "tool.deferred"), kindNeutral
	}
	return i18n.T(l, "tool.absent"), kindNeutral
}

// toolPanel asks for one component, before anything of it is downloaded
// (PRD 4.3, 5.6; Astryx Banner, which stays until the user acts, and
// ProgressBar). It shows why, the publisher, the version, the download and
// installed sizes, that the choice is remembered, and then the transfer
// and the check in the same place; a failure keeps its recovery there.
func toolPanel(m *Model, name components.Name, why func() string) {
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
		ui.Show(func() bool { return get().Err != nil }, func() {
			ui.Text(func() string {
				l := m.lang.Get()
				code := apperr.CodeOf(get().Err)
				return i18n.Error(l, code) + " " + i18n.F(l, "error.code", code)
			}).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Show(func() bool { return m.toolErr.Get() != "" }, func() {
			ui.Text(func() string { return m.toolErr.Get() }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Text(func() string {
			l := m.lang.Get()
			if get().Decision == components.Later {
				return i18n.F(l, "tool.deferred.note", tn())
			}
			return i18n.F(l, "tool.remember", tn())
		}).Style(metaText)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			ui.Show(func() bool { p := get().Phase; return p == components.Fetching || p == components.Checking }, func() {
				button("secondary", nil, m.t("tool.cancel"), func() { m.d.Components.Cancel(name) }).Style(smallPill)
			}, func() {
				ui.Show(func() bool { return get().Phase == components.Broken }, func() {
					button("ghost", nil, m.t("tool.remove"), func() { m.d.Components.Remove(name) }).Style(smallPill)
					button("primary", iconRetry, m.t("tool.retry"), func() { m.install(name) }).Style(smallPill)
				}, func() {
					ui.Show(func() bool { return get().Phase != components.Ready }, func() {
						ui.Show(func() bool { return get().Decision != components.Later }, func() {
							button("ghost", nil, m.t("tool.later"), func() { m.later(name) }).Style(smallPill)
						})
						button("primary", iconDownload, func() string {
							l := m.lang.Get()
							if get().Err != nil {
								return i18n.T(l, "tool.retry")
							}
							return i18n.F(l, "tool.install", tn())
						}, func() { m.install(name) }).Style(smallPill)
					})
				})
			})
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
		})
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
			})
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
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				st := func() components.Status { return get() }
				busy := func() bool { p := st().Phase; return p == components.Fetching || p == components.Checking }
				ui.Show(busy, func() {
					button("secondary", nil, m.t("tool.cancel"), func() { m.d.Components.Cancel(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.cancel") + " " + tn() })
				})
				ui.Show(func() bool { return !busy() && st().Installed == nil && st().Phase != components.Broken }, func() {
					button("primary", iconDownload, m.t("tool.install.short"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return i18n.F(m.lang.Get(), "tool.install", tn()) })
				})
				ui.Show(func() bool { return !busy() && st().UpdateAvailable() }, func() {
					button("primary", iconRetry, m.t("tool.update"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.update") + " " + tn() })
				})
				ui.Show(func() bool { return !busy() && st().Phase == components.Broken }, func() {
					button("primary", iconRetry, m.t("tool.retry"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.retry") + " " + tn() })
				})
				ui.Show(func() bool { return !busy() && st().Installed != nil && !st().RemoveWhenIdle }, func() {
					button("ghost", nil, func() string {
						if st().Users > 0 {
							return i18n.T(m.lang.Get(), "tool.remove.after")
						}
						return i18n.T(m.lang.Get(), "tool.remove")
					}, func() { m.d.Components.Remove(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.remove") + " " + tn() })
				})
			})
		})
	})
}
