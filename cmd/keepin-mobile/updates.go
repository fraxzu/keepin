package main

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
	"keepin.my.id/desktop/internal/update"
)

// The update channel, set at build time as in cmd/keepin: without keys the
// build checks nothing. MYGO_LDFLAGS passes them to mygo build.
var updateURL, updateKeys, updateThreshold string

// updater is update.Checker; tests replace it.
type updater interface {
	On() bool
	State() update.State
	Due() bool
	Check(ctx context.Context) (*update.Artifact, error)
	Download(ctx context.Context, progress func(done, total int64)) (string, error)
	Shutdown(ctx context.Context) error
}

// updateAddress is where the channels' manifests are, {channel} standing for
// the channel.
func updateAddress() string {
	if updateURL != "" {
		return updateURL
	}
	return update.Official
}

// manifestURL is the manifest that version follows, as its updater reads it.
func manifestURL(version string) string {
	return strings.ReplaceAll(updateAddress(), "{channel}", update.Served(update.Android, update.DefaultChannel(version)))
}

func newUpdater(root, version string) updater {
	keys, err := update.ParseKeys(updateKeys, updateThreshold)
	if err != nil && (updateKeys != "" || updateURL != "") {
		log.Printf("keepin: updates off: %v", err) // a doubtful build checks nothing
	}
	return update.New(update.Config{URL: updateAddress(), Keys: keys, Product: update.Android, Running: version,
		Dir: filepath.Join(root, "updates"), Replace: hostfs.Replace})
}

// What the updater is doing.
const (
	updIdle = iota
	updChecking
	updDownloading
	updInstalling
)

type updates struct {
	updater
	doing *ui.Signal[int]
	state *ui.Signal[update.State]
	done  *ui.Signal[float64] // of the download, -1 while unknown
	// problem is what went wrong with the last action, for the user.
	problem *ui.Signal[string]
	cancel  context.CancelFunc
	told    string // the version the user saw
	said    string // the version a message told of
	// tapped tells that the user waits for the update a notification told of.
	tapped bool

	// notice is what the phone is to know; sending keeps the last one last.
	notice  atomic.Pointer[phone.Updates]
	sending sync.Mutex
}

func newUpdates(u updater) *updates {
	return &updates{updater: u, doing: ui.NewSignal(updIdle), state: ui.NewSignalFunc(u.State(), nil), done: ui.NewSignal(-1.0), problem: ui.NewSignal("")}
}

// The first check waits for the app to have opened; the next are made every
// hour, and on each return to Keepin (returned), update.Every apart.
const updateFirst, updateEvery = 3 * time.Second, time.Hour

// watchUpdates checks by itself while Keepin runs, if the user lets it.
func (a *app) watchUpdates(stop <-chan struct{}) {
	if !a.updates.On() {
		return
	}
	next := time.NewTimer(updateFirst)
	defer next.Stop()
	for {
		select {
		case <-stop:
			return
		case <-next.C:
			a.onUI(a.autoCheck)
			next.Reset(updateEvery)
		}
	}
}

// autoCheck leaves an open sheet alone, which may offer what the last check
// found.
func (a *app) autoCheck() {
	if a.updates.On() && !a.sheet.open.Peek() && a.prefs.Peek().AutoUpdates() && a.connection.Peek().Transport != "offline" && a.updates.Due() {
		a.checkUpdate(false)
	}
}

// checkUpdate asks for a newer Keepin. One the user asked for opens what it
// found; one Keepin made by itself says so once.
func (a *app) checkUpdate(asked bool) {
	u := a.updates
	if !u.On() || u.doing.Peek() != updIdle {
		return
	}
	u.doing.Set(updChecking)
	u.problem.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		found, err := u.Check(ctx)
		a.onUI(func() {
			u.doing.Set(updIdle)
			u.state.Set(u.State())
			tapped := u.tapped
			u.tapped = false
			if err != nil {
				a.recordUpdate("check", err)
			}
			switch {
			case found != nil && (asked || tapped), tapped && u.state.Peek().Available != nil:
				a.showUpdate()
			case tapped && err != nil:
				a.toast(ui.Untrack(a.updateText), tr("Coba lagi", "Try again"), a.updateTapped)
			case tapped:
				a.toast(ui.Untrack(a.updateText), "", nil)
			case found != nil:
				a.offerUpdate()
			}
		})
	}()
}

