package transfer

// Regression tests from GPT Codex's independent review of Phase 1
// (17 December 2026), kept with stricter assertions.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// TestFetchRejectsChangedETag (review FIX 2): a strong ETag that changes
// between ranges means two representations; nothing of the second may be
// appended.
func TestFetchRejectsChangedETag(t *testing.T) {
	srv := rangeServer(t, testData(2000), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/2000", a, b))
		id := byte('A')
		if a > 0 {
			id = 'B'
		}
		w.Header().Set("ETag", fmt.Sprintf("\"%c\"", id))
		w.WriteHeader(206)
		w.Write(bytes.Repeat([]byte{id}, int(b-a+1)))
		return true
	})
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Identity: "v1", Size: 2000}, f, 0, nil, nil)
	if apperr.CodeOf(err) != apperr.RestartNeeded {
		t.Fatalf("err = %v, want restart_needed", err)
	}
	got := readAll(t, f)
	if n != 1000 || len(got) != 1000 || bytes.IndexByte(got, 'B') >= 0 {
		t.Fatalf("appended %d bytes (n=%d), with second representation: %v", len(got), n, bytes.IndexByte(got, 'B') >= 0)
	}
}

// validatorServer serves data with the given validators per range start.
func validatorServer(t *testing.T, data []byte, etagAt func(first int64) string, lmAt func(first int64) string) *httptest.Server {
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		if e := etagAt(a); e != "" {
			w.Header().Set("ETag", e)
		}
		if lm := lmAt(a); lm != "" {
			w.Header().Set("Last-Modified", lm)
		}
		return false
	})
	return srv
}

func TestFetchValidatorRules(t *testing.T) {
	data := testData(3000)
	const lm1, lm2 = "Mon, 01 Dec 2026 10:00:00 GMT", "Tue, 02 Dec 2026 10:00:00 GMT"
	cases := []struct {
		name    string
		etag    func(int64) string
		lm      func(int64) string
		known   Validators
		wantErr bool
	}{
		{"same strong ETag", func(int64) string { return `"x"` }, func(int64) string { return "" }, Validators{}, false},
		{"no validators at all", func(int64) string { return "" }, func(int64) string { return "" }, Validators{}, false},
		{"Last-Modified changes", func(int64) string { return "" }, func(a int64) string {
			if a > 0 {
				return lm2
			}
			return lm1
		}, Validators{}, true},
		{"ETag disappears", func(a int64) string {
			if a > 0 {
				return ""
			}
			return `"x"`
		}, func(int64) string { return "" }, Validators{}, true},
		{"ETag appears late", func(a int64) string {
			if a > 0 {
				return `"x"`
			}
			return ""
		}, func(int64) string { return "" }, Validators{}, true},
		{"differs from the check's", func(int64) string { return `"y"` }, func(int64) string { return "" }, Validators{ETag: `"x"`}, true},
		{"matches the check's", func(int64) string { return `"x"` }, func(int64) string { return "" }, Validators{ETag: `"x"`}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := validatorServer(t, data, c.etag, c.lm)
			f := tempFile(t)
			_, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: 3000, Validators: c.known}, f, 0, nil, nil)
			if c.wantErr && apperr.CodeOf(err) != apperr.RestartNeeded {
				t.Fatalf("err = %v, want restart_needed", err)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("err = %v", err)
			}
			if c.wantErr && c.known.ETag != "" && len(readAll(t, f)) != 0 {
				t.Fatal("bytes appended under another representation than the check's")
			}
		})
	}
}

