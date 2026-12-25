// Package transfer downloads a media source to a local file in ranged
// chunks (PRD 7.1 and 8.2): bounded memory, cancellation through the
// context, retries of transient failures, and appending only bytes whose
// 206 response matches the expected position, total and source identity
// (RFC 9110 section 14).
package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// DefaultChunk is the size of one ranged request. YouTube's media servers
// refuse unranged requests of some clients and serve ranges of this size
// at full speed.
const DefaultChunk = 10 << 20

// Source is what to download. URL and Header are temporary and live in
// memory only.
type Source struct {
	URL    string
	Header http.Header
	// Size is the total size in bytes; 0 when unknown, then learned from
	// the first Content-Range.
	Size int64
	// Identity is a strong marker of the source version; a refreshed URL
	// must serve the same one.
	Identity string
	// Chunk overrides the downloader's range size for this source; 0 keeps
	// the default.
	Chunk int64
	// DialNetwork, when set ("tcp4" or "tcp6"), pins requests for this
	// source to that IP family.
	DialNetwork string
	// Validators are the server's validators of the representation. Set,
	// every response must carry the same ones; empty, the first response's
	// are taken (RFC 9110 sections 8.8 and 14).
	Validators
	// Saved, when set, is called after a range, or what came of one cut
	// off or stopped, is written and synced to disk, with the bytes now
	// stored, the total size (learned from the first Content-Range when
	// Size was 0) and the validators they were checked against: a resume
	// point that never runs ahead of the data (PRD 8.2.1).
	Saved func(stored, total int64, v Validators)
	// whole tells that the last answer was the whole file, not a range:
	// nothing can be added later to what is left of one cut off.
	whole bool
}

// Validators identify one representation of a resource, as its server
// labels it.
type Validators struct {
	ETag         string
	LastModified string
}

// match compares the validators of a response with the expected ones and
// learns those not known yet. A validator the server stops sending, or
// starts sending only after the first response, cannot prove that the
// bytes belong together, and fails too.
func (v *Validators) match(h http.Header, first bool) error {
	etag, lm := h.Get("ETag"), h.Get("Last-Modified")
	check := func(name string, want *string, got string) error {
		switch {
		case *want == "" && first:
			*want = got
		case *want != got:
			return apperr.New(apperr.RestartNeeded, "the source's %s changed during the transfer", name)
		}
		return nil
	}
	if err := check("ETag", &v.ETag, etag); err != nil {
		return err
	}
	return check("Last-Modified", &v.LastModified, lm)
}

// Refresh returns a new URL for the same source when the media server
// refused the old one (expired, or refused as YouTube sometimes refuses a
// URL it just gave). It must return the same size and identity, else the
// download cannot safely go on.
type Refresh func(ctx context.Context) (Source, error)

// Downloader fetches sources.
type Downloader struct {
	HTTP  *http.Client
	Chunk int64
	// Backoff lists the waits before each retry of a transient failure
	// (PRD 8.2: two retries, after 2 and 8 seconds).
	Backoff []time.Duration
	// MaxRetryAfter is the longest Retry-After the downloader waits out
	// itself. A server asking for longer gets its full wait: the download
	// stops with rate_limited and the wait in RetryAfter, for the caller to
	// show and schedule (PRD 8.2). It never shortens the server's wait.
	MaxRetryAfter time.Duration
	// MaxRefresh is how many times one source's URL is renewed after the
	// media server refused it (PRD 8.2: once, for an expired URL).
	MaxRefresh int
	// Sleep waits, or returns early with ctx's error; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
	// EndWait bounds the wait for a range answer's end once all its bytes
	// arrived: a chunked answer must still close cleanly.
	EndWait time.Duration
	// Stall bounds the wait for the next bytes of an answer. A network
	// that disappears without closing the connection (a phone losing its
	// signal, a router losing its line) otherwise leaves a read waiting,
	// and the download never learns it is offline.
	Stall time.Duration

	mu      sync.Mutex
	clients map[string]*http.Client
}

// clientFor returns an HTTP client for network ("", "tcp4", or "tcp6").
func (d *Downloader) clientFor(network string) *http.Client {
	if network != "tcp4" && network != "tcp6" {
		return d.HTTP
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.clients[network]; ok {
		return c
	}
	tr, ok := d.HTTP.Transport.(*http.Transport)
	if !ok {
		return d.HTTP
	}
	tr2 := tr.Clone()
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	tr2.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, addr)
	}
	c := *d.HTTP
	c.Transport = tr2
	if d.clients == nil {
		d.clients = map[string]*http.Client{}
	}
	d.clients[network] = &c
	return &c
}

