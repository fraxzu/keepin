package components

// Written by the independent review of Phase 4 (components): resuming
// without a validator, partial downloads that would stay forever, a short
// package, a complete partial, and If-Range with a weak entity tag.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

// A1: a server with no validators: the resume is sent without If-Range and a
// 206 is appended although the representation cannot be identified
// (PRD 8.2.3 "identitas yang tidak dapat dipastikan tidak boleh langsung disambung").
func TestNoValidatorNoResume(t *testing.T) {
	e := newEnv(t)
	content := bigTool("1")
	r := e.pub.exeRelease("1", content)
	var mu sync.Mutex
	var ranges, ifr []string
	first := true
	e.pub.serve = func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/v1/tool.exe" {
			return false
		}
		mu.Lock()
		ranges = append(ranges, req.Header.Get("Range"))
		ifr = append(ifr, req.Header.Get("If-Range"))
		f := first
		first = false
		mu.Unlock()
		if f {
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			w.Write(content[:50000])
			w.(http.Flusher).Flush()
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return true
		}
		var a int
		fmt.Sscanf(req.Header.Get("Range"), "bytes=%d-", &a)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, len(content)-1, len(content)))
		w.Header().Set("Content-Length", fmt.Sprint(len(content)-a))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(content[a:])
		return true
	}
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	m.Install(YtDlp)
	s := settle(t, m, YtDlp)
	mu.Lock()
	defer mu.Unlock()
	t.Logf("phase=%v ranges=%q ifRange=%q", s.Phase, ranges, ifr)
	if len(ranges) == 2 && ranges[1] != "" && ifr[1] == "" && s.Phase == Ready {
		t.Errorf("appended a 206 with no validator to identify the representation")
	}
}

// A2: a partial left (crash) for a release that is installed stays forever:
// sweep keeps it, and Install never runs again for a Ready component.
func TestPartialOfAnInstalledReleaseGoes(t *testing.T) {
	e := newEnv(t)
	content := []byte("tool 1 body")
	r := e.pub.exeRelease("1", content)
	m := e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatal(s)
	}
	madeByKeepin(t, m, m.rel(m.partPath(r)), content)
	m.savePartial(r, &partial{SchemaVersion: 1, Asset: r.Asset, URL: r.URL, Size: r.Size, SHA256: r.SHA256, Stored: r.Size})
	m = e.manager(t, r)
	if _, err := os.Stat(m.partPath(r)); err == nil {
		t.Errorf("a partial of the installed release survived the start sweep")
	}
}

// A3: Remove (consent withdrawn) after a cut download keeps the partial,
// and the next start's sweep keeps it too.
func TestRemoveDropsThePartial(t *testing.T) {
	e, r, _, _ := cutEnv(t, 50000)
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	m.Remove(YtDlp)
	m = e.manager(t, r)
	if st, err := os.Stat(m.partPath(r)); err == nil {
		t.Errorf("after Hapus and a restart the partial (%d bytes) is still kept", st.Size())
	}
}

// A4: a publisher that serves a shorter package (200, Content-Length says so)
// is reported as Offline (a connection problem), not refused as integrity.
func TestShortPackageIsRefused(t *testing.T) {
	e := newEnv(t)
	content := bigTool("1")
	r := e.pub.exeRelease("1", content)
	e.pub.serve = func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/v1/tool.exe" {
			return false
		}
		short := content[:1000]
		w.Header().Set("Content-Length", fmt.Sprint(len(short)))
		w.Write(short)
		return true
	}
	m := e.manager(t, r)
	m.Install(YtDlp)
	s := settle(t, m, YtDlp)
	_, pt := readPart(t, m, r)
	t.Logf("code=%v partial=%+v", apperr.CodeOf(s.Err), pt)
	if apperr.CodeOf(s.Err) != apperr.ToolIntegrity {
		t.Errorf("a short package whose Content-Length is %d (approved %d) ends as %v", 1000, r.Size, apperr.CodeOf(s.Err))
	}
}

// A5: a complete partial (crash after the last byte) is downloaded again in full.
func TestCompletePartialIsNotDownloadedAgain(t *testing.T) {
	e, r, h, content := cutEnv(t, 0)
	m := e.manager(t, r)
	os.MkdirAll(filepath.Join(e.dir, "staging"), 0o755)
	madeByKeepin(t, m, m.rel(m.partPath(r)), content)
	m.savePartial(r, &partial{SchemaVersion: 1, Asset: r.Asset, URL: r.URL, Size: r.Size, SHA256: r.SHA256, ETag: `"v1"`, Stored: r.Size})
	e.dec.SetDecision(YtDlp, Granted, r.Publisher) // a partial exists only after consent
	m = e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatal(s, s.Err)
	}
	if h.sentBytes() != 0 {
		t.Errorf("a complete, verified-size partial was downloaded again: %d bytes sent, ranges %q", h.sentBytes(), h.ranges)
	}
}

// A6: weak ETag plus Last-Modified: If-Range carries the date (RFC 9110 13.1.5
// forbids an HTTP-date when the client has an entity tag).
func TestWeakETagSendsNoDate(t *testing.T) {
	e := newEnv(t)
	content := bigTool("1")
	r := e.pub.exeRelease("1", content)
	var mu sync.Mutex
	var ifr []string
	first := true
	e.pub.serve = func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/v1/tool.exe" {
			return false
		}
		mu.Lock()
		ifr = append(ifr, req.Header.Get("If-Range"))
		f := first
		first = false
		mu.Unlock()
		w.Header().Set("ETag", `W/"x"`)
		w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
		if f {
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			w.Write(content[:50000])
			w.(http.Flusher).Flush()
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return true
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		w.Write(content)
		return true
	}
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	mu.Lock()
	defer mu.Unlock()
	if len(ifr) == 2 && ifr[1] != "" {
		t.Errorf("If-Range = %q with a weak entity tag on hand", ifr[1])
	}
}

// madeByKeepin writes rel as Keepin's download does: entered in the
// ledger first, then written, its bytes confirmed (Codex review RC3-01).
func madeByKeepin(t *testing.T, m *Manager, rel string, content []byte) {
	t.Helper()
	if err := m.own.Reserve(rel); err != nil {
		t.Fatal(err)
	}
	p := m.abs(rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	proof, err := m.own.Prove(rel, f, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(content)
	proof.Write(content)
	f.Sync()
	if err := proof.Confirm(); err != nil {
		t.Fatal(err)
	}
}
