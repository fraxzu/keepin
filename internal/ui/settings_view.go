package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
)

var themeOrder = []string{settings.ThemeSystem, settings.ThemeLight, settings.ThemeDark}

// saveErrBanner tells of a setting that was not saved or a folder that was
// refused, on each screen that offers to change one, until it is put away.
func saveErrBanner(m *Model) {
	ui.Show(func() bool { return m.saveErr.Get() != "" }, func() {
		banner(kindError, func() string { return m.saveErr.Get() }, nil, func() {
			button("ghost", nil, m.t("bulk.ignore"), func() { m.saveErr.Set("") }).Style(smallPill)
		})
	})
}

// settingsScreen saves each change as it is made, shows a failed save and
// puts the view back to what is saved (PRD 5.5). Groups of Phase 3–5 say
// when they arrive.
func settingsScreen(m *Model) {
	ui.ScrollView().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Padding(contentPad), s.Gap(28)).Children(func() {
			ui.Text(m.t("settings.title")).Style(titleText).Role(ui.RoleHeading).Level(1)
			saveErrBanner(m)

			group(m.t("settings.downloads"), func() {
				settingRow(m.t("settings.folder"), func() string { return displayDirIn(m) }, func() {
					button("secondary", iconFolder, m.t("dest.change"), m.chooseFolder).Style(smallPill).Label(m.t("dest.change.label"))
				})
				settingRow(m.t("settings.quality"), nil, func() { qualitySelect(m) })
				qualityHint(m)
				settingRow(m.t("settings.active"), nil, func() {
					active := ui.NewSignal(m.maxActive.Peek() - 1)
					segmented(ui.Segmented(active, "1", "2", "3", "4"), 4).Label(m.t("settings.active")).OnChange(func() {
						m.maxActive.Set(active.Peek() + 1)
						m.save()
					})
					ui.Effect(func() { active.Set(m.maxActive.Get() - 1) })
				})
				ui.Show(func() bool { return m.d.Notify != nil }, func() {
					on := ui.NewSignal(m.notify.Peek())
					ui.Effect(func() { on.Set(m.notify.Get()) }) // back to what is saved
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingY(6)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(200)).Children(func() {
							ui.Text(m.t("settings.notify")).Style(bodyText, s.TextColor(s.Palette.TextMuted))
							ui.Text(m.t("settings.notify.note")).Style(metaText)
						})
						toggle(on).Label(m.t("settings.notify")).OnChange(func() {
							if on.Peek() != m.notify.Peek() {
								m.setNotify(on.Peek())
							}
						})
					})
				})
			})

			group(m.t("settings.appearance"), func() {
				settingRow(m.t("settings.theme"), nil, func() {
					idx := ui.NewSignal(indexOf(themeOrder, m.theme.Peek()))
					m.perLanguage(func() {
						segmented(ui.Segmented(idx, m.now("settings.theme.system"), m.now("settings.theme.light"),
							m.now("settings.theme.dark")), 3).Label(m.t("settings.theme")).OnChange(func() {
							m.theme.Set(themeOrder[idx.Peek()])
							m.save()
						})
					})
					ui.Effect(func() { idx.Set(indexOf(themeOrder, m.theme.Get())) })
				})
				settingRow(m.t("settings.language"), nil, func() {
					languageSelect(m)
				})
				ui.Show(func() bool { return i18n.Draft(m.lang.Get()) && m.d.OpenURL != nil }, func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(m.t("settings.language.draft")).Style(metaText, s.Grow(1), s.Basis(0), s.MinWidth(200))
						button("ghost", nil, m.t("settings.language.tell"), func() { m.openNotes(i18n.Corrections(m.lang.Peek())) }).Style(smallPill)
					})
				})
				settingRow(m.t("settings.font"), nil, func() { fontSelect(m) })
				ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.PaddingY(6)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Text(m.t("settings.tint")).Style(bodyText)
						ui.Text(m.t("settings.tint.note")).Style(metaText)
					})
					TintChooser(m.chooser(func() int { return lookColumns(m) }))
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.PaddingY(6)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Text(m.t("settings.backdrop")).Style(bodyText)
						ui.Text(m.t("settings.backdrop.note")).Style(metaText)
					})
					BackdropChooser(m.chooser(func() int { return min(lookColumns(m), 5) }))
				})
				GlassSwitch(m.chooser(nil))
				follow := ui.NewSignal(m.follow.Peek())
				ui.Effect(func() { follow.Set(m.follow.Get()) }) // back to what is saved
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingY(6)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(200)).Children(func() {
						ui.Text(m.t("settings.follow")).Style(bodyText, s.TextColor(s.Palette.TextMuted))
						ui.Text(m.t("settings.follow.note")).Style(metaText)
					})
					toggle(follow).Label(m.t("settings.follow")).OnChange(func() {
						if follow.Peek() != m.follow.Peek() {
							m.follow.Set(follow.Peek())
							m.save()
						}
					})
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.PaddingY(6)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Text(m.t("settings.layout")).Style(bodyText)
						ui.Text(m.t("settings.layout.note")).Style(metaText)
					})
					layoutPicker(m)
				})
			})

			if m.d.Network != nil {
				group(m.t("network.title"), func() { networkGroup(m) })
			}
			group(m.t("settings.components"), func() { componentsGroup(m) })
			group(m.t("settings.privacy"), func() {
				ui.Text(m.t("settings.privacy.note")).Style(mutedText)
				// After Astryx's Switch: on and off take effect at once.
				on := ui.NewSignal(m.keepHist.Peek())
				ui.Effect(func() { on.Set(m.keepHist.Get()) }) // back to what is saved
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(200)).Children(func() {
						ui.Text(m.t("settings.history")).Style(bodyText, s.FontWeight(s.Medium))
						ui.Text(m.t("settings.history.note")).Style(metaText)
					})
					toggle(on).Label(m.t("settings.history")).OnChange(func() {
						if on.Peek() != m.keepHist.Peek() {
							m.setKeepHistory(on.Peek())
						}
					})
				})
				// Local diagnostics: what they hold, their preview, a copy
				// saved only by the user's action, and their removal
				// (PRD 10.3).
				ui.Show(func() bool { return m.d.Diag != nil }, func() {
					m.reloadDiag()
					ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.PaddingTop(8)).Children(func() {
						ui.Text(m.t("settings.diag")).Style(bodyText, s.FontWeight(s.Medium))
						ui.Text(m.t("settings.diag.note")).Style(metaText)
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Text(func() string { return i18n.F(m.lang.Get(), "settings.diag.count", len(m.diagEvents.Get())) }).Style(metaText, s.Grow(1))
							button("ghost", nil, func() string {
								if m.diagOpen.Get() {
									return i18n.T(m.lang.Get(), "settings.diag.hide")
								}
								return i18n.T(m.lang.Get(), "settings.diag.show")
							}, func() { m.reloadDiag(); m.diagOpen.Set(!m.diagOpen.Peek()) }).Style(smallPill).
								Expanded(func() bool { return m.diagOpen.Get() })
							// A copy only of what the user has seen (PRD 10.3).
							ui.Show(func() bool { return m.diagOpen.Get() && len(m.diagEvents.Get()) > 0 && m.d.SaveFile != nil }, func() {
								button("secondary", nil, m.t("settings.diag.save"), m.saveDiag).Style(smallPill)
							})
							ui.Show(func() bool { return len(m.diagEvents.Get()) > 0 }, func() {
								button("ghost", iconClose, m.t("settings.diag.clear"), m.clearDiag).Style(smallPill)
							})
						})
						ui.Show(func() bool { return m.diagNote.Get() != "" }, func() {
							ui.Text(func() string { return i18n.T(m.lang.Get(), m.diagNote.Get()) }).Style(metaText)
						})
						ui.Show(func() bool { return m.diagOpen.Get() }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(12), s.Radius(12), s.Background(neutralBg())).
								Label(m.t("settings.diag")).Children(func() {
								ui.Show(func() bool { return len(m.diagEvents.Get()) == 0 }, func() {
									ui.Text(m.t("settings.diag.empty")).Style(metaText)
								})
								// Every entry the copy would hold, in a bounded virtual list.
								ui.Column().Style(s.Width(s.Fill), s.Height(220)).Children(func() {
									ui.List(func() []int {
										ids := make([]int, len(m.diagEvents.Get()))
										for i := range ids {
											ids[i] = i
										}
										return ids
									}, func(i int) int { return i }, func(i int, r ui.ListRow) {
										ui.Text(func() string {
											ev := m.diagEvents.Get()
											if i < len(ev) {
												return diagLine(ev[i])
											}
											return ""
										}).Style(numText)
									}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
								})
							})
						})
					})
				})
			})
			updates := group(m.t("settings.updates"), func() {
				updatesGroup(m)
			})
			if m.toUpdates {
				m.toUpdates = false
				updates.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
			}
			group(m.t("settings.shortcuts"), func() {
				ui.Text(m.t("settings.shortcuts.detail")).Style(mutedText)
			})
			group(m.t("settings.about"), func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Icon(iconLogo).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Text))
					ui.Text(func() string { return i18n.F(m.lang.Get(), "settings.version", m.d.Version) }).Style(bodyText, s.FontWeight(s.Medium))
				})
				ui.Text(m.t("settings.license")).Style(mutedText)
				ui.Text(m.t("settings.thirdparty")).Style(mutedText)
				ui.Text(m.t("settings.terms")).Style(mutedText)
			})
		})
	})
}