// newer is the version to offer unasked, nil without one or when the user
// turned the checks off.
func (a *app) newer(st update.State, p settings.Settings) *update.Artifact {
	if !a.updates.On() || !p.AutoUpdates() {
		return nil
	}
	return st.Available
}

// welcome shows what is new in this version, or else a newer one, to a user who
// has nothing else to look at. What a link or a failed download closes was not
// seen, and comes another time.
func (a *app) welcome() {
	if len(a.news) > 0 && !a.busy() && !a.sheet.open.Peek() && !a.service.outOfSight() {
		a.showNews(a.news)
		a.seen = func() {
			a.news = nil
			a.set(func(p *settings.Settings) { p.SeenVersion = a.version })
		}
		return
	}
	a.offerUpdate()
}

// busy is whether the user is at work with a link or a video.
func (a *app) busy() bool {
	return a.linked || a.input.Peek() != "" || a.looking.Peek() || a.player.now.Peek() != nil
}

// interrupt closes a sheet for something else: what it showed was not seen.
func (a *app) interrupt() {
	a.seen = nil
	a.sheet.close()
}

// offerUpdate opens the update once per version, also one that an earlier run
// found; the line on the Download page stays until it is installed. Out of
// sight it waits for the user to come back, or for the phone's notification.
// Someone at work only gets a message, and the update on the next return; an
// open sheet is left alone.
func (a *app) offerUpdate() {
	u := a.updates
	v := a.newer(u.state.Peek(), a.prefs.Peek())
	if v == nil || u.told == v.Version || u.tapped || a.service.outOfSight() || a.sheet.open.Peek() || a.prefs.Peek().UpdateDismissed == v.Version {
		return
	}
	if !a.busy() {
		a.showUpdate()
		return
	}
	if u.said == v.Version {
		return
	}
	u.said = v.Version
	a.toast(trf("Keepin %s tersedia.", "Keepin %s is available.", v.Version), tr("Lihat", "Show"), a.showUpdate)
}

// toldUpdate notes that the user knows of version, which no notification then
// tells of.
func (a *app) toldUpdate(version string) {
	if a.updates.told != version {
		a.updates.told = version
		a.followUpdates()
	}
}

// updateLine leads to a newer version from the top of the Download page.
func (a *app) updateLine() {
	version := func() string {
		if v := a.newer(a.updates.state.Get(), a.prefs.Get()); v != nil {
			return v.Version
		}
		return ""
	}
	ui.DynamicOn(version, func(v string) {
		if v == "" {
			return
		}
		text := trf("Keepin %s tersedia", "Keepin %s is available", v)
		fg, bg := kui.StatusColors("info")
		ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(touch), s.Padding(8, 14), s.Gap(10), s.Radius(14), s.Align(s.Center), s.Justify(s.Start),
			s.Background(bg), s.TextColor(fg), s.Pressed(s.Opacity(0.7))).Label(text).OnClick(a.showUpdate).Children(func() {
			glyph(kui.IconDownload, 18)
			ui.Text(text).Style(font(14), s.FontWeight(s.Medium), s.Grow(1), s.Shrink(1))
			ui.Text(tr("Lihat", "Show")).Style(font(14), s.FontWeight(s.Semibold), s.Underline(true))
		})
	})
}

// unrecorded stands for the version before in a profile without a record: up to
// 0.5.4 Keepin for Android kept none and showed no news. The last release but
// one was 0.5.2.
const unrecorded = "0.5.2"