// TestCheckIsStrict (review FIX 3): the preflight accepts only exactly the
// byte asked for, or a 200 of exactly the whole size.
func TestCheckIsStrict(t *testing.T) {
	for _, mode := range []string{"wrong-position", "empty-body", "two-bytes", "other-total", "whole-file-short", "whole-file-unknown-length"} {
		srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
			switch mode {
			case "wrong-position":
				w.Header().Set("Content-Range", "bytes 0-0/100")
				w.WriteHeader(206)
				w.Write([]byte("a"))
			case "empty-body":
				w.Header().Set("Content-Range", "bytes 99-99/100")
				w.Header().Set("Content-Length", "1")
				w.WriteHeader(206)
			case "two-bytes":
				w.Header().Set("Content-Range", "bytes 99-99/100")
				w.WriteHeader(206)
				w.Write([]byte("ab"))
			case "other-total":
				w.Header().Set("Content-Range", "bytes 99-99/101")
				w.WriteHeader(206)
				w.Write([]byte("a"))
			case "whole-file-short":
				w.WriteHeader(200)
				w.Write([]byte("incomplete"))
			case "whole-file-unknown-length":
				w.Header().Set("Transfer-Encoding", "chunked")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				w.Write(testData(100))
			}
			return true
		})
		// A body cut short is a broken connection (offline); any other
		// wrong answer cannot be the byte asked for (restart_needed).
		want := apperr.RestartNeeded
		if mode == "empty-body" {
			want = apperr.Offline
		}
		if _, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100}); apperr.CodeOf(err) != want {
			t.Errorf("%s: preflight = %v, want %s", mode, err, want)
		}
	}
	// A correct answer passes and returns the validators.
	srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("ETag", `"v"`)
		return false
	})
	v, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100})
	if err != nil || v.ETag != `"v"` {
		t.Fatalf("valid check = %+v, %v", v, err)
	}
}

// TestCheckRejectsIncompleteAnswers (review R2-02): one byte received, but
// a longer stated length or a body that does not end cleanly is no answer.
// A valid 206 without Content-Length still passes, and cancellation stays
// cancellation.
func TestCheckRejectsIncompleteAnswers(t *testing.T) {
	cases := map[string]struct {
		serve func(w http.ResponseWriter)
		code  apperr.Code
	}{
		"Content-Length 2, cut after 1 byte": {func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 99-99/100")
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(206)
			w.Write([]byte("A"))
		}, apperr.RestartNeeded},
		"chunked without the final chunk": {func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 99-99/100")
			w.WriteHeader(206)
			w.Write([]byte("A"))
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}, apperr.Offline},
		"Content-Length 0": {func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 99-99/100")
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(206)
		}, apperr.RestartNeeded},
	}
	for name, c := range cases {
		srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
			c.serve(w)
			return true
		})
		if _, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100}); apperr.CodeOf(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	// A complete chunked 206 of one byte, without Content-Length, passes.
	srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", "bytes 99-99/100")
		w.Header().Set("Last-Modified", "Mon, 01 Dec 2026 10:00:00 GMT")
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		w.Write([]byte("A"))
		return true
	})
	v, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100})
	if err != nil || v.LastModified == "" {
		t.Fatalf("valid chunked check: %+v, %v", v, err)
	}
	// Cancellation while the answer is held is reported as such.
	hold := make(chan struct{})
	slow := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", "bytes 99-99/100")
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		return true
	})
	defer close(hold)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := newDL(slow).Check(ctx, Source{URL: slow.URL, Size: 100}); apperr.CodeOf(err) != apperr.Canceled && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled check: %v", err)
	}
}

// TestFetchRejectsContradictoryLength: a 206 whose Content-Length differs
// from its Content-Range writes nothing.
func TestFetchRejectsContradictoryLength(t *testing.T) {
	srv := rangeServer(t, testData(3000), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/3000", a, b))
		w.Header().Set("Content-Length", fmt.Sprint(b-a+2))
		w.WriteHeader(206)
		w.Write(make([]byte, b-a+2))
		return true
	})
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: 3000}, f, 0, nil, nil)
	if apperr.CodeOf(err) != apperr.RestartNeeded || n != 0 || len(readAll(t, f)) != 0 {
		t.Fatalf("Fetch = %d, %v; wrote %d bytes", n, err, len(readAll(t, f)))
	}
}

