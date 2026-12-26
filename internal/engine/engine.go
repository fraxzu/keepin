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
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp3check"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mpegts"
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
	// StageConverting is the MP3 conversion.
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
	// Claim reserves a new name in dir made of base and ext, never one
	// taken ("base (2)ext" and so on), as an empty file, and returns its
	// path.
	Claim(dir, base, ext string) (string, error)
	// Move puts the verified file src in place of the claimed file dst in
	// one step. src is on dst's volume.
	Move(src, dst string) error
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
	// Now stamps the joined files' creation times; nil is the clock.
	// Tests pin it to compare results byte for byte.
	Now func() time.Time
	// MaxChunk caps the size of one range request; 0 keeps the sizes of
	// chunkFor. Tests set it to save small sources in several ranges.
	MaxChunk int64
	// YtDlp reads TikTok, Instagram, Facebook and X, and YouTube when its
	// native route cannot read an answer. Nil: those need yt-dlp.
	YtDlp *ytdlp.Client
	// Readers read the public posts of a platform without YtDlp: those of
	// siteReaders everywhere, more where a host adds them (Android). A
	// platform without one goes through YtDlp.
	Readers map[link.Platform]Reader
	// Tools leases installed components (FFmpeg for MP3); Runner runs
	// them. Nil Tools: MP3 needs FFmpeg.
	Tools  Tools
	Runner tool.Runner
	// MP3, when set, converts to MP3 without a component (Android).
	MP3 ConvertMP3

	// PlaysH265 tells whether the device has a decoder for H.265; nil: it
	// has. Asked only where a video is offered in it.
	PlaysH265 func() bool
	// PlaysAV1 is the same for AV1.
	PlaysAV1 func() bool

	// networks counts the changes NetworkChanged was told of.
	networks atomic.Int64

	convertOnce sync.Once
	converting  chan struct{}
}

// ConvertMP3 writes the sound of the file at in as an MP3 to out. progress
// hears how much of it, in microseconds, is done.
type ConvertMP3 func(ctx context.Context, in, out string, progress func(us int64)) error

// Reader reads the media of one platform's links.
type Reader interface {
	Fetch(ctx context.Context, l link.Link) (*platform.Media, error)
}

// Tools leases installed components.
type Tools interface {
	Acquire(name components.Name) (*components.Lease, error)
}

// New returns an engine with the default clients, storing through st.
func New(st Storage) *Engine {
	// Media transfers have no overall timeout: a long video takes as long
	// as it takes. Stalls are bounded by the transport's timeouts and the
	// downloader's Stall.
	media := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   4,
		// Finds an HTTP/2 connection that died without closing, which
		// every retry would otherwise share.
		HTTP2: &http.HTTP2Config{SendPingTimeout: 15 * time.Second, PingTimeout: 10 * time.Second},
	}}
	yt := youtube.New()
	return &Engine{
		Storage:       st,
		YouTube:       yt,
		Readers:       siteReaders(yt.HTTP.Transport),
		Downloader:    transfer.New(media),
		HTTP:          &http.Client{Timeout: 20 * time.Second},
		ProgressEvery: 250 * time.Millisecond,
		Margin:        32 << 20,
	}
}

// NetworkChanged closes the unused connections, which belong to the network
// the device left. Transfers under way keep theirs, and recover by
// themselves when those are gone.
func (e *Engine) NetworkChanged() {
	e.networks.Add(1)
	if e.YouTube != nil {
		e.YouTube.ResetVisitor()
		if e.YouTube.HTTP != nil {
			e.YouTube.HTTP.CloseIdleConnections()
		}
	}
	if e.Downloader != nil {
		e.Downloader.CloseIdleConnections()
	}
	if e.HTTP != nil {
		e.HTTP.CloseIdleConnections()
	}
}

// Lookup is the result of a single link's lookup.
type Lookup struct {
	Link    link.Link
	Media   *platform.Media
	Options []planner.Option
	// Needs names an optional component that may give a better format
	// than these (Deno for YouTube's fallback): the formats stand, and the
	// user may install it and look again (PRD 4.3).
	Needs string
}

