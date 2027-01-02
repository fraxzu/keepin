package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/netroute"
	"keepin.my.id/desktop/internal/settings"
)

// networkGroup is Settings > Jaringan: the proxy, the version of IP, the DNS,
// and a test of them.
func networkGroup(m *Model) {
	f := NewNetworkForm(NetworkHost{Route: m.d.Network, Lang: m.lang.Get, Changed: m.networkChanged, Post: m.ctx.Post,
		Save: func(edit func(*netroute.Config)) (netroute.Config, error) {
			if m.d.Settings == nil {
				cfg := m.d.Network.Config()
				edit(&cfg)
				return cfg, nil
			}
			err := m.update(func(st *settings.Settings) { edit(&st.Network) })
			return m.saved.Network, err
		}})
	m.network = f

	networkRow(m, "network.proxy", "network.proxy.note", func() {
		networkChoice(m, "network.proxy", f.Mode, f.Modes(), f.ModeName, f.SetMode)
	})
	ui.Show(f.Manual, func() { networkProxy(m, f) })

	networkRow(m, "network.ip", "network.ip.note", func() {
		networkChoice(m, "network.ip", f.IP, f.Versions(), f.VersionName, f.SetIP)
	})

	networkRow(m, "network.dns", "network.dns.note", func() {
		networkSelect(m, "network.dns", f.DNS, netroute.Resolvers(), f.ResolverName, f.SetDNS)
	})
	ui.Show(f.CustomDNS, func() {
		ui.Column().Style(card(), s.Gap(12)).Children(func() {
			networkField(m, f, "network.dns.url", "", f.DNSURL, f.UseDNS).Placeholder("https://dns.example/dns-query")
			networkProblem(m, f, "network.problem.dns")
			networkUse(m, f.DNSUsed, "network.dns.use", f.UseDNS)
		})
	})

	ui.Show(func() bool { return f.Limits() != "" }, func() {
		ui.Text(f.Limits).Style(metaText)
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true), s.PaddingY(6)).Children(func() {
		button("secondary", nil, m.t("network.test"), f.Test).Style(smallPill).Disabled(f.Testing.Get)
		ui.Text(func() string {
			if f.Testing.Get() {
				return m.t("network.testing")()
			}
			text, _ := f.Result()
			return text
		}).Role(ui.RoleStatus).Style(s.FontSize(sizeMeta), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.MinWidth(200),
			s.When(func() bool { text, ok := f.Result(); return text != "" && !ok }, s.Of(s.TextColor(statusText(kindError)))))
	})
}

// networkChanged tells the host that the way out is another.
func (m *Model) networkChanged() {
	if m.d.NetworkChanged != nil {
		m.d.NetworkChanged()
	}
}

// networkProxy are the fields of the manual proxy.
func networkProxy(m *Model, f *NetworkForm) {
	ui.Column().Style(card(), s.Gap(12)).Role(ui.RoleGroup).Label(m.t("network.manual")).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(m.t("network.kind")).Style(bodyText, s.Grow(1))
			networkSelect(m, "network.kind", f.Kind, netroute.Kinds(), KindName, f.SetKind)
		})
		networkField(m, f, "network.address", "network.address.note", f.Address, f.UseProxy).Placeholder("127.0.0.1:8080")
		networkProblem(m, f, "network.problem.address")
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
			networkField(m, f, "network.user", "", f.User, f.UseProxy)
			ui.Show(f.HasPassword, func() {
				networkField(m, f, "network.password", "", f.Password, f.UseProxy).Password(true).Placeholder(func() string {
					if f.KeepsPassword() {
						return m.t("network.password.kept")()
					}
					return ""
				})
			})
		})
		networkField(m, f, "network.bypass", "network.bypass.note", f.Bypass, f.UseProxy)
		networkProblem(m, f, "network.problem.bypass")
		ui.Text(m.t("network.warning")).Style(metaText)
		ui.Show(f.Session.Get, func() {
			ui.Text(m.t("network.session")).Role(ui.RoleStatus).Style(s.FontSize(sizeMeta), s.TextColor(statusText(kindWarning)))
		})
		networkUse(m, f.ProxyUsed, "network.use", f.UseProxy, func() {
			button("ghost", nil, m.t("network.bypass.reset"), f.ResetBypass).Style(smallPill)
		})
	})
}

// networkRow is a choice with its name and a note.
func networkRow(m *Model, label, note string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true), s.PaddingY(6)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2), s.Basis(0), s.MinWidth(240)).Children(func() {
			ui.Text(m.t(label)).Style(bodyText)
			ui.Text(m.t(note)).Style(metaText)
		})
		control()
	})
}

// networkChoice offers a few values side by side, and networkSelect more of
// them in a list.
func networkChoice(m *Model, label string, value *ui.Signal[string], values []string, name func(string) string, set func(string)) {
	idx := ui.NewSignal(indexOf(values, value.Peek()))
	ui.Effect(func() { idx.Set(indexOf(values, value.Get())) }) // also back, when it could not be saved
	m.perLanguage(func() {
		names := make([]string, len(values))
		for i, v := range values {
			names[i] = name(v)
		}
		segmented(ui.Segmented(idx, names...), len(names)).Label(m.t(label)).OnChange(func() { set(values[idx.Peek()]) })
	})
}

func networkSelect(m *Model, label string, value *ui.Signal[string], values []string, name func(string) string, set func(string)) {
	selectNamed(value, values, name).Label(m.t(label)).OnChange(func() { set(value.Peek()) })
}

// networkField is a text field under its name, with a note, "" for none.
func networkField(m *Model, f *NetworkForm, label, note string, value *ui.Signal[string], use func()) *ui.TextInputElement {
	var in *ui.TextInputElement
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(220), s.Gap(4)).Children(func() {
		name := ui.Text(m.t(label)).Style(metaText)
		in = ui.TextInput(value).OnChange(f.Typed).OnSubmit(use)
		in.LabelledBy(name).Style(s.Width(s.Fill))
		if note != "" {
			in.DescribedBy(ui.Text(m.t(note)).Style(metaText))
		}
	})
	return in
}

// networkProblem says what is wrong with the fields above it.
func networkProblem(m *Model, f *NetworkForm, key string) {
	ui.Show(func() bool { return f.Problem.Get() == key }, func() {
		ui.Text(m.t(key)).Role(ui.RoleAlert).Style(s.FontSize(sizeMeta), s.TextColor(statusText(kindError)))
	})
}

// networkUse says whether the fields are in use and puts them in use.
func networkUse(m *Model, used func() bool, label string, use func(), more ...func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(func() string {
			if used() {
				return m.t("network.used")()
			}
			return m.t("network.unused")()
		}).Role(ui.RoleStatus).Style(metaText, s.Grow(1), s.FontWeight(s.Medium))
		for _, fn := range more {
			fn()
		}
		button("primary", nil, m.t(label), use).Style(smallPill).Disabled(used)
	})
}