// CloseIdleConnections closes idle connections on the default and per-family
// HTTP clients.
func (d *Downloader) CloseIdleConnections() {
	if d.HTTP != nil {
		d.HTTP.CloseIdleConnections()
	}
	d.mu.Lock()
	for _, c := range d.clients {
		c.CloseIdleConnections()
	}
	d.mu.Unlock()
}

// New returns a downloader with the PRD's defaults.
func New(client *http.Client) *Downloader {
	return &Downloader{
		HTTP:          client,
		Chunk:         DefaultChunk,
		Backoff:       []time.Duration{2 * time.Second, 8 * time.Second},
		MaxRetryAfter: 60 * time.Second, // longer waits go back to the caller
		MaxRefresh:    1,
		EndWait:       10 * time.Second,
		Stall:         30 * time.Second,
	}
}

func (d *Downloader) sleep(ctx context.Context, dur time.Duration) error {
	if d.Sleep != nil {
		return d.Sleep(ctx, dur)
	}
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// transient is a failure worth retrying, with the wait the server asked.
type transient struct {
	err   error
	after time.Duration
}

func (t *transient) Error() string { return t.err.Error() }
func (t *transient) Unwrap() error { return t.err }

// expired marks a URL the server refuses (403, 410): refresh it once.
var errExpired = errors.New("media server refused the URL")

// Fetch downloads src into dst, from offset start (the bytes already in
// dst, which must hold exactly start bytes). progress is called with each
// count of bytes written. It returns the total size.
func (d *Downloader) Fetch(ctx context.Context, src Source, dst *os.File, start int64, progress func(int64), refresh Refresh) (int64, error) {
	if _, err := dst.Seek(start, io.SeekStart); err != nil {
		return 0, apperr.Wrap(apperr.Internal, err, "seeking the destination")
	}
	off := start
	refreshes := 0
	// The first response may set validators unless the caller knows them
	// (from Check, or from a download being resumed).
	first := src.ETag == "" && src.LastModified == ""
	chunk := d.Chunk
	if src.Chunk > 0 {
		chunk = src.Chunk
	}
	if chunk <= 0 {
		chunk = DefaultChunk
	}
	buf := make([]byte, 256<<10)
	for src.Size == 0 || off < src.Size {
		var err error
		for attempt := 0; ; attempt++ {
			var n int64
			n, err = d.chunk(ctx, &src, dst, off, chunk, buf, progress, first)
			off += n
			if n > 0 {
				first = false
			}
			if src.Saved != nil && n > 0 && (err == nil || !src.whole) {
				if serr := dst.Sync(); serr == nil {
					src.Saved(off, src.Size, src.Validators)
				} else if err == nil || ctx.Err() == nil {
					// Never gone on from: a later sync that succeeds would
					// not tell that these bytes are lost.
					return off, writeError(serr)
				}
			}
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return off, ctx.Err()
			}
			if errors.Is(err, errExpired) && refresh != nil && refreshes < d.MaxRefresh {
				refreshes++
				if refreshes > 1 {
					if serr := d.sleep(ctx, time.Second); serr != nil {
						return off, serr
					}
				}
				next, rerr := refresh(ctx)
				if rerr != nil {
					return off, rerr
				}
				// A size not stated on one side (0) is no change of size: the
				// one known stays, and every 206 is still held to it and to
				// the validators (reviews of Phase 4).
				if next.Size != 0 && src.Size != 0 && next.Size != src.Size || next.Identity != src.Identity {
					return off, apperr.New(apperr.RestartNeeded, "the refreshed source is another version")
				}
				if next.Size == 0 {
					next.Size = src.Size
				}
				// The renewed URL must serve the same representation. It keeps its
				// own DialNetwork: it was given to an address of that IP family.
				next.Chunk, next.Validators, next.Saved, next.whole = src.Chunk, src.Validators, src.Saved, src.whole
				src = next
				attempt = -1
				continue
			}
			if errors.Is(err, errExpired) {
				return off, apperr.Wrap(apperr.SourceRefused, err, "media server refused the download")
			}
			var tr *transient
			if !errors.As(err, &tr) {
				return off, finalError(err)
			}
			if tr.after > d.MaxRetryAfter {
				// The server's wait is longer than a job waits in place: it
				// goes back whole, never shortened.
				return off, &apperr.Error{Code: apperr.RateLimited, Detail: "the server asked to wait before retrying",
					RetryAfter: int((tr.after + time.Second - 1) / time.Second), Err: tr.err}
			}
			if attempt >= len(d.Backoff) {
				return off, finalError(err)
			}
			wait := max(d.Backoff[attempt], tr.after)
			if serr := d.sleep(ctx, wait); serr != nil {
				return off, serr
			}
		}
		if src.Size == 0 {
			return off, apperr.New(apperr.Internal, "server told no total size")
		}
	}
	if err := dst.Sync(); err != nil {
		return off, writeError(err)
	}
	return off, nil
}

