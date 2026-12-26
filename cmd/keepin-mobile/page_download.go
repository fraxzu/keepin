package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	kui "keepin.my.id/desktop/internal/ui"
)

func (a *app) downloadPage() {
	page := scroll(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			kui.LogoMark(s.Palette.Text, 26)
			ui.Text("Keepin").Style(font(18), s.FontWeight(s.Semibold))
		})
		a.updateLine()
		title(tr("Unduh dari tautan", "Download from a link"))
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			a.linkField()
			a.searchButtons()
			a.chips()
			ui.Show(func() bool { return a.input.Get() == "" && a.lookup.Get() == nil && !a.looking.Get() }, func() {
				ui.Text(tr("Tanpa salin tautan: di aplikasi lain, ketuk Bagikan lalu pilih Keepin.",
					"No copying needed: in another app, tap Share, then choose Keepin.")).Style(mutedText())
			})
			a.messages()
		})
		ui.Show(a.looking.Get, searching)
		ui.Dynamic(func() {
			if r := a.lookup.Get(); r != nil {
				a.preview(r)
			}
		})
		ui.Show(func() bool { return active(a.jobs.Get()) > 0 }, a.queueSummary)
		a.recentDownloads()
	})
	a.toTop = func() { page.ScrollTo(0, 0) }
}

// linkField is the link with its icon before it and, while there is text,
// the button that clears it after it. The text itself is Android's own field
// (phone.LinkField), which keeps off both.
func (a *app) linkField() {
	some := func() bool { return a.input.Get() != "" }
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(54), s.Radius(27), s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong),
		s.Background(s.Palette.Surface), s.Align(s.Center), s.Padding(2, 2, 2, 16), s.Gap(10)).Children(func() {
		glyph(kui.IconLink, 20).Style(s.TextColor(s.Palette.TextMuted))
		ui.Dynamic(func() {
			if field := a.field.Get(); field != nil {
				ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(44)).Children(func() {
					ui.WebView(field.View).Style(s.Width(s.Fill), s.Height(44))
					// MyGo rounds the hole for Android's view up to whole
					// pixels and the view down: without these the page
					// shows through as a line at the edge.
					ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(1), s.Background(s.Palette.Surface))
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(s.Palette.Surface))
				})
				return
			}
			ui.TextInputBase(a.input).Keyboard(ui.KeyboardURL).ReturnKey(ui.ReturnGo).Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Placeholder(tr("Tempel tautan di sini", "Paste a link here")).OnSubmit(a.check).Label(tr("Tautan video", "Video link")).
				Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(44))
		})
		// Its place is kept, so that the text never moves as it comes.
		ui.Box().Style(s.Width(touch), s.Height(touch), s.NoShrink(true)).Children(func() {
			ui.Show(some, func() {
				// A disc around the cross tells it from the X of the platform.
				ui.ButtonBase().Style(s.Width(touch), s.Height(touch), s.Align(s.Center), s.Justify(s.Center), s.Radius(round),
					s.Pressed(s.Background(s.Palette.SurfaceHover))).Label(tr("Bersihkan tautan", "Clear the link")).OnClick(a.clear).Children(func() {
					ui.Box().Style(s.Width(26), s.Height(26), s.Radius(13), s.Background(s.Palette.SurfacePressed), s.Align(s.Center), s.Justify(s.Center),
						s.TextColor(s.Palette.Text)).Children(func() { glyph(kui.IconClose, 15) })
				})
			})
		})
	})
}

