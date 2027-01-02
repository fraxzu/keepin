package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
)

// qualityKeys are the queue preferences, in the order Settings lists them.
var qualityKeys = []struct {
	pref planner.Preference
	key  string
}{
	{planner.Auto, "quality.best"}, // "MP4 · Otomatis" (PRD 6.2, v1.3)
	{planner.Up1080, "quality.1080"},
	{planner.Up720, "quality.720"},
	{planner.Up480, "quality.480"},
	{planner.PrefM4A, "quality.m4a"},
	{planner.PrefOpus, "quality.opus"},
	{planner.PrefMP3, "quality.mp3"},
}

func qualityLabel(l i18n.Lang, pref string) string {
	for _, q := range qualityKeys {
		if string(q.pref) == pref {
			return i18n.T(l, q.key)
		}
	}
	return pref
}

// qualityValues are the stored values of the queue preferences.
func qualityValues() []string {
	out := make([]string, len(qualityKeys))
	for i, q := range qualityKeys {
		out[i] = string(q.pref)
	}
	return out
}

// qualitySelect chooses the queue quality; the choice is saved at once.
// It holds the stored value ("best", "1080", …), so a change of language
// changes only the names shown (PRD 5.9, v1.3).
func qualitySelect(m *Model) ui.Element {
	return selectNamed(m.quality, qualityValues(), func(v string) string {
		return qualityLabel(m.lang.Get(), v)
	}).Label(m.t("quality.label")).OnChange(m.save)
}

// qualityHint says what Auto does, while it is the preference.
func qualityHint(m *Model) {
	ui.Show(func() bool { return m.quality.Get() == string(planner.Auto) }, func() {
		ui.Text(m.t("quality.best.hint")).Style(metaText)
	})
}

// optionName names an option as the quality dropdown and the rows show
// it: "MP4 · 1080p" from the class the video really offers, or the audio
// format.
func optionName(l i18n.Lang, o planner.Option) string {
	switch {
	case o.Kind == planner.Photo:
		return PhotosName(l, o)
	case o.Kind == planner.Video:
		return i18n.F(l, "format.class", planner.ClassLabel(o.Class))
	case o.Container == planner.WebM:
		return i18n.T(l, "quality.opus")
	case o.Container == planner.MP3:
		return i18n.T(l, "quality.mp3")
	}
	return i18n.T(l, "quality.m4a")
}

// optionSpoken is an option's accessible name: its name with the real
// dimensions and codec, as "MP4 · 1080p, 1080 × 1920, H.264".
func optionSpoken(l i18n.Lang, o planner.Option) string {
	if o.Kind == planner.Photo {
		return optionName(l, o)
	}
	if o.Kind == planner.Video {
		spoken := []string{optionName(l, o), fmt.Sprintf("%d × %d", o.Width, o.Height), planner.CodecName(o.VideoCodec)}
		if !planner.PlaysEverywhere(o.VideoCodec) {
			spoken = append(spoken, i18n.T(l, "format.av1.note"))
		}
		return strings.Join(spoken, i18n.T(l, "list.comma"))
	}
	if o.Container == planner.MP3 {
		return optionName(l, o) + i18n.T(l, "list.comma") + i18n.T(l, "format.mp3.note")
	}
	return optionName(l, o) + i18n.T(l, "list.comma") + planner.CodecName(o.AudioCodec)
}

