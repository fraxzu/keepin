package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	kui "keepin.my.id/desktop/internal/ui"
)

var (
	heading = s.Of(s.FontSize(20), s.FontWeight(s.Semibold))
	muted   = s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	pill    = s.Of(s.Height(48), s.Radius(24), s.FontWeight(s.Semibold))
	card    = s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Radius(20), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
)

func (a *app) view() {
	c := ui.Current()
	a.setPost(c.Post)
	// What the queue did before there was a window to tell.
	c.Post(func() { a.changed(a.queue.Snapshot()) })
	c.SetThemes(kui.Theme(false), kui.Theme(true))
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(24, 20, 32, 20), s.Gap(20)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
				kui.LogoMark(s.Palette.Text, 32)
				ui.Text("Keepin").Style(s.FontSize(26), s.FontWeight(s.Semibold))
			})
			// The formats take its place once found.
			ui.Show(func() bool { return a.lookup.Get() == nil }, hero)
			a.linkCard()
			ui.Effect(a.inputChanged)
			ui.Dynamic(func() {
				if r := a.lookup.Get(); r != nil {
					a.options(r)
				}
			})
			ui.Show(func() bool { return len(a.jobs.Get()) > 0 }, a.queueSection)
			a.library()
		})
	})
}

// hero says what the web app's first screen says.
func hero() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 0, 4, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Align(s.Center)).Role(ui.RoleHeading).Level(1).Label("Unduh video dari link").Children(func() {
			big := s.Of(s.FontSize(38), s.LineHeight(1.1), s.TextAlign(s.Center))
			ui.Text("Unduh video").Style(big)
			ui.Text("dari link").Style(big, s.FontWeight(s.Semibold))
		})
		ui.Text("Tempel link, pilih kualitas, simpan. Gratis, tanpa iklan, tanpa akun.").
			Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
	})
}

// platformOf is the platform of the link in text, "" without one Keepin
// reads on this phone.
func (a *app) platformOf(text string) link.Platform {
	if l, err := link.ParseText(text); err == nil && a.reads(l.Platform) {
		return l.Platform
	}
	return ""
}

// chips name the platforms; the one of the link in the field lights up.
func (a *app) chips() {
	var here []link.Platform
	for _, p := range platforms {
		if a.reads(p) {
			here = append(here, p)
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Justify(s.Center)).
		Group().Label("Platform yang didukung").Children(func() {
		for _, p := range here {
			on := func() bool { return a.platformOf(a.input.Get()) == p }
			ui.Row().Style(s.Height(30), s.PaddingX(12), s.Radius(15), s.Align(s.Center), s.BorderWidth(1),
				s.BorderColor(s.Palette.Border), s.When(on, s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent)))).Children(func() {
				ui.Text(p.Name()).Style(s.FontSize(13), s.When(on, s.Of(s.TextColor(s.Palette.AccentText))))
			})
		}
	})
	// Another party sees the link: said where it is about to be sent.
	ui.Show(func() bool { return a.platformOf(a.input.Get()) == link.TikTok }, func() {
		ui.Text("Link TikTok dikirim ke tikwm.com untuk mencari videonya.").Style(muted, s.TextAlign(s.Center), s.Width(s.Fill))
	})
}

func connectionText(c phone.Connection) string {
	name := "Jaringan"
	switch c.Transport {
	case "offline":
		return "Tidak ada koneksi"
	case "wifi":
		name = "Wi-Fi"
	case "cellular":
		name = "Data seluler"
	case "ethernet":
		name = "Ethernet"
	case "vpn":
		name = "VPN"
	}
	if c.Portal {
		return name + " · Masuk ke jaringan dulu"
	}
	if !c.Validated {
		return name + " · Internet belum terdeteksi"
	}
	return name + " · Internet tersambung"
}

