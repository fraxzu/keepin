package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/settings"
)

var themeOrder = []string{settings.ThemeSystem, settings.ThemeLight, settings.ThemeDark}

// settingsScreen saves each change as it is made, shows a failed save and
// puts the view back to what is saved (PRD 5.5). Groups of Phase 3–5 say
// when they arrive.
func settingsScreen(m *Model) {
	ui.ScrollView().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Padding(contentPad), s.Gap(28)).Children(func() {
			ui.Text(m.t("settings.title")).Style(titleText).Role(ui.RoleHeading).Level(1)
			ui.Show(func() bool { return m.saveErr.Get() != "" }, func() {
				banner(kindError, func() string { return m.saveErr.Get() }, nil, func() {
					button("ghost", nil, m.t("bulk.ignore"), func() { m.saveErr.Set("") }).Style(smallPill)
				})
			})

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
			})

			group(m.t("settings.appearance"), func() {
				settingRow(m.t("settings.theme"), nil, func() {
					idx := ui.NewSignal(indexOf(themeOrder, m.theme.Peek()))
					segmented(ui.Segmented(idx, i18n.T(m.lang.Peek(), "settings.theme.system"), i18n.T(m.lang.Peek(), "settings.theme.light"),
						i18n.T(m.lang.Peek(), "settings.theme.dark")), 3).Label(m.t("settings.theme")).OnChange(func() {
						m.theme.Set(themeOrder[idx.Peek()])
						m.save()
					})
					ui.Effect(func() { idx.Set(indexOf(themeOrder, m.theme.Get())) })
				})
				settingRow(m.t("settings.language"), nil, func() {
					idx := ui.NewSignal(0)
					if m.lang.Peek() == i18n.EN {
						idx.Set(1)
					}
					// Each language named in itself.
					segmented(ui.Segmented(idx, "Indonesia", "English"), 2).Label(m.t("settings.language")).OnChange(func() {
						if idx.Peek() == 1 {
							m.lang.Set(i18n.EN)
						} else {
							m.lang.Set(i18n.ID)
						}
						m.save()
					})
				})
			})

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
					ui.Switch(on, "").Label(m.t("settings.history")).OnChange(func() {
						if on.Peek() != m.keepHist.Peek() {
							m.setKeepHistory(on.Peek())
						}
					})
				})
			})
			group(m.t("settings.updates"), func() {
				ui.Text(m.t("settings.updates.note")).Style(mutedText)
			})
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

func group(title func() string, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Role(ui.RoleGroup).Label(title).Children(func() {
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