// finalError turns an exhausted transient failure into its code.
func finalError(err error) error {
	var tr *transient
	if errors.As(err, &tr) {
		err = tr.err
	}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return err
	}
	return apperr.Wrap(apperr.Offline, err, "download interrupted")
}

// chunk fetches one range at off into dst and returns the bytes written.
func (d *Downloader) chunk(ctx context.Context, src *Source, dst *os.File, off, size int64, buf []byte, progress func(int64), first bool) (int64, error) {
	end := off + size - 1
	if src.Size > 0 && end >= src.Size {
		end = src.Size - 1
	}
	// The request has its own context, so that the wait for its answer's
	// end can be bounded without canceling the download.
	reqCtx, cancelReq := context.WithCancel(ctx)
	defer cancelReq()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src.URL, nil)
	if err != nil {
		return 0, apperr.New(apperr.Internal, "a source URL that does not parse")
	}
	for k, v := range src.Header {
		req.Header[k] = v
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, end))
	// Byte ranges of a compressed representation would not line up.
	req.Header.Set("Accept-Encoding", "identity")
	res, err := d.clientFor(src.DialNetwork).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &transient{err: apperr.Wrap(apperr.Offline, stripURL(err), "requesting a range")}
	}
	defer res.Body.Close()
	trace("range %d-%d of %d (%s): HTTP %d %s", off, end, src.Size, src.Identity, res.StatusCode, res.Proto)
	src.whole = res.StatusCode == http.StatusOK
	var want int64
	switch res.StatusCode {
	case http.StatusPartialContent:
		first, last, total, ok := parseContentRange(res.Header.Get("Content-Range"))
		switch {
		case !ok:
			return 0, apperr.New(apperr.RestartNeeded, "206 without a valid Content-Range")
		case first != off:
			return 0, apperr.New(apperr.RestartNeeded, "206 at position %d, expected %d", first, off)
		case src.Size > 0 && total != src.Size:
			return 0, apperr.New(apperr.RestartNeeded, "source size changed from %d to %d", src.Size, total)
		case total <= 0 || last < first || last >= total:
			return 0, apperr.New(apperr.RestartNeeded, "206 with an inconsistent Content-Range")
		}
		if src.Size == 0 {
			src.Size = total
		}
		want = last - first + 1
		if res.ContentLength >= 0 && res.ContentLength != want {
			return 0, apperr.New(apperr.RestartNeeded, "206 with Content-Length %d for a range of %d bytes", res.ContentLength, want)
		}
	case http.StatusOK:
		// A whole-file answer can start a download, never extend one.
		if off != 0 {
			return 0, apperr.New(apperr.RestartNeeded, "server answered 200 to a ranged request")
		}
		if res.ContentLength <= 0 || src.Size > 0 && res.ContentLength != src.Size {
			return 0, apperr.New(apperr.RestartNeeded, "200 answer of an unknown or changed size")
		}
		src.Size = res.ContentLength
		want = res.ContentLength
	case http.StatusForbidden, http.StatusGone:
		return 0, errExpired
	case http.StatusNotFound:
		return 0, apperr.New(apperr.Unavailable, "media server answered 404")
	case http.StatusRequestedRangeNotSatisfiable:
		return 0, apperr.New(apperr.RestartNeeded, "media server answered 416")
	case http.StatusTooManyRequests:
		return 0, &apperr.Error{Code: apperr.RateLimited, Detail: "media server answered 429", RetryAfter: int(retryAfter(res.Header).Seconds())}
	default:
		if res.StatusCode >= 500 {
			return 0, &transient{err: apperr.New(apperr.Offline, "media server answered %d", res.StatusCode), after: retryAfter(res.Header)}
		}
		return 0, apperr.New(apperr.Internal, "media server answered %d", res.StatusCode)
	}
	// Bytes of another representation are never appended (RFC 9110 14.3).
	if err := src.Validators.match(res.Header, first); err != nil {
		return 0, err
	}
	var written int64
	body := io.LimitReader(res.Body, want)
	stall := d.Stall
	if stall <= 0 {
		stall = 30 * time.Second
	}
	// The timer runs only while a read waits, so a slow disk is no stall.
	var stalled atomic.Bool
	timer := time.AfterFunc(stall, func() {
		stalled.Store(true)
		cancelReq()
	})
	defer timer.Stop()
	for written < want {
		timer.Reset(stall)
		n, rerr := body.Read(buf)
		timer.Stop()
		if n > 0 {
			m, werr := dst.Write(buf[:n])
			written += int64(m)
			if m > 0 && progress != nil {
				progress(int64(m))
			}
			if werr != nil {
				return written, writeError(werr)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return written, ctx.Err()
			}
			if stalled.Load() {
				// Not wrapped: the canceled request is no canceled download.
				return written, &transient{err: apperr.New(apperr.Offline, "no data for %s", stall)}
			}
			return written, &transient{err: apperr.Wrap(apperr.Offline, stripURL(rerr), "reading a range")}
		}
	}
	if written != want {
		return written, &transient{err: apperr.New(apperr.Offline, "range cut short: %d of %d bytes", written, want)}
	}
	// The answer must end right after the bytes asked for. A chunked answer
	// that loses its final chunk, or one that carries more bytes, is not
	// one complete answer: its bytes are taken back, the file returns to
	// the range's start, and the progress with it (review of Phase 1 R2).
	if err := d.endOfAnswer(ctx, cancelReq, res.Body); err != nil {
		if rerr := rollback(dst, off, written, progress); rerr != nil {
			return 0, rerr
		}
		return 0, err
	}
	return written, nil
}

