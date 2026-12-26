package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/diag"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/history"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	pics "keepin.my.id/desktop/internal/pictures"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/releasenotes"
	"keepin.my.id/desktop/internal/settings"
	kui "keepin.my.id/desktop/internal/ui"
	"keepin.my.id/desktop/internal/update"
)

// nativeEngine offers only what Keepin saves by itself: Android has no
// FFmpeg, and MP3 where the build has its own converter. A job read again
// after a restart sees the same choices.
type nativeEngine struct {
	*engine.Engine
	tool  *ytdlpTool // nil in a build without yt-dlp
	guard *botGuard  // nil without yt-dlp or a phone
}

// NetworkChanged also drops the session BotGuard's tokens belong to. It does
// not wait for a token being made.
func (e nativeEngine) NetworkChanged() {
	e.Engine.NetworkChanged()
	e.guard.reset()
}

// YtDlpVersion is the version of the yt-dlp in the app, "" without one. The
// first call after an update unpacks it, which takes a moment.
func (e nativeEngine) YtDlpVersion() string { return e.tool.version() }

func (e nativeEngine) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	r, err := e.Engine.Lookup(ctx, text)
	if err != nil {
		return nil, err
	}
	if r.Options = available(r.Options, e.SavesMP3()); len(r.Options) == 0 {
		return nil, apperr.New(apperr.NoFormat, "no native formats")
	}
	return r, nil
}

// Reads reports whether links of p can be read on this phone.
func (e nativeEngine) Reads(p link.Platform) bool {
	return p == link.YouTube || e.Readers[p] != nil
}

// SavesMP3 reports whether this build converts to MP3.
func (e nativeEngine) SavesMP3() bool { return e.MP3 != nil }

func available(opts []planner.Option, mp3 bool) []planner.Option {
	var out []planner.Option
	for _, opt := range opts {
		if opt.Container == planner.MP3 && mp3 {
			opt.Tool = "" // converted here, without FFmpeg
		}
		if opt.Tool == "" && len(opt.Streams) > 0 {
			out = append(out, opt)
		}
	}
	return out
}

// The pages of the navigation, in its order.
const (
	pageDownload = iota
	pageQueue
	pageHistory
	pageSettings
)

type app struct {
	dir, root string
	version   string
	engine    jobs.Engine
	queue     *jobs.Manager
	phone     device
	service   *service
	history   *history.Store
	settings  *settings.Store
	pictures  *pictures
	diag      *diag.Log
	updates   *updates
	fresh     bool                   // a new installation
	news      []releasenotes.Release // to show once the user has nothing else to look at
	seen      func()                 // notes that what opened by itself was seen, as it is closed
	// fontAt is the file fontFile last wrote, of the font fontOf.
	fontOf, fontAt string

	// back leads to what went wrong while Keepin was out of sight. A file
	// keeps it for the next start too: Android may end the process before the
	// user comes back. linked tells that a link brought Keepin back.
	backMu sync.Mutex
	back   wayBack
	linked bool

	// page is the one shown; prefs are the settings as last saved.
	page  *ui.Signal[int]
	prefs *ui.Signal[settings.Settings]
	sheet sheet
	// player plays a saved file inside Keepin.
	player player
	ctx    *ui.Context
	// toTop scrolls the first page to its field.
	toTop func()

	// status is what the last search says under the field, wrong whether it
	// tells of a failure.
	input, status *ui.Signal[string]
	wrong         *ui.Signal[bool]
	field         *ui.Signal[*phone.LinkField]
	looking       *ui.Signal[bool]
	connection    *ui.Signal[phone.Connection]
	noGallery     *ui.Signal[bool] // Android 8 and 9
	diagnostic    *ui.Signal[string]
	details       *ui.Signal[bool] // the diagnostic is unfolded
	refused       *ui.Signal[string]
	lookup        *ui.Signal[*engine.Lookup]
	selected      *ui.Signal[int]
	thumb         *ui.Signal[*ui.Bitmap]
	thumbErr      *ui.Signal[bool]
	thumbTint     *ui.Signal[string] // the colors it asks for, "" without it
	jobs          *ui.Signal[[]jobs.Job]
	// listed is the history, files what Keepin's folder holds.
	listed, files *ui.Signal[[]row]
	// day is the date by now the lists were last made at.
	day    *ui.Signal[string]
	now    func() time.Time
	ended  map[int]bool // the finished jobs the user was told of
	states map[int]jobs.State

	// cancel ends the lookup under way, whose number is turn: an answer of
	// an earlier one is not shown.
	cancel       context.CancelFunc
	turn         int
	pending      string // the key of the link being looked up
	checkedInput string
	recent       lookupCache
	shot         *shot // the picture of the result shown
	// Only an explicit check can retry the last verification. Android can
	// deliver the same shared link again when returning from YouTube.
	verification string // its key

	// post runs fn on the window's thread, once there is one.
	postMu sync.Mutex
	post   func(func())
}

