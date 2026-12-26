package transfer

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// Part is one segment of an HLS playlist.
type Part struct {
	URL    string // temporary, memory only
	Length time.Duration
}

const (
	maxPlaylist = 64 << 20
	maxPart     = 128 << 20
	// partsAhead is how many segments are asked for at once: each is made by
	// the server when asked, and takes longer to start than to arrive.
	partsAhead = 4
)

// Parts reads the playlist at src and checks that its last segment is
// served, without keeping anything: the same proof Check gives for a file.
// It returns ErrRefused when the media server refuses either.
func (d *Downloader) Parts(ctx context.Context, src Source) ([]Part, error) {
	parts, err := d.playlist(ctx, src)
	if err != nil {
		return nil, plain(err)
	}
	if _, err := d.part(ctx, src, parts[len(parts)-1]); err != nil {
		return nil, plain(err)
	}
	return parts, nil
}

// plain is finalError, with ErrRefused left for the caller to renew.
func plain(err error) error {
	if errors.Is(err, errExpired) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return finalError(err)
}

// FetchParts gets the segments of src from number start on, and gives each
// to store, in their order. parts is the playlist as Parts returned it. A
// refused URL is renewed as Fetch does; the new playlist must be cut the
// same way.
func (d *Downloader) FetchParts(ctx context.Context, src Source, parts []Part, start int, store func(part int, data []byte) error, refresh Refresh) error {
	next := start
	for refreshes := 0; ; refreshes++ {
		err := d.fetchParts(ctx, src, parts, &next, store)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, errExpired) {
			return plain(err)
		}
		if refresh == nil || refreshes >= d.MaxRefresh {
			return apperr.Wrap(apperr.SourceRefused, err, "media server refused the download")
		}
		renewed, err := refresh(ctx)
		if err != nil {
			return err
		}
		if renewed.Identity != src.Identity {
			return apperr.New(apperr.RestartNeeded, "the refreshed source is another version")
		}
		again, err := d.playlist(ctx, renewed)
		if errors.Is(err, errExpired) {
			return apperr.Wrap(apperr.SourceRefused, err, "media server refused the download")
		}
		if err != nil {
			return plain(err)
		}
		if !sameCut(parts, again) {
			return apperr.New(apperr.RestartNeeded, "the refreshed playlist is cut another way")
		}
		src, parts = renewed, again
	}
}

func sameCut(a, b []Part) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Length != b[i].Length {
			return false
		}
	}
	return true
}

// fetchParts gets segments until one fails; next counts those stored.
func (d *Downloader) fetchParts(ctx context.Context, src Source, parts []Part, next *int, store func(int, []byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		data []byte
		err  error
	}
	var queue []chan answer
	for *next < len(parts) {
		for len(queue) < partsAhead && *next+len(queue) < len(parts) {
			ch, p := make(chan answer, 1), parts[*next+len(queue)]
			queue = append(queue, ch)
			go func() {
				data, err := d.part(ctx, src, p)
				ch <- answer{data, err}
			}()
		}
		a := <-queue[0]
		queue = queue[1:]
		if a.err != nil {
			return a.err
		}
		if err := store(*next, a.data); err != nil {
			return err
		}
		*next++
	}
	return nil
}

func (d *Downloader) part(ctx context.Context, src Source, p Part) ([]byte, error) {
	return d.whole(ctx, src, p.URL, maxPart)
}