// Lookup finds the link in text and reads its media (PRD 6.1, 7.1).
// YouTube goes through Keepin's native route; a technical incompatibility
// of that route (a failure marked Fallback) and YouTube's bot check go on
// to yt-dlp, any other refusal never. TikTok, Instagram, Facebook and X go through
// yt-dlp. A missing component fails with tool_required naming it.
func (e *Engine) Lookup(ctx context.Context, text string) (*Lookup, error) {
	l, err := link.ParseText(text)
	if err != nil {
		return nil, err
	}
	var m *platform.Media
	// native is what the native route could read when it still asks for
	// the fallback for a better format (HD, AAC): kept, should the
	// fallback fail or offer nothing better.
	var native *Lookup
	var nativeErr error
	if l.Platform == link.YouTube {
		m, err = e.YouTube.Fetch(ctx, l.ID)
		if m != nil {
			m.PageURL = l.URL
		}
		if err == nil {
			if opts := e.options(m); len(opts) > 0 {
				return &Lookup{Link: l, Media: m, Options: opts}, nil
			}
			err = (&apperr.Error{Code: apperr.NoFormat, Detail: "no stream the native route can save"}).WithFallback()
		}
		var ae *apperr.Error
		verifyHuman := apperr.RefusalOf(err) == apperr.VerifyHuman
		if (!errors.As(err, &ae) || !ae.Fallback) && !(e.YtDlp != nil && verifyHuman) {
			return nil, err
		}
		if verifyHuman {
			nativeErr = err
		}
		if m != nil {
			if opts := e.options(m); len(opts) > 0 {
				native = &Lookup{Link: l, Media: m, Options: opts}
			}
		}
	}
	if r := e.Readers[l.Platform]; r != nil && l.Platform != link.YouTube {
		if m, err = r.Fetch(ctx, l); l.Platform == link.TikTok && e.YtDlp != nil && serviceFails(err) {
			m, err = e.viaYtDlp(ctx, l)
		}
		if err != nil {
			return nil, err
		}
		opts := e.options(m)
		if len(opts) == 0 {
			return nil, apperr.New(apperr.NoFormat, "no format Keepin can save")
		}
		return &Lookup{Link: l, Media: m, Options: opts}, nil
	}
	// A host without a fallback client (Android) cannot install tools.
	// Keep native formats when only a better format needs the fallback.
	if native != nil && e.YtDlp == nil && ctx.Err() == nil {
		return native, nil
	}
	if err != nil && e.YtDlp == nil {
		return nil, err // the reason, not a component nobody can install
	}
	first := err
	m, err = e.viaYtDlp(ctx, l)
	if err != nil {
		// What no client can play is told as YouTube told it, not as the
		// fallback's failure. One that may pass is told as it is, and the
		// queue tries again.
		if apperr.CodeOf(first) == apperr.Unavailable && ctx.Err() == nil && !isRefusalErr(err) {
			switch apperr.CodeOf(err) {
			case apperr.ToolRequired, apperr.Offline, apperr.ServiceDown, apperr.FolderDenied:
			default:
				return nil, first
			}
		}
		// A component still to install is asked for (the user can say
		// Nanti); any other failure of the fallback keeps what the native
		// route read.
		if native != nil && ctx.Err() == nil {
			switch {
			case apperr.CodeOf(err) != apperr.ToolRequired:
				return native, nil
			case apperr.ToolOf(err) != string(components.YtDlp):
				// An optional component (Deno) may find better: the native
				// formats stay offered, with it named (owner, 2026-12-20).
				native.Needs = apperr.ToolOf(err)
				return native, nil
			}
		}
		if nativeErr != nil && ctx.Err() == nil {
			return nil, afterRefusal(nativeErr, err)
		}
		return nil, err
	}
	opts := e.options(m)
	if native != nil && !fallbackBetter(native.Options, opts) {
		return native, nil // the fallback offers nothing better
	}
	if len(opts) == 0 {
		return nil, apperr.New(apperr.NoFormat, "no format Keepin can save")
	}
	return &Lookup{Link: l, Media: m, Options: opts}, nil
}

// options lists the options of m, those marked that this device cannot play.
func (e *Engine) options(m *platform.Media) []planner.Option {
	opts := planner.Options(m)
	lacks := func(plays func() bool, is func(codec string) bool) {
		of := func(o planner.Option) bool { return o.Kind == planner.Video && is(o.VideoCodec) }
		if plays == nil || !slices.ContainsFunc(opts, of) || plays() {
			return
		}
		for i := range opts {
			opts[i].NoDecoder = opts[i].NoDecoder || of(opts[i])
		}
	}
	lacks(e.PlaysH265, planner.IsH265)
	lacks(e.PlaysAV1, planner.IsAV1)
	return opts
}

// confirmOffered checks, for an option built on a stream whose probe
// failed (its codec and size were the source's word), that the saved file
// is what was offered: the same codec family and class. A file that is
// not fails, rather than be kept under a claim it does not meet (owner,
// 2026-12-20).
func confirmOffered(opt planner.Option, r *mp4check.Report) error {
	unverified := false
	for _, s := range opt.Streams {
		unverified = unverified || s.Unverified || s.Playlist != nil
	}
	if !unverified || opt.Kind != planner.Video {
		return nil
	}
	v := r.Video()
	if v == nil {
		return apperr.New(apperr.MediaInvalid, "the result has no video track")
	}
	if planner.VideoRank(v.Codec) != planner.VideoRank(opt.VideoCodec) || platform.ClassOf(v.Width, v.Height) != opt.Class {
		return apperr.New(apperr.MediaInvalid, "the result is %s %dx%d, not the %s %dp offered",
			v.Codec, v.Width, v.Height, planner.CodecName(opt.VideoCodec), opt.Class)
	}
	return nil
}

// topVideo is the highest video option, nil without video.
func topVideo(opts []planner.Option) *planner.Option {
	var best *planner.Option
	for i := range opts {
		if o := &opts[i]; o.Kind == planner.Video && (best == nil || o.Class > best.Class) {
			best = o
		}
	}
	return best
}

// topClass is the highest video class of options, 0 without video.
func topClass(opts []planner.Option) int {
	if o := topVideo(opts); o != nil {
		return o.Class
	}
	return 0
}

// fallbackBetter reports whether the fallback's options beat the native
// route's: a higher top class, or at the same class a codec that plays
// more widely (H.264 over AV1), the video's own AAC track rather than one
// borrowed from a low muxed file, or sound rather than none. Anything else
// keeps the native route, which runs no tool (owner, 2026-12-20).
func fallbackBetter(native, fb []planner.Option) bool {
	n, f := topVideo(native), topVideo(fb)
	switch {
	case f == nil:
		return false
	case n == nil:
		return true
	case f.Class != n.Class:
		// A higher class that loses the sound native has is not better.
		return f.Class > n.Class && (!f.NoAudio || n.NoAudio)
	}
	if rf, rn := planner.VideoRank(f.VideoCodec), planner.VideoRank(n.VideoCodec); rf != rn {
		return rf > rn
	}
	if bf, bn := borrowedAudio(f), borrowedAudio(n); bf != bn {
		return !bf
	}
	return n.NoAudio && !f.NoAudio
}