func (a *app) linkCard() {
	ui.Column().Style(card).Children(func() {
		ui.Dynamic(func() {
			if field := a.field.Get(); field != nil {
				ui.WebView(field.View).Style(s.Width(s.Fill), s.Height(50), s.Radius(12))
				return
			}
			ui.TextInput(a.input).Keyboard(ui.KeyboardURL).ReturnKey(ui.ReturnGo).Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Placeholder("Tempel link di sini").OnSubmit(a.check).Label("Link video").
				Style(s.Width(s.Fill), s.Height(50), s.Radius(12), s.PaddingX(12)).Disabled(a.looking.Get)
		})
		ui.Dynamic(func() {
			if a.looking.Get() {
				ui.ProgressBar(-1.0).Style(s.Width(s.Fill))
				ui.Button("Batalkan").Style(pill, s.Width(s.Fill)).OnClick(a.cancelLookup)
				return
			}
			ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Button("Tempel").Style(pill, s.PaddingX(18)).OnClick(func() { a.paste(mygo.Clipboard.ReadText()) })
				ui.PrimaryButton("Cari").Style(pill, s.Grow(1)).OnClick(a.check)
			})
		})
		a.chips()
		ui.Dynamic(func() {
			if c := a.connection.Get(); c.Transport != "" {
				ui.Text(connectionText(c)).Style(muted, s.Width(s.Fill), s.TextAlign(s.Center))
			}
		})
		ui.Show(func() bool { return a.status.Get() != "" }, func() { ui.Text(a.status.Get).Style(muted) })
		// Open after a failure, which it explains. After a check that worked it
		// would push the formats and their button off the screen.
		ui.Show(func() bool { return a.diagnostic.Get() != "" && !a.details.Get() }, func() {
			ui.Button("Detail koneksi").Style(pill, s.Width(s.Fill)).OnClick(func() { a.details.Set(true) })
		})
		ui.Show(func() bool { return a.diagnostic.Get() != "" && a.details.Get() }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(6), s.Radius(12),
				s.Background(s.LightDark(s.Hex("#F5F4F2"), s.Hex("#222120")))).Children(func() {
				ui.Text("Detail koneksi").Style(s.FontSize(14), s.FontWeight(s.Semibold))
				ui.Text(a.diagnostic.Get).Style(muted)
			})
		})
		ui.Dynamic(func() { a.sourceButton(a.refused.Get()) })
	})
}

// Queue entries survive restarts. Only ever open a platform's normalized
// page, never arbitrary stored text or a temporary download URL.
func (a *app) sourceButton(page string) {
	if page == "" {
		return
	}
	l, err := link.ParseText(page)
	if err != nil {
		return
	}
	failed := ui.NewSignal(false)
	ui.Button("Buka di "+l.Platform.Name()).Style(pill, s.Width(s.Fill)).OnClick(func() {
		failed.Set(a.phone.OpenExternal(l.URL) != nil)
	})
	ui.Show(failed.Get, func() { ui.Text("Link tidak bisa dibuka.").Style(muted) })
}

func (a *app) options(r *engine.Lookup) {
	ui.Column().Style(card).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			a.picture()
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(4)).Children(func() {
				ui.Text(link.Platform(r.Media.Platform).Name()).Style(s.FontSize(12), s.FontWeight(s.Semibold),
					s.TextColor(s.LightDark(s.Hex("#24426B"), s.Hex("#A9C4EA"))))
				ui.Text(r.Media.Title).Style(s.FontWeight(s.Semibold), s.FontSize(16), s.MaxLines(3), s.Ellipsis("…"))
				if about := aboutText(r.Media); about != "" {
					ui.Text(about).Style(muted, s.MaxLines(1), s.Ellipsis("…"))
				}
			})
		})
		ui.Text("Pilih format").Style(muted)
		for i, opt := range r.Options {
			active := func() bool { return a.selected.Get() == i }
			choice(opt, active, func() { a.selected.Set(i) })
		}
		ui.PrimaryButton(func() string {
			opt := r.Options[a.selected.Get()]
			if opt.NoAudio {
				return "Unduh tanpa suara"
			}
			if opt.Kind == planner.Audio {
				return "Unduh audio"
			}
			return "Unduh video"
		}).Style(pill, s.Width(s.Fill)).OnClick(a.download)
	})
}

// picture has its size before the image comes, so the formats below never
// move under a finger. An upright Short keeps its shape inside it.
func (a *app) picture() {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	ui.ZStack().Style(s.Width(128), s.Height(72), s.Radius(10), s.Background(s.Palette.SurfaceHover),
		s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return a.thumb.Get() != nil }, func() {
			ui.Image(func() ui.ImageSource { return a.thumb.Get() }).Fit(ui.Contain).
				Style(fill).Label("Gambar mini video")
		}, func() {
			ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Show(a.thumbErr.Get, func() {
					ui.Text("Gambar tidak tersedia").Style(muted, s.FontSize(12), s.TextAlign(s.Center))
				}, func() { ui.Spinner().Style(s.Width(18), s.Height(18)).Label("Memuat gambar") })
			})
		})
	})
}

func aboutText(m *platform.Media) string {
	var parts []string
	if m.Author != "" {
		parts = append(parts, m.Author)
	}
	if m.Duration > 0 {
		parts = append(parts, i18n.Clock(m.Duration))
	}
	return strings.Join(parts, " · ")
}