func (a *app) searchButtons() {
	ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
		button("secondary", kui.IconPaste, tr("Tempel", "Paste"), func() { a.paste(mygo.Clipboard.ReadText()) })
		ui.Dynamic(func() {
			if a.looking.Get() {
				b := button("primary", nil, tr("Mencari…", "Searching…"), func() {})
				b.Style(s.Grow(1)).Disabled(true).Busy(true)
				return
			}
			button("primary", kui.IconSearch, tr("Cari", "Search"), a.check).Style(s.Grow(1)).
				Disabled(func() bool { return strings.TrimSpace(a.input.Get()) == "" })
		})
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
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).
		Group().Label(tr("Platform yang didukung", "Supported platforms")).Children(func() {
		for _, p := range platforms {
			if !a.reads(p) {
				continue
			}
			on := func() bool { return a.platformOf(a.input.Get()) == p }
			ui.Text(p.Name()).Style(tight(12), s.FontWeight(s.Medium), s.Padding(4, 10), s.Radius(round), s.BorderWidth(1), s.TextColor(s.Palette.TextMuted),
				s.BorderColor(s.Palette.Border), s.When(on, s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				ui.Animate(&ui.Transition{Colors: true}))
		}
	})
	// Another party sees the link: said where it is about to be sent.
	ui.Show(func() bool { return a.platformOf(a.input.Get()) == link.TikTok }, func() {
		ui.Text(tr("Tautan TikTok dikirim ke tikwm.com untuk mencari videonya.", "TikTok links are sent to tikwm.com to find the video.")).Style(mutedText())
	})
}

func connectionText(c phone.Connection) string {
	name := tr("Jaringan", "Network")
	switch c.Transport {
	case "offline":
		return tr("Tidak ada koneksi", "No connection")
	case "wifi":
		name = "Wi-Fi"
	case "cellular":
		name = tr("Data seluler", "Mobile data")
	case "ethernet":
		name = "Ethernet"
	case "vpn":
		name = "VPN"
	}
	if c.Portal {
		return name + " · " + tr("Masuk ke jaringan dulu", "Sign in to the network first")
	}
	if !c.Validated {
		return name + " · " + tr("Internet belum terdeteksi", "No internet detected yet")
	}
	return name + " · " + tr("Internet tersambung", "Internet connected")
}

// banner is a message near what it is about.
func banner(kind string, ic *ui.SVG, text func() string) {
	fg, bg := kui.StatusColors(kind)
	ui.Row().Style(s.Width(s.Fill), s.Background(bg), s.Radius(14), s.Padding(12), s.Gap(10), s.TextColor(fg)).Role(ui.RoleAlert).Label(text).Children(func() {
		glyph(ic, 18)
		ui.Text(text).Style(font(14), s.LineHeight(1.4), s.Grow(1), s.Shrink(1), s.Basis(0))
	})
}

func (a *app) messages() {
	trouble := func() bool {
		c := a.connection.Get()
		return c.Transport != "" && (c.Transport == "offline" || c.Portal || !c.Validated)
	}
	ui.Show(trouble, func() {
		banner("warning", kui.IconAlert, func() string { return connectionText(a.connection.Get()) })
	})
	said := func() bool { return a.status.Get() != "" }
	ui.Show(func() bool { return said() && a.wrong.Get() }, func() { banner("error", kui.IconAlert, a.status.Get) })
	ui.Show(func() bool { return said() && !a.wrong.Get() }, func() { ui.Text(a.status.Get).Style(mutedText()) })
	ui.Dynamic(func() { a.sourceButton(a.refused.Get()) })
	// Open after a failure, which it explains. After a check that worked it
	// would push the formats and their button off the screen.
	ui.Show(func() bool { return a.diagnostic.Get() != "" && !a.details.Get() }, func() {
		ui.ButtonBase().Style(s.MinHeight(36), s.AlignSelf(s.Start), s.PaddingX(2), s.TextColor(s.Palette.TextMuted), s.Pressed(s.TextColor(s.Palette.Text))).
			OnClick(func() { a.details.Set(true) }).Children(func() {
			ui.Text(tr("Detail koneksi", "Connection details")).Style(font(sizeMeta), s.FontWeight(s.Medium), s.Underline(true))
		})
	})
	ui.Show(func() bool { return a.diagnostic.Get() != "" && a.details.Get() }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(6), s.Radius(14), s.Background(s.Palette.SurfaceHover)).Children(func() {
			ui.Text(tr("Detail koneksi", "Connection details")).Style(font(14), s.FontWeight(s.Semibold))
			ui.Text(func() string { return reportText(a.diagnostic.Get()) }).Style(mutedText())
		})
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
	button("secondary", nil, trf("Buka di %s", "Open in %s", l.Platform.Name()), func() {
		if a.phone.OpenExternal(l.URL) != nil {
			a.toast(tr("Tautan tidak bisa dibuka.", "The link could not be opened."), "", nil)
		}
	}).Style(s.Width(s.Fill))
}