// downloadScreen is the link field fixed at the top and the results below
// it, which scroll on their own (PRD 5.1).
func downloadScreen(m *Model, root ui.Element) {
	compact := func() bool { w := root.Size().Get().Width; return w > 0 && w < compactWidth }
	screen := ui.Column()
	screen.Style(fill, s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingTop(contentPad), s.PaddingBottom(12), s.Gap(16)).Children(func() {
			updateBanner(m, screen, compact)
			ui.Show(func() bool { st := m.state.Get(); return st == lkIdle || st == lkBulk }, func() {
				ui.Text(m.t("download.title")).Style(titleText).Role(ui.RoleHeading).Level(1)
			})
			inputGroup(m, compact)
			// The quality and the one Download stay in view while the
			// formats scroll below, also in a narrow window.
			ui.Show(func() bool { return m.state.Get() == lkResult }, func() { pickRow(m) })
			// Not above the card, where scrolling to its folder hides it.
			ui.Show(func() bool { return m.state.Get() == lkResult }, func() { saveErrBanner(m) })
			ui.Show(func() bool { return m.state.Get() == lkResult && needsFor(m) != "" }, func() { needsNote(m) })
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(contentPad), s.PaddingBottom(contentPad), s.Gap(16)).Children(func() {
				ui.Show(func() bool { return m.loadErr.Get() != "" }, func() {
					banner(kindWarning, m.t("settings.loadfailed"), func() string { return m.loadErr.Get() }, func() {
						button("ghost", nil, m.t("bulk.ignore"), func() { m.loadErr.Set("") }).Style(smallPill)
					})
				})
				ui.Show(func() bool { return m.state.Get() == lkIdle }, func() { idleState(m) })
				ui.Show(func() bool { return m.state.Get() == lkLoading }, func() { loadingState(m) })
				ui.Show(func() bool { return m.state.Get() == lkError }, func() { errorState(m) })
				ui.Show(func() bool { return m.state.Get() == lkResult }, func() { resultState(m, compact) })
				ui.Show(func() bool { return m.state.Get() == lkBulk }, func() { bulkState(m) })
				ui.Show(func() bool { return m.state.Get() == lkTool }, func() { toolState(m) })
			})
		})
	})
}

// updateBanner tells of a newer Keepin at the top of the screen: its
// version and size, how its download goes or why it failed, that it is ready
// to be put in place, and what to do (PRD 9.4). It stays until Keepin runs
// that version, or is closed for it. The link and its result come first: in a low
// window the banner gives way to them, and shows only where what is under
// it still fits.
func updateBanner(m *Model, screen ui.Element, compact func() bool) {
	fits := ui.NewMemo(func() bool {
		h := screen.Size().Get().Height
		if st := m.state.Get(); st == lkIdle || st == lkBulk {
			return h == 0 || h >= bannerRoomIdle
		}
		return h == 0 || h >= bannerRoom
	})
	if m.d.Linux {
		toldBanner(m, fits.Get, compact)
		return
	}
	ui.Show(func() bool { return m.updOffer() != nil && fits.Get() }, func() {
		downloading := func() bool { return m.updBusy.Get() == "settings.update.downloading" }
		m.updBanner = notice(func() string { return updTitle(m.lang.Get(), m.updOffer()) }, func() string {
			l := m.lang.Get()
			var parts []string
			b, failed := m.updBusy.Get(), m.updErr.Get()
			switch st, f := m.upd.Get(), m.d.ApplyFailed; {
			case m.updReady() && f[0] != "" && st.Available.Version == f[1]:
				// Why the last close did not put it in place.
				parts = append(parts, i18n.F(l, "settings.update.applyfail."+f[0], f[1]))
			case m.updReady():
				// The hourly check looks at it again, which is no news.
				parts = append(parts, i18n.F(l, "settings.update.ready", st.Available.Version))
			case b != "":
				parts = append(parts, i18n.T(l, b))
				if b == "settings.update.downloading" && m.updDone.Get() >= 0 {
					parts = append(parts, i18n.Percent(int64(m.updDone.Get()*1000), 1000))
				}
			}
			if failed != "" {
				parts = append(parts, i18n.T(l, failed))
			}
			return strings.Join(parts, " ")
		}, func() {
			// One button, so the focus stays on it as the download starts.
			// The rest of a double click, or of Enter held down, must not
			// go on to Settings.
			var pressed time.Time
			ui.Show(func() bool { return !m.updReady() }, func() {
				button("primary", nil, func() string {
					if downloading() {
						return i18n.T(m.lang.Get(), "update.banner.progress")
					}
					return i18n.T(m.lang.Get(), "settings.update.download")
				}, func() {
					again := time.Since(pressed) < 600*time.Millisecond
					pressed = time.Now()
					switch {
					case m.updBusy.Peek() != "settings.update.downloading":
						m.downloadUpdate()
					case !again:
						m.seeUpdate()
					}
				}).Style(smallPill)
			})
			// Offered once the queue is done, as in Settings: an update never
			// cuts it.
			ui.Show(func() bool { return m.d.Restart != nil && m.updReady() && queueDone(m.jobs.Get()) }, func() {
				shown := time.Now()
				button("primary", nil, m.t("settings.update.restart"), func() {
					// Neither while the file is looked at again, nor by the
					// click that was meant for the button before.
					if m.updBusy.Peek() != "settings.update.downloading" && time.Since(shown) > 600*time.Millisecond {
						m.d.Restart()
					}
				}).Style(smallPill)
			})
			ui.Show(func() bool { a := m.updOffer(); return a != nil && a.Notes != "" && m.d.OpenURL != nil }, func() {
				button("ghost", nil, m.t("settings.update.notes"), func() {
					if a := m.updOffer(); a != nil {
						m.openNotes(a.Notes)
					}
				}).Style(smallPill)
			})
			button("ghost", nil, m.t("update.banner.close"), m.dismissUpdate).Style(smallPill).Label(m.t("update.banner.close.label"))
		})
		m.updBanner.Style(s.When(compact, s.Of(s.PaddingX(12), s.PaddingY(10), s.Gap(8))))
	})
}