// borrowedAudio reports a video whose sound comes from another, muxed file.
func borrowedAudio(o *planner.Option) bool {
	return len(o.Streams) == 2 && o.Streams[1].HasVideo()
}

func (e *Engine) viaYtDlp(ctx context.Context, l link.Link) (*platform.Media, error) {
	if e.YtDlp == nil {
		return nil, apperr.NeedTool(string(components.YtDlp), "%s is read through yt-dlp", l.Platform.Name())
	}
	return e.YtDlp.Fetch(ctx, l)
}

// serviceFails tells that the service which finds TikTok's videos on Android
// (tikwm) does not answer this device, as one that blocks its network: the post
// itself, which yt-dlp asks TikTok for, says nothing of that.
func serviceFails(err error) bool {
	switch apperr.CodeOf(err) {
	case apperr.SourceRefused, apperr.RateLimited, apperr.ServiceDown:
		return true
	}
	return false
}

// afterRefusal is the failure to tell when YouTube refused the native route
// (native) and the fallback failed too. Deno is asked
// for: with it the fallback may answer. yt-dlp itself missing, or any
// other failure, leaves the reason told.
func afterRefusal(native, fallback error) error {
	asksDeno := apperr.CodeOf(fallback) == apperr.ToolRequired && apperr.ToolOf(fallback) != string(components.YtDlp)
	if !asksDeno && !isRefusalErr(fallback) {
		return native
	}
	return fallback
}

// Job is one download.
type Job struct {
	Media  *platform.Media
	Option planner.Option
	// Dir is the destination folder; it is created when missing.
	Dir string
	// AllowNoAudio confirms saving a video whose source has no sound.
	AllowNoAudio bool
	// Key names the job's folder of temporary files in Dir,
	// ".keepin-<Key>", the same in every run of the job, so that a run
	// stopped to continue later leaves what it saved for the next
	// (PRD 8.2, 10.1). Empty: a folder for this run alone.
	Key string
	// Resume is where an earlier run of the job stopped; nil starts anew.
	Resume *Checkpoint
	// Saved receives each new resume point as it becomes true on disk.
	Saved func(Checkpoint)
	// Renewed receives the media as looked up again after its URLs were
	// refused, for the job's next run to start from.
	Renewed func(*platform.Media)
}

// Checkpoint is where a job stands, enough to go on after Keepin stopped
// (PRD 8.2.1): for each track, the representation and the bytes stored,
// and once finalizing began, the name claimed for the result. It holds no
// URL or header, which live in memory only (PRD 10.3).
type Checkpoint struct {
	OptionID string  `json:"option"`
	Tracks   []Track `json:"tracks"`
	// Out is the verified result's file in the job folder, Final the name
	// claimed for it and Size its size; set once finalizing began, and kept
	// when the move into place failed: only that is left to do. Final is
	// empty when no name could be claimed, and may be gone or taken by then.
	Out   string `json:"out,omitempty"`
	Final string `json:"final,omitempty"`
	Size  int64  `json:"size,omitempty"`
}

