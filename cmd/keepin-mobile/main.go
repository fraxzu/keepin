// Command keepin-mobile runs Keepin's native Go downloader on Android.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/mp3"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform/facebook"
	"keepin.my.id/desktop/internal/platform/tikwm"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	kui "keepin.my.id/desktop/internal/ui"
)

func main() {
	mygo.App.WhenReady(func() {
		if err := kui.RegisterFonts(); err != nil {
			log.Print(err)
		}
		root, err := mygo.App.Path(mygo.PathUserData)
		if err != nil || root == "" {
			log.Fatalf("Keepin storage unavailable: %v", err)
		}
		a := newApp(root, newEngineFor(realPhone{}), realPhone{})
		a.version = mygo.App.Version()
		a.updates = newUpdates(newUpdater(root, a.version))
		a.noteVersion()
		closed := make(chan struct{})
		go a.watchUpdates(closed)
		_ = a.diag.Record(diag.Event{Kind: "start", Version: a.version})
		a.dress()
		go a.askGallery()
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Keepin", Width: 392, Height: 820, Content: ui.View(a.view)})
		field, err := phone.NewLinkField(w, a.fontFile(), func(text string, submit bool) {
			a.input.Set(text)
			if submit {
				a.check()
			}
		})
		if err == nil {
			a.field.Set(field)
		} else {
			log.Print("Native link field unavailable, using MyGo text input")
		}
		a.playIn(w)
		w.OnClosed(func() {
			close(closed)
			a.stopPlaying(a.player.now.Peek())
			if field != nil {
				a.field.Set(nil)
				field.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			a.close(ctx)
		})
		mygo.Power.OnSuspend(a.left) // out of sight, on a phone
		mygo.Power.OnResume(a.returned)
		phone.Listen(a.share, a.pauseAll, a.connectionChanged, a.updateTapped)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// fontFile keeps the typeface chosen where Android's own field can read it;
// "" is Android's own. Call it on the window's thread.
func (a *app) fontFile() string {
	name := a.prefs.Peek().Font
	if a.fontAt != "" && a.fontOf == name {
		return a.fontAt
	}
	font := kui.FontFile(name)
	if font == nil {
		return ""
	}
	path := filepath.Join(a.root, strings.ReplaceAll(kui.FontName(i18n.EN, name), " ", "")+"-Regular.ttf")
	if st, err := os.Stat(path); err != nil || st.Size() != int64(len(font)) {
		if err := os.WriteFile(path, font, 0o600); err != nil {
			return ""
		}
	}
	a.fontOf, a.fontAt = name, path
	return path
}

// maxChunk is the most a download can lose when Android ends the process: a
// range counts as saved when it ends or is cut off. Phones lose their
// network often and may pay for the data, so theirs are smaller than the
// desktop's 10 MB.
const maxChunk = 2 << 20

func newEngine() nativeEngine { return newEngineFor(nil) }

func newEngineFor(ph device) nativeEngine {
	e := engine.New(hostfs.Local{})
	e.MaxChunk = maxChunk
	// These two are read here too, and share the connections that a change of
	// network closes.
	tk, fb := tikwm.New(), facebook.New()
	tk.HTTP.Transport, fb.HTTP.Transport = e.YouTube.HTTP.Transport, e.YouTube.HTTP.Transport
	e.Readers[link.TikTok], e.Readers[link.Facebook] = tk, fb
	if ph != nil {
		d := &decoders{phone: ph}
		e.PlaysAV1 = func() bool { return d.get().AV1 }
		e.PlaysH265 = func() bool { return d.get().H265 }
	}
	if mp3.Available() {
		e.MP3 = mp3.Convert
	}
	t := newYtDlp()
	var guard *botGuard
	if t != nil {
		c := &ytdlp.Client{
			Runner:          t,
			Tools:           t,
			HTTP:            e.HTTP,
			JSRuntimes:      t.jsRuntimes(),
			YouTubeClients:  "mweb,web_safari,web_embedded,visionos",
			RetryIPFamilies: true,
		}
		if ph != nil {
			guard = newBotGuard(e.YouTube.HTTP, ph)
			c.POTProvider = guard.pot
		}
		e.YtDlp = c
		e.Readers[link.Instagram], e.Readers[link.X] = c, c
	}
	return nativeEngine{e, t, guard}
}

// decoders asks the phone once which videos it has decoders for, as the first
// one that needs it is looked up. A phone that does not answer is taken to have
// them, and asked again for the next video.
type decoders struct {
	phone device
	mu    sync.Mutex
	known bool
	have  phone.Decoders
}

func (d *decoders) get() phone.Decoders {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.known {
		have, err := d.phone.Decoders()
		if err != nil {
			log.Printf("keepin: decoders: %v", err)
			return phone.Decoders{AV1: true, H265: true}
		}
		d.have, d.known = have, true
	}
	return d.have
}

// device is what the app asks of the phone; tests replace it.
type device interface {
	// Dress gives Android's own part the theme and its texts.
	Dress(theme string, t phone.Texts)
	Draw(ctx context.Context, from, to string, side int) (phone.Picture, error)
	PickFolder(context.Context) (phone.Folder, error)
	CopyTo(ctx context.Context, folder, path, name, mime string) error
	Show(phone.Work) error
	Idle() error
	Finished(title, text string) error
	AskNotifications(context.Context) error
	Gallery(ctx context.Context, path, name, mime string) (string, error)
	HasGallery(ctx context.Context) (bool, error)
	SaveCopy(path, name string) (string, error)
	Share(path string) error
	Play(path, mime string) error
	OpenExternal(url string) error
	// Install hands an APK of Keepin to Android's installer. It returns
	// false when the user did not allow Keepin to install apps.
	Install(ctx context.Context, path string) (bool, error)
	Decoders() (phone.Decoders, error)
	// FollowUpdates has the phone tell of a new version with Keepin closed.
	FollowUpdates(phone.Updates) error
	BGSnapshot(ctx context.Context, interpreterJS, program, globalName string) (string, error)
	BGMint(ctx context.Context, integrityTokenB64, contentBinding string) (string, error)
}

type realPhone struct{}

func (realPhone) Dress(theme string, t phone.Texts) {
	mygo.Theme.SetSource(mygo.ThemeSource(theme))
	go func() { _ = phone.SetTexts(t) }()
}
func (realPhone) Draw(ctx context.Context, from, to string, side int) (phone.Picture, error) {
	return phone.Draw(ctx, from, to, side)
}
func (realPhone) PickFolder(ctx context.Context) (phone.Folder, error) { return phone.PickFolder(ctx) }
func (realPhone) CopyTo(ctx context.Context, folder, path, name, mime string) error {
	return phone.CopyTo(ctx, folder, path, name, mime)
}
func (realPhone) Show(w phone.Work) error                      { return phone.Show(w) }
func (realPhone) Idle() error                                  { return phone.Idle() }
func (realPhone) Finished(title, text string) error            { return phone.Finished(title, text) }
func (realPhone) AskNotifications(ctx context.Context) error   { return phone.AskNotifications(ctx) }
func (realPhone) HasGallery(ctx context.Context) (bool, error) { return phone.HasGallery(ctx) }
func (realPhone) Gallery(ctx context.Context, path, name, mime string) (string, error) {
	return phone.Gallery(ctx, path, name, mime)
}
func (realPhone) SaveCopy(path, name string) (string, error) {
	return mygo.Dialog.SaveCopy(path, name)
}
func (realPhone) Share(path string) error {
	return mygo.Share(mygo.ShareOptions{Files: []string{path}})
}
func (realPhone) Play(path, mime string) error  { return phone.Play(path, mime) }
func (realPhone) OpenExternal(url string) error { return mygo.Shell.OpenExternal(url) }
func (realPhone) Install(ctx context.Context, path string) (bool, error) {
	return phone.Install(ctx, path)
}
func (realPhone) Decoders() (phone.Decoders, error)   { return phone.ReadDecoders() }
func (realPhone) FollowUpdates(u phone.Updates) error { return phone.FollowUpdates(u) }
func (realPhone) BGSnapshot(ctx context.Context, interpreterJS, program, globalName string) (string, error) {
	return phone.BGSnapshot(ctx, interpreterJS, program, globalName)
}
func (realPhone) BGMint(ctx context.Context, integrityTokenB64, contentBinding string) (string, error) {
	return phone.BGMint(ctx, integrityTokenB64, contentBinding)
}

// storage names the app's folders under its private data folder.
func storage(root string) (media, queue string) {
	return filepath.Join(root, "media"), filepath.Join(root, "queue.json")
}