// inputGroup is the platform's name, the field, Clear, Paste and Search,
// read as one group (Astryx InputGroup). Below 640 DIPs the actions take
// a second row.
func inputGroup(m *Model, compact func() bool) {
	group := ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Group().Label(m.t("input.group"))
	group.Children(func() {
		// The buttons sit inset by the same 10 DIPs on every side, room for
		// a button's focus ring inside the field's edge. The field draws its
		// 2-DIP focus outline only while its text has the focus: a focused
		// button shows its own ring, never doubled by the field's, which
		// made Search look stuck to the edge.
		textFocus := ui.NewSignal(false)
		ui.Row().Style(s.Width(s.Fill), s.Height(60), s.Radius(pillRadius), s.BorderWidth(1),
			s.BorderColor(controlEdge), s.Background(s.Palette.Surface), s.PaddingLeft(22), s.PaddingRight(10),
			s.Gap(8), s.Align(s.Center),
			s.When(textFocus.Get, s.Of(s.BorderColor(s.Palette.Text), s.BorderWidth(2)))).Children(func() {
			// The link icon becomes the platform's name once recognized.
			ui.Show(func() bool { return m.recognized() == "" }, func() {
				ui.Icon(iconLink).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted))
			}, func() {
				badge(kindNeutral, func() string { return link.Platform(m.recognized()).Name() })
			})
			m.inputEl = ui.TextInputBase(m.input).
				Placeholder(m.t("input.placeholder")).
				OnSubmit(m.search).
				OnPaste(m.onPaste).
				OnChange(m.linkChanged).
				Label(m.t("input.label")).
				AutoFocus().
				OnFocus(textFocus.Set).
				Style(s.Grow(1), s.MinWidth(80), s.Height(s.Fill), s.FontSize(sizeBody), s.TextColor(s.Palette.Text),
					s.PlaceholderColor(s.Palette.TextMuted))
			m.hasInput = true
			ui.Show(func() bool { return !compact() }, func() { inputActions(m) })
		})
		ui.Show(compact, func() {
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() { inputActions(m) })
		})
	})
}

func inputActions(m *Model) {
	ui.Show(func() bool { return m.input.Get() != "" }, func() {
		button("ghost", iconClose, m.t("input.clear"), m.clear).Style(s.Height(40), s.PaddingX(12))
	})
	button("secondary", iconPaste, m.t("input.paste"), m.pasteButton).Style(s.Height(40))
	button("primary", iconSearch, m.t("input.search"), m.search).Style(s.Height(40)).
		Disabled(func() bool { return m.input.Get() == "" })
}

