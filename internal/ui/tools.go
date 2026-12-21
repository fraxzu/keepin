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
	case st.Verifying:
		return i18n.T(l, "tool.verifying"), kindInfo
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

// panelKind is where a component request shows: a plain request, the
// request for yt-dlp, which search and downloads need (Wajib), or the
// first start's set-up, which is that request in full.
type panelKind int

const (
	panelPlain panelKind = iota
	panelRequired
	panelSetUp
)

// toolPanel asks for one component, before anything of it is downloaded
// (PRD 4.3, 5.6; Astryx Banner, which stays until the user acts, and
// ProgressBar). It shows why, the publisher, the version, the download and
// installed sizes, that the choice is remembered, and then the transfer
// with its percentage and the check in the same place; a failure keeps its
// recovery there (Coba lagi and Nanti; Perbaiki and Hapus once broken).
func toolPanel(m *Model, name components.Name, why func() string, kind panelKind) {
	get := func() components.Status { return m.comps.Get()[name] }
	tn := func() string { return toolName(m.lang.Get(), name) }
	heading := func() string {
		if kind == panelSetUp {
			return i18n.T(m.lang.Get(), "onboard.title")
		}
		return i18n.F(m.lang.Get(), "tool.title", tn())
	}
	title := func() string {
		phase, _ := toolPhase(m.lang.Get(), get())
		return heading() + " · " + phase
	}
	ui.Column().Style(card, s.Gap(12)).Role(ui.RoleGroup).Label(title).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Icon(iconDownload).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Text), s.NoShrink(true))
			level := 2
			if kind == panelSetUp {
				level = 1 // the screen's own heading
			}
			ui.Text(heading).Style(subText, s.Grow(1)).Role(ui.RoleHeading).Level(level)
			if kind != panelPlain {
				badge(kindInfo, i18n.T(m.lang.Get(), "tool.required"))
			}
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
		// The transfer, with its percentage once the total is known, and
		// the check, in place (PRD 5.6).
		ui.Show(func() bool { return installing(get()) || get().Verifying }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.ProgressBar(func() float64 {
					st := get()
					if st.Phase != components.Fetching || st.Total <= 0 {
						return -1
					}
					return float64(st.Done) / float64(st.Total)
				}).Label(func() string { return i18n.F(m.lang.Get(), "tool.progress", tn()) }).
					Style(s.Grow(1), s.Height(6), s.Radius(3), s.Background(trackColor))
				ui.Text(func() string {
					st := get()
					if st.Phase != components.Fetching || st.Total <= 0 {
						return ""
					}
					return i18n.Percent(st.Done, st.Total)
				}).Style(numText, s.NoWrap(true))
			})
		})
		ui.Show(func() bool { return toolErrText(m.lang.Get(), get()) != "" }, func() {
			ui.Text(func() string { return toolErrText(m.lang.Get(), get()) }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Show(func() bool { return m.toolErr.Get() != "" }, func() {
			ui.Text(func() string { return m.toolErr.Get() }).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
		})
		ui.Text(func() string {
			l := m.lang.Get()
			switch {
			case kind == panelSetUp:
				return i18n.T(l, "onboard.note")
			case get().Decision == components.Later:
				return i18n.F(l, "tool.deferred.note", tn())
			case kind == panelRequired:
				return i18n.F(l, "tool.required.note", tn())
			}
			return i18n.F(l, "tool.remember", tn())
		}).Style(metaText)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			ui.Show(func() bool { return installing(get()) }, func() {
				b := button("secondary", nil, m.t("tool.cancel"), func() { m.cancelInstall(name) }).Style(smallPill)
				if kind == panelSetUp {
					b.AutoFocus() // the button it replaces had the focus
				}
			}, func() {
				ui.Show(func() bool { return newer(get()) || get().Verifying }, func() {}, func() {
					toolActions(m, name, get, tn, kind)
				})
			})
		})
	})
}