// searching has the shape of the preview that takes its place.
func searching() {
	bone := func(w s.Attr, h float32) {
		ui.Box().Style(w, s.Height(h), s.Radius(8), s.Background(s.Palette.SurfaceHover))
	}
	ui.Column().Style(cardStyle()).Label(tr("Mencari video", "Finding the video")).Busy(true).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.AspectRatio(16.0/9), s.Radius(14), s.Background(s.Palette.SurfaceHover), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
			ui.Spinner().Style(s.Width(24), s.Height(24)).Label(tr("Mencari", "Searching"))
			ui.Text(tr("Mencari video…", "Finding the video…")).Style(mutedText())
		})
		bone(s.Width(s.Percent(85)), 16)
		bone(s.Width(s.Percent(45)), 12)
	})
}

func (a *app) preview(r *engine.Lookup) {
	m := r.Media
	ui.Column().Style(cardStyle(), s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true})).Children(func() {
		tells := func(lines int) {
			badge("info", link.Platform(m.Platform).Name()).Style(s.AlignSelf(s.Start))
			ui.Text(m.Title).Style(font(16), s.FontWeight(s.Semibold), s.LineHeight(1.35), s.MaxLines(lines), s.Ellipsis("…"))
			if about := aboutText(m); about != "" {
				ui.Text(about).Style(mutedText(), s.MaxLines(2), s.Ellipsis("…"))
			}
		}
		if upright(m) {
			// Beside its words, a tall picture leaves the formats on the screen.
			ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(tallWidth), s.Height(tallHeight), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
					a.picture(r, s.Of(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Height(tallPicture(a.thumb.Get())) })))
				})
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(8)).Children(func() { tells(6) })
			})
		} else {
			a.picture(r, s.Of(s.Width(s.Fill), s.AspectRatio(16.0/9)))
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() { tells(3) })
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
		a.formats(r)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.TextColor(s.Palette.TextMuted)).Children(func() {
			glyph(kui.IconFolder, 18)
			ui.Text(func() string { return trf("Disimpan di %s", "Saved in %s", placeText(a.places())) }).
				Style(mutedText(), s.Grow(1), s.Shrink(1), s.Basis(0))
			ui.ButtonBase().Style(s.MinHeight(40), s.PaddingX(10), s.Radius(round), s.TextColor(s.Palette.Text), s.Pressed(s.Background(s.Palette.SurfacePressed))).
				Label(tr("Ubah lokasi simpan", "Change where files are saved")).OnClick(func() { a.page.Set(pageSettings) }).Children(func() {
				ui.Text(tr("Ubah", "Change")).Style(font(sizeMeta), s.FontWeight(s.Semibold))
			})
		})
		button("primary", kui.IconDownload, func() string {
			opt := r.Options[a.selected.Get()]
			if opt.NoAudio {
				return tr("Unduh tanpa suara", "Download without sound")
			}
			if opt.Kind == planner.Audio {
				return tr("Unduh audio", "Download audio")
			}
			return tr("Unduh video", "Download video")
		}, a.download).Style(s.Width(s.Fill))
	})
}

// The room of a portrait video's picture.
const tallWidth, tallHeight = 124, 220

// tallPicture is the height of b in that room, without strips above and
// below one that is not as tall as the video.
func tallPicture(b *ui.Bitmap) float32 {
	if b == nil {
		return tallHeight
	}
	w, h := b.Size()
	return min(max(tallWidth*float32(h)/float32(max(w, 1)), 70), tallHeight)
}

// upright reports a portrait video, whose picture gets another box.
func upright(m *platform.Media) bool {
	var w, h int
	for _, st := range m.Streams {
		if st.Width*st.Height > w*h {
			w, h = st.Width, st.Height
		}
	}
	if w == 0 {
		// No size told: the picture's own shape, where one is stated.
		if t, ok := m.BestThumbnail(); ok {
			w, h = t.Width, t.Height
		}
	}
	return h > w
}