// idleState teaches the two flows and shows where files go and at what
// quality the queue saves, before anything is pasted (PRD 5.2).
func idleState(m *Model) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Group().Label(m.t("platforms.label")).Children(func() {
			for _, p := range link.All {
				p := p
				on := func() bool { return m.recognized() == string(p) }
				ui.Text(p.Name()).Style(s.FontSize(sizeMeta), s.FontWeight(s.Medium), s.PaddingX(12), s.PaddingY(5),
					s.Radius(pillRadius), s.BorderWidth(1), s.BorderColor(hairline), s.TextColor(s.Palette.TextMuted),
					s.When(on, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.BorderColor(s.Palette.Accent))))
			}
		})
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(m.t("hint.single")).Style(bodyText)
			ui.Text(m.t("hint.bulk")).Style(bodyText)
			ui.Text(m.t("platforms.phase3")).Style(metaText, s.MarginTop(4))
		})
		saveErrBanner(m)
		ui.Column().Style(s.Width(s.Fill), s.Gap(0), s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(hairline)).Children(func() {
			settingRow(m.t("dest.label"), func() string { return displayDirIn(m) }, func() {
				button("secondary", iconFolder, m.t("dest.change"), m.chooseFolder).Style(smallPill).Label(m.t("dest.change.label"))
			})
			settingRow(m.t("quality.label"), nil, func() { qualitySelect(m) })
			qualityHint(m)
		})
	})
}

func displayDirIn(m *Model) string {
	d := m.dir()
	if d == m.d.DefaultDir {
		return i18n.T(m.lang.Get(), "dest.default")
	}
	return d
}

// settingRow is a label, its value and its control, on a hairline.
func settingRow(label func() string, value func() string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(56), s.Gap(16), s.Align(s.Center), s.PaddingY(8),
		s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(hairline), s.Wrap(true)).Children(func() {
		ui.Text(label).Style(s.FontSize(sizeBody), s.TextColor(s.Palette.TextMuted), s.Width(150), s.NoShrink(true))
		if value != nil {
			ui.Text(value).Style(s.FontSize(sizeBody), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text),
				s.Grow(1), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(120)).Tooltip(value)
		} else {
			ui.Spacer()
		}
		control()
	})
}

// loadingState is the skeleton of a result, with Cancel (PRD 5.2).
func loadingState(m *Model) {
	ui.Column().Style(card()).Busy(true).Label(m.t("lookup.loading")).Children(func() {
		ui.Row().Style(s.Gap(20), s.Width(s.Fill), s.Wrap(true)).Children(func() {
			ui.Box().Style(s.Width(240), s.Height(135), s.Radius(imageRadius), s.Background(neutralBg()))
			ui.Column().Style(s.Grow(1), s.Gap(12), s.MinWidth(200)).Children(func() {
				ui.Box().Style(s.Width(s.Percent(80)), s.Height(18), s.Radius(9), s.Background(neutralBg()))
				ui.Box().Style(s.Width(s.Percent(45)), s.Height(14), s.Radius(7), s.Background(neutralBg()))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MarginTop(8)).Children(func() {
					ui.Spinner().Style(s.Width(18), s.Height(18)).Label(m.t("lookup.loading"))
					ui.Text(m.t("lookup.loading")).Style(mutedText)
				})
				// Until the formats are known, the quality is the
				// preference, as "MP4 · Otomatis" (PRD 6.2, v1.3).
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(m.t("pick.label")).Style(metaText)
					selectNamed(m.quality, qualityValues(), func(v string) string {
						return qualityLabel(m.lang.Get(), v)
					}).Label(m.t("pick.a11y")).Disabled(true)
				})
			})
		})
		ui.Row().Style(s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			button("secondary", iconClose, m.t("lookup.cancel"), m.stopLookup).Style(smallPill).Tooltip("Esc")
		})
	})
}

// errorState shows the failure near the field, in words and its stable
// code, with what can be done (PRD 11).
func errorState(m *Model) {
	banner(kindError, func() string {
		if m.fail.Get().Several {
			return i18n.T(m.lang.Get(), "line.several")
		}
		return i18n.Error(m.lang.Get(), m.fail.Get().Code)
	}, func() string {
		f := m.fail.Get()
		out := i18n.F(m.lang.Get(), "error.code", f.Code)
		if f.RetryAfter > 0 {
			out += " · " + i18n.F(m.lang.Get(), "error.retryin", f.RetryAfter)
		}
		return out
	}, func() {
		ui.Show(func() bool {
			c := m.fail.Get().Code
			return c != apperr.InvalidLink && c != apperr.Unsupported
		}, func() {
			button("secondary", iconRetry, m.t("lookup.retry"), m.search).Style(smallPill)
		})
	})
}