// toolActions are a panel's actions while nothing installs: Perbaiki and
// Hapus for a broken component, else Nanti and Pasang (Coba lagi after a
// failure). The set-up's Nanti always shows: it is how Keepin opens
// without yt-dlp (PRD 4.3); its Pasang is Pasang & Lanjutkan.
func toolActions(m *Model, name components.Name, get func() components.Status, tn func() string, kind panelKind) {
	focus := func(b ui.Element) {
		if kind == panelSetUp {
			b.AutoFocus()
		}
	}
	ui.Show(func() bool { return get().Phase == components.Broken }, func() {
		if kind == panelSetUp {
			button("ghost", nil, m.t("tool.later"), m.setUpLater).Style(smallPill)
		} else {
			button("ghost", nil, m.t("tool.remove"), func() { m.remove(name) }).Style(smallPill)
		}
		focus(button("primary", iconRetry, m.t("tool.repair"), func() { m.install(name) }).Style(smallPill))
	}, func() {
		ui.Show(func() bool { return get().Phase != components.Ready }, func() {
			ui.Show(func() bool { return kind == panelSetUp || get().Decision != components.Later }, func() {
				later := func() { m.later(name) }
				if kind == panelSetUp {
					later = m.setUpLater
				}
				button("ghost", nil, m.t("tool.later"), later).Style(smallPill)
			})
			focus(button("primary", iconDownload, func() string {
				l := m.lang.Get()
				switch {
				case get().Err != nil:
					return i18n.T(l, "tool.retry")
				case kind == panelSetUp:
					return i18n.T(l, "onboard.install")
				}
				return i18n.F(l, "tool.install", tn())
			}, func() { m.install(name) }).Style(smallPill))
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
			// yt-dlp is needed to search on every platform (PRD v1.4).
			return i18n.F(l, "tool.why.ytdlp", link.Platform(m.recognized()).Name())
		}, panelFor(name))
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
			}, panelFor(name))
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
					if name == components.YtDlp {
						badge(kindInfo, i18n.T(m.lang.Get(), "tool.required"))
					}
					ui.Dynamic(func() {
						phase, kind := toolPhase(m.lang.Get(), get())
						badge(kind, phase)
					})
				})
				ui.Text(m.t("tool.purpose." + map[components.Name]string{components.YtDlp: "ytdlp", components.FFmpeg: "ffmpeg", components.Deno: "deno"}[name])).Style(metaText)
				if name == components.YtDlp {
					// What removing it does, and how it comes back (PRD 9.3).
					ui.Text(m.t("tool.required.impact")).Style(metaText)
				}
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
					button("secondary", nil, m.t("tool.cancel"), func() { m.cancelInstall(name) }).Style(smallPill).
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
					button("primary", iconRetry, m.t("tool.repair"), func() { m.install(name) }).Style(smallPill).
						Label(func() string { return m.now("tool.repair") + " " + tn() })
				})
				// Hapus, Hapus setelah selesai, or Coba lagi after a removal
				// that could not be saved (review P3-03). Removing yt-dlp
				// withdraws its consent and holds search and downloads.
				ui.Show(func() bool {
					return idle() && (st().Installed != nil || st().Phase == components.Broken) && !st().RemoveWhenIdle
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

// panelFor is the request kind of a component: yt-dlp is Wajib.
func panelFor(name components.Name) panelKind {
	if name == components.YtDlp {
		return panelRequired
	}
	return panelPlain
}

// needsSetUp reports a profile that has never decided about yt-dlp and
// has none: a new one, or one whose yt-dlp was removed (PRD 4.3, 5.6).
func needsSetUp(st components.Status) bool {
	return !newer(st) && st.Installed == nil && st.Decision == components.Undecided
}

// ytReady reports whether search and downloads are open: yt-dlp installed,
// checked and not on its way out (PRD 4.3). Without a component manager
// (tests of other parts) nothing is held.
func (m *Model) ytReady() bool {
	if m.d.Components == nil {
		// No component manager: held when the host says why (yt-dlp
		// cannot be set up), open only in tests of other parts.
		return m.d.ComponentsErr == nil
	}
	return m.comps.Get()[components.YtDlp].Usable()
}

// onboarding reports whether the set-up shows. Whether it does is decided
// when Keepin opens, and it stays until yt-dlp is ready (Pasang &
// Lanjutkan) or the user picks Nanti, which is remembered; a component
// breaking later goes through the usual requests and the banner.
func (m *Model) onboarding() bool { return m.onboardOn.Get() }

// setUpLater is the set-up's Nanti: remembered, and Keepin opens with
// search and downloads held until yt-dlp is ready (PRD 4.3.2).
func (m *Model) setUpLater() {
	m.later(components.YtDlp)
	m.onboardOn.Set(false)
	m.toolErr.Set("")
}

// onboardingScreen is the first start's set-up, in place of the screens
// (PRD 4.3, 5.6): the language, then what yt-dlp is for, its publisher,
// version and sizes, Wajib, Nanti and Pasang & Lanjutkan. Nothing is
// downloaded before Pasang & Lanjutkan.
func onboardingScreen(m *Model) {
	problem := func() string {
		_ = m.comps.Get()
		if errors.Is(m.d.Components.Problem(), components.ErrDamagedState) {
			return i18n.T(m.lang.Get(), "tool.damaged.note")
		}
		return ""
	}
	ui.ScrollView().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(680), s.Padding(contentPad), s.Gap(20)).Role(ui.RoleMain).
			Label(m.t("onboard.title")).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				LogoMark(s.Palette.Text, 28)
				ui.Text("Keepin").Style(subText, s.Grow(1))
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
			ui.Show(func() bool { return problem() != "" }, func() {
				ui.Text(problem).Style(s.FontSize(sizeMeta), s.TextColor(errorFg))
			})
			toolPanel(m, components.YtDlp, m.t("onboard.body"), panelSetUp)
		})
	})
}

