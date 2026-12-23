package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp3check"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mp4probe"
	"keepin.my.id/desktop/internal/media/webm"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/tool"
	"keepin.my.id/desktop/internal/transfer"
)

// toMP3 converts the downloaded audio to MP3 with FFmpeg, or with the host's
// own converter where it has one (PRD 6.2, 7.1). Either only ever reads
// audio: an MP4 source's sound is first taken out natively into an M4A, and
// a WebM source holds Opus only. One conversion
// runs at a time (PRD 8.1). The result must be a whole MP3 as long as its
// source.
func (e *Engine) toMP3(ctx context.Context, ffmpeg *components.Lease, opt planner.Option, src, work string, rep *reporter) (string, *mp3check.Report, error) {
	in, ref := src, time.Duration(0)
	switch opt.Streams[0].Container {
	case "mp4":
		in = filepath.Join(work, "audio.m4a")
		os.Remove(in) // what an earlier run left unfinished starts over
		rep.stage(StageMuxing, 0, 0)
		if _, err := mp4mux.Mux(ctx, []string{src}, in, mp4mux.Options{Audio: true, AudioOnly: true,
			Progress: func(done, total int64) { rep.update(StageMuxing, done, total) }}); err != nil {
			return "", nil, muxError(ctx, err)
		}
		chk, err := mp4check.File(in, mp4check.Expect{Audio: true})
		if err != nil {
			return "", nil, apperr.Wrap(apperr.MediaInvalid, err, "the separated audio")
		}
		if chk.Video() != nil {
			return "", nil, apperr.New(apperr.Internal, "the audio to convert holds video")
		}
		ref = chk.Audio().Duration
	case "webm":
		chk, err := webm.File(src, "A_OPUS", 0, 0)
		if err != nil {
			return "", nil, apperr.Wrap(apperr.MediaInvalid, err, "the Opus source")
		}
		ref = chk.Duration
	default:
		return "", nil, apperr.New(apperr.NoFormat, "no audio source for MP3")
	}

	e.convertOnce.Do(func() { e.converting = make(chan struct{}, 1) })
	select {
	case e.converting <- struct{}{}:
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	defer func() { <-e.converting }()

	out := filepath.Join(work, "out.mp3")
	os.Remove(out) // an earlier run's output goes first
	total := ref.Microseconds()
	rep.stage(StageConverting, 0, total)
	progress := func(us int64) { rep.update(StageConverting, min(us, total), total) }
	var err error
	if e.MP3 != nil {
		err = hostMP3(ctx, e.MP3, in, out, progress)
	} else {
		err = e.ffmpegMP3(ctx, ffmpeg, in, out, work, progress)
	}
	if err != nil {
		return "", nil, err
	}
	rep.flush(StageConverting, total, total)
	rep.stage(StageVerifying, 0, 0)
	chk, err := mp3check.File(out, ref, 500*time.Millisecond)
	if err != nil {
		return "", nil, apperr.Wrap(apperr.MediaInvalid, err, "result check")
	}
	if err := syncFile(out); err != nil {
		return "", nil, muxError(ctx, err)
	}
	return out, chk, nil
}

// syncFile puts a file another writer closed on the disk, so that a power
// loss after the job is done does not leave it empty.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// hostMP3 converts with the host's own converter.
func hostMP3(ctx context.Context, convert ConvertMP3, in, out string, progress func(us int64)) error {
	err := convert(ctx, in, out, progress)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, syscall.ENOSPC):
		return apperr.Wrap(apperr.DiskFull, err, "writing the MP3")
	}
	return apperr.Wrap(apperr.MediaInvalid, err, "converting to MP3")
}

func (e *Engine) ffmpegMP3(ctx context.Context, ffmpeg *components.Lease, in, out, work string, progress func(us int64)) error {
	stderr := &tool.Limited{Max: 16 << 10}
	err := e.Runner.Run(ctx, tool.Command{
		Path: ffmpeg.Exe,
		Args: []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "error", "-n",
			"-i", in, "-map", "0:a:0", "-vn", "-sn", "-dn", "-map_metadata", "-1",
			"-c:a", "libmp3lame", "-q:a", "2", "-f", "mp3", "-progress", "pipe:1", out},
		Dir: work, Stdout: &ffProgress{fn: progress}, Stderr: stderr,
	})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *tool.ExitError
	if errors.As(err, &exit) {
		return apperr.New(apperr.MediaInvalid, "FFmpeg could not convert the audio (exit %d)", exit.Code)
	}
	return apperr.Wrap(apperr.Internal, err, "running FFmpeg")
}

