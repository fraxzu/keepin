package main

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/link"
	kui "keepin.my.id/desktop/internal/ui"
)

// line is a line of the history's list: a download, or the heading of its day
// above it.
type line struct {
	day string
	row row
}

// key keeps the line's place in the list. A heading goes by its date: at
// midnight "Today" becomes the name of another.
func (l line) key() string {
	if l.day != "" {
		return "\n" + l.row.At.Local().Format(time.DateOnly)
	}
	return l.row.Key
}

// lines are the rows that match, under their days.
func lines(rows []row, query, platform string, now time.Time) []line {
	var out []line
	day := ""
	for _, r := range rows {
		if !r.Match(query, platform) {
			continue
		}
		if d := dayName(r.At, now); d != day {
			day = d
			out = append(out, line{day: d, row: r})
		}
		out = append(out, line{row: r})
	}
	return out
}

func (a *app) historyPage() {
	files := ui.NewSignal(false) // Keepin's files, in place of the history
	query, platform := ui.NewSignal(""), ui.NewSignal("")
	rows := func() []row {
		if files.Get() {
			return a.files.Get()
		}
		return a.listed.Get()
	}
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinHeight(0), s.Padding(12, gutter, 0, gutter), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(touch), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			title(tr("Riwayat", "History"))
			ui.Show(func() bool { return !files.Get() && len(a.listed.Get()) > 0 }, func() {
				button("ghost", nil, tr("Hapus semua", "Clear all"), a.askClear).Label(tr("Hapus semua riwayat", "Clear all history"))
			})
		})
		segments(tr("Tampilan", "View"), []bool{false, true}, func(files bool) string {
			if files {
				return tr("File tersimpan", "Saved files")
			}
			return tr("Riwayat", "History")
		}, files.Get, files.Set)
		ui.Show(func() bool { return len(rows()) > 0 }, func() {
			search(query)
			a.filters(rows, platform)
		})
		ui.Show(files.Get, func() {
			ui.Text(tr("File di sini ikut terhapus jika Keepin dicopot. Simpan ke galeri untuk menyimpannya di luar Keepin.",
				"These files go when Keepin is uninstalled. Save them to the gallery to keep them outside Keepin.")).Style(mutedText())
		})
		shown := func() []line { return lines(rows(), query.Get(), platform.Get(), a.today()) }
		ui.Show(func() bool { return len(shown()) > 0 }, func() {
			ui.List(shown, line.key, func(l line, _ ui.ListRow) {
				if l.day != "" {
					ui.Text(l.day).Style(font(sizeMeta), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(12, 0, 4, 0)).Role(ui.RoleHeading).Level(2)
					return
				}
				a.fileRow(l.row, false)
			}).Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.Basis(0), s.MinHeight(0), s.PaddingBottom(16)).Label(tr("Unduhan", "Downloads"))
		}, func() {
			ui.Dynamic(func() {
				switch {
				case len(rows()) > 0:
					empty(kui.IconSearch, tr("Tidak ditemukan", "Nothing found"), tr("Coba kata lain atau pilih semua platform.", "Try other words or choose all platforms."))
				case files.Get():
					empty(kui.IconFolder, tr("Belum ada file", "No files yet"), tr("File yang selesai diunduh tersimpan di sini.", "Finished downloads are kept here."))
				case !a.prefs.Get().KeepHistory():
					empty(kui.IconHistory, tr("Riwayat dimatikan", "History is off"), tr("Nyalakan di Pengaturan untuk mencatat unduhan berikutnya. File tetap ada di File tersimpan.",
						"Turn it on in Settings to record the next downloads. Files are still under Saved files."))
				default:
					empty(kui.IconHistory, tr("Belum ada unduhan", "No downloads yet"), tr("Unduhan yang selesai akan muncul di sini.", "Finished downloads show here."))
				}
			})
		})
	})
}

