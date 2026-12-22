package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/youtube"
)

// nativeEngine offers only what Keepin saves by itself: Android runs no
// yt-dlp or FFmpeg. A job read again after a restart sees the same choices.
type nativeEngine struct{ *engine.Engine }

func (e nativeEngine) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	r, err := e.Engine.Lookup(ctx, text)
	if err != nil {
		return nil, err
	}
	if r.Options = available(r.Options); len(r.Options) == 0 {
		return nil, apperr.New(apperr.NoFormat, "no native formats")
	}
	return r, nil
}

// Reads reports whether links of p can be read on this phone.
func (e nativeEngine) Reads(p link.Platform) bool {
	return p == link.YouTube || e.Readers[p] != nil
}

func available(opts []planner.Option) []planner.Option {
	var out []planner.Option
	for _, opt := range opts {
		if opt.Tool == "" && len(opt.Streams) > 0 {
			out = append(out, opt)
		}
	}
	return out
}

type app struct {
	dir     string
	engine  jobs.Engine
	queue   *jobs.Manager
	phone   device
	service *service

	input, status *ui.Signal[string]
	field         *ui.Signal[*phone.LinkField]
	looking       *ui.Signal[bool]
	connection    *ui.Signal[phone.Connection]
	diagnostic    *ui.Signal[string]
	details       *ui.Signal[bool] // the diagnostic is unfolded
	refused       *ui.Signal[string]
	lookup        *ui.Signal[*engine.Lookup]
	selected      *ui.Signal[int]
	thumb         *ui.Signal[*ui.Bitmap]
	thumbErr      *ui.Signal[bool]
	jobs          *ui.Signal[[]jobs.Job]
	files         *ui.Signal[[]os.FileInfo]

	// cancel ends the lookup under way, whose number is turn: an answer of
	// an earlier one is not shown.
	cancel       context.CancelFunc
	turn         int
	pending      string // the key of the link being looked up
	checkedInput string
	recent       lookupCache
	pictured     *platform.Media // whose picture thumb is, or will be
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
		dir: media, engine: eng, phone: ph,
		input: ui.NewSignal(""), status: ui.NewSignal(""),
		field:      ui.NewSignal[*phone.LinkField](nil),
		looking:    ui.NewSignal(false),
		diagnostic: ui.NewSignal(""), details: ui.NewSignal(false),
		connection: ui.NewSignal(phone.Connection{}), refused: ui.NewSignal(""),
		lookup: ui.NewSignal[*engine.Lookup](nil), selected: ui.NewSignal(0),
		thumb: ui.NewSignal[*ui.Bitmap](nil), thumbErr: ui.NewSignal(false),
		jobs:  ui.NewSignalFunc[[]jobs.Job](nil, func(_, _ []jobs.Job) bool { return false }),
		files: ui.NewSignalFunc[[]os.FileInfo](nil, func(_, _ []os.FileInfo) bool { return false }),
	}
	a.service = newService(ph)
	// One transfer at a time: phones have less memory and bandwidth, and
	// the notification follows one.
	a.queue = jobs.New(eng, 1)
	a.queue.OnDone = func(j jobs.Job) { _ = ph.Finished("Unduhan selesai", j.Title) }
	store := jobs.NewFileStore(queueFile, hostfs.Replace)
	saved, err := store.Load()
	if err == nil {
		sweep(media, saved)
	} else {
		a.status.Set("Antrean sebelumnya tidak bisa dibaca.")
	}
	a.queue.Store = store
	a.queue.Restore(saved)
	a.jobs.Set(a.queue.Snapshot())
	a.queue.OnChange(a.changed)
	a.refresh()
	a.settle(a.queue.Snapshot())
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
		a.settle(js)
	})
}

// settle takes the jobs that ended off the queue: a finished file is in
// the list below it.
func (a *app) settle(js []jobs.Job) {
	for _, j := range js {
		switch j.State {
		case jobs.Done:
			a.status.Set("Unduhan selesai. File tersimpan di Keepin.")
			a.refresh()
			a.queue.Remove(j.ID)
		case jobs.Canceled:
			a.status.Set("Unduhan dibatalkan.")
			a.queue.Remove(j.ID)
		}
	}
}

// Work directories, symlinks and empty reservations are not completed files.
func (a *app) refresh() {
	entries, err := os.ReadDir(a.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.status.Set("Penyimpanan Keepin tidak bisa dibuka.")
		return
	}
	var files []os.FileInfo
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if f, err := e.Info(); err == nil && f.Size() > 0 {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].ModTime().After(files[j].ModTime()) })
	a.files.Set(files)
}