// TestRangeEndRollsBack: a range whose answer does not end cleanly is
// taken back whole: the file and the progress return to its start, and a
// download whose ranges never end cleanly fails without reporting success.
func TestRangeEndRollsBack(t *testing.T) {
	data := testData(3000)
	cuts := 0
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/3000", a, b))
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		w.Write(data[a : b+1])
		if a == 1000 && cuts < 1 {
			cuts++
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // the final chunk never comes
		}
		return true
	})
	var progress int64
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: 3000}, f, 0, func(k int64) { progress += k }, nil)
	if err != nil || n != 3000 || progress != 3000 || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v; progress %d", n, err, progress)
	}

	// Never ending cleanly: the retries run out, nothing counts as done.
	never := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/3000", a, b))
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		w.Write(data[a : b+1])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	progress = 0
	f2 := tempFile(t)
	n, err = newDL(never).Fetch(context.Background(), Source{URL: never.URL, Size: 3000}, f2, 0, func(k int64) { progress += k }, nil)
	if apperr.CodeOf(err) != apperr.Offline || n != 0 || progress != 0 || len(readAll(t, f2)) != 0 {
		t.Fatalf("never-ending answers: n=%d err=%v progress=%d file=%d", n, err, progress, len(readAll(t, f2)))
	}
}

// TestRangeEndWaitIsBounded: an answer whose bytes all came but whose end
// never comes is given up after EndWait, and a cancellation meanwhile is
// reported as such.
func TestRangeEndWaitIsBounded(t *testing.T) {
	data := testData(8)
	release := make(chan struct{})
	defer close(release)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/8", a, b))
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		w.Write(data[a : b+1])
		w.(http.Flusher).Flush()
		select { // hold the answer open, without its final chunk
		case <-release:
		case <-r.Context().Done():
		}
		return true
	})
	d := newDL(srv)
	d.EndWait = 50 * time.Millisecond
	f := tempFile(t)
	start := time.Now()
	n, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: 8}, f, 0, nil, nil)
	// The given-up wait must not read as a canceled download, whose data goes.
	if apperr.CodeOf(err) != apperr.Offline || errors.Is(err, context.Canceled) || n != 0 || time.Since(start) > 5*time.Second {
		t.Fatalf("held answer: n=%d err=%v after %v", n, err, time.Since(start))
	}
	d.EndWait = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := d.Fetch(ctx, Source{URL: srv.URL, Size: 8}, tempFile(t), 0, nil, nil); apperr.CodeOf(err) != apperr.Canceled && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled while waiting for the end: %v", err)
	}
}

// TestRetryAfterNotShortened (review FIX 4): a server's Retry-After is never
// shortened. A wait longer than the downloader waits in place goes back
// to the caller whole, as rate_limited.
func TestRetryAfterNotShortened(t *testing.T) {
	srv := rangeServer(t, testData(8), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Retry-After", "180")
		w.WriteHeader(503)
		return true
	})
	var waits []time.Duration
	d := newDL(srv)
	d.Sleep = func(ctx context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
	_, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: 8}, tempFile(t), 0, nil, nil)
	for _, v := range waits {
		if v < 180*time.Second {
			t.Fatalf("Retry-After 180 s, scheduled waits %v", waits)
		}
	}
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.RateLimited || ae.RetryAfter != 180 {
		t.Fatalf("err = %v, want rate_limited after 180 s", err)
	}
}

func TestRetryAfterWaitedInPlace(t *testing.T) {
	data := testData(8)
	tries := 0
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		tries++
		if tries == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(503)
			return true
		}
		return false
	})
	var waits []time.Duration
	d := newDL(srv)
	d.Sleep = func(ctx context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
	if _, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: 8}, tempFile(t), 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 1 || waits[0] != 30*time.Second {
		t.Fatalf("waits = %v, want the server's 30 s", waits)
	}
}
