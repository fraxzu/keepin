package transfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// rangeServer serves data with byte ranges; misbehave may alter a response.
func rangeServer(t *testing.T, data []byte, misbehave func(w http.ResponseWriter, r *http.Request, first, last int64) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		if rng == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var first, last int64
		if _, err := fmt.Sscanf(rng, "bytes=%d-%d", &first, &last); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if last >= int64(len(data)) {
			last = int64(len(data)) - 1
		}
		if misbehave != nil && misbehave(w, r, first, last) {
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
		w.Header().Set("Content-Length", strconv.FormatInt(last-first+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[first : last+1])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testData(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func newDL(srv *httptest.Server) *Downloader {
	d := New(srv.Client())
	d.Chunk = 1000
	d.Sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return d
}

func tempFile(t *testing.T) *os.File {
	f, err := os.Create(filepath.Join(t.TempDir(), "part"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func readAll(t *testing.T, f *os.File) []byte {
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFetchWhole(t *testing.T) {
	data := testData(10_500)
	srv := rangeServer(t, data, nil)
	f := tempFile(t)
	var progress int64
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f, 0, func(k int64) { progress += k }, nil)
	if err != nil || n != int64(len(data)) || progress != n {
		t.Fatalf("Fetch = %d, %v (progress %d)", n, err, progress)
	}
	if !bytes.Equal(readAll(t, f), data) {
		t.Fatal("content differs")
	}
}

func TestFetchUnknownSize(t *testing.T) {
	data := testData(2_345)
	srv := rangeServer(t, data, nil)
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL}, f, 0, nil, nil)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v", n, err)
	}
}

func TestFetchResumeFromOffset(t *testing.T) {
	data := testData(5_000)
	srv := rangeServer(t, data, nil)
	f := tempFile(t)
	f.Write(data[:1_234])
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f, 1_234, nil, nil)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("resume = %d, %v", n, err)
	}
}

func TestFetchRejectsUnsafeAnswers(t *testing.T) {
	data := testData(3_000)
	cases := map[string]struct {
		mis  func(w http.ResponseWriter, r *http.Request, first, last int64) bool
		code apperr.Code
	}{
		"206 wrong position": {func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
			if first == 1000 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first+10, last, len(data)))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(data[first+10 : last+1])
				return true
			}
			return false
		}, apperr.RestartNeeded},
		"206 other total": {func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
			if first == 1000 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)+1))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(data[first : last+1])
				return true
			}
			return false
		}, apperr.RestartNeeded},
		"200 mid-file": {func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
			if first == 1000 {
				w.WriteHeader(http.StatusOK)
				w.Write(data)
				return true
			}
			return false
		}, apperr.RestartNeeded},
		"416": {func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
			if first == 1000 {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return true
			}
			return false
		}, apperr.RestartNeeded},
		"429": {func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			return true
		}, apperr.RateLimited},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			srv := rangeServer(t, data, c.mis)
			f := tempFile(t)
			n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f, 0, nil, nil)
			if apperr.CodeOf(err) != c.code {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
			// Nothing after the bad answer was appended.
			if got := readAll(t, f); int64(len(got)) != n || !bytes.Equal(got, data[:n]) {
				t.Fatalf("appended unsafe bytes: n=%d len=%d", n, len(got))
			}
		})
	}
}

func TestFetchRetriesTransient(t *testing.T) {
	data := testData(4_000)
	var fails atomic.Int32
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if first == 2000 && fails.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	f := tempFile(t)
	var waits []time.Duration
	d := newDL(srv)
	d.Sleep = func(ctx context.Context, w time.Duration) error { waits = append(waits, w); return nil }
	n, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f, 0, nil, nil)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v", n, err)
	}
	if len(waits) != 2 || waits[0] != 2*time.Second || waits[1] != 8*time.Second {
		t.Fatalf("waits = %v", waits)
	}
	// A third failure in a row gives up.
	fails.Store(-10)
	f2 := tempFile(t)
	if _, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f2, 0, nil, nil); apperr.CodeOf(err) != apperr.Offline {
		t.Fatalf("persistent 503: %v", err)
	}
}