// resultState is the preview and the formats of the found media (PRD 5.3).
func resultState(m *Model, compact func() bool) {
	ui.Column().Style(card()).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(20), s.Wrap(true)).Children(func() {
			// The picture keeps its own ratio, with neutral room around it;
			// a picture that does not load never holds the result back.
			ui.ZStack().Style(s.Width(240), s.Height(135), s.Radius(imageRadius), s.Background(neutralBg()),
				s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return m.thumb.Get() != nil }, func() {
					ui.Image(func() ui.ImageSource { return m.thumb.Get() }).Fit(ui.Contain).
						Style(fill).Label(m.t("preview.thumbnail"))
				}, func() {
					ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Show(func() bool { return m.thumbErr.Get() }, func() {
							ui.Text(m.t("preview.nothumb")).Style(metaText)
						}, func() { ui.Spinner().Style(s.Width(18), s.Height(18)).Label(m.t("preview.loading")) })
					})
				})
				ui.Show(func() bool { return m.watchable() != "" }, func() {
					PlayButton(m.t("preview.play"), m.watch)
				})
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(220), s.Gap(6)).Children(func() {
				title := func() string {
					if lk := m.result.Get(); lk != nil {
						return lk.Media.Title
					}
					return ""
				}
				// Two lines at most; the whole title by focus, pointer and
				// screen reader.
				ui.Text(title).Style(subText, s.MaxLines(2), s.Ellipsis("…")).Role(ui.RoleHeading).Level(1).
					Tooltip(title).Focusable().Label(title)
				ui.Text(func() string {
					lk := m.result.Get()
					if lk == nil {
						return ""
					}
					parts := []string{lk.Link.Platform.Name()}
					if m.photos.Get() == nil {
						parts = append(parts, i18n.Clock(lk.Media.Duration))
					}
					if lk.Media.Author != "" {
						parts = append(parts, lk.Media.Author)
					}
					return join(parts)
				}).Style(metaText, s.MaxLines(1), s.Ellipsis("…"))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MarginTop(8), s.Width(s.Fill)).Children(func() {
					ui.Icon(iconFolder).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string { return displayDirIn(m) }).Style(metaText, s.Grow(1), s.MaxLines(1), s.Ellipsis("…")).
						Tooltip(func() string { return m.dir() })
					button("ghost", nil, m.t("dest.change"), m.chooseFolder).Style(smallPill).Label(m.t("dest.change.label"))
				})
			})
		})
		ui.Dynamic(func() {
			if p := m.photos.Get(); p != nil {
				photoChoice(m, p)
				return
			}
			// Video and Audio, switched with the arrow keys (Astryx TabList).
			tabs := ui.Tabs(m.tab, i18n.T(m.lang.Peek(), "tab.video"), i18n.T(m.lang.Peek(), "tab.audio"))
			tabs.Label(m.t("tabs.label"))
			for i := range 2 {
				tabs.Choice(i).Style(pointer)
			}
			ui.DynamicOn(func() string {
				return fmt.Sprintf("%d %s %p", m.tab.Get(), m.lang.Get(), m.result.Get())
			}, func(string) {
				formatRows(m, compact)
			})
		})
		ui.Show(func() bool { return m.photos.Get() == nil }, func() {
			ui.Show(m.part.Offered, func() { ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(hairline)) })
			m.part.View(PartLook{Body: bodyText, Meta: metaText, Height: 40}, m.lang.Get, m.picked)
		})
	})
}