// ytBanner says, on every screen, that search and downloads wait for
// yt-dlp and what to do: checking it, its transfer, Pasang, Perbaiki or
// Coba lagi (PRD 4.3, 9.3). It is left out where the link's own request
// for yt-dlp already shows.
func ytBanner(m *Model) {
	if m.d.Components == nil {
		if m.d.ComponentsErr != nil {
			// yt-dlp cannot be set up here: search and downloads stay held,
			// with why and its code (PRD 4.3, 11).
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
				banner(kindError, m.t("yt.banner.unavailable"), func() string {
					l := m.lang.Get()
					code := apperr.CodeOf(m.d.ComponentsErr)
					return i18n.Error(l, code) + " " + i18n.F(l, "error.code", code)
				}, nil)
			})
		}
		return
	}
	get := func() components.Status { return m.comps.Get()[components.YtDlp] }
	show := func() bool {
		if m.ytReady() || m.onboarding() || newer(get()) {
			return false
		}
		return !(m.screen.Get() == scrDownload && m.state.Get() == lkTool && m.need.Get() == components.YtDlp)
	}
	ui.Show(show, func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(16)).Children(func() {
			kind := func() string {
				st := get()
				switch {
				case st.Verifying, installing(st):
					return kindInfo
				case st.Phase == components.Broken || st.Err != nil:
					return kindError
				}
				return kindWarning
			}
			ui.Dynamic(func() {
				banner(kind(), func() string {
					l := m.lang.Get()
					st := get()
					switch {
					case st.Verifying:
						return i18n.T(l, "yt.banner.verifying")
					case installing(st):
						phase, _ := toolPhase(l, st)
						return phase
					case st.Phase == components.Broken:
						return i18n.T(l, "yt.banner.broken")
					case st.RemoveWhenIdle:
						return i18n.T(l, "yt.banner.removing")
					}
					return i18n.T(l, "yt.banner.absent")
				}, func() string {
					if st := get(); st.Err != nil {
						return toolErrText(m.lang.Get(), st)
					}
					return i18n.T(m.lang.Get(), "yt.banner.body")
				}, func() {
					ui.Show(func() bool { st := get(); return !installing(st) && !st.Verifying && !st.RemoveWhenIdle }, func() {
						button("primary", iconDownload, func() string {
							l := m.lang.Get()
							st := get()
							switch {
							case st.Phase == components.Broken:
								return i18n.T(l, "tool.repair")
							case st.Err != nil:
								return i18n.T(l, "tool.retry")
							}
							return i18n.F(l, "tool.install", toolName(l, components.YtDlp))
						}, func() { m.install(components.YtDlp) }).Style(smallPill)
					})
					ui.Show(func() bool { return installing(get()) }, func() {
						button("secondary", nil, m.t("tool.cancel"), func() { m.cancelInstall(components.YtDlp) }).Style(smallPill)
					})
				})
			})
		})
	})
}