func TestFetchCutShortIsRetried(t *testing.T) {
	data := testData(3_000)
	var once atomic.Bool
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if first == 1000 && once.CompareAndSwap(false, true) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
			w.Header().Set("Content-Length", strconv.FormatInt(last-first+1, 10))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[first : first+100]) // connection ends early
			return true
		}
		return false
	})
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data))}, f, 0, nil, nil)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v", n, err)
	}
}

func TestFetchRefreshesExpiredURL(t *testing.T) {
	data := testData(3_000)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if first >= 1000 && !strings.Contains(r.URL.RawQuery, "fresh") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	src := Source{URL: srv.URL + "/?old", Size: int64(len(data)), Identity: "v1"}
	refresh := func(ctx context.Context) (Source, error) {
		return Source{URL: srv.URL + "/?fresh", Size: int64(len(data)), Identity: "v1"}, nil
	}
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), src, f, 0, nil, refresh)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v", n, err)
	}
	// A refresh that returns another version must not be appended to.
	other := func(ctx context.Context) (Source, error) {
		return Source{URL: srv.URL + "/?fresh", Size: int64(len(data)), Identity: "v2"}, nil
	}
	f2 := tempFile(t)
	if _, err := newDL(srv).Fetch(context.Background(), src, f2, 0, nil, other); apperr.CodeOf(err) != apperr.RestartNeeded {
		t.Fatalf("other version: %v", err)
	}
	// A second refusal after the one renewal is final.
	var calls int
	stale := func(ctx context.Context) (Source, error) {
		calls++
		return Source{URL: srv.URL + "/?still-old", Size: int64(len(data)), Identity: "v1"}, nil
	}
	f4 := tempFile(t)
	if _, err := newDL(srv).Fetch(context.Background(), src, f4, 0, nil, stale); apperr.CodeOf(err) != apperr.SourceRefused || calls != 1 {
		t.Fatalf("refused renewal: %v after %d renewals", err, calls)
	}
	// Without a refresh, the refusal is final.
	f3 := tempFile(t)
	if _, err := newDL(srv).Fetch(context.Background(), src, f3, 0, nil, nil); apperr.CodeOf(err) != apperr.SourceRefused {
		t.Fatalf("no refresh: %v", err)
	}
}

func TestFetchSourceChunk(t *testing.T) {
	data := testData(5_000)
	var ranges atomic.Int32
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		ranges.Add(1)
		return false
	})
	f := tempFile(t)
	if _, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: 5_000, Chunk: 500}, f, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if ranges.Load() != 10 {
		t.Fatalf("%d ranges, want 10 of 500 bytes", ranges.Load())
	}
}

func TestFetchCancel(t *testing.T) {
	data := testData(50_000)
	ctx, cancel := context.WithCancel(context.Background())
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if first >= 5000 {
			cancel()
		}
		return false
	})
	f := tempFile(t)
	_, err := newDL(srv).Fetch(ctx, Source{URL: srv.URL, Size: int64(len(data))}, f, 0, nil, nil)
	if apperr.CodeOf(err) != apperr.Canceled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestCheck(t *testing.T) {
	data := testData(3_000)
	var last string
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last_ int64) bool {
		last = r.Header.Get("Range")
		if strings.Contains(r.URL.RawQuery, "refused") && first > 1000 {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	d := newDL(srv)
	if _, err := d.Check(context.Background(), Source{URL: srv.URL, Size: 3_000}); err != nil || last != "bytes=2999-2999" {
		t.Fatalf("check = %v, range %q", err, last)
	}
	if _, err := d.Check(context.Background(), Source{URL: srv.URL + "/?refused", Size: 3_000}); err != ErrRefused {
		t.Fatalf("refused check = %v", err)
	}
}

func TestParseContentRange(t *testing.T) {
	a, b, c, ok := parseContentRange("bytes 0-9/100")
	if !ok || a != 0 || b != 9 || c != 100 {
		t.Fatal("valid range")
	}
	for _, bad := range []string{"", "bytes */100", "items 0-9/100", "bytes 0-9/*", "bytes 0-x/100"} {
		if _, _, _, ok := parseContentRange(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

// A source whose platform states no size renews its URL with no size
// either: the size learned from the first answer stays, and the renewal
// goes on (second review of Phase 4).
func TestRefreshOfASourceOfUnknownSize(t *testing.T) {
	data := testData(3_000)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if first >= 1000 && !strings.Contains(r.URL.RawQuery, "fresh") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	refresh := func(ctx context.Context) (Source, error) {
		return Source{URL: srv.URL + "/?fresh", Identity: "v1"}, nil // no size stated
	}
	for _, size := range []int64{0, int64(len(data))} { // unknown, or learned in an earlier run
		f := tempFile(t)
		n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL + "/?old", Size: size, Identity: "v1"}, f, 0, nil, refresh)
		if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
			t.Errorf("size %d: Fetch = %d, %v", size, n, err)
		}
	}
}

// Refused before any answer told the size, a source of unknown size takes
// the size its renewal states (third review of Phase 4).
func TestRefreshStatesTheSizeWhenNoneIsKnown(t *testing.T) {
	data := testData(3_000)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if !strings.Contains(r.URL.RawQuery, "fresh") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	refresh := func(ctx context.Context) (Source, error) {
		return Source{URL: srv.URL + "/?fresh", Size: int64(len(data)), Identity: "v1"}, nil
	}
	f := tempFile(t)
	n, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL + "/?old", Identity: "v1"}, f, 0, nil, refresh)
	if err != nil || n != int64(len(data)) || !bytes.Equal(readAll(t, f), data) {
		t.Fatalf("Fetch = %d, %v", n, err)
	}
}