func search(query *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(touch), s.Radius(24), s.Background(s.Palette.SurfaceHover), s.Align(s.Center), s.Padding(0, 0, 0, 14), s.Gap(8)).Children(func() {
		glyph(kui.IconSearch, 18).Style(s.TextColor(s.Palette.TextMuted))
		ui.TextInputBase(query).Search().ReturnKey(ui.ReturnSearch).Autocorrect(false).Placeholder(tr("Cari judul atau kreator", "Search titles or creators")).
			Label(tr("Cari di riwayat", "Search the history")).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(44), font(sizeBody))
		ui.Show(func() bool { return query.Get() != "" }, func() {
			iconButton(kui.IconClose, tr("Bersihkan pencarian", "Clear the search"), func() { query.Set("") })
		})
	})
}

// filters are the platforms there are downloads of, where there is a choice.
func (a *app) filters(rows func() []row, platform *ui.Signal[string]) {
	ui.DynamicOn(func() string {
		have := map[string]bool{}
		for _, r := range rows() {
			have[r.Platform] = true
		}
		var found []string
		for _, p := range platforms {
			if have[string(p)] {
				found = append(found, string(p))
			}
		}
		return strings.Join(found, " ")
	}, func(key string) {
		found := strings.Fields(key)
		if !strings.Contains(" "+key+" ", " "+platform.Peek()+" ") {
			platform.Set("")
		}
		if len(found) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Role(ui.RoleRadioGroup).Label(tr("Saring platform", "Filter by platform")).Children(func() {
			for _, p := range append([]string{""}, found...) {
				name := tr("Semua", "All")
				if p != "" {
					name = link.Platform(p).Name()
				}
				on := func() bool { return platform.Get() == p }
				ui.ButtonBase().Style(s.MinHeight(38), s.Padding(4, 14), s.Radius(round), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					s.When(on, s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent), s.TextColor(s.Palette.AccentText)))).
					Role(ui.RoleRadio).Checked(on).OnClick(func() { platform.Set(p) }).Children(func() {
					ui.Text(name).Style(font(sizeMeta), s.FontWeight(s.Medium))
				})
			}
		})
	})
}

func rowIcon(r row) *ui.SVG {
	if r.audio() {
		return iconMusic
	}
	return iconVideo
}

// origin tells where a download is from: "TikTok · Creator".
func (r row) origin() string {
	var parts []string
	if r.Platform != "" {
		parts = append(parts, link.Platform(r.Platform).Name())
	}
	if r.Author != "" {
		parts = append(parts, r.Author)
	}
	return strings.Join(parts, " · ")
}

func (r row) length() string {
	if r.Seconds <= 0 {
		return ""
	}
	return i18n.Clock(time.Duration(r.Seconds) * time.Second)
}

func gone() string { return tr("File sudah dihapus", "File deleted") }

// fileRow shows a download, dated where no heading names its day.
func (a *app) fileRow(r row, dated bool) {
	when := clock(r.At)
	if dated {
		if day := dayName(r.At, a.today()); day != tr("Hari ini", "Today") {
			when = day
		}
	}
	// A line breaks between facts, not inside one.
	keep := func(text string) string { return strings.ReplaceAll(text, " ", "\u00a0") }
	facts := keep(when) + " · " + strings.ReplaceAll(r.Format, " · ", "\u00a0· ") + " · " + keep(size(r.Size))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		open := func() { a.playHere(r) }
		if r.Name == "" {
			open = func() { a.actions(r) }
		}
		says := []string{r.Title, r.origin(), facts, r.length()}
		if r.Name == "" {
			says = append(says, gone())
		}
		says = slices.DeleteFunc(says, func(t string) bool { return t == "" })
		ui.ButtonBase().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Padding(8, 0), s.Gap(12), s.Radius(14), s.Align(s.Center), s.Justify(s.Start),
			s.Pressed(s.Background(s.Palette.SurfaceHover))).Label(strings.Join(says, i18n.T(lang(), "list.comma"))).OnClick(open).Children(func() {
			ui.ZStack().Style(s.Width(72), s.Height(72), s.NoShrink(true)).Children(func() {
				a.thumbnail(r.Key, a.media(r), rowIcon(r), 72)
				if t := r.length(); t != "" {
					ui.Text(t).Style(s.Position(s.Absolute), s.Right(4), s.Bottom(4), s.FontSize(11), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(6),
						s.Background(s.RGBA(0, 0, 0, 0.72)), s.TextColor(s.Hex("#FFFFFF")))
				}
			})
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(3)).Children(func() {
				ui.Text(r.Title).Style(font(14), s.FontWeight(s.Semibold), s.LineHeight(1.3), s.MaxLines(2), s.Ellipsis("…"))
				if o := r.origin(); o != "" {
					ui.Text(o).Style(mutedText(), s.MaxLines(1), s.Ellipsis("…"))
				}
				ui.Text(facts).Style(mutedText(), s.MaxLines(2))
				if r.Name == "" {
					badge("warning", gone()).Style(s.AlignSelf(s.Start))
				}
			})
		})
		iconButton(iconMore, trf("Tindakan untuk %s", "Actions for %s", r.Title), func() { a.actions(r) })
	})
}

