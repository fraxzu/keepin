package main

import (
	"context"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
)

const (
	website  = "https://keepin.my.id"
	releases = "https://github.com/fraxzu/keepin/releases"
	source   = "https://github.com/fraxzu/keepin"
	notices  = source + "/blob/main/THIRD_PARTY_NOTICES.md"
)

// places are the settings as this phone can follow them.
func (a *app) places() settings.Settings {
	p := a.prefs.Get()
	p.Gallery = p.Gallery && !a.noGallery.Get()
	return p
}

// placeText names where finished files go.
func placeText(p settings.Settings) string {
	switch folder := p.CopyToName; {
	case p.Gallery && p.CopyTo != "":
		return trf("Keepin, galeri, dan folder %s", "Keepin, the gallery and the folder %s", folder)
	case p.Gallery:
		return tr("Keepin dan galeri", "Keepin and the gallery")
	case p.CopyTo != "":
		return trf("Keepin dan folder %s", "Keepin and the folder %s", folder)
	}
	return "Keepin"
}

// group is a card of settings under a heading.
func group(name string, content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		section(name)
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(20), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(4, 14)).Children(content)
	})
}

func rule() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
}

func words(name string, note func() string) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(2)).Children(func() {
		ui.Text(name).Style(font(sizeBody), s.FontWeight(s.Medium), s.LineHeight(1.3))
		if note != nil {
			ui.Show(func() bool { return note() != "" }, func() { ui.Text(note).Style(mutedText()) })
		}
	})
}

func fixed(text string) func() string { return func() string { return text } }

// choose is a setting of a few values, under its name.
func choose(name string, note func() string, control func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 0), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() { words(name, note) })
		control()
	})
}

// press is a line that opens or does something.
func press(name string, note func() string, danger bool, do func()) ui.Element {
	color := s.Palette.Text
	if danger {
		color = s.Palette.Danger
	}
	return ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(56), s.Padding(10, 0), s.Gap(12), s.Align(s.Center), s.Justify(s.Start), s.TextColor(color), s.Pressed(s.Opacity(0.6))).
		Label(name).OnClick(do).Children(func() {
		words(name, note)
		glyph(iconNext, 18).Style(s.TextColor(s.Palette.TextMuted))
	})
}

func fact(name string, value func() string) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(48), s.Padding(10, 0), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(name).Style(font(sizeBody), s.FontWeight(s.Medium), s.Grow(1))
		ui.Text(value).Style(mutedText())
	})
}