// playlist reads the list of segments of a finished video.
func (d *Downloader) playlist(ctx context.Context, src Source) ([]Part, error) {
	raw, err := d.whole(ctx, src, src.URL, maxPlaylist)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(src.URL)
	if err != nil {
		return nil, apperr.New(apperr.Internal, "a source URL that does not parse")
	}
	bad := func(why string) ([]Part, error) {
		return nil, apperr.New(apperr.NoFormat, "the playlist %s", why)
	}
	var (
		parts  []Part
		length time.Duration
		ended  bool
	)
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, 1<<20)
	for first := true; sc.Scan(); first = false {
		l := strings.TrimSpace(sc.Text())
		tag, value, _ := strings.Cut(l, ":")
		switch {
		case first && l != "#EXTM3U":
			return bad("is none")
		case l == "":
		case tag == "#EXTINF":
			value, _, _ = strings.Cut(value, ",")
			s, err := strconv.ParseFloat(value, 64)
			if err != nil || !(s >= 0 && s < 86400) {
				return bad("has a segment of no length")
			}
			length = time.Duration(s * float64(time.Second))
		case tag == "#EXT-X-ENDLIST":
			ended = true
		case tag == "#EXT-X-KEY" && !strings.Contains(value, "METHOD=NONE"):
			return nil, apperr.New(apperr.Restricted, "the media is protected (encrypted)")
		case tag == "#EXT-X-MAP", tag == "#EXT-X-BYTERANGE", tag == "#EXT-X-DISCONTINUITY", tag == "#EXT-X-STREAM-INF":
			return bad("is of a kind Keepin does not read: " + tag)
		case l[0] == '#':
		default:
			u, err := base.Parse(l)
			if err != nil || u.Scheme != base.Scheme || u.Host == "" {
				return bad("names a segment elsewhere")
			}
			parts = append(parts, Part{URL: u.String(), Length: length})
			length = 0
		}
	}
	if sc.Err() != nil || len(parts) == 0 {
		return bad("has no segments")
	}
	if !ended {
		return bad("has no end")
	}
	return parts, nil
}

// whole gets a small file in one answer, trying again after a passing
// failure as Fetch does. Nothing of an answer cut short is kept.
func (d *Downloader) whole(ctx context.Context, src Source, from string, limit int64) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		b, err := d.wholeOnce(ctx, src, from, limit)
		var tr *transient
		if err == nil || !errors.As(err, &tr) || attempt >= len(d.Backoff) {
			return b, err
		}
		if tr.after > d.MaxRetryAfter {
			return nil, &apperr.Error{Code: apperr.RateLimited, Detail: "the server asked to wait before retrying",
				RetryAfter: int((tr.after + time.Second - 1) / time.Second), Err: tr.err}
		}
		if err := d.sleep(ctx, max(d.Backoff[attempt], tr.after)); err != nil {
			return nil, err
		}
	}
}

func (d *Downloader) wholeOnce(ctx context.Context, src Source, from string, limit int64) ([]byte, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, from, nil)
	if err != nil {
		return nil, apperr.New(apperr.Internal, "a source URL that does not parse")
	}
	for k, v := range src.Header {
		req.Header[k] = v
	}
	req.Header.Del("Accept-Encoding") // left to the HTTP client, which undoes it
	res, err := d.clientFor(src.DialNetwork).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &transient{err: apperr.Wrap(apperr.Offline, stripURL(err), "requesting a segment")}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusOK:
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusGone:
		return nil, errExpired
	case res.StatusCode == http.StatusNotFound:
		return nil, apperr.New(apperr.Unavailable, "media server answered 404")
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, &apperr.Error{Code: apperr.RateLimited, Detail: "media server answered 429", RetryAfter: int(retryAfter(res.Header).Seconds())}
	case res.StatusCode >= 500:
		return nil, &transient{err: apperr.New(apperr.Offline, "media server answered %d", res.StatusCode), after: retryAfter(res.Header)}
	default:
		return nil, apperr.New(apperr.Internal, "media server answered %d", res.StatusCode)
	}
	stall := d.Stall
	if stall <= 0 {
		stall = 30 * time.Second
	}
	var stalled atomic.Bool
	timer := time.AfterFunc(stall, func() { stalled.Store(true); cancel() })
	defer timer.Stop()
	var out bytes.Buffer
	buf := make([]byte, 64<<10)
	for {
		n, err := res.Body.Read(buf)
		timer.Reset(stall)
		out.Write(buf[:n])
		switch {
		case int64(out.Len()) > limit:
			return nil, apperr.New(apperr.NoFormat, "a segment is too large")
		case err == io.EOF:
			trace("segment (%s): HTTP %d, %d bytes", src.Identity, res.StatusCode, out.Len())
			return out.Bytes(), nil
		case err == nil:
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case stalled.Load():
			return nil, &transient{err: apperr.New(apperr.Offline, "no data for %s", stall)}
		default:
			return nil, &transient{err: apperr.Wrap(apperr.Offline, stripURL(err), "reading a segment")}
		}
	}
}