func newApp(root string, eng jobs.Engine, ph device) *app {
	media, queueFile := storage(root)
	a := &app{
		dir: media, root: root, engine: eng, phone: ph, ended: map[int]bool{}, states: map[int]jobs.State{},
		page: ui.NewSignal(pageDownload), sheet: newSheet(), player: newPlayer(),
		prefs: ui.NewSignalFunc(settings.Defaults(), nil),
		input: ui.NewSignal(""), status: ui.NewSignal(""), wrong: ui.NewSignal(false),
		field:      ui.NewSignal[*phone.LinkField](nil),
		looking:    ui.NewSignal(false),
		diagnostic: ui.NewSignal(""), details: ui.NewSignal(false),
		connection: ui.NewSignal(phone.Connection{}), refused: ui.NewSignal(""), noGallery: ui.NewSignal(false),
		lookup: ui.NewSignal[*engine.Lookup](nil), selected: ui.NewSignal(0),
		thumb: ui.NewSignal[*ui.Bitmap](nil), thumbErr: ui.NewSignal(false), thumbTint: ui.NewSignal(""),
		jobs:   ui.NewSignalFunc[[]jobs.Job](nil, nil),
		listed: ui.NewSignalFunc[[]row](nil, nil), files: ui.NewSignalFunc[[]row](nil, nil),
		day: ui.NewSignal(""), now: time.Now,
	}
	a.loadSettings()
	a.updates = newUpdates(update.New(update.Config{Product: update.Android}))
	a.loadHistory()
	a.loadBack()
	a.service = newService(ph, a.tellMissed)
	a.queue = jobs.New(eng, a.prefs.Peek().MaxActive)
	a.queue.OnDone = a.finished
	store := jobs.NewFileStore(queueFile, hostfs.Replace)
	saved, err := store.Load()
	if err == nil {
		sweep(media, saved)
	} else {
		a.fail(tr("Antrean sebelumnya tidak bisa dibaca.", "The earlier queue could not be read."))
	}
	a.queue.Store = store
	a.queue.Restore(saved)
	for _, j := range a.queue.Snapshot() {
		a.states[j.ID] = j.State // how they ended is no news
	}
	a.jobs.Set(a.queue.Snapshot())
	a.queue.OnChange(a.changed)
	a.importFiles()
	a.refresh()
	a.settle(a.queue.Snapshot())
	keep := map[string]bool{}
	for _, r := range saved.Jobs {
		keep[r.Key] = true
	}
	for _, rows := range [][]row{a.listed.Peek(), a.files.Peek()} {
		for _, r := range rows {
			keep[r.Key] = true
		}
	}
	if err == nil {
		a.pictures.prune(keep)
	}
	return a
}

var workDir = regexp.MustCompile(`^\.keepin-([0-9a-f]{1,32})$`)