// pickRow is the quality dropdown of the video on screen, the details of
// the format chosen, and the one Download (review P2-01, owner's UI
// revision): the formats the video really offers, one per class, largest
// first, the same list as the rows below. The choice follows the tab shown
// (syncPick); choosing never downloads, and choosing here leaves the
// preference as it is (PRD 6.2, v1.3).
func pickRow(m *Model) {
	ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Role(ui.RoleGroup).Label(m.t("pick.label")).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			// Pictures are chosen one by one in the card below.
			ui.Show(func() bool { return m.photos.Get() != nil }, func() {
				ui.Text(func() string {
					if o, ok := m.picked(); ok {
						return optionName(m.lang.Get(), o)
					}
					return ""
				}).Style(bodyText, s.FontWeight(s.Semibold), s.FontFeatures("tnum"))
			}, func() { qualityPick(m) })
			// The format chosen, in full: dimensions, codec, frame rate, size.
			ui.Text(func() string {
				o, ok := m.picked()
				if !ok {
					return ""
				}
				l := m.lang.Get()
				parts := append(optionDetails(l, o), m.fmtSize(o))
				if r, _ := m.part.Range(); r.Set() {
					parts = append(parts, i18n.T(l, "detail.part")+" "+r.String())
				}
				return join(parts)
			}).Style(metaText, s.FontFeatures("tnum"), s.Grow(1), s.MinWidth(160))
			button("primary", iconDownload, func() string {
				if o, ok := m.picked(); ok && m.inQueue(o) {
					return i18n.T(m.lang.Get(), "format.queued")
				}
				return i18n.T(m.lang.Get(), "format.download")
			}, func() {
				if o, ok := m.picked(); ok {
					m.download(o)
				}
			}).Style(smallPill).Disabled(func() bool {
				_, ok := m.picked()
				return !ok || m.part.Problem(m.lang.Get()) != ""
			}).Label(func() string {
				l := m.lang.Get()
				if o, ok := m.picked(); ok {
					return i18n.F(l, "format.download.name", optionSpoken(l, o))
				}
				return i18n.T(l, "pick.download")
			})
		})
		// Why Download is off, or what a silent source asks for.
		ui.Show(func() bool { return pickNote(m) != "" }, func() {
			ui.Text(func() string { return pickNote(m) }).Style(metaText, s.TextColor(warningFg))
		})
	})
}

// qualityPick is the dropdown of the formats a video offers.
func qualityPick(m *Model) {
	ui.Text(m.t("pick.label")).Style(metaText)
	selectNamed(m.pick, func() []string {
		var ids []string
		if lk := m.result.Get(); lk != nil {
			for _, o := range lk.Options {
				ids = append(ids, o.ID)
			}
		}
		return ids
	}, func(id string) string {
		l := m.lang.Get()
		if lk := m.result.Get(); lk != nil {
			if o, ok := planner.Find(lk.Options, id); ok {
				return optionName(l, o)
			}
		}
		return i18n.T(l, "pick.none")
	}).Label(m.t("pick.a11y")).OnChange(func() {
		// An audio choice shows the Audio tab, a video one Video.
		if o, ok := m.picked(); ok {
			m.tab.Set(tabOf(o.Kind))
		}
	})
}

// optionDetails are an option's real dimensions, codec and frame rate, or
// its audio codec and file type.
func optionDetails(l i18n.Lang, o planner.Option) []string {
	if o.Kind == planner.Photo {
		return nil // the name says it
	}
	if o.Kind == planner.Video {
		out := []string{fmt.Sprintf("%d × %d", o.Width, o.Height), planner.CodecName(o.VideoCodec)}
		if o.FPS > 0 {
			out = append(out, i18n.F(l, "format.fps", o.FPS))
		}
		// AV1 and H.265 are offered where H.264 has no such class; not every
		// device plays them (owner, 2026-12-20).
		if !planner.PlaysEverywhere(o.VideoCodec) {
			out = append(out, i18n.T(l, "format.av1.note"))
		}
		return out
	}
	if o.Container == planner.MP3 {
		return []string{i18n.T(l, "format.mp3.note"), o.Container.Ext()}
	}
	return []string{planner.CodecName(o.AudioCodec), o.Container.Ext()}
}