func choice(opt planner.Option, active func() bool, pick func()) {
	label := opt.Label()
	if opt.Size > 0 {
		size := i18n.Size(i18n.ID, opt.Size)
		if opt.SizeEstimated {
			size = "≈" + size
		}
		label += " · " + size
	}
	ui.Button("").Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(10), s.Radius(12), s.BorderWidth(1),
		s.BorderColor(s.Palette.Border), s.When(active, s.Of(s.BorderColor(s.Palette.Text), s.BorderWidth(2)))).
		Label(label).OnClick(pick).Children(func() { ui.Text(label).Style(s.FontSize(14), s.Shrink(1)) })
}

func (a *app) queueSection() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Antrean").Style(heading)
		// Keyed by job, so that progress moves inside a card and never takes
		// a button from under a finger.
		ui.For(func() []int {
			var ids []int
			for _, j := range a.jobs.Get() {
				ids = append(ids, j.ID)
			}
			return ids
		}, func(id int) int { return id }, a.jobCard)
	})
}

// job returns the queue's state of a job, zero once it left.
func (a *app) job(id int) jobs.Job {
	for _, j := range a.jobs.Get() {
		if j.ID == id {
			return j
		}
	}
	return jobs.Job{}
}

func (a *app) jobCard(id int) {
	ui.Column().Style(card).Children(func() {
		ui.Text(func() string { return a.job(id).Title }).Style(s.FontWeight(s.Semibold), s.MaxLines(2), s.Ellipsis("…"))
		ui.Text(func() string { return jobText(a.job(id)) }).Style(muted)
		ui.Show(func() bool { return a.job(id).State.Busy() }, func() {
			ui.ProgressBar(func() float64 {
				if j := a.job(id); j.State == jobs.Downloading {
					return j.Fraction()
				}
				return -1
			}).Style(s.Width(s.Fill)).Label("Progres unduhan")
		})
		type face struct {
			state    jobs.State
			err      apperr.Code
			pausable bool
			choices  int
			restart  bool
		}
		ui.DynamicOn(func() face {
			j := a.job(id)
			return face{j.State, j.Err, j.Pausable, len(j.Options), j.State == jobs.Failed && j.Err == apperr.SourceRefused && j.Done == 0}
		}, func(face) { a.jobActions(ui.Untrack(func() jobs.Job { return a.job(id) })) })
	})
}

func (a *app) jobActions(j jobs.Job) {
	q, id := a.queue, j.ID
	if j.State == jobs.Failed && j.Err == apperr.SourceRefused {
		a.sourceButton(j.PageURL)
	}
	if j.State == jobs.NeedsAction && len(j.Options) > 0 {
		ui.Text("Pilih format lain").Style(muted)
		for _, opt := range j.Options {
			choice(opt, func() bool { return false }, func() { _ = q.Choose(id, opt.ID) })
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		main := func(label string, fn func()) {
			ui.PrimaryButton(label).Style(pill, s.Grow(1)).OnClick(fn)
		}
		switch {
		case j.State == jobs.Downloading && j.Pausable, j.State == jobs.Waiting, j.State == jobs.Looking:
			ui.Button("Jeda").Style(pill, s.Grow(1)).OnClick(func() { q.Pause(id) })
		case j.State == jobs.Paused:
			main("Lanjutkan", func() { q.Resume(id) })
		case j.State == jobs.WaitingNetwork:
			main("Coba sekarang", func() { q.Resume(id) })
		case j.State == jobs.NeedsAction && j.Silent:
			main("Simpan tanpa suara", func() { _ = q.AllowNoAudio(id) })
		case j.State == jobs.NeedsAction && j.Duplicate:
			main("Tetap unduh", func() { q.Confirm(id) })
		case j.State == jobs.NeedsAction && j.Err == apperr.DiskFull:
			main("Coba lagi", func() { q.Resume(id) })
		case j.State == jobs.NeedsAction && j.Err == apperr.RestartNeeded:
			main("Unduh dari awal", func() { q.StartOver(id) })
		case j.State == jobs.Failed && j.Err == apperr.SourceRefused && j.Done == 0:
			main("Unduh ulang", func() { q.Retry(id) })
		case j.State == jobs.Failed:
			main("Coba lagi", func() { q.Retry(id) })
		}
		if j.State == jobs.Failed || j.State == jobs.WaitingTool {
			ui.Button("Hapus dari antrean").Style(pill, s.Grow(1)).OnClick(func() { q.Remove(id) })
			return
		}
		ui.Button("Batalkan").Style(pill, s.Grow(1)).OnClick(func() { q.Cancel(id) })
	})
}