// Track is one source's resume point.
type Track struct {
	// File is the source's file in the job folder.
	File string `json:"file"`
	// Identity, Size and the validators identify the representation the
	// stored bytes belong to; Stored counts them.
	Identity string `json:"identity,omitempty"`
	Size     int64  `json:"size,omitempty"`
	// Total is the size the server told for a stream that stated none
	// (Size 0), so that a complete track is known as complete.
	Total        int64  `json:"total,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Stored       int64  `json:"stored"`
	// Parts is set for a playlist: which segments the stored bytes hold.
	Parts *mpegts.State `json:"parts,omitempty"`
}

// ErrStopped is the cause of a run stopped to go on later, because the
// user paused it or Keepin is closing: its saved bytes stay (PRD 8.2).
var ErrStopped = errors.New("engine: stopped to continue later")

// keeps reports whether a failed run's saved bytes stay for a later run:
// stopped to go on later, cut off, out of space, a folder that cannot be
// written now, rate limited, refused, a service that does not work, or a
// source that changed, which the user decides on before anything goes
// (PRD 8.2.4).
func keeps(ctx context.Context, err error) bool {
	if errors.Is(context.Cause(ctx), ErrStopped) {
		return true
	}
	switch apperr.CodeOf(err) {
	case apperr.Offline, apperr.DiskFull, apperr.FolderDenied, apperr.RateLimited, apperr.ServiceDown, apperr.RestartNeeded, apperr.SourceRefused:
		return true
	}
	return false
}

// WorkDir returns the folder of temporary files of the job with key in
// dir, "" for a key that is not a plain one.
func WorkDir(dir, key string) string {
	if key == "" || strings.Trim(key, "0123456789abcdef") != "" || len(key) > 32 {
		return ""
	}
	return filepath.Join(dir, ".keepin-"+key)
}

// Discard removes the temporary files of the job with key in dir: what a
// canceled or removed job leaves, or a resume point given up for a new
// start.
func Discard(dir, key string) {
	if w := WorkDir(dir, key); w != "" {
		os.RemoveAll(w)
	}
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

// NewKey returns a key for a new job.
func NewKey() string { return newID() }

func newID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run runs a job. progress, when set, receives throttled progress and
// every stage change. A failed keyed job retains its temporary folder
// only for the resumable conditions in keeps. No partial result is published.
func (e *Engine) Run(ctx context.Context, job Job, progress func(Progress)) (res *Result, err error) {
	opt := job.Option
	if len(opt.Streams) == 0 {
		return nil, apperr.New(apperr.NoFormat, "option has no streams")
	}
	if opt.NoAudio && !job.AllowNoAudio {
		return nil, apperr.New(apperr.NoFormat, "the source has no sound; confirm to save it without audio")
	}
	if r := job.Resume; r != nil && r.Out != "" && r.OptionID == opt.ID {
		return e.place(ctx, job, newReporter(progress, e.ProgressEvery))
	}
	// A component the option needs is leased before any media moves, so
	// nothing is downloaded for a conversion that cannot run.
	var lease *components.Lease
	if opt.Tool != "" && !(opt.Container == planner.MP3 && e.MP3 != nil) {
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
	key := job.Key
	if key == "" {
		key = newID()
	}
	work := WorkDir(job.Dir, key)
	if work == "" {
		return nil, apperr.New(apperr.Internal, "job key %q", key)
	}
	resume := job.Resume
	if resume != nil {
		switch st, err := os.Stat(work); {
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			// It may still be there: nothing is removed.
			return nil, apperr.Wrap(apperr.FolderDenied, err, "reading the job folder")
		case err != nil || !st.IsDir():
			resume = nil // nothing saved is left: a new start
		}
	}
	if resume == nil {
		os.RemoveAll(work)
		if err := os.Mkdir(work, 0o755); err != nil {
			return nil, apperr.Wrap(apperr.FolderDenied, err, "creating the job folder")
		}
	}
	e.Storage.HideWorkDir(work)
	defer func() {
		err = folderFailure(ctx, work, err)
		// The job folder holds only this job's files. It goes once the job
		// ends, and stays for a run stopped to go on later (PRD 8.2).
		if err == nil || job.Key == "" || !keeps(ctx, err) {
			os.RemoveAll(work)
		}
	}()
	if err := e.checkSpace(job.Dir, opt, resume); err != nil {
		return nil, err
	}

	rep := newReporter(progress, e.ProgressEvery)
	cp := &checkpoints{saved: job.Saved}
	paths, downloaded, refreshes, err := e.download(ctx, job, work, resume, cp, rep)
	if err != nil {
		return nil, e.reroute(ctx, job, cp.stored(), err)
	}

	var out string
	res = &Result{Downloaded: downloaded, Refreshes: refreshes}
	switch opt.Container {
	case planner.MP4, planner.M4A:
		out = filepath.Join(work, "out"+opt.Container.Ext())
		if err := fresh(ctx, out); err != nil { // a join an earlier run left unfinished starts over
			return nil, err
		}
		rep.stage(StageMuxing, 0, 0)
		_, err := mp4mux.Mux(ctx, paths, out, mp4mux.Options{
			Now:       e.Now,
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
		if job.Media.Platform != string(link.YouTube) || job.Media.Route == ytdlp.Route {
			// Only YouTube's own answer states each stream's length. Any
			// other is rounded, or that of the longer track of a file: the
			// sources' own files are the reference, for each track.
			own := expectFromSources(opt, paths)
			if job.Media.Route == ytdlp.Route || own.VideoDuration > 0 || own.AudioDuration > 0 {
				want = own
			}
		}
		res.MP4, err = mp4check.File(out, want)
		if err != nil {
			return nil, apperr.Wrap(apperr.MediaInvalid, err, "result check")
		}
		if err := confirmOffered(opt, res.MP4); err != nil {
			return nil, err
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

	rep.stage(StageFinalizing, 0, 0)
	res.Path, res.Size, err = e.name(ctx, job, out, "", cp)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// name gives the verified file out its name in the destination, in one
// move, and returns its path and size. Finalizing is not canceled: ctx only
// ends the wait for a file another program holds. The claimed name is saved
// before the move, so that a run cut off here is settled at the next start
// without a second copy (PRD 8.2.5, 10.2). When the move fails, out stays
// and the resume point tells that only its name is left to give. It keeps
// the claimed name, which may not have been released (held too, or on a
// drive that is away): claimed is that of an earlier try, "" for none, and
// is taken again while it is still empty.
func (e *Engine) name(ctx context.Context, job Job, out, claimed string, cp *checkpoints) (string, int64, error) {
	st, err := os.Stat(out)
	if err != nil {
		return "", 0, apperr.Wrap(apperr.FolderDenied, err, "reading the result")
	}
	rel, size, final := filepath.Base(out), st.Size(), claimed
	if !emptyFile(final) {
		base := fsutil.SafeName(job.Media.Title, job.Media.Platform+"-"+job.Media.ID)
		if final, err = e.Storage.Claim(job.Dir, base, job.Option.Container.Ext()); err != nil {
			cp.finalize(rel, claimed, size)
			return "", 0, apperr.Wrap(apperr.FolderDenied, err, "naming the result")
		}
	}
	cp.finalize(rel, final, size)
	if err := e.move(ctx, out, final); err != nil {
		os.Remove(final)
		return "", 0, apperr.Wrap(apperr.FolderDenied, err, "moving the result into place")
	}
	return final, size, nil
}

// emptyFile reports a claimed name nothing has moved into yet.
func emptyFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() == 0
}

// heldWaits are the pauses before each further try of a file another
// program holds, five seconds in all: a scanner reads a large file for
// longer than a small one.
var heldWaits = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond,
	600 * time.Millisecond, time.Second, 1500 * time.Millisecond, 1500 * time.Millisecond}

// whileHeld runs do, trying again for a while when it fails because another
// program (a scanner, an indexer) holds a file. ctx ends the wait.
func whileHeld(ctx context.Context, do func() error) error {
	for try := 0; ; try++ {
		err := do()
		if err == nil || try == len(heldWaits) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(heldWaits[try]):
		}
	}
}

// move puts src in place of dst. src stays until it moved.
func (e *Engine) move(ctx context.Context, src, dst string) error {
	return whileHeld(ctx, func() error { return e.Storage.Move(src, dst) })
}

// fresh removes what an earlier run left at path, for it to be written
// anew.
func fresh(ctx context.Context, path string) error {
	err := whileHeld(ctx, func() error {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
	if err != nil {
		return apperr.Wrap(apperr.FolderDenied, err, "removing an unfinished file")
	}
	return nil
}

// folderFailure tells a failure of the job folder itself from one of the
// media or of Keepin: work cannot be read (its drive went away), or a file
// in it could not be. Such a run fails with folder_denied, which keeps what
// it downloaded.
func folderFailure(ctx context.Context, work string, err error) error {
	if err == nil || ctx.Err() != nil || keeps(ctx, err) {
		return err
	}
	var pe *fs.PathError
	if errors.As(err, &pe) && strings.HasPrefix(pe.Path, work) {
		return apperr.Wrap(apperr.FolderDenied, err, "using the job folder")
	}
	if _, derr := os.ReadDir(work); derr != nil {
		return apperr.Wrap(apperr.FolderDenied, errors.Join(derr, err), "reading the job folder")
	}
	return err
}

// place ends a job whose verified result an earlier run could not move into
// place: nothing is downloaded or joined again. A result no longer there as
// it was fails with restart_needed.
func (e *Engine) place(ctx context.Context, job Job, rep *reporter) (*Result, error) {
	r := job.Resume
	out, err := finished(job.Dir, job.Key, *r)
	if err != nil {
		return nil, err
	}
	rep.stage(StageFinalizing, 0, 0)
	res := &Result{}
	for _, t := range r.Tracks {
		res.Downloaded += max(t.Stored, t.Size) // whole; yt-dlp's tell no Stored
	}
	if out == "" {
		res.Path, res.Size = r.Final, r.Size
	} else if res.Path, res.Size, err = e.name(ctx, job, out, r.Final, &checkpoints{cp: *r, saved: job.Saved}); err != nil {
		return nil, err
	}
	Discard(job.Dir, job.Key)
	return res, nil
}

// plainName reports a file name without a folder, as Checkpoint.Out is.
func plainName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\:`)
}

