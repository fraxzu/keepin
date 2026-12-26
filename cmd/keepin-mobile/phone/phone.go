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

// Finished tells the user of a download that finished, or of what went wrong
// with one, when the app is not in front. Without the permission nothing
// shows.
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

// HasGallery reports whether Gallery works on this phone.
func HasGallery(ctx context.Context) (bool, error) {
	var has bool
	err := mygo.Native(id).Call(ctx, "hasGallery", nil, &has)
	return has, err
}

// Folder is one the user picked: how Android names it and how it reads.
type Folder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// PickFolder asks the user for a folder, which Keepin may write to from then
// on. It returns the zero Folder when the user goes back.
func PickFolder(ctx context.Context) (Folder, error) {
	var f Folder
	err := mygo.Native(id).Call(ctx, "folder", nil, &f)
	return f, err
}

// CopyTo copies the file at path into a folder of PickFolder's under name,
// or a name like it when that is taken.
func CopyTo(ctx context.Context, folder, path, name, mime string) error {
	return mygo.Native(id).Call(ctx, "copyTo", map[string]string{"folder": folder, "path": path, "name": name, "mime": mime}, nil)
}

// Picture is what Android read of a media file or an image.
type Picture struct {
	// Made tells that a picture was written.
	Made          bool
	Width, Height int
	Millis        int64
}

// Draw writes a JPEG of the file at from to the file at to, no longer than
// side: a frame of a video, the cover of a recording, or an image of a
// format Android reads. It also returns the media's size and length.
func Draw(ctx context.Context, from, to string, side int) (Picture, error) {
	var p Picture
	err := mygo.Native(id).Call(ctx, "picture", map[string]any{"from": from, "to": to, "side": side}, &p)
	return p, err
}

// Install hands the APK at path, a newer Keepin, to Android's installer,
// which asks the user. Android first wants the user to allow Keepin to
// install apps: Install returns false when they do not. Android may end the
// app when they do.
func Install(ctx context.Context, path string) (bool, error) {
	var allowed bool
	err := mygo.Native(id).Call(ctx, "install", map[string]string{"path": path}, &allowed)
	return allowed, err
}

// Decoders are those this phone has for the videos not every phone plays: AV1
// in hardware, H.265 in any way.
type Decoders struct {
	AV1  bool `json:"av1"`
	H265 bool `json:"h265"`
}

// ReadDecoders asks Android for them.
func ReadDecoders() (Decoders, error) {
	var d Decoders
	ctx, cancel := context.WithTimeout(context.Background(), answer)
	defer cancel()
	err := mygo.Native(id).Call(ctx, "decoders", nil, &d)
	return d, err
}

// Updates is what Android needs to tell of a new version while Keepin is
// closed: a daily job reads the version offered at URL and shows a
// notification. It verifies and downloads nothing.
type Updates struct {
	// On has the job run; without, it is canceled.
	On bool `json:"on"`
	// URL is the manifest's address.
	URL string `json:"url"`
	// Title, with %s for the version, and Text are the notification's;
	// Channel names its channel in Android's settings.
	Title   string `json:"title"`
	Text    string `json:"text"`
	Channel string `json:"channel"`
	// Told is the version Keepin told the user of itself, "" for none.
	Told string `json:"told"`
}

// FollowUpdates starts, changes or ends the job.
func FollowUpdates(u Updates) error { return call("updates", u) }

// BGSnapshot executes a BotGuard challenge in Android's cookie-less WebView
// and returns the botguardResponse string.
func BGSnapshot(ctx context.Context, interpreterJS, program, globalName string) (string, error) {
	var resp string
	err := mygo.Native(id).Call(ctx, "bgSnapshot", map[string]string{
		"interpreterJs": interpreterJS,
		"program":       program,
		"globalName":    globalName,
	}, &resp)
	return resp, err
}

// BGMint mints a BotGuard PO token bound to contentBinding using the WebView
// minter initialized by the preceding BGSnapshot call.
func BGMint(ctx context.Context, integrityTokenB64, contentBinding string) (string, error) {
	var tok string
	err := mygo.Native(id).Call(ctx, "bgMint", map[string]string{
		"integrityToken": integrityTokenB64,
		"contentBinding": contentBinding,
	}, &tok)
	return tok, err
}

// Texts are the words Android shows by itself, in the app's language.
type Texts struct {
	Hint  string `json:"hint"`
	Field string `json:"field"`
	Pause string `json:"pause"`
	// Working and Done name the channels of the notifications.
	Working string `json:"working"`
	Done    string `json:"done"`
	// Light and Dark color the link field in the two themes.
	Light FieldColors `json:"light"`
	Dark  FieldColors `json:"dark"`
	// Font is the file of the link field's typeface, "" for Android's own.
	Font string `json:"font"`
}

// FieldColors are the colors of the link field, as #rrggbb.
type FieldColors struct {
	Text string `json:"text"`
	Hint string `json:"hint"`
	Fill string `json:"fill"`
}

// SetTexts changes them.
func SetTexts(t Texts) error { return call("texts", t) }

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
// to pause. update hears of a tap on the notification of a new version. All
// callbacks run on the main thread. Call it once the app is ready.
func Listen(shared func(text string), pause func(), connection func(Connection), update func()) {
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
	p.On("update", func([]byte) { update() })
	go func() { _ = call("ready", nil) }()
}
