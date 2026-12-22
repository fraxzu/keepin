// Command keepin-mobile runs Keepin's native Go downloader on Android.
package main

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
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
		a := newApp(root, newEngine(), realPhone{})
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Keepin", Width: 392, Height: 820, Content: ui.View(a.view)})
		field, err := phone.NewLinkField(w, func(text string, submit bool) {
			if a.looking.Peek() {
				return
			}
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
		w.OnClosed(func() {
			if field != nil {
				a.field.Set(nil)
				field.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			a.close(ctx)
		})
		phone.Listen(a.share, a.pauseAll, a.connectionChanged)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// maxChunk is the most a stopped download can lose: only whole ranges count
// as saved. Phones lose their network often and may pay for the data, so
// theirs are smaller than the desktop's 10 MB.
const maxChunk = 2 << 20

func newEngine() nativeEngine {
	e := engine.New(hostfs.Local{})
	e.MaxChunk = maxChunk
	// These two are read here, and share the connections that a change of
	// network closes. The yt-dlp in the app reads the others, never YouTube:
	// that takes more than Python (PRD 6.1).
	tk, fb := tikwm.New(), facebook.New()
	tk.HTTP.Transport, fb.HTTP.Transport = e.YouTube.HTTP.Transport, e.YouTube.HTTP.Transport
	e.Readers = map[link.Platform]engine.Reader{link.TikTok: tk, link.Facebook: fb}
	if t, ok := newYtDlp(); ok {
		c := &ytdlp.Client{Runner: t, Tools: t, HTTP: e.HTTP}
		e.Readers[link.Instagram], e.Readers[link.X] = c, c
	}
	return nativeEngine{e}
}

// device is what the app asks of the phone; tests replace it.
type device interface {
	Show(phone.Work) error
	Idle() error
	Finished(title, text string) error
	AskNotifications(context.Context) error
	Gallery(ctx context.Context, path, name, mime string) (string, error)
	SaveCopy(path, name string) (string, error)
	Share(path string) error
	Play(path, mime string) error
	OpenExternal(url string) error
}

type realPhone struct{}

func (realPhone) Show(w phone.Work) error                    { return phone.Show(w) }
func (realPhone) Idle() error                                { return phone.Idle() }
func (realPhone) Finished(title, text string) error          { return phone.Finished(title, text) }
func (realPhone) AskNotifications(ctx context.Context) error { return phone.AskNotifications(ctx) }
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

// storage names the app's folders under its private data folder.
func storage(root string) (media, queue string) {
	return filepath.Join(root, "media"), filepath.Join(root, "queue.json")
}
