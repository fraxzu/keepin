package components

import (
	"bytes"
	"fmt"
	"keepin.my.id/desktop/internal/owned"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// Phase 4, owner's decision: a package download cut off goes on where it
// stopped, with Range, Content-Range, the size, the package's identity and
// its whole SHA-256 checked (review P3 resume note).

// rangeHost serves the package with ranges and If-Range, as GitHub's
// release hosting does, after cutting the first answer part way.
type rangeHost struct {
	mu      sync.Mutex
	etag    string
	cutAt   int // bytes of the first answer before the connection drops; 0 none
	ranges  []string
	ifRange []string
	sent    int64
	answer  func(w http.ResponseWriter, r *http.Request) bool // overrides, once
}

func (h *rangeHost) serve(pkg []byte, path string) func(w http.ResponseWriter, r *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != path {
			return false
		}
		h.mu.Lock()
		h.ranges = append(h.ranges, r.Header.Get("Range"))
		h.ifRange = append(h.ifRange, r.Header.Get("If-Range"))
		cut, etag, answer := h.cutAt, h.etag, h.answer
		h.cutAt, h.answer = 0, nil
		h.mu.Unlock()
		if answer != nil && answer(w, r) {
			return true
		}
		if cut > 0 {
			w.Header().Set("ETag", etag)
			w.Header().Set("Content-Length", fmt.Sprint(len(pkg)))
			w.Write(pkg[:cut])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			h.mu.Lock()
			h.sent += int64(cut)
			h.mu.Unlock()
			return true
		}
		w.Header().Set("ETag", etag)
		cw := &countWriter{ResponseWriter: w}
		http.ServeContent(cw, r, "pkg", time.Time{}, bytes.NewReader(pkg))
		h.mu.Lock()
		h.sent += cw.n
		h.mu.Unlock()
		return true
	}
}

type countWriter struct {
	http.ResponseWriter
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

func (h *rangeHost) sentBytes() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sent
}

func bigTool(version string) []byte {
	return []byte(version + strings.Repeat(" tool body", 20000)) // about 200 kB
}

// cutEnv publishes a 200 kB tool whose first download is cut at cut.
func cutEnv(t *testing.T, cut int) (*env, Release, *rangeHost, []byte) {
	t.Helper()
	e := newEnv(t)
	content := bigTool("1")
	r := e.pub.exeRelease("1", content)
	h := &rangeHost{etag: `"v1"`, cutAt: cut}
	e.pub.serve = h.serve(content, "/v1/tool.exe")
	return e, r, h, content
}

func readPart(t *testing.T, m *Manager, r Release) (int64, *partial) {
	t.Helper()
	st, err := os.Stat(m.partPath(r))
	if err != nil {
		return -1, nil
	}
	return st.Size(), m.readPartial(r)
}

func TestCutDownloadGoesOnWhereItStopped(t *testing.T) {
	e, r, h, content := cutEnv(t, 50000)
	m := e.manager(t, r)
	m.Install(YtDlp)
	s := settle(t, m, YtDlp)
	if s.Phase != Absent || apperr.CodeOf(s.Err) != apperr.Offline {
		t.Fatalf("after the cut: %v %v", s, s.Err)
	}
	size, pt := readPart(t, m, r)
	if pt == nil || pt.Stored == 0 || pt.Stored > 50000 || size < pt.Stored || pt.ETag != `"v1"` {
		t.Fatalf("partial = %d bytes, %+v", size, pt)
	}
	stored := pt.Stored
	// Keepin restarts: the partial download survives the sweep.
	m = e.manager(t, r)
	before := h.sentBytes()
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("going on: %v %v", s, s.Err)
	}
	h.mu.Lock()
	last, ifr := h.ranges[len(h.ranges)-1], h.ifRange[len(h.ifRange)-1]
	h.mu.Unlock()
	if last != fmt.Sprintf("bytes=%d-", stored) || ifr != `"v1"` {
		t.Errorf("asked Range %q If-Range %q", last, ifr)
	}
	if got := h.sentBytes() - before; got != int64(len(content))-stored {
		t.Errorf("going on downloaded %d bytes; %d were left", got, int64(len(content))-stored)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, m.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
		t.Error("the installed tool differs from the package")
	}
	if _, pt := readPart(t, m, r); pt != nil {
		t.Error("the partial download stayed after the install")
	}
}