// toggle is a setting that is on or off.
func (a *app) toggle(name string, note func() string, get func(settings.Settings) bool, edit func(*settings.Settings, bool)) {
	on := ui.NewSignal(get(a.prefs.Peek()))
	ui.Effect(func() { on.Set(get(a.prefs.Get())) }) // also back, when it could not be saved
	ui.Watch(on.Get, func(v, _ bool) {
		if v != get(a.prefs.Peek()) {
			a.set(func(p *settings.Settings) { edit(p, v) })
			on.Set(get(a.prefs.Peek()))
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(56), s.Padding(10, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
		words(name, note)
		mobile.Switch(on, name)
	})
}

func (a *app) settingsPage() {
	shown := func() bool { return a.page.Get() == pageSettings }
	scroll(func() {
		title(tr("Pengaturan", "Settings"))
		a.downloadSettings()
		a.lookSettings()
		a.privacySettings(shown)
		a.partSettings(shown)
		a.updateSettings()
		a.aboutKeepin()
	})
}

func (a *app) downloadSettings() {
	quality := func() planner.Preference { return planner.Preference(a.prefs.Get().Quality) }
	kind := func() string {
		switch quality() {
		case planner.PrefM4A, planner.PrefMP3, planner.PrefOpus:
			return string(quality())
		}
		return "mp4"
	}
	kinds := []string{"mp4", string(planner.PrefM4A), string(planner.PrefMP3), string(planner.PrefOpus)}
	if e, ok := a.engine.(interface{ SavesMP3() bool }); ok && !e.SavesMP3() {
		kinds = slices.Delete(kinds, 2, 3)
	}
	setQuality := func(q planner.Preference) { a.set(func(p *settings.Settings) { p.Quality = string(q) }) }
	group(tr("Unduhan", "Downloads"), func() {
		press(tr("Lokasi simpan", "Where files are saved"), func() string {
			if p := a.prefs.Get(); p.CopyTo != "" {
				return trf("Di Keepin, dan disalin ke folder %s", "In Keepin, and copied to the folder %s", p.CopyToName)
			}
			return tr("Di Keepin", "In Keepin")
		}, false, a.askPlace)
		rule()
		// Before Android 10 a folder is picked instead, above.
		ui.Show(func() bool { return !a.noGallery.Get() }, func() {
			a.toggle(tr("Simpan otomatis ke galeri", "Save to the gallery automatically"), func() string {
				if a.prefs.Get().Gallery {
					return tr("Setiap unduhan juga disalin ke Movies/Keepin atau Music/Keepin", "Every download is also copied to Movies/Keepin or Music/Keepin")
				}
				return tr("Unduhan hanya ada di Keepin sampai kamu menyimpannya", "Downloads are in Keepin only until you save them")
			}, func(p settings.Settings) bool { return p.Gallery }, func(p *settings.Settings, on bool) { p.Gallery = on })
			rule()
		})
		choose(tr("Format bawaan", "Default format"), fixed(tr("Dipilih lebih dulu saat video ditemukan", "Chosen first when a video is found")), func() {
			segments(tr("Format bawaan", "Default format"), kinds, func(k string) string {
				switch planner.Preference(k) {
				case planner.PrefM4A:
					return trf("Audio %s", "Audio %s", "M4A")
				case planner.PrefMP3:
					return trf("Audio %s", "Audio %s", "MP3")
				case planner.PrefOpus:
					return trf("Audio %s", "Audio %s", "WebM")
				}
				return trf("Video %s", "Video %s", "MP4")
			}, kind, func(k string) {
				if k == kind() {
					return
				}
				if k == "mp4" {
					k = string(planner.Up1080)
				}
				setQuality(planner.Preference(k))
			})
		})
		ui.Show(func() bool { return kind() == "mp4" }, func() {
			rule()
			choose(tr("Kualitas bawaan", "Default quality"), fixed(tr("Yang tertinggi sampai batas ini. Bisa diganti di setiap video.", "The highest up to this limit. It can be changed for each video.")), func() {
				segments(tr("Kualitas bawaan", "Default quality"), []planner.Preference{planner.Auto, planner.Up1080, planner.Up720, planner.Up480}, func(q planner.Preference) string {
					if q == planner.Auto {
						return tr("Tertinggi", "Highest")
					}
					return string(q) + "p"
				}, quality, setQuality)
			})
		})
		rule()
		choose(tr("Unduhan bersamaan", "Downloads at once"), fixed(tr("Lebih banyak memakai lebih banyak memori dan data.", "More use more memory and data.")), func() {
			segments(tr("Unduhan bersamaan", "Downloads at once"), []int{1, 2, 3, 4}, number, func() int { return a.prefs.Get().MaxActive },
				func(n int) { a.set(func(p *settings.Settings) { p.MaxActive = n }) })
		})
	})
}

// askPlace chooses a folder of the user's beside Keepin's own.
func (a *app) askPlace() {
	a.sheet.show(tr("Lokasi simpan", "Where files are saved"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10), s.Gap(4)).Children(func() {
			section(tr("Lokasi simpan", "Where files are saved"))
			ui.Text(tr("Keepin selalu menyimpan file di foldernya sendiri supaya Riwayat dan Putar tetap berfungsi. Pilih folder lain untuk mendapat salinan otomatis di sana.",
				"Keepin always keeps files in its own folder, so that History and Play work. Choose another folder to get a copy there by itself.")).Style(mutedText())
		})
		if a.prefs.Peek().CopyTo != "" {
			a.sheet.action(kui.IconCheck, tr("Di Keepin saja", "In Keepin only"), trf("Berhenti menyalin ke folder %s", "Stop copying to the folder %s", a.prefs.Peek().CopyToName), false, func() {
				a.set(func(p *settings.Settings) { p.CopyTo, p.CopyToName = "", "" })
			})
		}
		a.sheet.action(kui.IconFolder, tr("Pilih folder…", "Choose a folder…"), tr("Berlaku untuk unduhan berikutnya", "For the next downloads"), false, func() {
			go func() {
				f, err := a.phone.PickFolder(context.Background())
				a.onUI(func() {
					switch {
					case err != nil:
						a.toast(tr("Folder ini tidak bisa dipakai.", "This folder cannot be used."), "", nil)
					case f.URI != "":
						a.set(func(p *settings.Settings) { p.CopyTo, p.CopyToName = f.URI, f.Name })
					}
				})
			}()
		})
	})
}

