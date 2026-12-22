package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/planner"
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
	a.post = c.Post
	c.SetThemes(kui.Theme(false), kui.Theme(true))
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(24, 20, 32, 20), s.Gap(20)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
				kui.LogoMark(s.Palette.Text, 32)
				ui.Text("Keepin").Style(s.FontSize(26), s.FontWeight(s.Semibold))
			})
			ui.Column().Style(card).Children(func() {
				ui.Text("Unduh dari YouTube").Style(heading)
				ui.TextInput(a.input).Keyboard(ui.KeyboardURL).ReturnKey(ui.ReturnGo).Autocorrect(false).Capitalize(ui.CapitalizeNone).
					Placeholder("Tempel tautan video atau Shorts").OnSubmit(a.check).Label("Tautan YouTube").
					Style(s.Width(s.Fill), s.Height(50), s.Radius(12), s.PaddingX(12)).Disabled(a.busy.Get)
				ui.Dynamic(func() {
					if a.busy.Get() {
						ui.ProgressBar(a.progress.Get).Style(s.Width(s.Fill))
						ui.Button("Batalkan").Style(pill, s.Width(s.Fill)).OnClick(a.stop)
						return
					}
					ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
						ui.Button("Tempel").Style(pill, s.PaddingX(18)).OnClick(func() {
							value := strings.TrimSpace(mygo.Clipboard.ReadText())
							if value == "" {
								a.status.Set("Tidak ada teks yang bisa ditempel.")
								return
							}
							a.input.Set(value)
							a.status.Set("")
						})
						ui.PrimaryButton("Cek tautan").Style(pill, s.Grow(1)).OnClick(a.check)
					})
				})
				ui.Show(func() bool { return a.status.Get() != "" }, func() { ui.Text(a.status.Get).Style(muted) })
			})
			ui.Effect(func() { _ = a.input.Get(); a.lookup.Set(nil) })
			ui.Dynamic(func() {
				if r := a.lookup.Get(); r != nil && !a.busy.Get() {
					a.options(r)
				}
			})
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
					ui.Text("File ada di Keepin. Simpan salinan agar tetap ada saat aplikasi dihapus.").Style(muted)
					for _, f := range files {
						a.fileRow(f)
					}
				})
			})
		})
	})
}

func (a *app) options(r *engine.Lookup) {
	ui.Column().Style(card).Children(func() {
		ui.Text(r.Media.Title).Style(s.FontWeight(s.Semibold), s.FontSize(17), s.MaxLines(3), s.Ellipsis("…"))
		ui.Text("Pilih format").Style(muted)
		for i, opt := range r.Options {
			active := func() bool { return a.selected.Get() == i }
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
				Label(label).OnClick(func() { a.selected.Set(i) }).Children(func() { ui.Text(label).Style(s.FontSize(14), s.Shrink(1)) })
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

func (a *app) fileRow(f os.FileInfo) {
	name := f.Name()
	path := filepath.Join(a.dir, name)
	note := ui.NewSignal("")
	confirm := ui.NewSignal(false)
	ui.Column().Style(card).Children(func() {
		ui.Text(name).Style(s.FontWeight(s.Semibold), s.MaxLines(3), s.Ellipsis("…"))
		ui.Text(i18n.Size(i18n.ID, f.Size()) + " · " + f.ModTime().Format("02/01/2006 15:04")).Style(muted)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.PrimaryButton("Simpan salinan").Style(pill, s.Grow(1)).OnClick(func() {
				saved, err := mygo.Dialog.SaveCopy(path, name)
				switch {
				case err != nil:
					note.Set("Salinan gagal disimpan.")
				case saved != "":
					note.Set("Salinan tersimpan.")
				default:
					note.Set("")
				}
			})
			ui.Button("Bagikan").Style(pill).OnClick(func() {
				if err := mygo.Share(mygo.ShareOptions{Files: []string{path}}); err != nil {
					note.Set("File gagal dibagikan.")
				}
			})
		})
		ui.Show(func() bool { return note.Get() != "" }, func() { ui.Text(note.Get).Style(muted) })
		ui.Dynamic(func() {
			if !confirm.Get() {
				ui.Button("Hapus dari Keepin").Style(s.Height(44), s.Width(s.Fill), s.Radius(22)).OnClick(func() { confirm.Set(true) })
				return
			}
			ui.Text("Hapus file ini dari Keepin?").Style(muted)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Button("Batal").Style(pill, s.Grow(1)).OnClick(func() { confirm.Set(false) })
				ui.Button("Hapus").Style(pill, s.Grow(1), s.TextColor(s.Palette.Danger)).OnClick(func() {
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