func (a *app) library() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Unduhan").Style(heading)
		ui.Dynamic(func() {
			files := a.files.Get()
			if len(files) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(24, 16), s.Align(s.Center), s.Radius(18),
					s.Background(s.LightDark(s.Hex("#F5F4F2"), s.Hex("#222120")))).Children(func() {
					kui.LogoMark(s.Palette.TextMuted, 36)
					ui.Text("Belum ada unduhan").Style(s.FontWeight(s.Semibold))
					ui.Text("File yang selesai diunduh akan muncul di sini.").Style(muted, s.TextAlign(s.Center))
				})
				return
			}
			ui.Text("File ada di Keepin. Simpan ke galeri agar tetap ada saat aplikasi dihapus.").Style(muted)
			for _, f := range files {
				a.fileRow(f)
			}
		})
	})
}

func (a *app) fileRow(f os.FileInfo) {
	name := f.Name()
	path := filepath.Join(a.dir, name)
	note := ui.NewSignal("")
	saving := ui.NewSignal(false)
	more := ui.NewSignal(false)
	confirm := ui.NewSignal(false)
	post := ui.Current().Post
	// away runs what waits for the phone off the window's thread, and shows
	// what it says.
	away := func(fn func() string) {
		go func() {
			said := fn()
			post(func() { note.Set(said) })
		}()
	}
	saveCopy := func() {
		away(func() string {
			saved, err := a.phone.SaveCopy(path, name)
			switch {
			case err != nil:
				return "Salinan gagal disimpan."
			case saved != "":
				return "Salinan tersimpan."
			}
			return ""
		})
	}
	ui.Column().Style(card).Children(func() {
		ui.Text(name).Style(s.FontWeight(s.Semibold), s.MaxLines(3), s.Ellipsis("…"))
		ui.Text(i18n.Size(i18n.ID, f.Size()) + " · " + f.ModTime().Format("02/01/2006 15:04")).Style(muted)
		ui.PrimaryButton("Simpan ke galeri").Style(pill, s.Width(s.Fill)).Disabled(saving.Get).OnClick(func() {
			saving.Set(true)
			note.Set("Menyimpan…")
			go func() {
				folder, err := a.phone.Gallery(context.Background(), path, name, mimeOf(name))
				post(func() {
					saving.Set(false)
					switch {
					case errors.Is(err, errors.ErrUnsupported):
						// Android 8 and 9: the user picks the folder.
						note.Set("")
						saveCopy()
					case err != nil:
						note.Set("Gagal menyimpan ke galeri. Periksa ruang kosong di HP.")
					default:
						note.Set("Tersimpan di " + folder + ".")
					}
				})
			}()
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("Putar").Style(pill, s.Grow(1)).OnClick(func() {
				away(func() string {
					if err := a.phone.Play(path, mimeOf(name)); err != nil {
						return "Tidak ada aplikasi yang bisa memutar file ini."
					}
					return ""
				})
			})
			ui.Button("Bagikan").Style(pill, s.Grow(1)).OnClick(func() {
				away(func() string {
					if err := a.phone.Share(path); err != nil {
						return "File gagal dibagikan."
					}
					return ""
				})
			})
			ui.Button("Lainnya").Style(pill, s.Grow(1)).OnClick(func() { more.Set(!more.Peek()); confirm.Set(false) })
		})
		ui.Show(func() bool { return note.Get() != "" }, func() { ui.Text(note.Get).Style(muted) })
		ui.Dynamic(func() {
			if !more.Get() {
				return
			}
			if !confirm.Get() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Button("Simpan salinan").Style(pill, s.Grow(1)).OnClick(saveCopy)
					ui.Button("Hapus").Style(pill, s.Grow(1)).Label("Hapus dari Keepin").OnClick(func() { confirm.Set(true) })
				})
				return
			}
			ui.Text("Hapus file ini dari Keepin? Salinan di galeri tetap ada.").Style(muted)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Button("Batal").Style(pill, s.Grow(1)).OnClick(func() { confirm.Set(false) })
				ui.Button("Ya, hapus").Style(pill, s.Grow(1), s.TextColor(s.Palette.Danger)).OnClick(func() {
					if err := os.Remove(path); err != nil {
						note.Set("File gagal dihapus.")
						return
					}
					a.refresh()
				})
			})
		})
	})
}