// picture has its size before the image comes, so the formats below never
// move under a finger. The image shows whole, in its own shape.
func (a *app) picture(r *engine.Lookup, shape s.Attr) {
	m := r.Media
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	ui.ZStack().Style(shape, s.Radius(14), s.Background(s.Palette.SurfaceHover), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return a.thumb.Get() != nil }, func() {
			ui.Image(func() ui.ImageSource { return a.thumb.Get() }).Fit(ui.Contain).Style(fill).Label(tr("Gambar mini video", "The video's picture"))
		}, func() {
			ui.Show(a.thumbErr.Get, func() {
				ui.ButtonBase().Style(fill, s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.TextColor(s.Palette.TextMuted)).
					Label(tr("Gambar tidak tersedia. Ketuk untuk memuat lagi.", "No picture. Tap to load it again.")).
					OnClick(func() { a.loadThumb(m) }).Children(func() {
					glyph(iconVideo, 30)
					ui.Text(tr("Gambar tidak tersedia", "No picture")).Style(mutedText(), s.TextAlign(s.Center))
					ui.Text(tr("Ketuk untuk memuat lagi", "Tap to load it again")).Style(tight(12), s.TextAlign(s.Center))
				})
			}, func() {
				ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(22), s.Height(22)).Label(tr("Memuat gambar", "Loading the picture"))
				})
			})
		})
		if a.watchable(r).Address != "" {
			// Without a picture the same place loads it again.
			ui.Show(func() bool { return !a.thumbErr.Get() }, func() {
				kui.PlayButton(func() string { return i18n.T(lang(), "preview.play") }, func() { a.watch(r) })
			})
		}
		if m.Duration > 0 {
			ui.Text(i18n.Clock(m.Duration)).Style(s.Position(s.Absolute), s.Right(8), s.Bottom(8), s.FontSize(12), s.FontWeight(s.Semibold), s.Padding(2, 7), s.Radius(8),
				s.Background(s.RGBA(0, 0, 0, 0.72)), s.TextColor(s.Hex("#FFFFFF"))).AccessHidden(true)
		}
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

func optionSize(opt planner.Option) string {
	if opt.Size <= 0 {
		return ""
	}
	if opt.SizeEstimated {
		return "≈" + size(opt.Size)
	}
	return size(opt.Size)
}

// optionNote warns of a video that not every device plays, "" for others:
// AV1 and H.265, offered where the source has no H.264 of that quality.
func optionNote(opt planner.Option) string {
	switch codec := planner.CodecName(opt.VideoCodec); {
	case opt.Kind != planner.Video || opt.VideoCodec == "" || planner.PlaysEverywhere(opt.VideoCodec):
		return ""
	case opt.NoDecoder:
		return trf("HP ini mungkin tidak bisa memutar video %s.", "This phone may not be able to play %s video.", codec)
	default:
		return trf("Video %s belum tentu diputar di semua perangkat.", "%s video may not play on every device.", codec)
	}
}

// optionLabel tells all of a format, for screen readers.
func optionLabel(opt planner.Option) string {
	if note := optionNote(opt); note != "" {
		return optionLine(opt) + " · " + note
	}
	return optionLine(opt)
}

// optionLine is the line of the format chosen, below the choices.
func optionLine(opt planner.Option) string {
	label := opt.Label()
	if opt.Container == planner.MP3 {
		label = "MP3" // its codec has the same name
	}
	label = strings.ReplaceAll(label, "Tanpa audio", tr("Tanpa audio", "No sound"))
	if size := optionSize(opt); size != "" {
		label += " · " + size
	}
	return label
}