func (a *app) lookSettings() {
	group(tr("Tampilan", "Appearance"), func() {
		choose(tr("Tema", "Theme"), nil, func() {
			segments(tr("Tema", "Theme"), []string{settings.ThemeSystem, settings.ThemeLight, settings.ThemeDark}, func(t string) string {
				return map[string]string{settings.ThemeSystem: tr("Sistem", "System"), settings.ThemeLight: tr("Terang", "Light"), settings.ThemeDark: tr("Gelap", "Dark")}[t]
			}, func() string { return a.prefs.Get().Theme }, func(t string) { a.set(func(p *settings.Settings) { p.Theme = t }) })
		})
		rule()
		choose(tr("Nuansa", "Color"), fixed(tr("Warna tombol dan latar, di Terang maupun Gelap.", "The color of the buttons and the background, in light and dark.")), a.tints)
		a.toggle(tr("Ikuti gambar video", "Follow the video's picture"),
			fixed(tr("Warna aksen diambil dari gambar video yang dibuka atau sedang diunduh.", "The accent color comes from the picture of the video you opened or are downloading.")),
			func(p settings.Settings) bool { return p.FollowPicture }, func(p *settings.Settings, on bool) { p.FollowPicture = on })
		rule()
		press(tr("Bahasa", "Language"), fixed(i18n.Name(lang())), false, a.askLanguage)
		if i18n.Draft(lang()) {
			press(tr("Beri tahu kami", "Tell us"), fixed(tr("Terjemahan ini masih kami sempurnakan. Ada yang kurang pas?",
				"We are still polishing this translation. Does something read wrong?")), false, a.open(i18n.Corrections(lang())))
		}
		rule()
		press(tr("Jenis huruf", "Font"), func() string { return fontName(a.prefs.Get().Font) }, false, a.askFont)
	})
}

// tints choose the colors: a card for each, in its own colors.
func (a *app) tints() {
	names := map[string]string{settings.TintKeepin: "Keepin", settings.TintSea: tr("Laut", "Sea"), settings.TintForest: tr("Hutan", "Forest"),
		settings.TintDusk: tr("Senja", "Dusk"), settings.TintOrchid: tr("Anggrek", "Orchid")}
	window := ui.Current().Size()
	ui.Box().Style(s.Width(s.Fill), s.Gap(8), s.Columns(func() s.TrackList {
		if window.Get().Width >= 600 {
			return s.Repeat(len(names), s.Fr(1))
		}
		if textScale > 1.25 {
			return s.Repeat(2, s.Fr(1)) // room for the names
		}
		return s.Repeat(3, s.Fr(1))
	})).Role(ui.RoleRadioGroup).Label(tr("Nuansa", "Color")).Children(func() {
		for _, t := range settings.Tints() {
			on := func() bool { return a.prefs.Get().Tint == t }
			ui.ButtonBase().Style(s.Width(s.Fill), s.Padding(6), s.Gap(6), s.Radius(16), s.Direction(s.Vertical), s.Align(s.Center),
				s.BorderWidth(2), s.BorderColor(s.Palette.Border), s.Pressed(s.Background(s.Palette.SurfacePressed)),
				s.When(on, s.Of(s.BorderColor(s.Palette.Text)))).
				Role(ui.RoleRadio).Checked(on).Label(names[t]).OnClick(func() { a.set(func(p *settings.Settings) { p.Tint = t }) }).Children(func() {
				kui.TintDrawing(t, 52)
				ui.Text(names[t]).Style(font(13), s.FontWeight(s.Medium), s.TextAlign(s.Center), s.When(on, s.Of(s.FontWeight(s.Semibold))))
			})
		}
	})
}