// endOfAnswer waits, at most EndWait, for the body to end cleanly.
func (d *Downloader) endOfAnswer(ctx context.Context, cancelReq context.CancelFunc, body io.Reader) error {
	wait := d.EndWait
	if wait <= 0 {
		wait = 10 * time.Second
	}
	timer := time.AfterFunc(wait, cancelReq)
	defer timer.Stop()
	var one [1]byte
	n, err := io.ReadAtLeast(body, one[:], 1)
	switch {
	case n > 0:
		return apperr.New(apperr.RestartNeeded, "range answer carries more bytes than asked for")
	case err == io.EOF:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	// Not wrapped: the wait's own cancellation is no canceled download.
	return &transient{err: apperr.New(apperr.Offline, "range answer did not end cleanly: %v", stripURL(err))}
}

// rollback removes the bytes a range wrote from off on, and reports them
// back to the progress as negative.
func rollback(dst *os.File, off, written int64, progress func(int64)) error {
	if err := dst.Truncate(off); err != nil {
		return writeError(err)
	}
	if _, err := dst.Seek(off, io.SeekStart); err != nil {
		return apperr.Wrap(apperr.Internal, err, "seeking the destination")
	}
	if written > 0 && progress != nil {
		progress(-written)
	}
	return nil
}

// writeError maps a failed write: a full disk has its own code.
func writeError(err error) error {
	if isDiskFull(err) {
		return apperr.Wrap(apperr.DiskFull, err, "writing the download")
	}
	return apperr.Wrap(apperr.FolderDenied, err, "writing the download")
}

func isDiskFull(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		// ERROR_HANDLE_DISK_FULL (39), ERROR_DISK_FULL (112), ENOSPC.
		return errno == 39 || errno == 112 || errno == syscall.ENOSPC
	}
	return false
}