func (a *app) close(ctx context.Context) {
	a.stopLookup()
	_ = a.queue.Shutdown(ctx)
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
		field.Update(a.input.Peek(), a.looking.Peek())
	}
}

func (a *app) replaceInput(text string) {
	a.input.Set(text)
	a.syncField()
}

// platforms are those shown as supported, in the web app's order.
var platforms = []link.Platform{link.TikTok, link.Instagram, link.X, link.Facebook, link.YouTube}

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
		a.status.Set("Clipboard kosong.")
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
	a.status.Set("")
}

// share checks a shared link once. A previous verification needs a manual retry.
func (a *app) share(text string) {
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
			a.status.Set("YouTube meminta verifikasi pada cek terakhir. Tekan Cari untuk mencoba lagi.")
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
		return "Dibatalkan."
	case apperr.Is(err, apperr.SourceRefused):
		return refusalMessage("", apperr.RefusalOf(err))
	default:
		return codeMessage(apperr.CodeOf(err))
	}
}

// refusalMessage tells why the source, named when known, refused.
func refusalMessage(source string, why apperr.Refusal) string {
	if source == "" {
		source = "Sumber"
	}
	switch why {
	case apperr.VerifyHuman:
		return "YouTube meminta verifikasi bahwa kamu bukan bot, jadi Keepin berhenti di sini. Coba lagi nanti, atau tonton videonya di YouTube. Login di YouTube tidak memengaruhi Keepin."
	case apperr.Unauthorized:
		return source + " meminta autentikasi (HTTP 401)."
	case apperr.Forbidden:
		return source + " menolak akses (HTTP 403)."
	default:
		return source + " menolak akses ke media ini."
	}
}