func TestPartialThatCannotGoOnStartsOver(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(h *rangeHost)
	}{
		// If-Range does not match: the server sends the whole package.
		{"another representation", func(h *rangeHost) { h.etag = `"v2"` }},
		{"206 at another position", func(h *rangeHost) {
			h.answer = func(w http.ResponseWriter, r *http.Request) bool {
				w.Header().Set("ETag", `"v1"`)
				w.Header().Set("Content-Range", "bytes 0-9/100")
				w.WriteHeader(http.StatusPartialContent)
				w.Write([]byte("0123456789"))
				return true
			}
		}},
		// A server that ignores If-Range and sends another version's bytes
		// at the right position: refused by its entity tag.
		{"206 of another representation", func(h *rangeHost) {
			h.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Range") == "" {
					return false
				}
				var from int
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
				other := bytes.ToUpper(bigTool("1")) // another version, different throughout
				w.Header().Set("ETag", `"v2"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(other)-1, len(other)))
				w.Header().Set("Content-Length", fmt.Sprint(len(other)-from))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(other[from:])
				return true
			}
		}},
		// A whole, self-consistent answer, but from the first byte rather
		// than the stored position: refused by its position alone.
		{"206 from the start", func(h *rangeHost) {
			h.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Range") == "" {
					return false
				}
				var from int
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
				body := bigTool("1")
				n := len(body) - from
				w.Header().Set("ETag", `"v1"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", n-1, len(body)))
				w.Header().Set("Content-Length", fmt.Sprint(n))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(body[:n])
				return true
			}
		}},
		{"416", func(h *rangeHost) {
			h.answer = func(w http.ResponseWriter, r *http.Request) bool {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return true
			}
		}},
		{"range ignored", func(h *rangeHost) {
			h.answer = func(w http.ResponseWriter, r *http.Request) bool {
				r.Header.Del("Range")
				return false // served whole
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, r, h, content := cutEnv(t, 50000)
			m := e.manager(t, r)
			m.Install(YtDlp)
			settle(t, m, YtDlp)
			h.mu.Lock()
			tc.change(h)
			h.mu.Unlock()
			m.Install(YtDlp)
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Fatalf("%v %v", s, s.Err)
			}
			if b, _ := os.ReadFile(filepath.Join(e.dir, m.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
				t.Error("the installed tool differs from the package")
			}
		})
	}
}

// Bytes changed on disk are found by the whole SHA-256; that partial
// download is not used again.
func TestAlteredPartialIsRefusedAndDropped(t *testing.T) {
	e, r, _, content := cutEnv(t, 50000)
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	f, err := os.OpenFile(m.partPath(r), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt([]byte("XXXX"), 10)
	f.Close()
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Absent || apperr.CodeOf(s.Err) != apperr.ToolIntegrity {
		t.Fatalf("altered partial: %v %v", s, s.Err)
	}
	if _, pt := readPart(t, m, r); pt != nil {
		t.Fatal("the refused partial stayed")
	}
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("new start: %v %v", s, s.Err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, m.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
		t.Error("the installed tool differs from the package")
	}
}

// Batal removes what was downloaded (PRD 9.2.6).
func TestCancelRemovesThePartialDownload(t *testing.T) {
	e := newEnv(t)
	content := bigTool("1")
	r := e.pub.exeRelease("1", content)
	release := make(chan struct{})
	e.pub.serve = func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/v1/tool.exe" {
			return false
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		w.Write(content[:30000])
		w.(http.Flusher).Flush()
		select {
		case <-req.Context().Done():
		case <-release:
		}
		return true
	}
	defer close(release)
	m := e.manager(t, r)
	m.Install(YtDlp)
	deadline := time.Now().Add(5 * time.Second)
	for m.Status(YtDlp).Done == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	m.Cancel(YtDlp)
	settle(t, m, YtDlp)
	if size, _ := readPart(t, m, r); size >= 0 {
		t.Errorf("Batal left %d bytes", size)
	}
	if _, err := os.Stat(m.partPath(r) + ".json"); err == nil {
		t.Error("Batal left the record")
	}
}