// pickNote says why Download is off on the tab shown, or warns that the
// chosen source has no sound; "" otherwise.
func pickNote(m *Model) string {
	l := m.lang.Get()
	lk := m.result.Get()
	if lk == nil {
		return ""
	}
	if o, ok := m.picked(); ok {
		if o.NoAudio {
			return i18n.T(l, "pick.silent")
		}
		return m.part.Problem(l) // told here too, beside the button it turns off
	}
	if m.photos.Get() != nil {
		return i18n.T(l, "photos.pick")
	}
	kind := kindOfTab(m.tab.Get())
	if !hasKind(lk.Options, kind) {
		if kind == planner.Audio {
			return i18n.T(l, "pick.none.audio")
		}
		return i18n.T(l, "pick.none.video")
	}
	if pref, _ := planner.ParsePreference(m.quality.Get()); kind == planner.Video && pref != planner.Auto && !isAudioPref(pref) {
		return i18n.F(l, "pick.limit", qualityLabel(l, string(pref)))
	}
	return i18n.T(l, "pick.choose")
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += " · "
		}
		out += p
	}
	return out
}

// formatRows lists the formats of the tab, largest first, as one choice
// (Astryx RadioList, MyGo RadioGroup): each row shows the class the video
// really offers ("MP4 · 1080p"), its real dimensions, codec, frame rate
// and size, and Choose or Selected; the chosen row has a quiet tint and a
// 3:1 edge. A click, Space or the arrows choose a row; none downloads:
// the one Download above does (owner's UI revision, PRD 5.3).
func formatRows(m *Model, compact func() bool) {
	lk := m.result.Peek()
	if lk == nil {
		return
	}
	kind := kindOfTab(m.tab.Peek())
	l := m.lang.Peek()
	var rows []planner.Option
	for _, o := range lk.Options {
		if o.Kind == kind {
			rows = append(rows, o)
		}
	}
	if len(rows) == 0 {
		ui.Text(i18n.T(l, "format.none")).Style(mutedText, s.PaddingY(12))
		return
	}
	chosen := chosenRow()
	ui.RadioGroup(func() {
		for i, o := range rows {
			o := o
			on := func() bool { return m.pick.Get() == o.ID }
			spoken := func() string { return join(append([]string{optionSpoken(l, o)}, m.fmtSize(o))) }
			ui.RadioBase(m.pick, o.ID).Label(spoken).PositionInSet(i+1, len(rows)).
				Style(pointer, s.Width(s.Fill), s.MinHeight(56), s.Gap(16), s.Align(s.Center), s.PaddingX(14), s.PaddingY(8),
					s.Radius(12), s.Wrap(true), s.Direction(s.Horizontal), s.BorderWidth(1), s.BorderColor(s.Transparent),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Dynamic(func() s.Attr {
						return s.Checked(s.Background(chosen()), s.BorderColor(controlEdge))
					})).
				Children(func() {
					ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(200), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(optionName(l, o)).Style(s.FontSize(sizeBody), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.FontFeatures("tnum"), s.NoWrap(true))
						ui.Text(join(optionDetails(l, o))).Style(metaText, s.NoWrap(true), s.FontFeatures("tnum"))
						if o.Kind == planner.Video && o.Vertical() {
							badge(kindNeutral, i18n.T(l, "format.vertical"))
						}
						if o.NoAudio {
							badge(kindWarning, i18n.T(l, "format.noaudio"))
						}
						if o.Tool != "" && m.d.Components != nil {
							// MP3 says ahead that it needs FFmpeg (PRD 4.3).
							ui.Show(func() bool { return m.comps.Get()[components.Name(o.Tool)].Phase != components.Ready }, func() {
								badge(kindInfo, i18n.F(l, "format.needs", toolName(l, components.Name(o.Tool))))
							})
						}
					})
					ui.Text(func() string { return m.fmtSize(o) }).Style(numText, s.NoWrap(true))
					// Choose / Selected: what a click does, and what is.
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Height(32), s.PaddingX(12), s.Radius(pillRadius),
						s.BorderWidth(1), s.BorderColor(controlEdge), s.TextColor(s.Palette.Text), s.FontSize(sizeMeta),
						s.When(on, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.BorderColor(s.Palette.Accent), s.FontWeight(s.Semibold)))).
						Children(func() {
							ui.Show(on, func() { ui.Icon(iconCheck).Style(s.Width(14), s.Height(14)) })
							ui.Text(func() string {
								if on() {
									return i18n.T(m.lang.Get(), "format.selected")
								}
								return i18n.T(m.lang.Get(), "format.select")
							}).Style(s.NoWrap(true))
						})
				})
		}
	}).Label(i18n.F(l, "format.list", i18n.T(l, "tab."+string(kind)))).Style(s.Width(s.Fill), s.Gap(4))
}