// sweep removes what a process Android ended left in Keepin's private
// folder and no saved job goes on with: job folders, and names reserved
// for a result that never came.
func sweep(dir string, saved jobs.Saved) {
	keep := map[string]bool{}
	for _, r := range saved.Jobs {
		keep[r.Key] = true
		if r.Resume != nil && r.Resume.Final != "" {
			keep[filepath.Base(r.Resume.Final)] = true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if m := workDir.FindStringSubmatch(e.Name()); m != nil && e.IsDir() && !keep[m[1]] {
			engine.Discard(dir, m[1])
			continue
		}
		if e.Type().IsRegular() && !keep[e.Name()] {
			if f, err := e.Info(); err == nil && f.Size() == 0 {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

func (a *app) setPost(post func(func())) {
	a.postMu.Lock()
	a.post = post
	a.postMu.Unlock()
}

func (a *app) onUI(fn func()) {
	a.postMu.Lock()
	post := a.post
	a.postMu.Unlock()
	if post != nil {
		post(fn)
	}
}

// changed takes in the queue's state, from any goroutine. The service
// hears of it even while the window draws nothing, in the background.
func (a *app) changed(js []jobs.Job) {
	a.service.follow(js)
	a.onUI(func() {
		a.jobs.Set(js)
		a.pictures.tints.Keep(js)
		a.settle(js)
	})
}

// settle tells of the jobs that ended. A finished one stays in the queue
// until the user takes it off or Keepin closes.
func (a *app) settle(js []jobs.Job) {
	for _, j := range js {
		if was := a.states[j.ID]; was != j.State {
			a.states[j.ID] = j.State
			if j.State == jobs.Failed || j.State == jobs.NeedsAction || j.State == jobs.WaitingNetwork {
				a.record(j.Err, j.Platform, string(was))
			}
			// Only the queue shows a download that stopped for good. Out of
			// sight, the service tells of it.
			if stopped(j) && a.page.Peek() != pageQueue && !a.service.outOfSight() {
				a.toast(missedLine([]jobs.Job{j}), tr("Lihat", "Show"), func() { a.page.Set(pageQueue) })
			}
		}
		switch j.State {
		case jobs.Done:
			if a.ended[j.ID] {
				continue
			}
			a.ended[j.ID] = true
			a.refresh()
			a.toast(trf("Unduhan selesai: %s", "Downloaded: %s", j.Title), tr("Lihat", "Show"), func() { a.page.Set(pageHistory) })
		case jobs.Canceled:
			a.pictures.remove(j.Key)
			a.toast(tr("Unduhan dibatalkan.", "Download canceled."), "", nil)
			a.queue.Remove(j.ID)
		}
	}
}

// returned is called as Keepin comes back to the front, maybe days later in
// a process that lived on.
func (a *app) returned() {
	a.newDay()
	if !a.goBack(a.service.sight(true)) {
		a.welcome()
	}
	a.autoCheck()
}

// goBack shows what went wrong while Keepin was out of sight, with the jobs
// and copies no notification told of, and reports whether anything did.
func (a *app) goBack(missed []jobs.Job, copies []copyFailure) bool {
	b := a.takeBack()
	history := b.Said != "" // a notification told of it
	if len(missed) > 0 {
		b.Failed = missedLine(missed)
	}
	if len(copies) > 0 {
		_, b.Said = copiesText(copies)
	}
	a.showBack(b, history)
	return b != (wayBack{})
}

// left is called as Keepin goes out of sight.
func (a *app) left() {
	a.linked = false
	if p := a.player.now.Peek(); p != nil {
		p.Pause()
	}
	a.service.sight(false)
}

// wayBack is what coming back to Keepin shows: the downloads that Failed, in
// the queue, and what is Said of the copies, which no page shows.
type wayBack struct {
	Failed string `json:"failed"`
	Said   string `json:"said"`
}

func (a *app) backFile() string { return filepath.Join(a.root, "missed.json") }

func (a *app) loadBack() {
	data, err := os.ReadFile(a.backFile())
	if err != nil {
		return
	}
	var b wayBack
	if json.Unmarshal(data, &b) != nil {
		_ = os.Remove(a.backFile())
		return
	}
	a.back = b
}

// takeBack is the way back, once.
func (a *app) takeBack() wayBack {
	a.backMu.Lock()
	defer a.backMu.Unlock()
	b := a.back
	if b != (wayBack{}) {
		a.back = wayBack{}
		_ = os.Remove(a.backFile())
	}
	return b
}

// showBack leads to the queue for downloads that failed, or else to the history
// if told so. A link shared to Keepin stays in sight, and the queue is offered.
func (a *app) showBack(b wayBack, history bool) {
	queue := func() { a.page.Set(pageQueue) }
	switch {
	case b.Failed != "" && a.linked:
		if a.ctx != nil { // beside what is Said
			a.ctx.AddToast(ui.Toast{ID: toastID + "-queue", Title: b.Failed, Action: tr("Lihat", "Show"), OnAction: queue})
		}
	case b.Failed != "":
		a.interrupt()
		queue()
	case history && !a.linked:
		a.interrupt()
		a.page.Set(pageHistory)
	}
	if b.Said != "" {
		a.toast(b.Said, "", nil)
	}
}

// notice tells of what went wrong in a notification, which the phone shows
// only while Keepin is not in front and may notify, and has coming back show
// it.
func (a *app) notice(title, text string, b wayBack) {
	a.backMu.Lock()
	hidden := a.service.outOfSight()
	if hidden {
		if b.Failed == "" {
			b.Failed = a.back.Failed
		}
		if b.Said == "" {
			b.Said = a.back.Said
		}
		a.back = b
		if data, err := json.Marshal(b); err == nil {
			_ = os.WriteFile(a.backFile(), data, 0o600)
		}
	}
	a.backMu.Unlock()
	if !hidden { // back in this very moment
		a.onUI(func() { a.showBack(b, false) })
	}
	_ = a.phone.Finished(title, text)
}

// copiesText words the copies that failed: the video's own message for one,
// their number for several.
func copiesText(failed []copyFailure) (title, said string) {
	if len(failed) == 1 {
		return failed[0].title, failed[0].said
	}
	return "Keepin", trf("%d file gagal disalin. Semuanya tetap ada di Keepin.", "%d files could not be copied. They are still in Keepin.", len(failed))
}

// missedText words the downloads that ended without a file: the video's title
// for one, their number for several.
func missedText(js []jobs.Job) (title, text string) {
	var failed, ask int
	for _, j := range js {
		if j.State == jobs.Failed {
			failed++
		} else {
			ask++
		}
	}
	title, text = "notify.failed", js[0].Title
	switch {
	case len(js) > 1:
		var parts []string
		if failed > 0 {
			parts = append(parts, i18n.F(lang(), "notify.failed.count", failed))
		}
		if ask > 0 {
			parts = append(parts, i18n.F(lang(), "queue.attention", ask))
		}
		title, text = "notify.queue", strings.Join(parts, " · ")
	case ask > 0:
		title = "notify.ask"
	}
	return i18n.T(lang(), title), text
}

func missedLine(js []jobs.Job) string {
	title, text := missedText(js)
	return title + ": " + text
}

// tellMissed tells of the downloads that ended without a file, as many as
// they are in one notification, and so of the copies that failed.
func (a *app) tellMissed(js []jobs.Job, copies []copyFailure) {
	if len(copies) > 0 {
		title, said := copiesText(copies)
		a.notice(title, said, wayBack{Said: said})
	}
	if len(js) > 0 {
		title, text := missedText(js)
		a.notice(title, text, wayBack{Failed: missedLine(js)})
	}
}

func (a *app) newDay() { a.day.Set(a.now().Format(time.DateOnly)) }

// today is now, for the lists that name days: they are made anew on another.
func (a *app) today() time.Time {
	a.day.Get()
	return a.now()
}

const toastID = "keepin"

// toast says msg over any page for a moment, with an action if named.
func (a *app) toast(msg, action string, do func()) {
	if a.ctx != nil {
		a.ctx.AddToast(ui.Toast{ID: toastID, Title: msg, Action: action, OnAction: do})
	}
}

// say and fail put a message under the field.
func (a *app) say(msg string) {
	a.wrong.Set(false)
	a.status.Set(msg)
}

func (a *app) fail(msg string) {
	a.status.Set(msg)
	a.wrong.Set(msg != "")
}

func (a *app) close(ctx context.Context) {
	a.stopLookup()
	_ = a.queue.Shutdown(ctx)
	_ = a.updates.Shutdown(ctx)
	a.service.close()
}

func (a *app) stopLookup() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.turn++
	a.pending = ""
	if a.looking.Peek() {
		a.looking.Set(false)
		a.syncField()
	}
}

func (a *app) syncField() {
	if field := a.field.Peek(); field != nil {
		field.Update(a.input.Peek(), a.looking.Peek(), false)
	}
}

// clear empties the field and all that came of its link: a search under
// way, whose answer is then not shown, the preview, the choices and the
// messages. The queue and the history are not touched.
func (a *app) clear() {
	a.stopLookup()
	a.checkedInput = ""
	a.input.Set("")
	a.lookup.Set(nil)
	a.selected.Set(0)
	a.dropPicture()
	a.diagnostic.Set("")
	a.details.Set(false)
	a.refused.Set("")
	a.say("")
	if field := a.field.Peek(); field != nil {
		field.Update("", false, true)
	}
}

func (a *app) replaceInput(text string) {
	a.input.Set(text)
	a.syncField()
}

// platforms are those shown as supported: the web app's first, in its order.
var platforms = []link.Platform{link.TikTok, link.Instagram, link.X, link.Facebook, link.YouTube,
	link.Threads, link.Pinterest, link.Douyin, link.Bilibili, link.Bstation, link.Shopee, link.RedNote}

func (a *app) reads(p link.Platform) bool {
	e, ok := a.engine.(interface{ Reads(link.Platform) bool })
	return !ok || e.Reads(p)
}

// keyOf names what a link leads to. A YouTube ID joins the forms one video's
// link takes; a short link of another platform has no ID to go by.
func keyOf(l link.Link) string {
	if l.Platform == link.YouTube {
		return l.ID
	}
	return l.URL
}

// paste searches at once, as the web app does. A link already looked up, or
// refused, waits for the button.
func (a *app) paste(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		a.fail(tr("Papan klip kosong.", "The clipboard is empty."))
		return
	}
	if text == a.input.Peek() {
		return
	}
	if l, err := link.ParseText(text); err == nil && a.reads(l.Platform) {
		a.share(text)
		return
	}
	a.replaceInput(text)
	a.say("")
}

// share checks a shared link once. A previous verification needs a manual retry.
func (a *app) share(text string) {
	// The link shows where it is looked up, whatever was open or missed.
	a.linked = true
	a.interrupt()
	a.page.Set(pageDownload)
	if a.toTop != nil {
		a.toTop()
	}
	if l, err := link.ParseText(text); err == nil {
		if keyOf(l) == a.pending {
			return
		}
		if keyOf(l) == a.verification {
			if a.refused.Peek() == l.URL && a.input.Peek() == a.checkedInput {
				return
			}
			a.stopLookup()
			a.checkedInput = l.URL
			a.replaceInput(l.URL)
			a.lookup.Set(nil)
			a.diagnostic.Set("")
			a.refused.Set(l.URL)
			a.fail(tr("YouTube meminta verifikasi pada cek terakhir. Tekan Cari untuk mencoba lagi.",
				"YouTube asked for a verification last time. Press Search to try again."))
			return
		}
		text = l.URL
	}
	a.stopLookup()
	a.replaceInput(strings.TrimSpace(text))
	a.check()
}

// pauseAll pauses what transfers or waits its turn, saved bytes kept.
func (a *app) pauseAll() {
	// The last first, so that no job waiting its turn takes the place of the
	// one that stops.
	js := a.queue.Snapshot()
	for i := len(js) - 1; i >= 0; i-- {
		if st := js[i].State; st.Busy() || st == jobs.Waiting || st == jobs.WaitingNetwork {
			a.queue.Pause(js[i].ID)
		}
	}
}

func message(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled) || apperr.CodeOf(err) == apperr.Canceled:
		return tr("Dibatalkan.", "Canceled.")
	case apperr.Is(err, apperr.SourceRefused):
		return refusalMessage("", apperr.RefusalOf(err))
	default:
		return codeMessage(apperr.CodeOf(err))
	}
}

// refusalMessage tells why the source, named when known, refused.
func refusalMessage(source string, why apperr.Refusal) string {
	if source == "" {
		source = tr("Sumber", "The source")
	}
	switch why {
	case apperr.VerifyHuman:
		return tr("YouTube meminta verifikasi bahwa kamu bukan bot, jadi Keepin berhenti di sini. Coba lagi nanti, atau tonton videonya di YouTube. Login di YouTube tidak memengaruhi Keepin.",
			"YouTube asks to verify that you are not a bot, so Keepin stops here. Try again later, or watch the video on YouTube. Signing in to YouTube changes nothing for Keepin.")
	case apperr.Unauthorized:
		return trf("%s meminta autentikasi (HTTP 401).", "%s asks for authentication (HTTP 401).", source)
	case apperr.Forbidden:
		return trf("%s menolak akses (HTTP 403).", "%s refused access (HTTP 403).", source)
	default:
		return trf("%s menolak akses ke media ini.", "%s refused access to this media.", source)
	}
}

func codeMessage(code apperr.Code) string {
	switch code {
	case apperr.InvalidLink:
		return tr("Tautan tidak valid.", "The link is not valid.")
	case apperr.Unsupported:
		return tr("Tautan ini belum didukung. Keepin membuka satu video per tautan, bukan daftar putar atau siaran langsung.",
			"This link is not supported yet. Keepin opens one video per link, not playlists or live streams.")
	case apperr.ToolRequired:
		return tr("Video ini perlu komponen tambahan yang belum tersedia di Android.", "This video needs a component that Android does not have yet.")
	case apperr.DiskFull:
		return tr("Ruang kosong di HP tidak cukup. Kosongkan sebagian, lalu coba lagi.", "The phone has too little free space. Free some, then try again.")
	}
	return i18n.Error(lang(), code)
}

// Only the last successful check is reusable. The result includes temporary
// media URLs, so it stays in memory and never supplies a queue retry.
type lookupCache struct {
	key    string
	until  time.Time
	result *engine.Lookup
}

// maxReuse is how long a check answers for the same video. A new upload
// gains formats, so it ends well before the URLs do.
const maxReuse = time.Hour

// remember keeps a result while its URLs are served, so that saving the
// same video in a second format asks YouTube nothing more. The wall clock
// counts a phone's sleep.
func remember(key string, r *engine.Lookup) lookupCache {
	now := time.Now().Round(0)
	until := now.Add(2 * time.Minute)
	if r.Media != nil {
		if e := r.Media.Expires.Round(0).Add(-10 * time.Minute); e.After(until) {
			until = e
		}
	}
	if last := now.Add(maxReuse); until.After(last) {
		until = last
	}
	return lookupCache{key, until, r}
}

func (c lookupCache) holds(key string) bool {
	return c.result != nil && c.key == key && time.Now().Round(0).Before(c.until)
}

// connectionChanged follows the phone's default network. A result stays:
// the engine renews a URL another network's address is refused, once, and
// only when it is. A refused check is never repeated here.
func (a *app) connectionChanged(state phone.Connection) {
	before := a.connection.Peek()
	a.connection.Set(state)
	if state.Transport == "offline" {
		a.diagnostic.Set("")
		if a.looking.Peek() {
			a.stopLookup()
			a.fail(tr("Koneksi terputus. Cari lagi setelah tersambung.", "The connection dropped. Search again once connected."))
		}
		return
	}
	if before.Transport == "" {
		return
	}
	if before.Transport == "offline" {
		a.autoCheck()
	}
	// Android also reports a network it only checked again.
	moved := before.Network != state.Network || before.Transport != state.Transport
	if moved {
		a.diagnostic.Set("")
		if e, ok := a.engine.(interface{ NetworkChanged() }); ok {
			e.NetworkChanged()
		}
	}
	if state.Validated && (moved || !before.Validated) {
		a.queue.NetworkBack()
	}
}

func (a *app) inputChanged() {
	if a.input.Get() == a.checkedInput {
		return
	}
	if a.looking.Peek() {
		a.stopLookup()
	}
	a.lookup.Set(nil)
	a.dropPicture()
	a.diagnostic.Set("")
	a.refused.Set("")
	if a.checkedInput != "" {
		a.say("")
		a.checkedInput = ""
	}
}

func (a *app) check() {
	if a.looking.Peek() {
		return
	}
	a.checkedInput = a.input.Peek()
	a.diagnostic.Set("")
	a.refused.Set("")
	l, err := link.ParseText(a.checkedInput)
	if err == nil && a.recent.holds(keyOf(l)) {
		if a.lookup.Peek() == nil {
			a.show(a.recent.result)
		}
		a.say(tr("Menggunakan hasil sebelumnya.", "Using the earlier result."))
		return
	}
	a.lookup.Set(nil)
	if err != nil {
		if strings.TrimSpace(a.checkedInput) == "" {
			a.fail(tr("Tempel tautan videonya dulu.", "Paste the video's link first."))
			return
		}
		a.fail(message(err))
		return
	}
	if !a.reads(l.Platform) {
		a.fail(trf("%s belum didukung di versi Android ini.", "%s is not supported by this Android version yet.", l.Platform.Name()))
		return
	}
	if a.connection.Peek().Transport == "offline" {
		a.fail(tr("Hubungkan HP ke internet, lalu cari lagi.", "Connect the phone to the internet, then search again."))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopLookup()
	a.pending = keyOf(l)
	a.cancel = cancel
	turn := a.turn
	a.looking.Set(true)
	a.syncField()
	a.say("")
	go func() {
		defer cancel()
		ctx, d := youtube.WithDiagnostics(ctx)
		result, err := a.engine.Lookup(ctx, l.URL)
		detail := d.String()
		a.onUI(func() {
			if a.turn != turn {
				return
			}
			a.stopLookup()
			a.diagnostic.Set(detail)
			a.details.Set(err != nil)
			a.fail(message(err))
			if err != nil {
				a.record(apperr.CodeOf(err), string(l.Platform), "looking")
			}
			if apperr.RefusalOf(err) == apperr.VerifyHuman {
				a.verification = keyOf(l)
			} else if err == nil && a.verification == keyOf(l) {
				a.verification = ""
			}
			if apperr.Is(err, apperr.SourceRefused) {
				a.fail(refusalMessage(l.Platform.Name(), apperr.RefusalOf(err)))
				a.refused.Set(l.URL)
			}
			if err == nil {
				a.recent = remember(keyOf(l), result)
				a.show(result)
			}
		})
	}()
}

func (a *app) show(r *engine.Lookup) {
	a.selected.Set(firstChoice(r.Options, planner.Preference(a.prefs.Peek().Quality)))
	a.loadThumb(r.Media)
	a.lookup.Set(r)
}

// shot is the picture of one result: small is its JPEG for the lists, there
// once done is closed.
type shot struct {
	media *platform.Media
	done  chan struct{}
	small []byte
}

func (a *app) dropPicture() {
	a.shot = nil
	a.thumb.Set(nil)
	a.thumbErr.Set(false)
	a.thumbTint.Set("")
}

// loadThumb fetches the video's picture. It comes from the platform's
// image server, and a failure never holds the formats back. The
// same result shown again keeps its picture; one that failed is asked for
// again.
func (a *app) loadThumb(m *platform.Media) {
	e, ok := a.engine.(interface {
		Picture(ctx context.Context, m *platform.Media, accept func([]byte) error) ([]byte, error)
	})
	if a.shot != nil && a.shot.media == m && !a.thumbErr.Peek() {
		return
	}
	a.dropPicture()
	a.thumbErr.Set(!ok)
	if !ok {
		return
	}
	now := &shot{media: m, done: make(chan struct{})}
	a.shot = now
	go func() {
		defer close(now.done)
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var img image.Image
		_, err := e.Picture(ctx, m, func(b []byte) (err error) {
			img, err = a.pictures.decode(ctx, b)
			return err
		})
		var bm *ui.Bitmap
		tint := ""
		if err == nil {
			img = pics.Fit(img, previewSide)
			tint = kui.TintOf(img)
			bm = ui.NewBitmap(img)
			now.small = pics.Encode(pics.Fit(img, keptSide))
		} else {
			log.Printf("keepin: picture of a %s post: %v", m.Platform, err)
		}
		a.onUI(func() {
			if a.shot != now {
				return
			}
			a.thumbErr.Set(err != nil)
			a.thumb.Set(bm)
			a.thumbTint.Set(tint)
		})
	}()
}

// firstChoice is the format chosen until the user picks one: the settings'
// own, or else the best up to 1080p, which phones play and have room for,
// or else the best of all.
func firstChoice(opts []planner.Option, want planner.Preference) int {
	for _, p := range []planner.Preference{want, planner.Up1080, planner.Auto} {
		if best, err := planner.Choose(opts, p); err == nil {
			for i, o := range opts {
				if o.ID == best.ID {
					return i
				}
			}
		}
	}
	return 0
}

func (a *app) cancelLookup() {
	a.stopLookup()
	a.say(tr("Pencarian dibatalkan.", "Search canceled."))
}

func (a *app) download() {
	r, i := a.lookup.Peek(), a.selected.Peek()
	if r == nil || i < 0 || i >= len(r.Options) {
		return
	}
	opt := r.Options[i]
	j, err := a.queue.AddChosen(r.Media, opt, a.dir)
	switch {
	case errors.Is(err, jobs.ErrDuplicate):
		a.fail(tr("Unduhan ini sudah ada di antrean.", "This download is already in the queue."))
		return
	case err != nil:
		a.fail(message(err))
		return
	}
	if shot := a.shot; shot != nil && shot.media == r.Media {
		a.pictures.tints.Give(j.Key, a.thumbTint.Peek())
		go func() {
			<-shot.done
			a.pictures.put(j.Key, shot.small)
		}()
	}
	if opt.NoAudio {
		// The button said so: Unduh tanpa suara.
		_ = a.queue.AllowNoAudio(j.ID)
	}
	a.lookup.Set(nil)
	a.diagnostic.Set("")
	a.checkedInput = ""
	a.replaceInput("")
	a.say("")
	a.toast(tr("Ditambahkan ke antrean.", "Added to the queue."), tr("Lihat", "Show"), func() { a.page.Set(pageQueue) })
	go func() { _ = a.phone.AskNotifications(context.Background()) }()
}

// jobText describes the job and any recovery action.
func jobText(j jobs.Job) string {
	switch j.State {
	case jobs.Waiting:
		return tr("Menunggu giliran", "Waiting its turn")
	case jobs.Looking:
		return tr("Mencari video…", "Finding the video…")
	case jobs.Downloading:
		return progressText(j)
	case jobs.Converting:
		return tr("Mengonversi ke MP3", "Converting to MP3") + " " + percent(j)
	case jobs.Muxing:
		return tr("Menggabungkan video dan audio…", "Joining video and audio…")
	case jobs.Verifying:
		return tr("Memeriksa file…", "Checking the file…")
	case jobs.Finalizing:
		return tr("Menyimpan file…", "Saving the file…")
	case jobs.Paused:
		s := tr("Dijeda", "Paused")
		if j.Interrupted {
			s = tr("Terhenti saat Keepin ditutup", "Stopped when Keepin closed")
		}
		if j.Done > 0 {
			s += " · " + trf("%s tersimpan", "%s saved", size(j.Done))
		}
		return s
	case jobs.WaitingNetwork:
		return tr("Koneksi terputus. Dilanjutkan otomatis saat tersambung.", "The connection dropped. It goes on by itself once connected.")
	case jobs.Done:
		return size(j.Size)
	case jobs.Failed:
		if j.Err == apperr.SourceRefused {
			s := refusalMessage(link.Platform(j.Platform).Name(), j.Refusal)
			if j.Done > 0 {
				return s + "\n" + trf("Titik lanjut tercatat di %s. Saat dicoba lagi, Keepin akan memeriksa apakah unduhan bisa dilanjutkan.",
					"The download can go on from %s. When tried again, Keepin checks whether it still can.", size(j.Done))
			}
			return s + "\n" + tr("Tidak ada titik lanjut. Jika dicoba lagi, unduhan akan dimulai dari awal.", "Nothing was kept: trying again starts from the beginning.")
		}
	case jobs.NeedsAction:
		if j.Silent {
			return tr("Video ini tidak memiliki suara.", "This video has no sound.")
		}
		if j.Duplicate {
			return tr("Tautan ini sudah ada di antrean.", "This link is already in the queue.")
		}
	}
	if j.Err != "" {
		return codeMessage(j.Err)
	}
	return ""
}

func progressText(j jobs.Job) string {
	s := tr("Mengunduh", "Downloading") + " · " + size(j.Done)
	if j.Total > 0 {
		s = fmt.Sprintf("%s %d%% · %s / %s", tr("Mengunduh", "Downloading"), int(100*j.Fraction()), size(j.Done), size(j.Total))
	}
	if j.Speed > 0 {
		s += " · " + i18n.Speed(lang(), j.Speed)
	}
	if j.ETA > 0 {
		s += " · " + i18n.F(lang(), "state.remaining", i18n.Clock(j.ETA))
	}
	return s
}

// mimeOf is the type of a file Keepin saves, by its extension.
func mimeOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4":
		return "video/mp4"
	case ".m4a":
		return "audio/mp4"
	case ".mp3":
		return "audio/mpeg"
	case ".webm":
		return "audio/webm" // Keepin saves WebM for audio only
	}
	return "application/octet-stream"
}

