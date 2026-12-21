package ui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	"keepin.my.id/desktop/internal/update"
)

var channelOrder = []string{update.ChannelStable, update.ChannelBeta}

// whatsNewDialog shows, once after an update, what changed since the
// version that ran before (newest first); and again from Settings >
// Pembaruan > Apa yang baru. It keeps the keyboard while open, and Escape
// or Tutup closes it.
func whatsNewDialog(m *Model) {
	ui.Dialog(m.whatsNew, func(panel ui.Element) {
		panel.Style(s.Width(s.Fill), s.MaxWidth(560), s.Gap(16), s.Padding(24)).
			Label(func() string { return i18n.F(m.lang.Get(), "whatsnew.title", m.d.Version) })
		ui.Text(func() string { return i18n.F(m.lang.Get(), "whatsnew.title", m.d.Version) }).
			Style(subText).Role(ui.RoleHeading).Level(2)
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(360)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				for _, r := range m.whatsNewOf {
					releaseBlock(m, r, len(m.whatsNewOf) > 1)
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			button("ghost", iconHistory, m.t("whatsnew.history"), func() {
				m.whatsNew.Set(false)
				m.goTo(scrUpdates)
			}).Style(smallPill)
			button("primary", nil, m.t("whatsnew.close"), func() { m.whatsNew.Set(false) }).Style(smallPill).AutoFocus()
		})
	})
}

// releaseBlock is one release's notes: its version and date when asked,
// then each change.
func releaseBlock(m *Model, r releasenotes.Release, heading bool) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Role(ui.RoleGroup).
		Label(func() string { return i18n.F(m.lang.Get(), "whatsnew.version", r.Version, r.Date) }).Children(func() {
		if heading {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(func() string { return i18n.F(m.lang.Get(), "whatsnew.version", r.Version, r.Date) }).
					Style(bodyText, s.FontWeight(s.Semibold)).Role(ui.RoleHeading).Level(3)
				if r.Version == m.d.Version {
					ui.Text(m.t("updates.current")).Style(metaText, s.PaddingX(8), s.PaddingY(2), s.Radius(pillRadius), s.Background(neutralBg))
				}
			})
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Role(ui.RoleList).Children(func() {
			for i := range r.Lines("en") {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Role(ui.RoleListItem).Children(func() {
					ui.Text("•").Style(mutedText)
					ui.Text(func() string {
						if l := r.Lines(string(m.lang.Get())); i < len(l) {
							return l[i]
						}
						return ""
					}).Style(bodyText, s.Grow(1), s.Basis(0), s.MinWidth(0))
				})
			}
		})
	})
}

// channelRow is Settings > Pembaruan > Kanal pembaruan: Stable or Beta,
// saved and followed at once.
func channelRow(m *Model) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(200)).Children(func() {
			ui.Text(m.t("settings.update.channel")).Style(bodyText, s.FontWeight(s.Medium))
			ui.Text(m.t("settings.update.channel.note")).Style(metaText)
		})
		idx := ui.NewSignal(indexOf(channelOrder, m.updChannel.Peek()))
		segmented(ui.Segmented(idx, i18n.T(m.lang.Peek(), "settings.update.channel.stable"),
			i18n.T(m.lang.Peek(), "settings.update.channel.beta")), 2).Label(m.t("settings.update.channel")).OnChange(func() {
			m.setChannel(channelOrder[idx.Peek()])
            // Busy or read-only settings leave the model unchanged, so
            // the effect below won't run to restore the selection.
            idx.Set(indexOf(channelOrder,m.updChannel.Peek()))
		})
		ui.Effect(func() { idx.Set(indexOf(channelOrder, m.updChannel.Get())) }) // back to what is followed
	})
}

// updatesScreen is Settings > Riwayat pembaruan: the versions this
// computer ran, then the notes of every release, newest first.
func updatesScreen(m *Model) {
	var changes []settings.VersionChange
	if m.d.Settings != nil {
		changes = slices.Clone(m.d.Settings.Current().Versions)
		slices.Reverse(changes)
	}
	notes := releasenotes.All()
	ui.ScrollView().Style(fill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Padding(contentPad), s.Gap(28)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
				button("ghost", iconBack, m.t("updates.back"), func() { m.goTo(scrSettings) }).Style(smallPill, s.MarginLeft(-14))
				ui.Text(m.t("updates.title")).Style(titleText).Role(ui.RoleHeading).Level(1)
			})
			group(m.t("updates.device"), func() {
				if len(changes) == 0 {
					ui.Text(m.t("updates.device.empty")).Style(mutedText)
					return
				}
				ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleList).Children(func() {
					for _, c := range changes {
						ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.PaddingY(10), s.Align(s.Center), s.Wrap(true),
							s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(hairline)).Role(ui.RoleListItem).Children(func() {
							ui.Text(func() string {
								if c.From == "" {
									return i18n.F(m.lang.Get(), "updates.device.first", c.To)
								}
								return i18n.F(m.lang.Get(), "updates.device.change", c.From, c.To)
							}).Style(bodyText, s.Grow(1), s.Basis(0), s.MinWidth(200))
							ui.Text(c.At.Local().Format("2006-01-02 15:04")).Style(numText)
						})
					}
				})
			})
			group(m.t("updates.releases"), func() {
				if len(notes) == 0 {
					ui.Text(m.t("updates.releases.empty")).Style(mutedText)
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
					for _, r := range notes {
						releaseBlock(m, r, true)
					}
				})
			})
		})
	})
}