// noteVersion keeps what is new since the version whose news were seen, for
// welcome to show. A new installation has none, and starts its record.
func (a *app) noteVersion() {
	prev := a.prefs.Peek().SeenVersion
	if !a.fresh {
		if prev == "" {
			prev = unrecorded
		}
		a.news = releasenotes.Since(prev, a.version)
	}
	if len(a.news) > 0 || prev == a.version {
		return
	}
	now, err := a.settings.Update(func(s *settings.Settings) { s.SeenVersion = a.version })
	if err != nil {
		log.Printf("keepin: version: %v", err)
		return
	}
	a.prefs.Set(now)
}

// showNews shows what changed in the releases, newest first.
func (a *app) showNews(rs []releasenotes.Release) {
	if len(rs) == 0 {
		return
	}
	head := i18n.F(lang(), "whatsnew.title", rs[0].Version)
	a.sheet.show(head, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 4, 0, 4), s.Gap(12)).Children(func() {
			section(i18n.F(lang(), "whatsnew.title", rs[0].Version))
			for _, r := range rs {
				if len(rs) > 1 {
					ui.Text(i18n.F(lang(), "whatsnew.version", r.Version, r.Date)).Style(font(sizeBody), s.FontWeight(s.Semibold)).Role(ui.RoleHeading).Level(3)
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Role(ui.RoleList).Children(func() {
					for _, line := range r.Lines(string(lang())) {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Role(ui.RoleListItem).Children(func() {
							ui.Text("•").Style(font(sizeBody), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
							ui.Text(line).Style(font(sizeBody), s.LineHeight(1.4), s.Grow(1), s.Shrink(1), s.Basis(0))
						})
					}
				})
			}
			button("primary", nil, i18n.T(lang(), "whatsnew.close"), a.sheet.close).Style(s.Width(s.Fill))
		})
	})
}

// updateTapped shows the update a notification told of. The phone only read its
// number: the updater checks its signature first, though it is not due.
func (a *app) updateTapped() {
	u := a.updates
	if !u.On() {
		return
	}
	if doing := u.doing.Peek(); doing == updDownloading || doing == updInstalling {
		a.showUpdate()
		return
	}
	u.tapped = true
	a.toast(tr("Memeriksa pembaruan…", "Checking for updates…"), "", nil)
	a.checkUpdate(true) // one under way answers as well
}

// followUpdates has the phone look for a new version while Keepin is closed, or
// stop that, in the language shown.
func (a *app) followUpdates() {
	u := a.updates
	u.notice.Store(&phone.Updates{
		On: u.On() && a.prefs.Peek().AutoUpdates(), URL: manifestURL(a.version), Told: u.told,
		Title: trf("Keepin %s tersedia", "Keepin %s is available", "%s"), // Android puts the version in
		Text:  tr("Ketuk untuk melihat dan memperbarui.", "Tap to see it and update."), Channel: tr("Pembaruan", "Updates"),
	})
	go func() {
		u.sending.Lock()
		defer u.sending.Unlock()
		if err := a.phone.FollowUpdates(*u.notice.Load()); err != nil {
			log.Printf("keepin: update notifications: %v", err)
		}
	}()
}

func (a *app) recordUpdate(stage string, err error) {
	log.Printf("keepin: update %s: %v", stage, err)
	_ = a.diag.Record(diag.Event{Kind: "update", Code: string(apperr.Internal), Stage: stage, Version: a.version})
}