// service keeps the phone's notification in step with the queue. The
// phone's calls wait, so one goroutine makes them, for the last state only.
type service struct {
	phone device
	wake  chan struct{}
	done  chan struct{}
	once  sync.Once

	mu   sync.Mutex
	want *phone.Work
	// copies are the files being copied out of Keepin's folder.
	copies int
	// hidden tells that Keepin is not in front, stuck are the jobs that ended
	// without a file, and missed those that did meanwhile. tellMissed
	// hears of these once the queue rests: twenty that fail are one
	// notification. So are the missedCopies, once the last copy ended.
	hidden       bool
	stuck        map[int]bool
	missed       []jobs.Job
	missedCopies []copyFailure
	tellMissed   func([]jobs.Job, []copyFailure)
}

// copyFailure is a finished file that could not be copied out of Keepin's
// folder, and what is said of it.
type copyFailure struct {
	job         int
	title, said string
}

// serviceEvery keeps under Android's limit of notification updates.
const serviceEvery = time.Second

func newService(d device, tellMissed func([]jobs.Job, []copyFailure)) *service {
	s := &service{phone: d, tellMissed: tellMissed, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go s.run()
	return s
}

// stopped reports a job that ended without a file, or waits for the user.
func stopped(j jobs.Job) bool {
	return j.State == jobs.Failed || j.State == jobs.NeedsAction || j.State == jobs.WaitingTool
}

func (s *service) follow(js []jobs.Job) {
	w, stuck := workOf(js), map[int]bool{}
	s.mu.Lock()
	for _, j := range js {
		if !stopped(j) {
			continue
		}
		stuck[j.ID] = true
		if s.hidden && !s.stuck[j.ID] {
			s.missed = append(s.missed, j)
		}
	}
	s.want, s.stuck = w, stuck
	s.mu.Unlock()
	s.tell()
}

// sight tells whether Keepin is in front, where the user sees what fails. It
// returns the jobs and copies that failed and nobody was told of yet.
func (s *service) sight(front bool) (missed []jobs.Job, copies []copyFailure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hidden = !front
	if front {
		missed, copies = s.missed, s.missedCopies
		s.missed, s.missedCopies = nil, nil
	}
	return missed, copies
}

func (s *service) outOfSight() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hidden
}