// stripURL removes the request URL, which carries signed parameters and
// the user's address, from a transport error.
func stripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// parseContentRange reads "bytes first-last/total".
func parseContentRange(v string) (first, last, total int64, ok bool) {
	unit, rest, found := strings.Cut(strings.TrimSpace(v), " ")
	if !found || !strings.EqualFold(unit, "bytes") {
		return 0, 0, 0, false
	}
	rng, tot, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	a, b, found := strings.Cut(rng, "-")
	if !found {
		return 0, 0, 0, false
	}
	var err error
	if first, err = strconv.ParseInt(a, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if last, err = strconv.ParseInt(b, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if total, err = strconv.ParseInt(tot, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	return first, last, total, true
}

func retryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return 0
}

// ErrRefused is returned by Check when the media server refuses the URL.
var ErrRefused = errExpired

// Check asks for the last byte of a source of known size (the first byte
// when the size is unknown) without writing anything, and returns the
// server's validators, which the download then requires. YouTube's media
// servers serve some sessions only the first minute or so of a stream and
// refuse the rest; asking for the end reveals that before any media is
// downloaded. It returns ErrRefused for 403 and 410, and fails for an
// answer that does not hold exactly the byte asked for.
func (d *Downloader) Check(ctx context.Context, src Source) (Validators, error) {
	pos := int64(0)
	if src.Size > 0 {
		pos = src.Size - 1
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return Validators{}, apperr.New(apperr.Internal, "a source URL that does not parse")
	}
	for k, v := range src.Header {
		req.Header[k] = v
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", pos, pos))
	req.Header.Set("Accept-Encoding", "identity")
	res, err := d.clientFor(src.DialNetwork).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Validators{}, ctx.Err()
		}
		return Validators{}, apperr.Wrap(apperr.Offline, stripURL(err), "checking the source")
	}
	defer res.Body.Close()
	trace("check byte %d of %d (%s): HTTP %d", pos, src.Size, src.Identity, res.StatusCode)
	v := Validators{ETag: res.Header.Get("ETag"), LastModified: res.Header.Get("Last-Modified")}
	switch res.StatusCode {
	case http.StatusPartialContent:
		first, last, total, ok := parseContentRange(res.Header.Get("Content-Range"))
		switch {
		case !ok || first != pos || last != pos:
			return Validators{}, apperr.New(apperr.RestartNeeded, "check answered another range than byte %d", pos)
		case src.Size > 0 && total != src.Size:
			return Validators{}, apperr.New(apperr.RestartNeeded, "check found size %d, expected %d", total, src.Size)
		}
		// A length the server states must be the one byte asked for, and
		// the body must end cleanly after it: a byte followed by a cut
		// connection or a missing final chunk is no answer (R2-02).
		if res.ContentLength >= 0 && res.ContentLength != 1 {
			return Validators{}, apperr.New(apperr.RestartNeeded, "check answered Content-Length %d, expected 1", res.ContentLength)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 2))
		if err != nil {
			if ctx.Err() != nil {
				return Validators{}, ctx.Err()
			}
			return Validators{}, apperr.Wrap(apperr.Offline, stripURL(err), "check answer cut short")
		}
		if len(b) != 1 {
			return Validators{}, apperr.New(apperr.RestartNeeded, "check answered %d bytes, expected 1", len(b))
		}
		return v, nil
	case http.StatusOK:
		// The server ignored the range: only an answer of the whole, known
		// size counts, and it is not read.
		if src.Size <= 0 || res.ContentLength != src.Size {
			return Validators{}, apperr.New(apperr.RestartNeeded, "check answered 200 of %d bytes, expected %d", res.ContentLength, src.Size)
		}
		return v, nil
	case http.StatusForbidden, http.StatusGone:
		return Validators{}, ErrRefused
	case http.StatusNotFound:
		return Validators{}, apperr.New(apperr.Unavailable, "media server answered 404")
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return Validators{}, &apperr.Error{Code: apperr.RateLimited, Detail: fmt.Sprintf("media server answered %d", res.StatusCode),
			RetryAfter: int((retryAfter(res.Header) + time.Second - 1) / time.Second)}
	}
	return Validators{}, apperr.New(apperr.Offline, "media server answered %d", res.StatusCode)
}

// tracing is on when KEEPIN_TRACE=1: it prints each range's status, never
// the URL, which carries signed parameters (PRD 10.3).
var tracing = os.Getenv("KEEPIN_TRACE") == "1"

func trace(format string, args ...any) {
	if tracing {
		fmt.Fprintf(os.Stderr, "[transfer] "+format+"\n", args...)
	}
}
