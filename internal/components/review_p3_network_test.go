package components

import (
	"keepin.my.id/desktop/internal/apperr"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestReviewStalledMetadata(t *testing.T) {
	old := stallTimeout
	stallTimeout = 200 * time.Millisecond
	defer func() { stallTimeout = old }()
	for _, path := range []string{"/v1/SUMS", "/v1/SUMS.sig"} {
		t.Run(path, func(t *testing.T) {
			e := newEnv(t)
			r := e.pub.exeRelease("1", []byte("tool 1"))
			started := make(chan struct{})
			e.pub.serve = func(w http.ResponseWriter, q *http.Request) bool {
				if q.URL.Path != path {
					return false
				}
				w.Header().Set("Content-Length", "500")
				w.Write([]byte("a"))
				w.(http.Flusher).Flush()
				close(started)
				select {
				case <-q.Context().Done():
				case <-time.After(4 * time.Second):
				}
				return true
			}
			m := e.manager(t, r)
			if err := m.Install(YtDlp); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(4 * time.Second):
				t.Fatal("no partial response")
			}
			time.Sleep(6 * stallTimeout)
			st := m.Status(YtDlp)
			if st.Phase == Fetching {
				m.Cancel(YtDlp)
				settle(t, m, YtDlp)
				t.Fatalf("still fetching after 6 idle timeouts for %s; manually canceled", path)
			}
			if !apperr.Is(st.Err, apperr.Offline) {
				t.Errorf("want offline, got %v", st.Err)
			}
		})
	}
}
func TestReviewRetryAfterCut(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	if err := m.Install(YtDlp); err != nil {
		t.Fatal(err)
	}
	if settle(t, m, YtDlp).Phase != Ready {
		t.Fatal("setup")
	}
	r = e.pub.exeRelease("2", []byte("tool 2"))
	m = e.manager(t, r)
	var n atomic.Int32
	e.pub.serve = func(w http.ResponseWriter, q *http.Request) bool {
		if q.URL.Path != "/v2/tool.exe" {
			return false
		}
		t.Logf("attempt %d Range=%q", n.Add(1), q.Header.Get("Range"))
		if n.Load() == 1 {
			w.Header().Set("Content-Length", "6")
			w.Write([]byte("tool"))
			return true
		}
		return false
	}
	m.Install(YtDlp)
	st := settle(t, m, YtDlp)
	if st.Installed == nil || st.Installed.Version != "1" || !apperr.Is(st.Err, apperr.Offline) || st.Decision != Granted {
		t.Fatalf("bad rollback %v %v", st, st.Err)
	}
	m.Install(YtDlp)
	st = settle(t, m, YtDlp)
	if st.Phase != Ready || st.Installed.Version != "2" || n.Load() != 2 {
		t.Fatalf("bad retry %v %v", st, st.Err)
	}
}
