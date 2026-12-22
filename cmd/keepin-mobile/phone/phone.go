// Package phone is Keepin's Android side, written in Kotlin (android/) and
// built into the app by mygo build: the foreground service that keeps
// downloads running while Keepin is not in front, saving to the gallery,
// and links shared to Keepin by other apps. Elsewhere, as in tests on a
// desktop, it does nothing or reports errors.ErrUnsupported.
//
// Its functions wait for the phone: call them off the main goroutine.
package phone

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/egoist/mygo"
)

const id = "keepin"

// answer bounds the calls that never wait for the user.
const answer = 10 * time.Second

func call(method string, args any) error {
	ctx, cancel := context.WithTimeout(context.Background(), answer)
	defer cancel()
	return mygo.Native(id).Call(ctx, method, args, nil)
}

// Work is what the downloads' notification shows.
type Work struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	// Percent is the share done, -1 while unknown.
	Percent int `json:"percent"`
	// Pausable shows the button that pauses the downloads.
	Pausable bool `json:"pausable"`
}

// Show keeps the app running in the background, with w in its
// notification, until Idle.
func Show(w Work) error { return call("work", w) }

// Idle ends what Show began.
func Idle() error { return call("idle", nil) }

// Finished tells the user of a finished download, when the app is not in
// front.
func Finished(title, text string) error {
	return call("finished", map[string]string{"title": title, "text": text})
}

// AskNotifications asks the user for the permission to show notifications,
// which Android 13 and later want; once refused, the system no longer asks.
// Downloads run without it, their notification unseen.
func AskNotifications(ctx context.Context) error {
	return mygo.Native(id).Call(ctx, "notifications", nil, nil)
}

// Play opens the file at path in the user's player, which may read that
// file only.
func Play(path, mime string) error {
	return call("play", map[string]string{"path": path, "mime": mime})
}

// Gallery copies the file at path into the phone's shared media under name:
// videos into Movies/Keepin and audio into Music/Keepin, where galleries and
// players find them and where they stay when Keepin is removed. It returns
// the folder. Before Android 10 it reports errors.ErrUnsupported.
func Gallery(ctx context.Context, path, name, mime string) (string, error) {
	var folder string
	err := mygo.Native(id).Call(ctx, "gallery", map[string]string{"path": path, "name": name, "mime": mime}, &folder)
	var ne *mygo.NativeError
	if errors.As(err, &ne) && ne.Code == "Unsupported" {
		return "", errors.ErrUnsupported
	}
	return folder, err
}

// Connection describes Android's default route, without network identifiers.
type Connection struct {
	// Network numbers the default networks of this run: another number is
	// another network, even of the same kind.
	Network   int    `json:"network"`
	Transport string `json:"transport"`
	Validated bool   `json:"validated"`
	Portal    bool   `json:"portal"`
}

// Listen calls shared with the text other apps share to Keepin, one that
// opened it included, and pause when the user or Android asks the downloads
// to pause. All callbacks run on the main thread. Call it once the app is ready.
func Listen(shared func(text string), pause func(), connection func(Connection)) {
	p := mygo.Native(id)
	p.On("connection", func(data []byte) {
		var state Connection
		if json.Unmarshal(data, &state) == nil && state.Transport != "" {
			connection(state)
		}
	})
	p.On("shared", func(data []byte) {
		var e struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(data, &e) == nil && e.Text != "" {
			shared(e.Text)
		}
	})
	p.On("pause", func([]byte) { pause() })
	go func() { _ = call("ready", nil) }()
}