// formats chooses video or audio first, then the quality.
func (a *app) formats(r *engine.Lookup) {
	kinds := map[planner.Kind]int{}
	for _, opt := range r.Options {
		kinds[opt.Kind]++
	}
	kind := func() planner.Kind { return r.Options[a.selected.Get()].Kind }
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text(tr("Pilih format", "Choose a format")).Style(font(14), s.FontWeight(s.Semibold)).Role(ui.RoleHeading).Level(2)
		if len(kinds) > 1 {
			segments(tr("Jenis file", "Kind of file"), []planner.Kind{planner.Video, planner.Audio}, func(k planner.Kind) string {
				if k == planner.Audio {
					return tr("Audio", "Audio")
				}
				return tr("Video", "Video")
			}, kind, func(k planner.Kind) {
				if kind() == k {
					return
				}
				if k == planner.Video {
					i := firstChoice(r.Options, planner.Preference(a.prefs.Peek().Quality))
					if r.Options[i].Kind != k { // the settings ask for audio
						i = firstChoice(r.Options, planner.Up1080)
					}
					a.selected.Set(i)
				}
				for i, opt := range r.Options {
					if kind() != k && opt.Kind == k {
						a.selected.Set(i)
					}
				}
			})
		}
		ui.DynamicOn(kind, func(k planner.Kind) {
			choices(r.Options, k, func(i int) bool { return a.selected.Get() == i }, a.selected.Set)
		})
		ui.Text(func() string { return optionLine(r.Options[a.selected.Get()]) }).Style(mutedText())
		ui.Show(func() bool { return optionNote(r.Options[a.selected.Get()]) != "" }, func() {
			ui.Text(func() string { return optionNote(r.Options[a.selected.Get()]) }).
				Style(mutedText(), s.When(func() bool { return r.Options[a.selected.Get()].NoDecoder }, s.Of(s.TextColor(s.Palette.Text), s.FontWeight(s.Medium))))
		})
		ui.Show(func() bool { return r.Options[a.selected.Get()].Container == planner.MP3 }, func() {
			ui.Text(tr("Dikonversi di HP ini setelah diunduh. Itu memakai prosesor dan perlu waktu untuk rekaman panjang. Ukuran di atas adalah ukuran unduhannya.",
				"Converted on this phone after the download. It uses the processor and takes a while for long recordings. The size above is the download's.")).Style(mutedText())
		})
	})
}

// rowsOf shares n tiles out over rows of at most columns, none more than one
// short of the fullest, in an order that looks the same from both ends
// where one does: 7 are 2, 3 and 2, 8 are 3, 2 and 3, and 4 are 2 and 2.
func rowsOf(n, columns int) []int {
	if n <= 0 {
		return nil
	}
	count := (n + columns - 1) / columns
	full := (n + count - 1) / count
	short := count*full - n // rows with a tile less
	rows := make([]int, count)
	for i := range rows {
		rows[i] = full
	}
	if short%2 == 1 {
		at := count - 1
		if count%2 == 1 {
			at = count / 2
		}
		rows[at]--
	}
	for i, left := 0, short/2; left > 0; i, left = i+1, left-1 {
		rows[i]--
		rows[count-1-i]--
	}
	return rows
}