// TestFetchStall: an answer that stops sending without closing (a network
// that disappeared) is given up after Stall. When the network is back the
// download goes on from the bytes it has; when it is not, the download
// ends as offline, never as canceled.
func TestFetchStall(t *testing.T) {
	data := testData(3000)
	for _, tt := range []struct {
		name  string
		hangs int32
		ok    bool
	}{{"back", 1, true}, {"gone", 100, false}} {
		t.Run(tt.name, func(t *testing.T) {
			var hung, starts atomic.Int32
			srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
				if first < 1000 || hung.Load() >= tt.hangs {
					if first == 1400 {
						starts.Add(1)
					}
					return false
				}
				hung.Add(1)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
				w.Header().Set("Content-Length", strconv.FormatInt(last-first+1, 10))
				w.WriteHeader(http.StatusPartialContent)
				if first == 1000 {
					w.Write(data[1000:1400])
				}
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				return true
			})
			d := newDL(srv)
			d.Stall = 200 * time.Millisecond
			f := tempFile(t)
			var got int64
			n, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: 3000}, f, 0, func(m int64) { got += m }, nil)
			if tt.ok {
				if err != nil || n != 3000 || got != 3000 || !bytes.Equal(readAll(t, f), data) {
					t.Fatalf("n=%d progress=%d err=%v", n, got, err)
				}
				if starts.Load() != 1 {
					t.Error("the download did not go on from byte 1400")
				}
				return
			}
			if apperr.CodeOf(err) != apperr.Offline || errors.Is(err, context.Canceled) || n != 1400 {
				t.Fatalf("n=%d err=%v, want 1400 bytes and offline", n, err)
			}
			if hung.Load() != int32(1+len(d.Backoff)) {
				t.Errorf("%d attempts", hung.Load())
			}
		})
	}
}

// A renewed URL was given to an address of its own IP family: it is asked
// over that one, not over the family of the URL it replaces.
func TestRenewedSourceKeepsItsFamily(t *testing.T) {
	data := testData(1_000)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, _, _ int64) bool {
		if strings.Contains(r.URL.RawQuery, "old") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	// The server has no IPv6 address, so only a request over IPv6 fails.
	for family, want := range map[string]apperr.Code{"tcp4": "", "tcp6": apperr.Offline} {
		src := Source{URL: srv.URL + "/?old", Size: int64(len(data))}
		_, err := newDL(srv).Fetch(context.Background(), src, tempFile(t), 0, nil, func(context.Context) (Source, error) {
			return Source{URL: srv.URL + "/?new", Size: int64(len(data)), DialNetwork: family}, nil
		})
		if apperr.CodeOf(err) != want {
			t.Errorf("renewed for %s: %v", family, err)
		}
	}
}