// languageSelect chooses the language, each named in itself, and shows the
// interface in it at once.
func languageSelect(m *Model) {
	var codes []string
	for _, l := range i18n.Languages() {
		codes = append(codes, string(l.Lang))
	}
	code := ui.NewSignal(string(m.lang.Peek()))
	ui.Effect(func() { code.Set(string(m.lang.Get())) }) // also back, when it could not be saved
	selectNamed(code, codes, func(c string) string { return i18n.Name(i18n.Lang(c)) }).
		Label(m.t("settings.language")).OnChange(func() {
		m.lang.Set(i18n.Parse(code.Peek()))
		m.save()
	})
}

// fontSelect chooses the typeface, each named in itself: a Select in
// Keepin's look whose options have their own font. The fonts are registered
// as the options open.
func fontSelect(m *Model) {
	font := ui.NewSignal(m.font.Peek())
	ui.Effect(func() { font.Set(m.font.Get()) }) // also back, when it could not be saved
	name := func(f string) string { return FontName(m.lang.Get(), f) }
	sel := ui.SelectBase(font)
	sel.Trigger.Style(pointer, s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.MinWidth(140), s.NoShrink(true), s.Padding(6, 14), s.Radius(10),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).
		Label(m.t("settings.font")).Value(func() string { return name(font.Get()) }).OnChange(func() {
		m.font.Set(font.Peek())
		m.save()
	}).Children(func() {
		ui.Text(func() string { return name(font.Get()) }).Style(s.SingleLine(true))
		ui.Box().Style(s.Width(10), s.Height(10), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			var arrow ui.Path
			arrow.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&arrow, 1.5, s.Palette.TextMuted)
		})
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Padding(4), s.Radius(12), s.MinWidth(200), s.Overflow(s.Scroll), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.16)}))
		for _, f := range settings.Fonts() {
			sel.Item(f).Label(func() string { return name(f) }).
				Style(pointer, s.Align(s.Center), s.Gap(8), s.Padding(4, 8), s.MinHeight(30), s.Radius(9),
					s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))).Children(func() {
				ui.Text(func() string {
					if font.Get() == f {
						return "✓"
					}
					return ""
				}).Style(s.Width(12), s.NoShrink(true))
				ui.Text(func() string { return name(f) }).Style(s.Font(FontFamily(f)))
			})
		}
	})
}