// bulkState sums up a bulk paste: what was queued, and the lines to check
// with their numbers and reasons, to fix or ignore (PRD 4.2).
func bulkState(m *Model) {
	ignored := ui.NewSignalFunc(map[int]bool{}, nil)
	ui.Column().Style(card()).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Icon(iconCheck).Style(s.Width(20), s.Height(20), s.TextColor(successFg))
			ui.Text(func() string {
				b := m.bulk.Get()
				if b == nil {
					return ""
				}
				l := m.lang.Get()
				left := 0
				for _, p := range b.Problems {
					if !ignored.Get()[p.No] {
						left++
					}
				}
				if left == 0 {
					return i18n.F(l, "bulk.queued", b.Queued)
				}
				return i18n.F(l, "bulk.summary", b.Queued, left)
			}).Style(subText, s.Grow(1)).Role(ui.RoleStatus)
			button("secondary", iconQueue, m.t("queue.see"), func() { m.goTo(scrQueue) }).Style(smallPill)
		})
		ui.Text(func() string { return displayDirIn(m) + " · " + qualityLabel(m.lang.Get(), m.quality.Get()) }).Style(metaText)
		ui.DynamicOn(func() string { return fmt.Sprint(m.bulk.Get(), m.lang.Get(), len(ignored.Get())) }, func(string) {
			b := m.bulk.Peek()
			if b == nil {
				return
			}
			l := m.lang.Peek()
			ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleList).Children(func() {
				for _, p := range b.Problems {
					p := p
					if ignored.Peek()[p.No] {
						continue
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.PaddingY(10), s.Wrap(true),
						s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(hairline)).Role(ui.RoleListItem).Children(func() {
						badge(kindWarning, i18n.F(l, "bulk.line", p.No))
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(200), s.Gap(2)).Children(func() {
							ui.Text(p.Text).Style(bodyText, s.MaxLines(1), s.Ellipsis("…")).Tooltip(p.Text)
							ui.Text(lineReason(l, p)).Style(s.FontSize(sizeMeta), s.TextColor(warningFg))
						})
						button("secondary", nil, i18n.T(l, "bulk.fix"), func() {
							m.input.Set(p.Text)
							if m.hasInput {
								m.inputEl.Focus()
							}
						}).Style(smallPill).Label(i18n.F(l, "bulk.fix.of", p.No))
						button("ghost", nil, i18n.T(l, "bulk.ignore"), func() {
							ignored.Update(func(mp map[int]bool) map[int]bool {
								out := map[int]bool{p.No: true}
								for k, v := range mp {
									out[k] = v
								}
								return out
							})
						}).Style(smallPill).Label(i18n.F(l, "bulk.ignore.of", p.No))
					})
				}
			})
		})
	})
}

func lineReason(l i18n.Lang, p link.Line) string {
	switch {
	case p.Several:
		return i18n.T(l, "line.several")
	case p.Problem == apperr.Unsupported:
		return i18n.T(l, "line.unsupported")
	case len(link.FindURLs(p.Text)) == 0:
		return i18n.T(l, "line.nolink")
	}
	return i18n.T(l, "line.invalid")
}

// needsFor is the optional component that may give a better format than
// the ones shown (Deno for YouTube's fallback), "" for none.
func needsFor(m *Model) components.Name {
	lk := m.result.Get()
	if lk == nil || lk.Needs == "" || m.d.Components == nil {
		return ""
	}
	return components.Name(lk.Needs)
}

// needsNote says that a higher quality may come with that component, with
// Pasang; the formats shown stay usable (owner, 2026-12-20).
func needsNote(m *Model) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(func() string {
			l := m.lang.Get()
			return i18n.F(l, "result.needs", toolName(l, needsFor(m)))
		}).Style(metaText, s.Grow(1), s.Basis(0), s.MinWidth(200))
		button("secondary", iconDownload, func() string {
			l := m.lang.Get()
			return i18n.F(l, "tool.install", toolName(l, needsFor(m)))
		}, func() { m.install(needsFor(m)) }).Style(smallPill)
	})
}