// finished finds the verified result of a job that stopped or failed while
// finalizing: out is its file in the job folder, "" when it has its name
// already. A result in neither place, or whose folder was deleted, fails
// with restart_needed. While the folder cannot be read nothing is known of
// it, and that fails with folder_denied.
func finished(dir, key string, cp Checkpoint) (out string, err error) {
	work := WorkDir(dir, key)
	if work == "" || !plainName(cp.Out) || cp.Final != "" && filepath.Dir(cp.Final) != filepath.Clean(dir) {
		return "", apperr.New(apperr.RestartNeeded, "no result to move into place")
	}
	out = filepath.Join(work, cp.Out)
	ost, oerr := os.Stat(out)
	var fst fs.FileInfo
	ferr := fs.ErrNotExist
	if cp.Final != "" {
		fst, ferr = os.Stat(cp.Final)
	}
	// Asked last: a file not found is gone only if its folder is there, or
	// was deleted as well.
	if _, err := os.Stat(dir); err != nil && !deleted(dir, err) {
		return "", apperr.Wrap(apperr.FolderDenied, err, "reading the destination")
	}
	switch {
	case oerr == nil && ost.Mode().IsRegular() && ost.Size() == cp.Size:
		return out, nil
	case oerr != nil && !errors.Is(oerr, fs.ErrNotExist):
		return "", apperr.Wrap(apperr.FolderDenied, oerr, "reading the result")
	case ferr != nil && !errors.Is(ferr, fs.ErrNotExist):
		return "", apperr.Wrap(apperr.FolderDenied, ferr, "reading the result")
	case oerr != nil && ferr == nil && fst.Mode().IsRegular() && fst.Size() == cp.Size:
		return "", nil
	}
	Release(dir, cp) // the empty name it claimed, not a result
	return "", apperr.New(apperr.RestartNeeded, "the finished file is gone")
}

// deleted reports whether dir, which failed to be read with err, was
// deleted, rather than on a drive that is away: its volume is there, or
// elsewhere than on Windows, where a card is a folder, the folder above it.
func deleted(dir string, err error) bool {
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	above := filepath.Dir(dir)
	if v := filepath.VolumeName(dir); v != "" {
		above = v + string(filepath.Separator)
	}
	_, err = os.Stat(above)
	return err == nil
}

// Release removes the name cp's result had claimed in dir, if nothing has
// moved into it: the file of a move that failed can be left there while
// another program holds it.
func Release(dir string, cp Checkpoint) {
	if filepath.Dir(cp.Final) == filepath.Clean(dir) && emptyFile(cp.Final) {
		os.Remove(cp.Final)
	}
}