// actions are what can be done with a download. Taking it off the history
// and deleting its file are apart, and each says what it leaves.
func (a *app) actions(r row) {
	a.sheet.show(r.Title, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10), s.Gap(4)).Children(func() {
			ui.Text(r.Title).Style(font(16), s.FontWeight(s.Semibold), s.LineHeight(1.3), s.MaxLines(3), s.Ellipsis("…"))
			facts := []string{r.Format, r.length(), size(r.Size), dayName(r.At, a.now()) + " " + clock(r.At)}
			if o := r.origin(); o != "" {
				facts = append([]string{o}, facts...)
			}
			for i := len(facts) - 1; i >= 0; i-- {
				if facts[i] == "" {
					facts = append(facts[:i], facts[i+1:]...)
				}
			}
			ui.Text(strings.Join(facts, " · ")).Style(mutedText())
		})
		if r.Name != "" {
			a.sheet.action(iconPlay, tr("Putar", "Play"), "", false, func() { a.playHere(r) })
			if a.player.open != nil {
				a.sheet.action(iconVideo, i18n.T(lang(), "preview.play.other"), "", false, func() { a.play(r) })
			}
			a.sheet.action(iconGallery, tr("Simpan ke galeri", "Save to the gallery"), "", false, func() { a.toGallery(r) })
			a.sheet.action(iconShare, tr("Bagikan", "Share"), "", false, func() { a.shareFile(r) })
			a.sheet.action(iconCopy, tr("Simpan salinan", "Save a copy"), "", false, func() { a.away(func() string { return a.saveCopy(r) }) })
		} else {
			ui.Text(tr("File ini sudah tidak ada di Keepin. Salinan di galeri atau folder lain tidak terpengaruh.", "This file is no longer in Keepin. Copies in the gallery or other folders are not affected.")).
				Style(mutedText(), s.Padding(0, 10, 6, 10))
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border), s.MarginY(4))
		if r.Listed {
			note := ""
			if r.Name != "" {
				note = tr("File tetap ada di File tersimpan", "The file stays under Saved files")
			}
			a.sheet.action(iconRemove, tr("Hapus dari riwayat", "Remove from the history"), note, false, func() {
				a.forget(r)
				if r.Name != "" {
					a.toast(tr("Dihapus dari riwayat. File tetap ada.", "Removed from the history. The file stays."), "", nil)
				}
			})
		}
		if r.Name != "" {
			a.sheet.action(iconTrash, tr("Hapus file", "Delete the file"), tr("Menghapus media dari Keepin", "Deletes the media from Keepin"), true, func() {
				a.sheet.ask(tr("Hapus file ini?", "Delete this file?"),
					tr("File akan dihapus permanen dari Keepin dan tidak bisa dikembalikan. Salinan di galeri tetap ada.", "The file is deleted from Keepin for good. Copies in the gallery stay."),
					tr("Ya, hapus", "Yes, delete"), func() { a.deleteFile(r) })
			})
		}
	})
}

func (a *app) askClear() {
	a.sheet.ask(tr("Hapus semua riwayat?", "Clear all history?"),
		tr("Daftar riwayat akan dikosongkan. File yang sudah diunduh tidak dihapus dan tetap ada di File tersimpan.", "The list is emptied. Downloaded files are not deleted and stay under Saved files."),
		tr("Ya, kosongkan", "Yes, clear"), a.clearHistory)
}