// askLanguage chooses the language, each named in itself.
func (a *app) askLanguage() {
	a.sheet.show(tr("Bahasa", "Language"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10)).Children(func() { section(tr("Bahasa", "Language")) })
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Role(ui.RoleRadioGroup).Label(tr("Bahasa", "Language")).Children(func() {
			for _, l := range i18n.Languages() {
				on := l.Lang == lang()
				ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(8, 10), s.Gap(14), s.Radius(14), s.Align(s.Center), s.Justify(s.Start),
					s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).
					Role(ui.RoleRadio).Checked(on).Label(l.Name).OnClick(func() {
					a.sheet.close()
					a.set(func(p *settings.Settings) { p.Language = string(l.Lang) })
				}).Children(func() {
					weight := s.Medium
					if on {
						weight = s.Semibold
					}
					ui.Text(l.Name).Style(font(sizeBody), s.FontWeight(weight), s.Grow(1), s.Shrink(1))
					if on {
						glyph(kui.IconCheck, 20)
					}
				})
			}
		})
	})
}

func fontName(font string) string {
	if font == settings.FontSystem {
		return tr("Font perangkat", "Device font")
	}
	return kui.FontName(lang(), font)
}

// askFont chooses the font, each named in itself.
func (a *app) askFont() {
	a.sheet.show(tr("Jenis huruf", "Font"), func() {
		now := a.prefs.Peek().Font
		families := map[string]*ui.Signal[string]{}
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10)).Children(func() { section(tr("Jenis huruf", "Font")) })
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Role(ui.RoleRadioGroup).Label(tr("Jenis huruf", "Font")).Children(func() {
			for _, f := range settings.Fonts() {
				on := f == now
				family := ui.NewSignal(kui.FontFamily(now))
				families[f] = family
				ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(8, 10), s.Gap(14), s.Radius(14), s.Align(s.Center), s.Justify(s.Start),
					s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).
					Role(ui.RoleRadio).Checked(on).Label(fontName(f)).OnClick(func() {
					a.sheet.close()
					a.set(func(p *settings.Settings) { p.Font = f })
				}).Children(func() {
					weight := s.Medium
					if on {
						weight = s.Semibold
					}
					ui.Text(fontName(f)).Style(font(sizeBody), s.FontWeight(weight), s.Grow(1), s.Shrink(1), s.Font(family))
					if on {
						glyph(kui.IconCheck, 20)
					}
				})
			}
		})
		// The first time, a phone takes a moment to read the fonts: the
		// names turn to their own as each is there.
		go func() {
			for _, f := range settings.Fonts() {
				family := kui.FontFamily(f)
				a.onUI(func() { families[f].Set(family) })
			}
		}()
	})
}

