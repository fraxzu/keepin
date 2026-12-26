package engine

import (
	"context"
	"errors"
	"os"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/media/mpegts"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/transfer"
)

// bytesOf is how much a stream is expected to hold, 0 when unknown: exact
// for a file, what the source says of its tracks for a playlist.
func bytesOf(s platform.Stream) int64 {
	if s.Playlist != nil {
		return s.Playlist.Size
	}
	return s.Size
}

// openTrack opens a job's file for the bytes after start, which are all
// that is kept of it.
func openTrack(path string, start int64) (*os.File, error) {
	flag := os.O_RDWR
	if start == 0 {
		os.Remove(path) // nothing of it was confirmed
		flag |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return nil, apperr.Wrap(apperr.FolderDenied, err, "opening a download file")
	}
	if start > 0 {
		// Bytes past the resume point were never confirmed on disk.
		if err := f.Truncate(start); err != nil {
			f.Close()
			return nil, apperr.Wrap(apperr.FolderDenied, err, "trimming a download file")
		}
	}
	return f, nil
}

// fetchPlaylist gets the segments of s into f as one fragmented MP4, going
// on after those t holds. saved receives the track's new resume point after
// each segment, once its bytes are on disk. progress adds up to the size
// the source stated, by the length of what was received: the file's own
// size is known only at the end.
func (e *Engine) fetchPlaylist(ctx context.Context, src transfer.Source, s platform.Stream, parts []transfer.Part, t Track, f *os.File, saved func(Track), progress func(int64), refresh transfer.Refresh) error {
	var at mpegts.State
	if t.Stored > 0 {
		at = *t.Parts
	}
	if at.Parts > len(parts) {
		return apperr.New(apperr.RestartNeeded, "the playlist is shorter than what was saved")
	}
	var left, past time.Duration
	for _, p := range parts[at.Parts:] {
		left += p.Length
	}
	share, told := max(s.Playlist.Size-t.Stored, 0), int64(0)
	want := mpegts.Lengths{Video: s.Playlist.Video, Audio: s.Playlist.Audio}
	return e.Downloader.FetchParts(ctx, src, parts, at.Parts, func(i int, data []byte) error {
		b, next, err := at.Append(data, want)
		if errors.Is(err, mpegts.ErrUnsupported) {
			return apperr.Wrap(apperr.NoFormat, err, "reading a segment")
		}
		if err != nil {
			return apperr.Wrap(apperr.MediaInvalid, err, "reading a segment")
		}
		if _, err := f.WriteAt(b, t.Stored); err != nil {
			return transfer.WriteError(err)
		}
		if err := f.Sync(); err != nil {
			return transfer.WriteError(err)
		}
		at = next
		t.Stored += int64(len(b))
		state := at
		t.Parts = &state
		if at.Parts == len(parts) {
			t.Total = t.Stored
		}
		saved(t)
		past += parts[i].Length
		now := told + int64(len(b))
		if share > 0 && left > 0 {
			now = int64(float64(share) * float64(past) / float64(left))
		}
		progress(now - told)
		told = now
		return nil
	}, refresh)
}