// copyFailed notes a copy that failed, before copying(-1). Both copies of a
// file are one failure.
func (s *service) copyFailed(f copyFailure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hidden {
		return
	}
	for i := range s.missedCopies {
		if was := &s.missedCopies[i]; was.job == f.job {
			was.said += " " + f.said
			return
		}
	}
	s.missedCopies = append(s.missedCopies, f)
}

func (s *service) tell() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// copying keeps the app running for one copy more, or less.
func (s *service) copying(n int) {
	s.mu.Lock()
	s.copies += n
	s.mu.Unlock()
	s.tell()
}

func (s *service) close() { s.once.Do(func() { close(s.done) }) }

func (s *service) run() {
	var shown *phone.Work
	for {
		select {
		case <-s.done:
			if shown != nil {
				_ = s.phone.Idle()
			}
			return
		case <-s.wake:
		}
		s.mu.Lock()
		w := s.want
		var missed []jobs.Job
		var copies []copyFailure
		if w == nil {
			missed, s.missed = s.missed, nil
			if s.copies == 0 {
				copies, s.missedCopies = s.missedCopies, nil
			}
		}
		if w == nil && s.copies > 0 {
			w = &phone.Work{Title: "Keepin", Text: tr("Menyalin file yang selesai…", "Copying the finished file…"), Percent: -1}
		}
		s.mu.Unlock()
		if len(missed) > 0 || len(copies) > 0 {
			// Before Idle, after which Android may stop the process.
			s.tellMissed(missed, copies)
		}
		switch {
		case w == nil && shown == nil, w != nil && shown != nil && *w == *shown:
			continue
		case w == nil:
			_ = s.phone.Idle()
		default:
			_ = s.phone.Show(*w)
		}
		shown = w
		select {
		case <-s.done:
		case <-time.After(serviceEvery):
		}
	}
}

// workOf is what the notification says of the queue, nil when nothing runs:
// the job that runs, or else the one next to run. A job waiting for the
// network keeps the service, which Android would not let start again from
// the background.
func workOf(js []jobs.Job) *phone.Work {
	var cur *jobs.Job
	n := 0
	for i := range js {
		j := &js[i]
		if !j.State.Busy() && j.State != jobs.Waiting && j.State != jobs.WaitingNetwork {
			continue
		}
		n++
		if cur == nil || j.State.Busy() && !cur.State.Busy() {
			cur = j
		}
	}
	if cur == nil {
		return nil
	}
	w := &phone.Work{Title: cur.Title, Text: jobText(*cur), Percent: -1, Pausable: true}
	if f := share(*cur); (cur.State == jobs.Downloading || cur.State == jobs.Converting) && f >= 0 {
		w.Percent = int(100 * f)
	}
	if cur.State.Busy() && cur.State != jobs.Downloading && cur.State != jobs.Looking {
		w.Pausable = n > 1
	}
	if n > 1 {
		w.Text += " · " + trf("%d lagi", "%d more", n-1)
	}
	return w
}
