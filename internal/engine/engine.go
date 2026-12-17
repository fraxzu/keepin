// Package engine runs one download job from a pasted link to a verified
// file (PRD 7.1): look up the media, choose the streams, download them into
// the job's temporary folder beside the destination, join them natively,
// verify the result, and only then give it its final, unique name. A job
// that fails or is canceled leaves no file behind and is never reported as
// a success.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp3check"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/webm"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/youtube"
	"keepin.my.id/desktop/internal/platform/ytdlp"
	"keepin.my.id/desktop/internal/tool"
	"keepin.my.id/desktop/internal/transfer"
)

// Stage is a job's step, as the user sees it (PRD 8.1).
type Stage string

const (
	StageDownloading Stage = "downloading"
	StageMuxing      Stage = "muxing"
	// StageConverting is FFmpeg's MP3 conversion.
	StageConverting Stage = "converting"
	StageVerifying  Stage = "verifying"
	StageFinalizing Stage = "finalizing"
)

// Progress is a job's state at one moment. Total is 0 while unknown; then
// only the bytes received are meaningful, with no percentage.
type Progress struct {
	Stage Stage
	Done  int64
	Total int64
}

// Storage is the OS-specific side of saving a result. The desktop's is
// hostfs.Local; a phone supplies its own (Phase 6), such as one that
// publishes into the app's folder or the system's media store.
type Storage interface {
	// FreeSpace returns the bytes available on dir's volume.
	FreeSpace(dir string) (uint64, error)
	// HideWorkDir marks a job's temporary folder as hidden, where the
	// system has such a mark.
	HideWorkDir(path string)
	// Publish moves the verified file src into dir under a new name made
	// of base and ext, never replacing a file, and returns its path.
	Publish(src, dir, base, ext string) (string, error)
}

// Engine runs lookups and jobs. It is safe for concurrent use. It has no
// UI and no OS-specific code: progress goes to a callback, storage goes
// through Storage, and cancellation through the context.
type Engine struct {
	// Storage saves results; it must be set.
	Storage    Storage
	YouTube    *youtube.Client
	Downloader *transfer.Downloader
	// HTTP fetches thumbnails.
	HTTP *http.Client
	// ProgressEvery throttles progress events per job (PRD 8.1: at most
	// four a second).
	ProgressEvery time.Duration
	// Margin is free space kept beyond the job's needs.
	Margin int64
	// YtDlp reads TikTok, Instagram, Facebook and X, and YouTube when its
	// native route cannot read an answer. Nil: those need yt-dlp.
	YtDlp *ytdlp.Client
	// Tools leases installed components (FFmpeg for MP3); Runner runs
	// them. Nil Tools: MP3 needs FFmpeg.
	Tools  Tools
	Runner tool.Runner

	convertOnce sync.Once
	converting  chan struct{}
}

// Tools leases installed components.
type Tools interface {
	Acquire(name components.Name) (*components.Lease, error)
}

// New returns an engine with the default clients, storing through st.
func New(st Storage) *Engine {
	// Media transfers have no overall timeout: a long video takes as long
	// as it takes. Stalls are bounded by the transport's timeouts.
	media := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   4,
	}}
	return &Engine{
		Storage:       st,
		YouTube:       youtube.New(),
		Downloader:    transfer.New(media),
		HTTP:          &http.Client{Timeout: 20 * time.Second},
		ProgressEvery: 250 * time.Millisecond,
		Margin:        32 << 20,
	}
}

// Lookup is the result of a single link's lookup.
type Lookup struct {
	Link    link.Link
	Media   *platform.Media
	Options []planner.Option
}