func codeMessage(code apperr.Code) string {
	switch code {
	case apperr.InvalidLink:
		return "Link tidak valid."
	case apperr.Unsupported:
		return "Link ini belum didukung. Keepin membuka satu video per link, bukan daftar putar atau siaran langsung."
	case apperr.ToolRequired:
		return "Video ini perlu komponen tambahan yang belum tersedia di Android."
	case apperr.DiskFull:
		return "Ruang kosong di HP tidak cukup. Kosongkan sebagian, lalu coba lagi."
	}
	return i18n.Error(i18n.ID, code)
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
			a.status.Set("Koneksi terputus. Cari lagi setelah tersambung.")
		}
		return
	}
	if before.Transport == "" {
		return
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
	a.diagnostic.Set("")
	a.refused.Set("")
	if a.checkedInput != "" {
		a.status.Set("")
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
		a.status.Set("Menggunakan hasil sebelumnya.")
		return
	}
	a.lookup.Set(nil)
	if err != nil {
		if strings.TrimSpace(a.checkedInput) == "" {
			a.status.Set("Tempel link videonya dulu.")
			return
		}
		a.status.Set(message(err))
		return
	}
	if !a.reads(l.Platform) {
		a.status.Set(l.Platform.Name() + " belum didukung di versi Android ini.")
		return
	}
	if a.connection.Peek().Transport == "offline" {
		a.status.Set("Hubungkan HP ke internet, lalu cari lagi.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopLookup()
	a.pending = keyOf(l)
	a.cancel = cancel
	turn := a.turn
	a.looking.Set(true)
	a.syncField()
	a.status.Set("Mencari video…")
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
			a.status.Set(message(err))
			if apperr.RefusalOf(err) == apperr.VerifyHuman {
				a.verification = keyOf(l)
			} else if err == nil && a.verification == keyOf(l) {
				a.verification = ""
			}
			if apperr.Is(err, apperr.SourceRefused) {
				a.status.Set(refusalMessage(l.Platform.Name(), apperr.RefusalOf(err)))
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
	a.selected.Set(firstChoice(r.Options))
	a.loadThumb(r.Media)
	a.lookup.Set(r)
}

// loadThumb fetches the video's picture. It comes from the platform's
// image server, and a failure never holds the formats back. The
// same result shown again keeps its picture.
func (a *app) loadThumb(m *platform.Media) {
	e, ok := a.engine.(interface {
		Thumbnail(context.Context, *platform.Media) ([]byte, error)
	})
	if a.pictured == m && !a.thumbErr.Peek() {
		return
	}
	a.pictured = m
	a.thumb.Set(nil)
	a.thumbErr.Set(!ok)
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var bm *ui.Bitmap
		data, err := e.Thumbnail(ctx, m)
		if err == nil {
			bm, err = ui.DecodeBitmapScaled(data, 480)
		}
		a.onUI(func() {
			if a.pictured != m {
				return
			}
			a.thumbErr.Set(err != nil)
			a.thumb.Set(bm)
		})
	}()
}

// firstChoice is the format chosen until the user picks one: the best up to
// 1080p, which phones play and have room for, or else the first.
func firstChoice(opts []planner.Option) int {
	if best, err := planner.Choose(opts, planner.Up1080); err == nil {
		for i, o := range opts {
			if o.ID == best.ID {
				return i
			}
		}
	}
	return 0
}

func (a *app) cancelLookup() {
	a.stopLookup()
	a.status.Set("Dibatalkan.")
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
		a.status.Set("Unduhan ini sudah ada di antrean.")
		return
	case err != nil:
		a.status.Set(message(err))
		return
	}
	if opt.NoAudio {
		// The button said so: Unduh tanpa suara.
		_ = a.queue.AllowNoAudio(j.ID)
	}
	a.lookup.Set(nil)
	a.diagnostic.Set("")
	a.checkedInput = ""
	a.replaceInput("")
	a.status.Set("")
	go func() { _ = a.phone.AskNotifications(context.Background()) }()
}

// jobText describes the job and any recovery action.
func jobText(j jobs.Job) string {
	switch j.State {
	case jobs.Waiting:
		return "Menunggu giliran"
	case jobs.Looking:
		return "Mencari video…"
	case jobs.Downloading:
		return progressText(j)
	case jobs.Muxing:
		return "Menggabungkan video dan audio…"
	case jobs.Verifying:
		return "Memeriksa file…"
	case jobs.Finalizing:
		return "Menyimpan file…"
	case jobs.Paused:
		s := "Dijeda"
		if j.Interrupted {
			s = "Terhenti saat Keepin ditutup"
		}
		if j.Done > 0 {
			s += " · " + i18n.Size(i18n.ID, j.Done) + " tersimpan"
		}
		return s
	case jobs.WaitingNetwork:
		return "Koneksi terputus. Dilanjutkan otomatis saat tersambung."
	case jobs.Failed:
		if j.Err == apperr.SourceRefused {
			s := refusalMessage(link.Platform(j.Platform).Name(), j.Refusal)
			if j.Done > 0 {
				return s + "\nTitik lanjut tercatat di " + i18n.Size(i18n.ID, j.Done) + ". Saat dicoba lagi, Keepin akan memeriksa apakah unduhan bisa dilanjutkan."
			}
			return s + "\nTidak ada titik lanjut. Jika dicoba lagi, unduhan akan dimulai dari awal."
		}
	case jobs.NeedsAction:
		if j.Silent {
			return "Video ini tidak memiliki suara."
		}
		if j.Duplicate {
			return "Link ini sudah ada di antrean."
		}
	}
	if j.Err != "" {
		return codeMessage(j.Err)
	}
	return ""
}

func progressText(j jobs.Job) string {
	s := "Mengunduh · " + i18n.Size(i18n.ID, j.Done)
	if j.Total > 0 {
		s = fmt.Sprintf("Mengunduh %.0f%% · %s / %s", 100*j.Fraction(), i18n.Size(i18n.ID, j.Done), i18n.Size(i18n.ID, j.Total))
	}
	if j.Speed > 0 {
		s += " · " + i18n.Speed(i18n.ID, j.Speed)
	}
	if j.ETA > 0 {
		s += " · " + i18n.F(i18n.ID, "state.remaining", i18n.Clock(j.ETA))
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
}

// serviceEvery keeps under Android's limit of notification updates.
const serviceEvery = time.Second

func newService(d device) *service {
	s := &service{phone: d, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go s.run()
	return s
}

func (s *service) follow(js []jobs.Job) {
	w := workOf(js)
	s.mu.Lock()
	s.want = w
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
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
		s.mu.Unlock()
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
	if f := cur.Fraction(); cur.State == jobs.Downloading && f >= 0 {
		w.Percent = int(100 * f)
	}
	if cur.State.Busy() && cur.State != jobs.Downloading && cur.State != jobs.Looking {
		w.Pausable = n > 1
	}
	if n > 1 {
		w.Text += fmt.Sprintf(" · %d lagi", n-1)
	}
	return w
}