func (a *app) privacySettings(shown func() bool) {
	usage := ui.NewSignal("…")
	pics := ui.NewSignal("…")
	measure := func() {
		go func() {
			files, err := a.savedFiles()
			var total int64
			for _, f := range files {
				total += f.Size()
			}
			var kept int64
			n := 0
			a.pictures.each(func(_ string, size int64) { kept += size; n++ })
			text := size(total) + " · " + trf("%d file", "%d files", len(files))
			if free, ferr := hostfs.FreeSpace(a.root); ferr == nil {
				text += " · " + trf("%s kosong di HP", "%s free on the phone", size(int64(free)))
			}
			a.onUI(func() {
				if err == nil {
					usage.Set(text)
				}
				pics.Set(size(kept) + " · " + trf("%d gambar", "%d pictures", n))
			})
		}()
	}
	ui.Effect(func() {
		if shown() {
			a.files.Get()
			measure()
		}
	})
	group(tr("Privasi dan penyimpanan", "Privacy and storage"), func() {
		a.toggle(tr("Simpan riwayat", "Keep a history"), fixed(tr("Hanya di HP ini", "On this phone only")),
			func(p settings.Settings) bool { return p.KeepHistory() }, func(p *settings.Settings, on bool) { p.History = &on })
		rule()
		press(tr("Hapus semua riwayat", "Clear all history"), func() string {
			return trf("%d catatan. File tidak ikut dihapus.", "%d entries. No file is deleted.", len(a.listed.Get()))
		}, false, a.askClear).Disabled(func() bool { return len(a.listed.Get()) == 0 })
		rule()
		press(tr("Penyimpanan terpakai", "Storage used"), usage.Get, false, func() { a.page.Set(pageHistory) })
		rule()
		press(tr("Hapus cache gambar mini", "Clear the picture cache"), pics.Get, false, func() {
			a.sheet.ask(tr("Hapus cache gambar mini?", "Clear the picture cache?"),
				tr("Gambar video yang filenya masih ada dibuat lagi dari file itu. Untuk audio dan file yang sudah dihapus, gambarnya tidak kembali.",
					"Pictures of videos whose file is still here are made again from it. Those of audio and of deleted files do not come back."),
				tr("Ya, hapus", "Yes, clear"), func() {
					a.pictures.clear()
					a.refresh()
					a.jobs.Set(a.jobs.Peek())
					measure()
				})
		})
		rule()
		press(tr("Diagnostik lokal", "Local diagnostics"), func() string {
			if c := a.connection.Get(); c.Transport != "" {
				return connectionText(c)
			}
			return tr("Tidak dikirim ke mana pun", "Never sent anywhere")
		}, false, a.showDiagnostics)
	})
}

// diagLine is one diagnostic as Windows shows it.
func diagLine(e diag.Event) string {
	parts := []string{e.At.Local().Format("2006-01-02 15:04"), e.Kind}
	for _, f := range []string{e.Code, e.Platform, e.Stage, e.Version} {
		if f != "" {
			parts = append(parts, f)
		}
	}
	return strings.Join(parts, " · ")
}

func (a *app) showDiagnostics() {
	events, err := a.diag.Events()
	a.sheet.show(tr("Diagnostik lokal", "Local diagnostics"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10), s.Gap(8)).Children(func() {
			section(tr("Diagnostik lokal", "Local diagnostics"))
			ui.Text(tr("Hanya kode kesalahan, platform, tahap dan versi, tanpa tautan atau judul. Tersimpan paling lama 7 hari di HP ini dan tidak dikirim ke mana pun.",
				"Only error codes, platforms, steps and versions, without links or titles. Kept on this phone for 7 days at most, and never sent anywhere.")).Style(mutedText())
			var text []string
			for i := len(events) - 1; i >= 0; i-- {
				text = append(text, diagLine(events[i]))
			}
			switch {
			case err != nil:
				ui.Text(tr("Catatan tidak bisa dibaca.", "The entries could not be read.")).Style(font(14))
				return
			case len(text) == 0:
				ui.Text(tr("Belum ada catatan.", "No entries yet.")).Style(font(14))
				return
			}
			ui.Text(strings.Join(text[:min(len(text), 30)], "\n")).Style(font(12), s.LineHeight(1.5), s.Width(s.Fill), s.Padding(10), s.Radius(12), s.Background(s.Palette.SurfaceHover))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
				button("secondary", iconCopy, tr("Salin", "Copy"), func() {
					a.ctx.WriteClipboard(strings.Join(text, "\n"))
					a.sheet.close()
					a.toast(tr("Diagnostik disalin.", "Diagnostics copied."), "", nil)
				}).Style(s.Grow(1))
				button("secondary", iconTrash, tr("Hapus catatan", "Delete the entries"), func() {
					a.sheet.close()
					said := tr("Catatan diagnostik dihapus.", "Diagnostics deleted.")
					if a.diag.Clear() != nil {
						said = tr("Catatan gagal dihapus.", "The entries could not be deleted.")
					}
					a.toast(said, "", nil)
				}).Style(s.Grow(1))
			})
		})
	})
}