// choices are the formats of one kind, or of any for "", as tiles of one
// size: four in a row where their words fit, eight being four and four, else
// three or two. A row with a tile less stands in the middle of the others.
func choices(opts []planner.Option, k planner.Kind, on func(i int) bool, pick func(i int)) {
	var shown []int // indexes in opts
	for i, opt := range opts {
		if k == "" || opt.Kind == k {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		return
	}
	const gap, side = 8, 4 // between the tiles, and beside their words
	var texts []ui.Element
	grid := ui.Box()
	window := ui.Current().Size()
	columns := ui.NewMemo(func() int {
		var widest float32
		for _, t := range texts {
			widest = max(widest, t.Size().Get().Width)
		}
		room := grid.Size().Get().Width
		if room <= 0 || widest <= 0 { // not laid out yet: the likely one
			if window.Get().Width/textScale >= 380 {
				return 4
			}
			return 3
		}
		for n := 4; n > 2; n-- {
			if float32(n)*(widest+2*side+2)+float32(n-1)*gap <= room {
				return n
			}
		}
		return 2
	})
	// Two tracks for each tile, so that half a tile can stay free at the ends.
	full := func() int { return slices.Max(rowsOf(len(shown), columns.Get())) }
	place := func(at int) (row, column int) {
		for r, n := range rowsOf(len(shown), columns.Get()) {
			if at < n {
				return r + 1, full() - n + 1 + 2*at
			}
			at -= n
		}
		return 1, 1
	}
	grid.Style(s.Width(s.Fill), s.Gap(gap), s.Columns(func() s.TrackList { return s.Repeat(2*full(), s.Fr(1)) })).
		Role(ui.RoleRadioGroup).Label(tr("Kualitas", "Quality")).Children(func() {
		for at, i := range shown {
			choice(opts[i], side, &texts, func() bool { return on(i) }, func() { pick(i) }).
				Style(s.RowStart(func() int { r, _ := place(at); return r }), s.ColumnStart(func() int { _, c := place(at); return c }), s.ColumnSpan(2))
		}
	})
	if k == "" { // in the queue, where no line below tells of the one chosen
		var notes []string
		of := map[string][]string{} // the qualities a note is for
		for _, i := range shown {
			if note := optionNote(opts[i]); note != "" {
				if of[note] == nil {
					notes = append(notes, note)
				}
				of[note] = append(of[note], planner.ClassLabel(opts[i].Class))
			}
		}
		for _, note := range notes {
			ui.Text(strings.Join(of[note], ", ") + " · " + note).Style(mutedText())
		}
	}
}

// choice is the tile of a format, whose texts it adds to texts. The codec is
// said by the line under the tiles, and by the tile's label.
func choice(opt planner.Option, side float32, texts *[]ui.Element, chosen func() bool, pick func()) ui.Element {
	head := strings.ToUpper(string(opt.Container))
	if opt.Kind == planner.Video {
		head = planner.ClassLabel(opt.Class)
		if _, short, ok := strings.Cut(head, "("); ok {
			head = strings.TrimSuffix(short, ")") // 4K, of 2160p (4K)
		}
		if opt.FPS > 30 {
			head += " " + number(opt.FPS)
		}
	}
	return ui.ButtonBase().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(56), s.Padding(8, side), s.Radius(14), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(2),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.When(chosen, s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
		ui.Animate(&ui.Transition{Colors: true})).
		Role(ui.RoleRadio).Checked(chosen).Label(optionLabel(opt)).OnClick(pick).Children(func() {
		*texts = append(*texts, ui.Text(head).Style(font(14), s.FontWeight(s.Semibold), s.NoWrap(true), s.NoShrink(true)))
		if sub := optionSize(opt); sub != "" {
			*texts = append(*texts, ui.Text(sub).Style(tight(12), s.NoWrap(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted), s.When(chosen, s.Of(s.TextColor(s.Palette.AccentText)))))
		}
	})
}

// header is a heading with a link to the page of all of it.
func header(text, more string, open func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
		section(text)
		ui.ButtonBase().Style(s.MinHeight(40), s.PaddingX(8), s.Radius(round), s.Gap(2), s.NoShrink(true), s.Align(s.Center), s.TextColor(s.Palette.TextMuted),
			s.Pressed(s.Background(s.Palette.SurfacePressed))).OnClick(open).Children(func() {
			ui.Text(more).Style(font(sizeMeta), s.FontWeight(s.Semibold))
			glyph(iconNext, 16)
		})
	})
}

func (a *app) queueSummary() {
	// The one that runs, or else the first of the others.
	first := func() jobs.Job {
		var found jobs.Job
		for _, j := range a.jobs.Get() {
			if j.State.Finished() {
				continue
			}
			if j.State.Busy() {
				return j
			}
			if found.ID == 0 {
				found = j
			}
		}
		return found
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		header(tr("Sedang berjalan", "Under way"), tr("Lihat antrean", "Show the queue"), func() { a.page.Set(pageQueue) })
		ui.DynamicOn(func() int { return first().ID }, func(id int) {
			if id != 0 {
				a.jobLine(id)
			}
		})
		ui.Show(func() bool { return active(a.jobs.Get()) > 1 }, func() {
			ui.Text(func() string { return "+" + countText(active(a.jobs.Get())-1) }).Style(mutedText())
		})
	})
}

func (a *app) recentDownloads() {
	ui.Dynamic(func() {
		rows := a.listed.Get()
		if len(rows) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			header(tr("Terakhir diunduh", "Latest downloads"), tr("Lihat semua", "Show all"), func() { a.page.Set(pageHistory) })
			for _, r := range rows[:min(3, len(rows))] {
				a.fileRow(r, true)
			}
		})
	})
}