// cutServer sends at most cut bytes of each range answer, then drops the
// connection.
func cutServer(t *testing.T, data []byte, cut int64) *httptest.Server {
	return rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		if last-first+1 <= cut {
			return false
		}
		w.Header().Set("ETag", `"a"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
		w.Header().Set("Content-Length", strconv.FormatInt(last-first+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[first : first+cut])
		return true
	})
}

// savedPoint keeps the last resume point, and fails when it claims bytes
// the file does not hold as the source has them.
func savedPoint(t *testing.T, f *os.File, data []byte, at *int64, v *Validators) func(int64, int64, Validators) {
	return func(stored, total int64, got Validators) {
		if b := readAll(t, f); int64(len(b)) < stored || !bytes.Equal(b[:stored], data[:stored]) || total != int64(len(data)) {
			t.Errorf("saved %d of %d, the file holds %d bytes", stored, total, len(b))
		}
		*at, *v = stored, got
	}
}

// A connection cut within every range still moves forward from run to run:
// what each answer brought before the cut is saved (0.5.2, bug 13).
func TestCutRangesAreSaved(t *testing.T) {
	data := testData(10_000)
	srv := cutServer(t, data, 300)
	f := tempFile(t)
	var at int64
	var v Validators
	d := newDL(srv)
	d.Chunk = 5_000
	_, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data)), Saved: savedPoint(t, f, data, &at, &v)}, f, 0, nil, nil)
	if apperr.CodeOf(err) != apperr.Offline {
		t.Fatalf("err = %v, want offline", err)
	}
	if at != 900 || v.ETag != `"a"` {
		t.Fatalf("saved %d bytes of %+v, want the 900 of three cut answers", at, v)
	}
}

// Stopped within a range, the bytes that came are saved, at the latest when
// Fetch returns.
func TestStoppedRangeIsSaved(t *testing.T) {
	data := testData(10_000)
	srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(data)))
		w.Header().Set("Content-Length", strconv.FormatInt(last-first+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[first : first+700])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return true
	})
	f := tempFile(t)
	var at, got int64
	var v Validators
	d := newDL(srv)
	d.Chunk = 5_000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := d.Fetch(ctx, Source{URL: srv.URL, Size: int64(len(data)), Saved: savedPoint(t, f, data, &at, &v)}, f, 0, func(n int64) {
		if got += n; got == 700 {
			cancel()
		}
	}, nil)
	if !errors.Is(err, context.Canceled) || at != 700 {
		t.Fatalf("err = %v, saved %d of the 700 bytes that came", err, at)
	}
}

// What is left of an answer that was the whole file is not saved: its
// server gives no ranges, so nothing could be added to it later.
func TestCutWholeAnswerIsNotSaved(t *testing.T) {
	data := testData(5_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Write(data[:700])
	}))
	t.Cleanup(srv.Close)
	f := tempFile(t)
	_, err := newDL(srv).Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data)),
		Saved: func(stored, _ int64, _ Validators) { t.Errorf("saved %d bytes nothing can be added to", stored) }}, f, 0, nil, nil)
	if err == nil {
		t.Fatal("a cut answer was taken for the file")
	}
}

// Bytes that could not be synced are never gone on from: a later sync may
// succeed without them.
func TestFailedSyncOfACutRangeEnds(t *testing.T) {
	data := testData(10_000)
	var asked atomic.Int32
	cut := cutServer(t, data, 300)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		cut.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f := tempFile(t)
	d := newDL(srv)
	var got int64
	_, err := d.Fetch(context.Background(), Source{URL: srv.URL, Size: int64(len(data)),
		Saved: func(stored, _ int64, _ Validators) { t.Errorf("saved %d bytes", stored) }}, f, 0, func(n int64) {
		if got += n; got == 300 {
			f.Close() // the next thing done with it is the sync
		}
	}, nil)
	if !apperr.Is(err, apperr.FolderDenied) || asked.Load() != 1 {
		t.Errorf("err = %v after %d requests, want folder_denied after one", err, asked.Load())
	}
}