// Lookup finds the link in text and reads its media (PRD 6.1, 7.1).
// YouTube goes through Keepin's native route; only a technical
// incompatibility of that route (a failure marked Fallback, never a
// refusal) goes on to yt-dlp. TikTok, Instagram, Facebook and X go through
// yt-dlp. A missing component fails with tool_required naming it.
func (e *Engine) Lookup(ctx context.Context, text string) (*Lookup, error) {
	l, err := link.ParseText(text)
	if err != nil {
		return nil, err
	}
	var m *platform.Media
	if l.Platform == link.YouTube {
		m, err = e.YouTube.Fetch(ctx, l.ID)
		if err == nil {
			m.PageURL = l.URL
			if opts := planner.Options(m); len(opts) > 0 {
				return &Lookup{Link: l, Media: m, Options: opts}, nil
			}
			err = (&apperr.Error{Code: apperr.NoFormat, Detail: "no stream the native route can save"}).WithFallback()
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || !ae.Fallback {
			return nil, err
		}
	}
	m, err = e.viaYtDlp(ctx, l)
	if err != nil {
		return nil, err
	}
	opts := planner.Options(m)
	if len(opts) == 0 {
		return nil, apperr.New(apperr.NoFormat, "no format Keepin can save")
	}
	return &Lookup{Link: l, Media: m, Options: opts}, nil
}

func (e *Engine) viaYtDlp(ctx context.Context, l link.Link) (*platform.Media, error) {
	if e.YtDlp == nil {
		return nil, apperr.NeedTool(string(components.YtDlp), "%s is read through yt-dlp", l.Platform.Name())
	}
	return e.YtDlp.Fetch(ctx, l)
}

// maxThumbnail bounds a thumbnail download.
const maxThumbnail = 4 << 20

// Thumbnail downloads the media's largest thumbnail.
func (e *Engine) Thumbnail(ctx context.Context, m *platform.Media) ([]byte, error) {
	t, ok := m.BestThumbnail()
	if !ok {
		return nil, apperr.New(apperr.Unavailable, "no thumbnail")
	}
	u, err := url.Parse(t.URL)
	if err != nil || u.Scheme != "https" {
		return nil, apperr.New(apperr.Unavailable, "thumbnail URL is not HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return nil, err
	}
	res, err := e.HTTP.Do(req)
	if err != nil {
		return nil, youtube.NetworkError(ctx, err, "fetching the thumbnail")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, apperr.New(apperr.Unavailable, "thumbnail answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxThumbnail+1))
	if err != nil {
		return nil, youtube.NetworkError(ctx, err, "reading the thumbnail")
	}
	if len(b) > maxThumbnail {
		return nil, apperr.New(apperr.Unavailable, "thumbnail too large")
	}
	return b, nil
}

// Job is one download.
type Job struct {
	Media  *platform.Media
	Option planner.Option
	// Dir is the destination folder; it is created when missing.
	Dir string
	// AllowNoAudio confirms saving a video whose source has no sound.
	AllowNoAudio bool
}

// Result is a finished, verified file.
type Result struct {
	Path     string
	Size     int64
	Duration time.Duration
	// MP4 is the contract check of an MP4 or M4A result.
	MP4 *mp4check.Report
	// WebM is the check of a WebM result.
	WebM *webm.Report
	// MP3 is the check of an MP3 result.
	MP3 *mp3check.Report
	// Downloaded is the bytes transferred.
	Downloaded int64
	// Refreshes counts the stream URLs renewed after the media server
	// refused them.
	Refreshes int
}

func newID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run runs a job. progress, when set, receives throttled progress and
// every stage change. On any failure or cancellation, the job's temporary
// folder is removed and no result file exists.
func (e *Engine) Run(ctx context.Context, job Job, progress func(Progress)) (res *Result, err error) {
	opt := job.Option
	if len(opt.Streams) == 0 {
		return nil, apperr.New(apperr.NoFormat, "option has no streams")
	}
	if opt.NoAudio && !job.AllowNoAudio {
		return nil, apperr.New(apperr.NoFormat, "the source has no sound; confirm to save it without audio")
	}
	// A component the option needs is leased before any media moves, so
	// nothing is downloaded for a conversion that cannot run.
	var lease *components.Lease
	if opt.Tool != "" {
		if e.Tools == nil || e.Runner == nil {
			return nil, apperr.NeedTool(opt.Tool, "%s needs %s", opt.Container, opt.Tool)
		}
		l, err := e.Tools.Acquire(components.Name(opt.Tool))
		if err != nil {
			return nil, err
		}
		lease = l
		defer lease.Release()
	}
	if err := os.MkdirAll(job.Dir, 0o755); err != nil {
		return nil, apperr.Wrap(apperr.FolderDenied, err, "creating the destination")
	}
	work := filepath.Join(job.Dir, ".keepin-"+newID())
	if err := os.Mkdir(work, 0o755); err != nil {
		return nil, apperr.Wrap(apperr.FolderDenied, err, "creating the job folder")
	}
	e.Storage.HideWorkDir(work)
	defer func() {
		// The job folder holds only this job's files; it goes in every case.
		os.RemoveAll(work)
	}()
	if err := e.checkSpace(job.Dir, opt); err != nil {
		return nil, err
	}

	rep := newReporter(progress, e.ProgressEvery)
	paths, downloaded, refreshes, err := e.download(ctx, job, work, rep)
	if err != nil {
		return nil, err
	}

	var out string
	res = &Result{Downloaded: downloaded, Refreshes: refreshes}
	switch opt.Container {
	case planner.MP4, planner.M4A:
		out = filepath.Join(work, "out"+opt.Container.Ext())
		rep.stage(StageMuxing, 0, 0)
		_, err := mp4mux.Mux(ctx, paths, out, mp4mux.Options{
			Video:     opt.Kind == planner.Video,
			Audio:     !opt.NoAudio,
			AudioOnly: opt.Container == planner.M4A,
			Progress:  func(done, total int64) { rep.update(StageMuxing, done, total) },
		})
		if err != nil {
			return nil, muxError(ctx, err)
		}
		rep.stage(StageVerifying, 0, 0)
		want := expectFor(opt, job.Media.Duration)
		if job.Media.Route == ytdlp.Route {
			// yt-dlp's lengths are often rounded: the sources' own files
			// are the reference.
			want = expectFromSources(opt, paths)
		}
		res.MP4, err = mp4check.File(out, want)
		if err != nil {
			return nil, apperr.Wrap(apperr.MediaInvalid, err, "result check")
		}
		res.Duration = res.MP4.Duration
	case planner.WebM:
		out = paths[0]
		rep.stage(StageVerifying, 0, 0)
		res.WebM, err = webm.File(out, "A_OPUS", opt.Streams[0].Duration, 0)
		if err != nil {
			return nil, apperr.Wrap(apperr.MediaInvalid, err, "result check")
		}
		res.Duration = res.WebM.Duration
	case planner.MP3:
		out, res.MP3, err = e.toMP3(ctx, lease, opt, paths[0], work, rep)
		if err != nil {
			return nil, err
		}
		res.Duration = res.MP3.Duration
	default:
		return nil, apperr.New(apperr.NoFormat, "container %s", opt.Container)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Finalizing is not canceled: the verified file gets its name in one
	// move, and a claimed name that could not be filled is released.
	rep.stage(StageFinalizing, 0, 0)
	base := fsutil.SafeName(job.Media.Title, job.Media.Platform+"-"+job.Media.ID)
	final, err := e.Storage.Publish(out, job.Dir, base, opt.Container.Ext())
	if err != nil {
		return nil, apperr.Wrap(apperr.FolderDenied, err, "moving the result into place")
	}
	st, err := os.Stat(final)
	if err != nil {
		return nil, apperr.Wrap(apperr.FolderDenied, err, "reading the result")
	}
	res.Path, res.Size = final, st.Size()
	return res, nil
}

// expectFor sets what the result must hold: each kept track, and a
// reference length for each, so that no track goes unchecked (a source
// holding both tracks gives the reference of both). A stream that states
// no length takes the media's.
func expectFor(opt planner.Option, media time.Duration) mp4check.Expect {
	want := mp4check.Expect{Video: opt.Kind == planner.Video, Audio: !opt.NoAudio}
	for _, s := range opt.Streams {
		if s.HasVideo() {
			want.VideoDuration = s.Duration
		}
		if s.HasAudio() {
			want.AudioDuration = s.Duration
		}
	}
	if want.Video && want.VideoDuration == 0 {
		want.VideoDuration = media
	}
	if want.Audio && want.AudioDuration == 0 {
		want.AudioDuration = media
	}
	return want
}

// checkSpace makes sure the sources, the joined result and a margin fit
// (PRD 10.2). Unknown sizes are not guessed.
func (e *Engine) checkSpace(dir string, opt planner.Option) error {
	var need int64
	for _, s := range opt.Streams {
		need += s.Size
	}
	if need == 0 {
		return nil
	}
	if opt.Container != planner.WebM {
		need *= 2 // the sources and the joined copy exist together
	}
	need += e.Margin
	free, err := e.Storage.FreeSpace(dir)
	if err != nil {
		return nil // unknown: the writes report a full disk themselves
	}
	if free < uint64(need) {
		return apperr.New(apperr.DiskFull, "%d bytes free, %d needed", free, need)
	}
	return nil
}

// chunkFor sizes a stream's ranges to about a minute of media. YouTube's
// media servers refuse a share of the ranges that reach minutes ahead
// (observed in Phase 1: about a third of 2-10 MB first ranges of a
// 130 kbit/s audio track, none of 10 MB ranges of a 6.7 Mbit/s video).
func chunkFor(s platform.Stream) int64 {
	const mediaSeconds = 60
	if s.Bitrate <= 0 {
		return transfer.DefaultChunk
	}
	return min(max(s.Bitrate*mediaSeconds/8, 512<<10), transfer.DefaultChunk)
}

// download fetches the option's streams side by side into work. It
// returns the files, the bytes received and the count of URL renewals.
func (e *Engine) download(ctx context.Context, job Job, work string, rep *reporter) ([]string, int64, int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	streams := job.Option.Streams
	var total int64
	for _, s := range streams {
		if s.Size <= 0 {
			total = 0
			break
		}
		total += s.Size
	}
	rep.stage(StageDownloading, 0, total)
	// Before any media moves, every stream must be served to its end. A
	// refused URL is renewed once (it may have expired); a stream refused
	// again stops the job here, with nothing downloaded, and no other
	// route is tried (PRD 6.1). The check's validators bind the transfer to
	// the representation checked.
	streams = append([]platform.Stream(nil), streams...)
	validators := make([]transfer.Validators, len(streams))
	refreshes := 0
	for i, s := range streams {
		if s.Fetcher == ytdlp.Route {
			continue // yt-dlp transfers it and checks it itself
		}
		src := transfer.Source{URL: s.URL, Header: s.Header, Size: s.Size, Identity: s.Identity}
		v, err := e.Downloader.Check(ctx, src)
		if errors.Is(err, transfer.ErrRefused) {
			refreshes++
			next, rerr := e.refresher(job.Media, s)(ctx)
			if rerr != nil {
				return nil, 0, refreshes, rerr
			}
			if next.Size != s.Size || next.Identity != s.Identity {
				return nil, 0, refreshes, apperr.New(apperr.RestartNeeded, "the renewed stream is another version")
			}
			streams[i].URL, streams[i].Header = next.URL, next.Header
			src.URL, src.Header = next.URL, next.Header
			v, err = e.Downloader.Check(ctx, src)
		}
		if errors.Is(err, transfer.ErrRefused) {
			return nil, 0, refreshes, &apperr.Error{Code: apperr.SourceRefused,
				Detail: "the media server refused this stream beyond its start, also after renewing its URL; nothing was downloaded"}
		}
		if err != nil {
			return nil, 0, refreshes, err
		}
		validators[i] = v
	}
	var mu sync.Mutex
	var done int64
	paths := make([]string, len(streams))
	errs := make([]error, len(streams))
	var wg sync.WaitGroup
	for i, s := range streams {
		paths[i] = filepath.Join(work, fmt.Sprintf("src%d.%s", i, s.Container))
		wg.Add(1)
		if s.Fetcher == ytdlp.Route {
			go func() {
				defer wg.Done()
				errs[i] = e.fetchWithYtDlp(ctx, job.Media, s, paths[i], func(k int64) {
					mu.Lock()
					done += k
					d := done
					mu.Unlock()
					rep.update(StageDownloading, d, total)
				})
				if errs[i] != nil {
					cancel()
				}
			}()
			continue
		}
		go func() {
			defer wg.Done()
			f, err := os.OpenFile(paths[i], os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				errs[i] = apperr.Wrap(apperr.FolderDenied, err, "creating a download file")
				cancel()
				return
			}
			defer f.Close()
			src := transfer.Source{URL: s.URL, Header: s.Header, Size: s.Size, Identity: s.Identity, Chunk: chunkFor(s), Validators: validators[i]}
			refresh := e.refresher(job.Media, s)
			counted := func(ctx context.Context) (transfer.Source, error) {
				mu.Lock()
				refreshes++
				mu.Unlock()
				return refresh(ctx)
			}
			n, err := e.Downloader.Fetch(ctx, src, f, 0, func(k int64) {
				mu.Lock()
				done += k
				d := done
				mu.Unlock()
				rep.update(StageDownloading, d, total)
			}, counted)
			if err == nil && s.Size > 0 && n != s.Size {
				err = apperr.New(apperr.RestartNeeded, "downloaded %d of %d bytes", n, s.Size)
			}
			if err != nil {
				errs[i] = err
				cancel() // one failed track stops the other
			}
		}()
	}
	wg.Wait()
	if err := firstError(errs); err != nil {
		return nil, 0, refreshes, err
	}
	rep.flush(StageDownloading, done, total)
	return paths, done, refreshes, nil
}

// firstError prefers a real failure over the cancellation it caused.
func firstError(errs []error) error {
	var canceled error
	for _, err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, context.Canceled):
			canceled = err
		default:
			return err
		}
	}
	return canceled
}

// refresher looks the media up once more for a new URL of the same stream
// when the old one expired (PRD 8.2).
func (e *Engine) refresher(m *platform.Media, s platform.Stream) transfer.Refresh {
	if m.Route == ytdlp.Route {
		return e.ytdlpRefresher(m, s)
	}
	if m.Platform != string(link.YouTube) {
		return nil
	}
	return func(ctx context.Context) (transfer.Source, error) {
		fresh, err := e.YouTube.Fetch(ctx, m.ID)
		if err != nil {
			return transfer.Source{}, err
		}
		for _, f := range fresh.Streams {
			if f.ID == s.ID && f.AudioTrack == s.AudioTrack {
				return transfer.Source{URL: f.URL, Header: f.Header, Size: f.Size, Identity: f.Identity}, nil
			}
		}
		return transfer.Source{}, apperr.New(apperr.RestartNeeded, "the stream is no longer offered")
	}
}

// muxError maps a mux failure to its code.
func muxError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, mp4mux.ErrProtected):
		return &apperr.Error{Code: apperr.Restricted, Detail: "the media is protected (encrypted)", Err: err}
	case errors.Is(err, mp4mux.ErrUnsupported):
		return (&apperr.Error{Code: apperr.NoFormat, Detail: "the source cannot be joined natively", Err: err}).WithFallback()
	case errors.Is(err, mp4mux.ErrInput), errors.Is(err, mp4mux.ErrTracks):
		return apperr.Wrap(apperr.MediaInvalid, err, "joining the tracks")
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno == 39 || errno == 112 || errno == syscall.ENOSPC) {
		return apperr.Wrap(apperr.DiskFull, err, "writing the result")
	}
	if errors.Is(err, fs.ErrPermission) {
		return apperr.Wrap(apperr.FolderDenied, err, "writing the result")
	}
	return apperr.Wrap(apperr.Internal, err, "joining the tracks")
}

// reporter throttles progress events and always passes stage changes.
type reporter struct {
	fn    func(Progress)
	every time.Duration
	mu    sync.Mutex
	last  time.Time
	cur   Stage
}

func newReporter(fn func(Progress), every time.Duration) *reporter {
	return &reporter{fn: fn, every: every}
}

func (r *reporter) stage(s Stage, done, total int64) {
	if r.fn == nil {
		return
	}
	r.mu.Lock()
	r.cur, r.last = s, time.Now()
	r.mu.Unlock()
	r.fn(Progress{Stage: s, Done: done, Total: total})
}

func (r *reporter) update(s Stage, done, total int64) {
	if r.fn == nil {
		return
	}
	r.mu.Lock()
	if s == r.cur && time.Since(r.last) < r.every {
		r.mu.Unlock()
		return
	}
	r.cur, r.last = s, time.Now()
	r.mu.Unlock()
	r.fn(Progress{Stage: s, Done: done, Total: total})
}

func (r *reporter) flush(s Stage, done, total int64) {
	if r.fn != nil {
		r.fn(Progress{Stage: s, Done: done, Total: total})
	}
}
