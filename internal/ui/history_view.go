package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/settings"
)

// historyScreen lists the finished downloads by day, with a search of the
// titles and a platform filter (PRD 5.5). A file that moved says so, with
// its entry's removal; clearing the history says how many entries go and
// that the media stay. After Astryx's List and EmptyState, and AlertDialog
// for clearing.
func historyScreen(m *Model) {
	m.reloadHistory()
	ui.Column().Style(fill, s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(contentPad), s.PaddingBottom(12), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(m.t("history.title")).Style(titleText, s.Grow(1)).Role(ui.RoleHeading).Level(1)
				ui.Show(func() bool { return len(m.hist.Get()) > 0 }, func() {
					button("ghost", iconClose, m.t("history.clear"), func() { m.askClear.Set(true) }).Style(smallPill)
				})
			})
			ui.Show(func() bool { return m.histErr.Get() != "" }, func() {
				banner(kindError, func() string { return i18n.T(m.lang.Get(), m.histErr.Get()) }, nil, nil)
			})
			ui.Show(func() bool { return !m.keepHist.Get() }, func() {
				ui.Text(m.t("history.off")).Style(metaText)
			})
			ui.Show(func() bool { return len(m.hist.Get()) > 0 }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.TextInput(m.histQuery).Search().Placeholder(m.t("history.search")).Label(m.t("history.search")).
						Style(s.Grow(1), s.MinWidth(220), s.Basis(0))
					ui.SelectNamed(m.histPlat, func() []string {
						plats := []string{""}
						for _, e := range m.hist.Get() {
							if !slices.Contains(plats, e.Platform) {
								plats = append(plats, e.Platform)
							}
						}
						return plats
					}, func(p string) string {
						if p == "" {
							return i18n.T(m.lang.Get(), "history.platform.all")
						}
						return link.Platform(p).Name()
					}).Label(m.t("history.platform"))
				})
			})
		})
		ui.Show(func() bool { return len(m.hist.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.PaddingY(48), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Icon(iconHistory).Style(s.Width(36), s.Height(36), s.TextColor(s.Palette.TextMuted))
				ui.Text(m.t("history.empty")).Style(subText).Role(ui.RoleHeading).Level(2)
			})
		})
		ui.Show(func() bool { return len(m.hist.Get()) > 0 && len(shownHistory(m)) == 0 }, func() {
			ui.Text(m.t("history.none")).Style(mutedText, s.PaddingY(24), s.PaddingX(contentPad))
		})
		// A virtual list: only the rows in view are made, so 500 entries
		// cost what a screenful does (PRD 12.1 with a full history). Each
		// row carries its day's heading when it is the first of that day.
		shown, key := func() []history.Entry { return shownHistory(m) }, func(e history.Entry) string { return e.Key }
		listBox := s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(contentPad), s.PaddingBottom(contentPad))
		ui.Show(func() bool { return m.layout.Get() == settings.LayoutGallery }, func() {
			ui.GridView(shown, key, func(e history.Entry, r ui.ListRow) { historyCard(m, e.Key) }).
				CellSize(cardWidth, historyCardHeight).Style(listBox, s.Gap(16)).Label(m.t("history.list"))
		}, func() {
			ui.List(shown, key, func(e history.Entry, r ui.ListRow) { historyItem(m, e.Key) }).
				Style(listBox).Label(m.t("history.list"))
		})
		ui.AlertDialog(m.askClear, m.t("history.clear.title"),
			func() string { return i18n.F(m.lang.Get(), "history.clear.body", len(m.hist.Get())) },
			ui.AlertButton{Label: m.now("history.clear.cancel"), OnClick: func() { m.askClear.Set(false) }},
			ui.AlertButton{Label: m.now("history.clear.confirm"), Destructive: true, OnClick: func() {
				m.askClear.Set(false)
				m.clearHistory()
			}},
		)
	})
}

// shownHistory is the history through its search and platform filter.
func shownHistory(m *Model) []history.Entry {
	var out []history.Entry
	q, p := m.histQuery.Get(), m.histPlat.Get()
	for _, e := range m.hist.Get() {
		if e.Match(q, p) {
			out = append(out, e)
		}
	}
	return out
}