// Only the approved release's partial download stays at start.
func TestSweepKeepsOnlyTheApprovedPartial(t *testing.T) {
	e, r, _, _ := cutEnv(t, 50000)
	m := e.manager(t, r)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	staging := filepath.Join(e.dir, "staging")
	// Old partials Keepin made (entered in its ledger) go; the same names
	// written by someone else, never entered, stay (Codex review RC2-01).
	for _, junk := range []string{"yt-dlp-0.9.part", "yt-dlp-0.9.part.json", "ffmpeg-1.part"} {
		madeByKeepin(t, m, "staging/"+junk, []byte("old"))
	}
	os.WriteFile(filepath.Join(staging, "deno-2.part"), []byte("not Keepin's"), 0o644)
	os.MkdirAll(filepath.Join(staging, "yt-dlp-abcdef"), 0o755)
	e.manager(t, r)
	entries, _ := os.ReadDir(staging)
	var names []string
	for _, x := range entries {
		names = append(names, x.Name())
	}
	if len(names) != 3 || names[0] != "deno-2.part" || names[1] != "yt-dlp-1.part" || names[2] != "yt-dlp-1.part.json" {
		t.Errorf("staging = %v", names)
	}
	// A record that belongs to another package is dropped, not used.
	b, _ := os.ReadFile(filepath.Join(staging, "yt-dlp-1.part.json"))
	os.WriteFile(filepath.Join(staging, "yt-dlp-1.part.json"), bytes.Replace(b, []byte(`"size":`), []byte(`"size":1`), 1), 0o644)
	if m.readPartial(r) != nil {
		t.Error("a record of another size was taken")
	}
}

// Codex review RC3-01: a partial download replaced while Keepin was
// stopped is someone else's file, however recent: the start sweep keeps
// it, and going on neither appends to it nor trims it; it is set aside
// whole and the download starts over. The real partial, still holding the
// bytes Keepin confirmed, goes on (TestCutDownloadGoesOnWhereItStopped).
func TestReplacedPartialIsNeitherResumedNorTrimmed(t *testing.T) {
	for _, extra := range []int{0, 70000} {
		t.Run(fmt.Sprint("extra ", extra), func(t *testing.T) {
			e, r, h, _ := cutEnv(t, 50000)
			m := e.manager(t, r)
			m.Install(YtDlp)
			settle(t, m, YtDlp)
			size, pt := readPart(t, m, r)
			if pt == nil || pt.Stored == 0 {
				t.Fatalf("no partial to go on from: %d %+v", size, pt)
			}
			// Stopped; another file of the same size or longer is put there.
			other := bytes.Repeat([]byte("milik pengguna "), (int(size)+extra)/15+1)[:int(size)+extra]
			if err := os.WriteFile(m.partPath(r), other, 0o644); err != nil {
				t.Fatal(err)
			}
			m = e.manager(t, r)
			if b, err := os.ReadFile(m.partPath(r)); err != nil || !bytes.Equal(b, other) {
				t.Fatal("the start sweep changed or removed the other file")
			}
			before := len(h.ranges)
			m.Install(YtDlp)
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Fatalf("install: %v %v", s, s.Err)
			}
			h.mu.Lock()
			asked := h.ranges[before:]
			h.mu.Unlock()
			for _, rg := range asked {
				if rg != "" {
					t.Errorf("went on from the other file: Range %q", rg)
				}
			}
			kept, _ := os.ReadDir(filepath.Join(e.dir, "staging", "kept"))
			found := false
			for _, k := range kept {
				if b, _ := os.ReadFile(filepath.Join(e.dir, "staging", "kept", k.Name())); bytes.Equal(b, other) {
					found = true
				}
			}
			if !found {
				t.Error("the other file was not kept whole in staging\\kept")
			}
		})
	}
}

// Independent review of RC3-01: each file extracted from an archive is
// sealed once it is synced, so a stop during the extraction leaves the
// files written so far proven: the next start removes them.
func TestExtractedFilesAreProvenAtOnce(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "pkg.zip")
	os.WriteFile(archive, zipOf(t, map[string]string{"bin/a.exe": "satu", "bin/b.dll": "dua"}), 0o644)
	l := owned.Open(dir, nil)
	place := filepath.Join(dir, "staging", "ffmpeg-ab12", "files")
	reserve := func(p string) error { r, _ := l.Rel(p); return l.Reserve(r) }
	seal := func(p, sum string, n int64) error { r, _ := l.Rel(p); return l.SealAs(r, sum, n) }
	files := []File{{From: "bin/a.exe", To: "a.exe"}, {From: "bin/b.dll", To: "b.dll"}}
	if err := extract(archive, files, place, 1<<20, reserve, seal); err != nil {
		t.Fatal(err)
	}
	// Stopped here, before the install went on: the next run proves them.
	l2 := owned.Open(dir, nil)
	l2.RemoveTree("staging/ffmpeg-ab12")
	if _, err := os.Stat(filepath.Join(dir, "staging", "ffmpeg-ab12")); err == nil {
		t.Error("Keepin's extracted files stayed after a stop")
	}
}