func group(title func() string, fn func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Role(ui.RoleGroup).Label(title).Children(func() {
		sectionTitle(title)
		fn()
	})
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return 0
}

// updatesGroup is Settings > Pembaruan (PRD 5.5, 9.4): whether Keepin
// checks by itself, Periksa sekarang, and what the last check found; then
// What's New and the update history, which need no channel. A build without
// an update channel says so and checks nothing.
func updatesGroup(m *Model) {
	if m.d.Updates == nil || !m.d.Updates.On() {
		ui.Text(m.t("settings.update.off")).Style(mutedText)
	} else {
		updateChecks(m)
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.PaddingTop(4)).Children(func() {
		if _, ok := releasenotes.Get(m.d.Version); ok {
			button("secondary", nil, m.t("settings.update.whatsnew"), m.showWhatsNew).Style(smallPill)
		}
		button("secondary", iconHistory, m.t("settings.update.history"), func() { m.goTo(scrUpdates) }).Style(smallPill)
	})
}

// updateChecks is the part of Settings > Pembaruan of a build with an
// update channel.
func updateChecks(m *Model) {
	m.upd.Set(m.d.Updates.State())
	on := ui.NewSignal(m.autoUpd.Peek())
	ui.Effect(func() { on.Set(m.autoUpd.Get()) })
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(200)).Children(func() {
			ui.Text(m.t("settings.update.auto")).Style(bodyText, s.FontWeight(s.Medium))
			ui.Text(m.t("settings.update.auto.note")).Style(metaText)
		})
		toggle(on).Label(m.t("settings.update.auto")).OnChange(func() {
			if on.Peek() != m.autoUpd.Peek() {
				m.setAutoUpdate(on.Peek())
			}
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(func() string {
			l := m.lang.Get()
			if b := m.updBusy.Get(); b != "" {
				if d := m.updDone.Get(); d >= 0 && b == "settings.update.downloading" {
					return i18n.T(l, b) + " " + i18n.Percent(int64(d*1000), 1000)
				}
				return i18n.T(l, b)
			}
			st := m.upd.Get()
			switch {
			case !st.FailedAt.IsZero() && st.FailedAt.After(st.CheckedAt):
				// Never "up to date" after a check that was not taken.
				return i18n.F(l, "settings.update.lastfailed."+st.Failure, st.FailedAt.Local().Format("2006-01-02 15:04"))
			case st.Available != nil && st.Ready != "":
				return i18n.F(l, "settings.update.ready", st.Available.Version)
			case st.Available != nil && m.d.Linux:
				return i18n.F(l, "update.told.title", st.Available.Version) + " · " + i18n.T(l, "update.told.how")
			case st.Available != nil:
				return i18n.F(l, "settings.update.available", st.Available.Version, i18n.Size(l, st.Available.Size))
			case !st.CheckedAt.IsZero():
				return i18n.F(l, "settings.update.current", st.CheckedAt.Local().Format("2006-01-02 15:04"))
			}
			return i18n.T(l, "settings.update.never")
		}).Style(metaText, s.Grow(1), s.Basis(0), s.MinWidth(200)).Role(ui.RoleStatus)
		// What the release offered changes, from its signed notes address.
		ui.Show(func() bool {
			st := m.upd.Get()
			return st.Available != nil && st.Available.Notes != "" && m.d.OpenURL != nil && !m.d.Linux
		}, func() {
			button("ghost", nil, m.t("settings.update.notes"), func() {
				if st := m.upd.Peek(); st.Available != nil {
					m.openNotes(st.Available.Notes)
				}
			}).Style(smallPill)
		})
		releaseButton(m)
		ui.Show(func() bool {
			st := m.upd.Get()
			return st.Available != nil && st.Ready == "" && m.updBusy.Get() == "" && !m.d.Linux
		}, func() {
			button("primary", iconDownload, m.t("settings.update.download"), m.downloadUpdate).Style(smallPill)
		})
		// Restarting is offered once the queue is done: an update never
		// cuts it (PRD 9.4).
		ui.Show(func() bool {
			st := m.upd.Get()
			return m.d.Restart != nil && st.Available != nil && st.Ready != "" && m.updBusy.Get() == "" && queueDone(m.jobs.Get())
		}, func() {
			button("primary", iconRetry, m.t("settings.update.restart"), m.d.Restart).Style(smallPill)
		})
		ui.Show(func() bool { return m.updBusy.Get() == "" }, func() {
			button("secondary", iconRetry, m.t("settings.update.check"), func() { m.checkUpdate(false) }).Style(smallPill)
		})
	})
	ui.Show(func() bool { return m.updErr.Get() != "" }, func() {
		ui.Text(func() string { return i18n.T(m.lang.Get(), m.updErr.Get()) }).Style(metaText)
	})
	// Why the download waiting was not put in place at the last close.
	ui.Show(func() bool {
		st, f := m.upd.Get(), m.d.ApplyFailed
		return f[0] != "" && st.Available != nil && st.Ready != "" && st.Available.Version == f[1]
	}, func() {
		ui.Text(func() string {
			f := m.d.ApplyFailed
			return i18n.F(m.lang.Get(), "settings.update.applyfail."+f[0], f[1])
		}).Style(metaText).Role(ui.RoleStatus)
	})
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