func (a *app) open(url string) func() {
	return func() {
		if a.phone.OpenExternal(url) != nil {
			a.toast(tr("Tautan tidak bisa dibuka.", "The link could not be opened."), "", nil)
		}
	}
}

func (a *app) appVersion() string {
	if a.version == "" {
		return tr("tidak diketahui", "unknown")
	}
	return a.version
}

func (a *app) partSettings(shown func() bool) {
	ytdlp := ui.NewSignal("…")
	asked := false
	ui.Effect(func() {
		if !shown() || asked {
			return
		}
		asked = true
		e, ok := a.engine.(interface{ YtDlpVersion() string })
		none := tr("Tidak ada di versi ini", "Not in this build")
		if !ok {
			ytdlp.Set(none)
			return
		}
		go func() {
			v := e.YtDlpVersion()
			if v == "" {
				v = none
			}
			a.onUI(func() { ytdlp.Set(v) })
		}()
	})
	group(tr("Komponen", "Components"), func() {
		fact(tr("Mesin Keepin", "Keepin engine"), fixed(a.appVersion()+" · "+strings.Replace(runtime.Version(), "go", "Go ", 1)))
		rule()
		fact("yt-dlp", ytdlp.Get)
		ui.Text(tr("Dipakai untuk Instagram dan X. Versinya ikut diperbarui bersama aplikasi.", "Used for Instagram and X. It is updated together with the app.")).Style(mutedText(), s.PaddingBottom(12))
	})
}

func (a *app) aboutKeepin() {
	group(tr("Tentang", "About"), func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
			kui.LogoMark(s.Palette.Text, 40)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
				ui.Text("Keepin").Style(font(sizeHead), s.FontWeight(s.Semibold))
				ui.Text(trf("Versi %s", "Version %s", a.appVersion()) + " · Android").Style(mutedText())
			})
		})
		rule()
		press("keepin.my.id", fixed(tr("Situs Keepin", "Keepin's website")), false, a.open(website))
		rule()
		press(tr("Lisensi", "License"), fixed(tr("MIT atau GPL-3.0, sesuai pilihanmu", "MIT or GPL-3.0, at your option")), false, func() {
			a.sheet.show(tr("Lisensi", "License"), func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 8, 10), s.Gap(8)).Children(func() {
					section(tr("Lisensi", "License"))
					ui.Text(tr("Keepin gratis dan sumbernya terbuka, di bawah Lisensi MIT atau GNU GPL 3.0, sesuai pilihanmu. Aplikasi ini memakai:",
						"Keepin is free and open source, under the MIT License or the GNU GPL 3.0, at your option. This app uses:")).Style(mutedText())
					ui.Text("MyGo (MIT)\nmp4ff (MIT)\nGo, golang.org/x (BSD-3-Clause)\nFigtree, Nunito, Lora, Atkinson Hyperlegible, JetBrains Mono, Comic Neue (SIL OFL 1.1)\nLAME (LGPL-2.0-or-later) · lame.sourceforge.io\nyt-dlp (Unlicense)\nCPython (PSF-2.0)\nOpenSSL (Apache-2.0)\ncertifi (MPL-2.0)\nAndroidX, Material, Kotlin (Apache-2.0)").Style(font(14), s.LineHeight(1.5))
					button("secondary", nil, tr("Teks lisensi lengkap", "Full license texts"), a.open(notices)).Style(s.Width(s.Fill))
					button("secondary", nil, tr("Buka kode sumber", "Open the source code"), a.open(source)).Style(s.Width(s.Fill))
				})
			})
		})
	})
}