// Settle finishes a job whose run stopped while finalizing (cp.Final
// set): the verified result was either moved into its claimed name, or is
// still in the job folder and moves now. It never makes a second copy.
// A result that is in neither place fails with restart_needed. One that
// cannot move or be read now fails with folder_denied and stays where it
// is, for a run to go on with cp.
func (e *Engine) Settle(dir, key string, cp Checkpoint) (*Result, error) {
	if cp.Final == "" {
		return nil, apperr.New(apperr.RestartNeeded, "nothing to settle")
	}
	out, err := finished(dir, key, cp)
	if err != nil {
		return nil, err
	}
	if out != "" {
		final := cp.Final
		if !emptyFile(final) {
			// The claimed name went, or was taken since: claim another.
			ext := filepath.Ext(final)
			if final, err = e.Storage.Claim(dir, strings.TrimSuffix(filepath.Base(final), ext), ext); err != nil {
				return nil, apperr.Wrap(apperr.FolderDenied, err, "naming the result")
			}
		}
		if err := fsutil.Replace(e.Storage.Move, out, final); err != nil {
			os.Remove(final)
			return nil, apperr.Wrap(apperr.FolderDenied, err, "moving the result into place")
		}
		cp.Final = final
	}
	Discard(dir, key)
	return &Result{Path: cp.Final, Size: cp.Size}, nil
}

// checkpoints keeps a run's resume point and passes each change on.
type checkpoints struct {
	mu    sync.Mutex
	cp    Checkpoint
	saved func(Checkpoint)
}

func (c *checkpoints) set(fn func(*Checkpoint)) {
	c.mu.Lock()
	fn(&c.cp)
	cp := c.cp
	cp.Tracks = append([]Track(nil), c.cp.Tracks...)
	c.mu.Unlock()
	if c.saved != nil {
		c.saved(cp)
	}
}

// stored is how much the job has on disk.
func (c *checkpoints) stored() (n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.cp.Tracks {
		n += t.Stored
	}
	return n
}