// historyItem is one finished download, under its day's heading when it
// is the first of that day.
func historyItem(m *Model, key string) {
	get := func() history.Entry { return entryOf(m, key) }
	firstOfDay := func() bool {
		shown := shownHistory(m)
		for i, e := range shown {
			if e.Key == key {
				return i == 0 || dayOf(shown[i-1].At) != dayOf(e.At)
			}
		}
		return false
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Show(firstOfDay, func() {
			ui.Text(func() string { return m.dayName(get().At) }).Style(subText, s.PaddingTop(16), s.PaddingBottom(4)).
				Role(ui.RoleHeading).Level(2)
		})
		missing := func() bool { return !m.exists(get().Path) }
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingY(rowPad(m, 12, 5)), s.Wrap(true),
			s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(hairline)).Role(ui.RoleListItem).
			Label(func() string { return get().Title }).Children(func() {
			thumb(m, func() string { return key }, func() string { return get().Title }, func() bool { return audioEntry(get()) }, rowThumb(m)...)
			ui.Column().Style(s.Grow(1), s.Gap(4), s.MinWidth(220), s.Basis(0)).Children(func() {
				ui.Text(func() string { return get().Title }).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…")).Tooltip(func() string { return get().Title })
				ui.Text(func() string {
					e, l := get(), m.lang.Get()
					parts := []string{link.Platform(e.Platform).Name(), e.Format, i18n.Size(l, e.Size), clockOf(l, e.At)}
					return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
				}).Style(numText, s.MaxLines(1))
				ui.Show(missing, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						statusDot(func() string { return kindWarning })
						ui.Text(m.t("history.missing")).Style(metaText)
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				historyOpen(m, get, missing)
				historyForget(m, key, get)
			})
		})
	})
}

// entryOf reads an entry from the history shown.
func entryOf(m *Model, key string) history.Entry {
	for _, e := range m.hist.Get() {
		if e.Key == key {
			return e
		}
	}
	return history.Entry{}
}

// historyOpen shows an entry's file in its folder, while it is there.
func historyOpen(m *Model, get func() history.Entry, missing func() bool) {
	ui.Show(func() bool { return !missing() }, func() {
		button("secondary", iconFolder, m.t("job.open"), func() { m.reveal(get().Path) }).Style(smallPill).
			Label(m.tf("job.open.of", func() []any { return []any{get().Title} }))
	})
}

// historyForget takes an entry off the list; its file stays.
func historyForget(m *Model, key string, get func() history.Entry) {
	removeButton(m, "history.forget", func() { m.forget(key) }).
		Label(m.tf("history.forget.of", func() []any { return []any{get().Title} })).Tooltip(m.t("history.forget"))
}

// historyCardHeight fits a card's picture, two lines of title, its line
// and its actions: the cells of a virtual grid share one height.
const historyCardHeight = 284

// historyCard is an entry of the gallery. Its day stands on the card, as
// the grid has no headings.
func historyCard(m *Model, key string) {
	get := func() history.Entry { return entryOf(m, key) }
	missing := func() bool { return !m.exists(get().Path) }
	tile().Style(s.Height(s.Fill)).Role(ui.RoleGroup).Label(func() string { return get().Title }).Children(func() {
		thumb(m, func() string { return key }, func() string { return get().Title }, func() bool { return audioEntry(get()) },
			s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Radius(0))
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(12), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.MinHeight(32)).Children(func() {
				ui.Text(func() string { return get().Title }).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium), s.Grow(1), s.Basis(0),
					s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…")).Tooltip(func() string { return get().Title })
				historyForget(m, key, get)
			})
			ui.Text(func() string {
				e, l := get(), m.lang.Get()
				return joined([]string{link.Platform(e.Platform).Name(), e.Format, i18n.Size(l, e.Size)})
			}).Style(numText, s.MaxLines(1), s.Ellipsis("…"))
			ui.Text(func() string {
				if missing() {
					return i18n.T(m.lang.Get(), "history.missing")
				}
				return joined([]string{m.dayName(get().At), clockOf(m.lang.Get(), get().At)})
			}).Style(metaText, s.MaxLines(1), s.Ellipsis("…"))
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(32)).Children(func() { historyOpen(m, get, missing) })
		})
	})
}

// dayOf is the local calendar day of t.
func dayOf(t time.Time) string { return t.Local().Format("2006-01-02") }

// dayName names a day: today, yesterday, or its date.
func (m *Model) dayName(t time.Time) string {
	l := m.lang.Get()
	now := m.clock()
	switch dayOf(t) {
	case dayOf(now):
		return i18n.T(l, "history.today")
	case dayOf(now.AddDate(0, 0, -1)):
		return i18n.T(l, "history.yesterday")
	}
	lt := t.Local()
	return fmt.Sprintf("%d %s %d", lt.Day(), monthName(l, lt.Month()), lt.Year())
}

func monthName(l i18n.Lang, mo time.Month) string {
	if l == i18n.EN {
		return mo.String()
	}
	return [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus",
		"September", "Oktober", "November", "Desember"}[mo-1]
}

// clockOf is the local time of day, as each language writes it.
func clockOf(l i18n.Lang, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if l == i18n.EN {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("15.04")
}