// ffProgress reads FFmpeg's -progress lines ("out_time_us=1234").
type ffProgress struct {
	fn   func(us int64)
	line []byte
}

func (p *ffProgress) Write(b []byte) (int, error) {
	for _, c := range b {
		if c != '\n' {
			if len(p.line) < 256 {
				p.line = append(p.line, c)
			}
			continue
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(string(p.line)), "out_time_us="); ok {
			if us, err := strconv.ParseInt(v, 10, 64); err == nil && us >= 0 {
				p.fn(us)
			}
		}
		p.line = p.line[:0]
	}
	return len(b), nil
}

// expectFromSources takes the result's reference lengths from the
// downloaded sources' own files, for media whose stated lengths are
// rounded (read through yt-dlp). A source that cannot be read leaves no
// reference; mp4check still holds each track to the other's.
func expectFromSources(opt planner.Option, paths []string) mp4check.Expect {
	want := mp4check.Expect{Video: opt.Kind == planner.Video, Audio: !opt.NoAudio}
	for _, p := range paths {
		info, err := probeFile(p)
		if err != nil {
			continue
		}
		if want.Video && info.Video != nil && want.VideoDuration == 0 {
			want.VideoDuration = info.Video.Duration
		}
		if want.Audio && info.Audio != nil && want.AudioDuration == 0 {
			want.AudioDuration = info.Audio.Duration
		}
	}
	return want
}

// probeFile reads a local MP4's moov.
func probeFile(path string) (*mp4probe.Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return mp4probe.Probe(context.Background(), func(ctx context.Context, off, n int64) ([]byte, int64, error) {
		b := make([]byte, n)
		k, err := f.ReadAt(b, off)
		if err != nil && err != io.EOF {
			return nil, 0, err
		}
		return b[:k], st.Size(), nil
	})
}

// ytdlpRefresher reads the media through yt-dlp again for a new URL of the
// same format, when the old one expired (PRD 8.2).
func (e *Engine) ytdlpRefresher(m *platform.Media, s platform.Stream) transfer.Refresh {
	if e.YtDlp == nil {
		return nil
	}
	return func(ctx context.Context) (transfer.Source, error) {
		l, err := link.Parse(m.PageURL)
		if err != nil {
			return transfer.Source{}, err
		}
		fresh, err := e.YtDlp.Fetch(ctx, l)
		if err != nil {
			return transfer.Source{}, err
		}
		for _, f := range fresh.Streams {
			if f.ID == s.ID {
				return transfer.Source{URL: f.URL, Header: f.Header, Size: f.Size, Identity: f.Identity, DialNetwork: f.DialNetwork}, nil
			}
		}
		return transfer.Source{}, apperr.New(apperr.RestartNeeded, "the format is no longer offered")
	}
}

// fetchWithYtDlp has yt-dlp transfer a stream that only its client is
// served (platform.Stream.Fetcher). progress receives byte increments. The
// file must have the size the platform stated, when it stated one.
func (e *Engine) fetchWithYtDlp(ctx context.Context, m *platform.Media, s platform.Stream, dst string, progress func(int64)) error {
	if e.YtDlp == nil {
		return apperr.NeedTool(string(components.YtDlp), "the stream is transferred by yt-dlp")
	}
	var last int64
	err := e.YtDlp.Download(ctx, m.PageURL, s.ID, dst, func(done, total int64) {
		if done > last {
			progress(done - last)
			last = done
		}
	})
	if err != nil {
		return err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return apperr.Wrap(apperr.MediaInvalid, err, "yt-dlp wrote no file")
	}
	if st.Size() > last {
		progress(st.Size() - last)
	}
	if s.Size > 0 && st.Size() != s.Size {
		return apperr.New(apperr.RestartNeeded, "yt-dlp wrote %d of %d bytes", st.Size(), s.Size)
	}
	return nil
}