// installUpdate downloads the newer Keepin, unless it is here already, and
// hands it to Android, which asks the user and checks its signature against
// the app's.
func (a *app) installUpdate() {
	u := a.updates
	if u.doing.Peek() != updIdle {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	u.cancel = cancel
	u.problem.Set("")
	u.done.Set(-1)
	u.doing.Set(updDownloading)
	go func() {
		defer cancel()
		var shown time.Time
		path, err := u.Download(ctx, func(done, total int64) {
			if now := time.Now(); total > 0 && (now.Sub(shown) > 200*time.Millisecond || done == total) {
				shown = now
				a.onUI(func() { u.done.Set(float64(done) / float64(total)) })
			}
		})
		if err != nil {
			a.onUI(func() {
				u.doing.Set(updIdle)
				u.state.Set(u.State())
				if errors.Is(err, context.Canceled) {
					return
				}
				a.recordUpdate("fetch", err)
				u.problem.Set(tr("Pembaruan gagal diunduh atau tidak lolos pemeriksaan. Versi ini tetap dipakai.",
					"The update could not be downloaded or did not pass its check. This version stays in use."))
			})
			return
		}
		a.onUI(func() {
			u.state.Set(u.State())
			u.doing.Set(updInstalling)
		})
		allowed, err := a.phone.Install(context.Background(), path)
		a.onUI(func() {
			u.doing.Set(updIdle)
			switch {
			case err != nil:
				a.recordUpdate("apply", err)
				u.problem.Set(tr("Pemasang Android tidak bisa dibuka.", "Android's installer could not be opened."))
			case !allowed:
				u.problem.Set(tr("Izinkan Keepin memasang aplikasi, lalu ketuk Pasang lagi.", "Allow Keepin to install apps, then tap Install again."))
			}
		})
	}()
}

// updateText is the state of the updates in a line.
func (a *app) updateText() string {
	u := a.updates
	const day = "2006-01-02 15:04"
	switch u.doing.Get() {
	case updChecking:
		return tr("Memeriksa pembaruan…", "Checking for updates…")
	case updDownloading:
		return tr("Mengunduh pembaruan…", "Downloading the update…")
	}
	switch st := u.state.Get(); {
	case st.Available != nil && st.Ready != "":
		return trf("Versi %s sudah diunduh. Ketuk untuk memasang.", "Version %s is downloaded. Tap to install it.", st.Available.Version)
	case st.Available != nil:
		return trf("Versi %s tersedia · %s", "Version %s is available · %s", st.Available.Version, size(st.Available.Size))
	case st.Failure == "refused":
		return tr("Pembaruan terakhir ditolak: tidak lolos verifikasi. Versi ini tetap dipakai.", "The last update was refused: it did not verify. This version stays in use.")
	case st.Failure == "none":
		return tr("Belum ada rilis yang diterbitkan. Versi ini tetap dipakai.", "No release is published yet. This version stays in use.")
	case st.Failure != "":
		return tr("Pemeriksaan terakhir gagal: server pembaruan tidak terjangkau. Ketuk untuk mencoba lagi.", "The last check failed: the update server could not be reached. Tap to try again.")
	case st.CheckedAt.IsZero():
		return tr("Belum pernah diperiksa. Ketuk untuk memeriksa.", "Not checked yet. Tap to check.")
	default:
		return trf("Keepin sudah versi terbaru. Diperiksa %s.", "Keepin is up to date. Checked %s.", st.CheckedAt.Local().Format(day))
	}
}

func (a *app) updateSettings() {
	u := a.updates
	// This page is made as Keepin opens, and anew in another language.
	ui.Watch(func() bool { return a.prefs.Get().AutoUpdates() }, func(_, _ bool) { a.followUpdates() })
	group(tr("Pembaruan", "Updates"), func() {
		if !u.On() {
			press(tr("Pembaruan aplikasi", "App updates"), fixed(tr("Versi ini tidak memeriksa pembaruan. Versi baru dipasang dari berkas APK, dan data tetap ada. Ketuk untuk membuka halaman rilis.",
				"This version does not check for updates. A new version is installed from its APK, and your data stays. Tap to open the releases page.")), false, a.open(releases))
			return
		}
		press(tr("Pembaruan aplikasi", "App updates"), a.updateText, false, func() {
			if u.state.Peek().Available != nil {
				a.showUpdate()
				return
			}
			a.checkUpdate(true)
		})
		rule()
		a.toggle(tr("Periksa pembaruan otomatis", "Check for updates automatically"),
			fixed(tr("Setiap kali Keepin dibuka. Saat tertutup, diperiksa sekitar sekali sehari dan notifikasi memberi tahu kalau ada versi baru. Hanya rilis bertanda tangan yang diterima.",
				"Each time Keepin is opened. While it is closed, about once a day, and a notification tells you of a new version. Only signed releases are taken.")),
			func(p settings.Settings) bool { return p.AutoUpdates() }, func(p *settings.Settings, on bool) { p.AutoUpdate = &on })
		if r, ok := releasenotes.Get(a.version); ok {
			rule()
			press(i18n.T(lang(), "settings.update.whatsnew"), fixed(trf("Versi %s", "Version %s", r.Version)), false, func() { a.showNews([]releasenotes.Release{r}) })
		}
	})
}

// showUpdate offers the newer Keepin.
func (a *app) showUpdate() {
	u := a.updates
	st := u.state.Peek()
	if st.Available == nil {
		return
	}
	v := *st.Available
	a.seen = func() { // it does not open by itself again
		a.toldUpdate(v.Version)
		if a.prefs.Peek().UpdateDismissed != v.Version {
			a.set(func(p *settings.Settings) { p.UpdateDismissed = v.Version })
		}
	}
	head := "Keepin " + v.Version
	a.sheet.show(head, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 4, 0, 4), s.Gap(10)).Children(func() {
			section(trf("Keepin %s tersedia", "Keepin %s is available", v.Version))
			ui.Text(size(v.Size) + " · " + trf("Kamu memakai versi %s", "You use version %s", a.appVersion())).Style(mutedText())
			ui.Text(tr("Keepin memeriksa tanda tangan dan isi berkasnya, lalu Android meminta persetujuanmu untuk memasang. Unduhan, riwayat dan pengaturan tetap ada.",
				"Keepin checks the file's signature and contents, then Android asks you to confirm. Your downloads, history and settings stay.")).Style(mutedText())
			ui.Text(tr("Pertama kali, Android meminta izin memasang aplikasi dari Keepin dan mungkin menutup Keepin. Buka lagi, lalu ketuk Pasang.",
				"The first time, Android asks to allow installs from Keepin and may close Keepin. Open it again, then tap Install.")).Style(mutedText())
			ui.Show(func() bool { return active(a.jobs.Get()) > 0 }, func() {
				ui.Text(tr("Unduhan yang berjalan berhenti saat pemasangan dan bisa dilanjutkan sesudahnya.", "Downloads under way stop for the installation and can go on after it.")).Style(mutedText())
			})
			ui.Show(func() bool { return u.problem.Get() != "" }, func() {
				ui.Text(u.problem.Get).Style(font(sizeMeta), s.LineHeight(1.4), s.TextColor(s.Palette.Danger))
			})
			ui.DynamicOn(u.doing.Get, func(doing int) {
				if doing == updDownloading {
					ui.ProgressBar(u.done.Get).Style(s.Width(s.Fill), s.Height(6)).Label(tr("Progres pembaruan", "Update progress"))
				}
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.PaddingTop(6)).Children(func() {
					switch doing {
					case updDownloading:
						button("secondary", nil, tr("Batal", "Cancel"), func() { u.cancel() }).Style(s.Grow(1))
					case updIdle, updChecking: // Keepin may be checking by itself
						button("primary", nil, func() string {
							if u.state.Get().Ready != "" {
								return tr("Pasang", "Install")
							}
							return tr("Unduh dan pasang", "Download and install")
						}, a.installUpdate).Style(s.Width(s.Fill)).Disabled(func() bool { return doing != updIdle })
						button("secondary", nil, i18n.T(lang(), "tool.later"), a.sheet.close).Style(s.Grow(1))
						if v.Notes != "" {
							button("secondary", nil, tr("Catatan rilis", "Release notes"), a.open(v.Notes)).Style(s.Grow(1))
						}
					}
				})
			})
		})
	})
}