func (c *checkpoints) finalize(out, final string, size int64) {
	c.set(func(cp *Checkpoint) { cp.Out, cp.Final, cp.Size = out, final, size })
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
func (e *Engine) checkSpace(dir string, opt planner.Option, resume *Checkpoint) error {
	var need int64
	for _, s := range opt.Streams {
		need += bytesOf(s)
	}
	if resume != nil {
		for _, t := range resume.Tracks {
			need -= t.Stored // already on the disk
		}
		need = max(need, 0)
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

// download fetches the option's streams side by side into work, going on
// from resume where it is given and still holds. It returns the files,
// the bytes received and the count of URL renewals.
func (e *Engine) download(ctx context.Context, job Job, work string, resume *Checkpoint, cp *checkpoints, rep *reporter) ([]string, int64, int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	streams := job.Option.Streams
	var total int64
	for _, s := range streams {
		if bytesOf(s) <= 0 {
			total = 0
			break
		}
		total += bytesOf(s)
	}
	tracks, err := resumeTracks(job, work, resume)
	if err != nil {
		return nil, 0, 0, err
	}
	cp.set(func(c *Checkpoint) { c.OptionID, c.Tracks = job.Option.ID, tracks })
	var done int64
	for _, t := range tracks {
		done += t.Stored
	}
	rep.stage(StageDownloading, done, total)
	// Before any media moves, every stream must be served to its end. A
	// refused URL is renewed once (it may have expired); a stream refused
	// again stops the job here, with nothing downloaded, and no other
	// route is tried (PRD 6.1). The check's validators bind the transfer to
	// the representation checked; going on, they must be those the stored
	// bytes were checked against (PRD 8.2.3).
	streams = append([]platform.Stream(nil), streams...)
	validators := make([]transfer.Validators, len(streams))
	parts := make([][]transfer.Part, len(streams))
	refreshes := 0
	renew := e.renewer(job.Media, job.Renewed)
	for i, s := range streams {
		if s.Fetcher == ytdlp.Route {
			continue // yt-dlp transfers it and checks it itself
		}
		if full := max(s.Size, tracks[i].Total); full > 0 && tracks[i].Stored == full {
			validators[i] = transfer.Validators{ETag: tracks[i].ETag, LastModified: tracks[i].LastModified}
			continue // complete already
		}
		src := transfer.Source{URL: s.URL, Header: s.Header, Size: s.Size, Identity: s.Identity, DialNetwork: s.DialNetwork}
		check := func() (v transfer.Validators, err error) {
			if s.Playlist != nil {
				parts[i], err = e.Downloader.Parts(ctx, src)
				return v, err // its identity alone holds the segments together
			}
			return e.Downloader.Check(ctx, src)
		}
		v, err := check()
		if src.DialNetwork != "" && ctx.Err() == nil && apperr.Is(err, apperr.Offline) {
			// The network the device is on now may lack the IP family this
			// URL was given to. Asked over any other, the media server
			// refuses the URL, and it is renewed below.
			src.DialNetwork, streams[i].DialNetwork = "", ""
			v, err = check()
		}
		if errors.Is(err, transfer.ErrRefused) {
			refreshes++
			next, rerr := renew(ctx, s, s.URL)
			if rerr != nil {
				return nil, 0, refreshes, rerr
			}
			if next.Size != s.Size || next.Identity != s.Identity {
				return nil, 0, refreshes, apperr.New(apperr.RestartNeeded, "the renewed stream is another version")
			}
			streams[i].URL, streams[i].Header, streams[i].DialNetwork = next.URL, next.Header, next.DialNetwork
			src.URL, src.Header, src.DialNetwork = next.URL, next.Header, next.DialNetwork
			v, err = check()
		}
		if errors.Is(err, transfer.ErrRefused) {
			return nil, 0, refreshes, &apperr.Error{Code: apperr.SourceRefused,
				Detail: "the media server refused this stream beyond its start, also after renewing its URL; nothing was downloaded", Err: err}
		}
		if err != nil {
			return nil, 0, refreshes, err
		}
		if t := tracks[i]; t.Stored > 0 && (t.ETag != v.ETag || t.LastModified != v.LastModified) {
			return nil, 0, refreshes, apperr.New(apperr.RestartNeeded, "the source changed since its bytes were saved")
		}
		validators[i] = v
	}
	var mu sync.Mutex
	paths := make([]string, len(streams))
	errs := make([]error, len(streams))
	var wg sync.WaitGroup
	for i, s := range streams {
		paths[i] = filepath.Join(work, tracks[i].File)
		wg.Add(1)
		if s.Fetcher == ytdlp.Route {
			go func() {
				defer wg.Done()
				os.Remove(paths[i]) // yt-dlp's transfers start over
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
			start := tracks[i].Stored
			full := max(s.Size, tracks[i].Total) // 0 while unknown
			if full > 0 && start == full {
				return // complete already
			}
			f, err := openTrack(paths[i], start)
			if err != nil {
				errs[i] = err
				cancel()
				return
			}
			defer f.Close()
			chunk := chunkFor(s)
			if e.MaxChunk > 0 {
				chunk = min(chunk, e.MaxChunk)
			}
			src := transfer.Source{URL: s.URL, Header: s.Header, Size: full, Identity: s.Identity, Chunk: chunk, DialNetwork: s.DialNetwork, Validators: validators[i],
				Saved: func(stored, total int64, v transfer.Validators) {
					cp.set(func(c *Checkpoint) {
						c.Tracks[i].Stored, c.Tracks[i].ETag, c.Tracks[i].LastModified = stored, v.ETag, v.LastModified
						if s.Size == 0 {
							c.Tracks[i].Total = total
						}
					})
				}}
			refused := s.URL
			counted := func(ctx context.Context) (transfer.Source, error) {
				mu.Lock()
				refreshes++
				mu.Unlock()
				next, err := renew(ctx, s, refused)
				refused = next.URL
				return next, err
			}
			moved := func(k int64) {
				mu.Lock()
				done += k
				d := done
				mu.Unlock()
				rep.update(StageDownloading, d, total)
			}
			if s.Playlist != nil {
				if errs[i] = e.fetchPlaylist(ctx, src, s, parts[i], tracks[i], f, func(t Track) {
					cp.set(func(c *Checkpoint) { c.Tracks[i] = t })
				}, moved, counted); errs[i] != nil {
					cancel()
				}
				return
			}
			n, err := e.Downloader.Fetch(ctx, src, f, start, moved, counted)
			if err == nil && full > 0 && n != full {
				err = apperr.New(apperr.RestartNeeded, "downloaded %d of %d bytes", n, full)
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

// resumeTracks returns the job's tracks, with the bytes already stored
// where resume holds them for the same representation: the same option,
// each stream of the same identity and size, and a local file at least
// as long as its resume point. Anything else stops the job with
// restart_needed, the saved bytes left for the user's decision
// (PRD 8.2.2, 8.2.4).
func resumeTracks(job Job, work string, resume *Checkpoint) ([]Track, error) {
	streams := job.Option.Streams
	tracks := make([]Track, len(streams))
	for i, s := range streams {
		tracks[i] = Track{File: fmt.Sprintf("src%d.%s", i, s.Container), Identity: s.Identity, Size: s.Size}
	}
	if resume == nil || !slices.ContainsFunc(resume.Tracks, func(t Track) bool { return t.Stored > 0 }) {
		return tracks, nil // nothing saved: nothing to hold the source to
	}
	if resume.OptionID != job.Option.ID || len(resume.Tracks) != len(streams) {
		return nil, apperr.New(apperr.RestartNeeded, "the format to go on with is no longer offered")
	}
	for i, s := range streams {
		r := resume.Tracks[i]
		if r.Identity == "" {
			// Saved before yt-dlp's streams had one: the size, and then the
			// server's validators, still hold the bytes to the source.
			r.Identity = s.Identity
		}
		if r.File != tracks[i].File || r.Identity != s.Identity || r.Size != s.Size {
			return nil, apperr.New(apperr.RestartNeeded, "the source changed since its bytes were saved")
		}
		if s.Fetcher == ytdlp.Route || r.Stored <= 0 {
			continue
		}
		st, err := os.Stat(filepath.Join(work, r.File))
		if err != nil || (s.Playlist != nil) != (r.Parts != nil) || st.Size() < r.Stored || (s.Size > 0 && r.Stored > s.Size) || (r.Total > 0 && r.Stored > r.Total) {
			return nil, apperr.New(apperr.RestartNeeded, "the saved bytes are incomplete")
		}
		tracks[i] = r
	}
	return tracks, nil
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

// renewed is how long a renewal's other URLs are taken for new.
const renewed = 5 * time.Minute

// renewer returns the function that gives a stream a new URL in place of
// the refused one, by looking the media up once more (PRD 8.2). A video's
// two tracks lose their URLs together, when these expire or the device
// changes networks: one lookup then serves both. A failed one stops the
// job, and is never asked again for the other track (PRD 6.1).
func (e *Engine) renewer(m *platform.Media, renewedTo func(*platform.Media)) func(ctx context.Context, s platform.Stream, refused string) (transfer.Source, error) {
	var (
		mu      sync.Mutex
		fresh   *platform.Media
		at      time.Time
		network int64
		failed  error
	)
	return func(ctx context.Context, s platform.Stream, refused string) (transfer.Source, error) {
		read := e.reader(m)
		if read == nil {
			return transfer.Source{}, apperr.New(apperr.SourceRefused, "the media server refused the URL, and nothing here renews it")
		}
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return transfer.Source{}, err
		}
		if failed != nil {
			return transfer.Source{}, failed
		}
		now := e.networks.Load()
		if fresh != nil && network == now && time.Now().Round(0).Sub(at) < renewed {
			if src, ok := sourceOf(fresh, s); ok && src.URL != refused {
				return src, nil
			}
		}
		got, err := read(ctx)
		// A fallback asked for a better format does not matter here: the
		// stream being saved is looked for in what was read.
		if err != nil && got == nil {
			failed = err
			return transfer.Source{}, err
		}
		if got.Route == ytdlp.Route && m.Route != ytdlp.Route {
			failed = &Rerouted{Media: got}
			return transfer.Source{}, failed
		}
		fresh, at, network = got, time.Now().Round(0), now // a phone's sleep counts
		src, ok := sourceOf(fresh, s)
		if !ok {
			failed = apperr.New(apperr.RestartNeeded, "the stream is no longer offered")
			return transfer.Source{}, failed
		}
		if renewedTo != nil {
			renewedTo(got)
		}
		return src, nil
	}
}

// Rerouted ends a run of the native route that YouTube refused, by its bot
// check or its media server, once the fallback has read the video. The job
// goes on with Media in the quality chosen, and from the bytes saved where
// the streams are the same. For any other caller it is a source that
// changed.
type Rerouted struct{ Media *platform.Media }

// reroute takes a run that YouTube's media server refused, also after a
// renewal, to the fallback (owner, 2026-12-26). This happens once: Media is
// the fallback's then, and a refusal of that is final. stored is what the
// job has on disk.
func (e *Engine) reroute(ctx context.Context, job Job, stored int64, refused error) error {
	m := job.Media
	if !errors.Is(refused, transfer.ErrRefused) || ctx.Err() != nil ||
		e.YtDlp == nil || m.Platform != string(link.YouTube) || m.Route == ytdlp.Route {
		return refused
	}
	l, err := link.Parse(m.PageURL)
	if err != nil {
		return refused
	}
	got, err := e.viaYtDlp(ctx, l)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return afterRefusal(refused, err)
	}
	if stored == 0 {
		got = withoutRefused(got, job.Option)
	}
	return &Rerouted{Media: got}
}

// withoutRefused leaves out of the fallback's reading the files given to the
// client the media server just refused, which yt-dlp asks as well and which
// may be refused again. It does so where the others give the quality of opt,
// if only as a playlist. A job that has bytes of those files on disk needs
// them to go on. Sound alone stays with them: theirs is the best.
func withoutRefused(m *platform.Media, opt planner.Option) *platform.Media {
	if opt.Kind != planner.Video {
		return m
	}
	rest := *m
	rest.Streams = slices.DeleteFunc(slices.Clone(m.Streams), func(s platform.Stream) bool {
		u, err := url.Parse(s.URL)
		return err == nil && u.Query().Get("c") == youtube.ClientName
	})
	if o, ok := planner.FindAgain(planner.Options(&rest), opt.ID); !ok || o.NoAudio && !opt.NoAudio {
		return m
	}
	return &rest
}

func (r *Rerouted) Error() string {
	return "engine: the native route was refused: " + r.Unwrap().Error()
}

func (r *Rerouted) Unwrap() error {
	return apperr.New(apperr.RestartNeeded, "the fallback goes on with it")
}

// reader reads m again the way Keepin itself read it, nil when it did not.
// YouTube's bot check goes on to the fallback, as in Lookup.
func (e *Engine) reader(m *platform.Media) func(context.Context) (*platform.Media, error) {
	l, err := link.Parse(m.PageURL)
	if m.Platform == string(link.YouTube) && m.Route != ytdlp.Route {
		return func(ctx context.Context) (*platform.Media, error) {
			got, refused := e.YouTube.Fetch(ctx, m.ID)
			if e.YtDlp == nil || err != nil || apperr.RefusalOf(refused) != apperr.VerifyHuman {
				return got, refused
			}
			got, failed := e.viaYtDlp(ctx, l)
			if failed != nil && ctx.Err() == nil {
				failed = afterRefusal(refused, failed)
			}
			return got, failed
		}
	}
	if err != nil {
		return nil
	}
	if m.Route == ytdlp.Route && e.YtDlp != nil {
		return func(ctx context.Context) (*platform.Media, error) { return e.YtDlp.Fetch(ctx, l) }
	}
	r := e.Readers[link.Platform(m.Platform)]
	if r == nil {
		return nil
	}
	return func(ctx context.Context) (*platform.Media, error) { return r.Fetch(ctx, l) }
}

// sourceOf finds the same stream as s in m.
func sourceOf(m *platform.Media, s platform.Stream) (transfer.Source, bool) {
	for _, f := range m.Streams {
		if f.ID == s.ID && f.AudioTrack == s.AudioTrack && f.IsDrc == s.IsDrc {
			return transfer.Source{URL: f.URL, Header: f.Header, Size: f.Size, Identity: f.Identity, DialNetwork: f.DialNetwork}, true
		}
	}
	return transfer.Source{}, false
}

func isRefusalErr(err error) bool {
	switch apperr.CodeOf(err) {
	case apperr.SourceRefused, apperr.Restricted, apperr.RateLimited:
		return true
	}
	return false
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
