package components

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/owned"
	"keepin.my.id/desktop/internal/tool"
)

// copiesOf counts the files under dir holding exactly b.
func copiesOf(t *testing.T, dir string, b []byte) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			if got, err := os.ReadFile(p); err == nil && bytes.Equal(got, b) {
				n++
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// Codex review RC4-01: after a cut, in the same run, Hapus, Nanti and Batal
// remove Keepin's own partial download and never a file put in its place.
func TestAfterACutInTheSameRun(t *testing.T) {
	for _, action := range []string{"Hapus", "Nanti", "Batal"} {
		for _, replaced := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s replaced=%v", action, replaced), func(t *testing.T) {
				e, r, h, _ := cutEnv(t, 50000)
				m := e.manager(t, r)
				m.Install(YtDlp)
				if s := settle(t, m, YtDlp); s.Phase != Absent || apperr.CodeOf(s.Err) != apperr.Offline {
					t.Fatalf("after the cut: %v %v", s, s.Err)
				}
				size, pt := readPart(t, m, r)
				if pt == nil || pt.Stored == 0 {
					t.Fatalf("no partial: %d %+v", size, pt)
				}
				keepin, _ := os.ReadFile(m.partPath(r))
				other := bytes.Repeat([]byte("milik pengguna "), int(size)/15+1)[:int(size)]
				if replaced {
					if err := os.Remove(m.partPath(r)); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(m.partPath(r), other, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				switch action {
				case "Hapus":
					if err := m.Remove(YtDlp); err != nil {
						t.Fatal(err)
					}
				case "Nanti":
					if err := m.Later(YtDlp); err != nil {
						t.Fatal(err)
					}
				case "Batal":
					// The retry is held until Batal ends it.
					asked := make(chan struct{}, 1)
					h.mu.Lock()
					h.answer = func(w http.ResponseWriter, req *http.Request) bool {
						asked <- struct{}{}
						<-req.Context().Done()
						return true
					}
					h.mu.Unlock()
					m.Install(YtDlp)
					<-asked
					m.Cancel(YtDlp)
					if s := settle(t, m, YtDlp); s.Phase == Ready {
						t.Fatalf("after Batal: %v", s)
					}
				}
				if replaced {
					if copiesOf(t, e.dir, other) == 0 {
						t.Error("the file put in place of the partial is gone")
					}
					return
				}
				if _, err := os.Lstat(m.partPath(r)); err == nil {
					t.Error("Keepin's partial download stayed")
				}
				if _, err := os.Lstat(m.partPath(r) + ".json"); err == nil {
					t.Error("the partial's record stayed")
				}
				if n := copiesOf(t, e.dir, keepin); n != 0 {
					t.Errorf("Keepin's partial was kept %d times instead of removed", n)
				}
			})
		}
	}
}

// Resume is kept (RC4-01): two cuts in the same run, then the rest; each
// retry goes on from the bytes the one before confirmed.
func TestRetryAfterACutKeepsResuming(t *testing.T) {
	e, r, h, content := cutEnv(t, 50000)
	m := e.manager(t, r)
	for i := 0; i < 2; i++ {
		// Two cuts in a row, then the rest: each retry goes on from the
		// bytes the last one confirmed.
		m.Install(YtDlp)
		if s := settle(t, m, YtDlp); s.Phase != Absent || apperr.CodeOf(s.Err) != apperr.Offline {
			t.Fatalf("cut %d: %v %v", i, s, s.Err)
		}
		h.mu.Lock()
		h.cutAt = 0
		if i == 0 {
			stored := 0
			if _, pt := readPart(t, m, r); pt != nil {
				stored = int(pt.Stored)
			}
			h.answer = func(w http.ResponseWriter, req *http.Request) bool {
				// The second try is cut again, 30 000 bytes on.
				w.Header().Set("ETag", `"v1"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", stored, len(content)-1, len(content)))
				w.Header().Set("Content-Length", fmt.Sprint(len(content)-stored))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(content[stored : stored+30000])
				w.(http.Flusher).Flush()
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
				return true
			}
		}
		h.mu.Unlock()
	}
	_, pt := readPart(t, m, r)
	if pt == nil || pt.Stored < 50000 {
		t.Fatalf("the second try did not go on: %+v", pt)
	}
	stored := pt.Stored
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("going on: %v %v", s, s.Err)
	}
	h.mu.Lock()
	last := h.ranges[len(h.ranges)-1]
	h.mu.Unlock()
	if last != fmt.Sprintf("bytes=%d-", stored) {
		t.Errorf("asked Range %q, want from %d", last, stored)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, m.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
		t.Error("the installed tool differs from the package")
	}
}

// An extraction that fails once a file's bytes are written (here, a wrong
// CRC) confirms them before it closes the file: in the same run, Keepin's
// file goes and a file put in its place stays (RC4-01).
func TestFailedExtractionIsProvenByContent(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprint("replaced ", replaced), func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "pkg.zip")
			body := []byte(strings.Repeat("deno body ", 3000))
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			w, err := zw.CreateRaw(&zip.FileHeader{Name: "deno.exe", Method: zip.Store, CRC32: 1,
				CompressedSize64: uint64(len(body)), UncompressedSize64: uint64(len(body))})
			if err != nil {
				t.Fatal(err)
			}
			w.Write(body)
			zw.Close()
			if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			l := owned.Open(dir, nil)
			place := filepath.Join(dir, "staging", "deno-ab12", "files")
			reserve := func(p string) (func(bool), error) { r, _ := l.Rel(p); return func(bool) { l.Closed(r) }, l.Reserve(r) }
			prove := func(p string, f *os.File) (*owned.Proof, error) { r, _ := l.Rel(p); return l.Prove(r, f, 0) }
			if err := extract(archive, []File{{From: "deno.exe", To: "deno.exe"}}, place, 1<<20, reserve, prove, nil); err == nil {
				t.Fatal("a wrong CRC was extracted")
			}
			dst := filepath.Join(place, "deno.exe")
			if got, _ := os.ReadFile(dst); !bytes.Equal(got, body) {
				t.Fatalf("the failed file holds %d bytes, not what was written", len(got))
			}
			if replaced {
				if err := os.WriteFile(dst, []byte("milik pengguna"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			l.RemoveTree("staging/deno-ab12")
			got, err := os.ReadFile(dst)
			switch {
			case replaced && string(got) != "milik pengguna":
				t.Error("the file put in place of Keepin's was removed or changed")
			case !replaced && err == nil:
				t.Error("Keepin's failed extraction stayed")
			}
		})
	}
}

// Independent review of the RC4-01 fix: a fresh download that ends before
// or soon after its first byte (Batal, or a cut right after the headers)
// leaves no file of Keepin's behind, in the same run, and its own file is
// never set aside into staging\kept as if it were someone else's.
func TestEarlyEndLeavesNothingBehind(t *testing.T) {
	for _, tc := range []struct {
		name string
		body int
		cut  bool
	}{{"Batal before the first byte", 0, false}, {"Batal after 50000 bytes", 50000, false}, {"cut before the first byte", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			e, r, h, content := cutEnv(t, 0)
			m := e.manager(t, r)
			h.mu.Lock()
			h.answer = func(w http.ResponseWriter, req *http.Request) bool {
				w.Header().Set("ETag", `"v1"`)
				w.Header().Set("Content-Length", fmt.Sprint(len(content)))
				w.WriteHeader(http.StatusOK)
				w.Write(content[:tc.body])
				w.(http.Flusher).Flush()
				if tc.cut {
					time.Sleep(100 * time.Millisecond)
					conn, _, _ := w.(http.Hijacker).Hijack()
					conn.Close()
					return true
				}
				<-req.Context().Done()
				return true
			}
			h.mu.Unlock()
			m.Install(YtDlp)
			if !tc.cut {
				for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					if st, err := os.Stat(m.partPath(r)); err == nil && st.Size() >= int64(tc.body) {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("the download did not start")
					}
				}
				time.Sleep(100 * time.Millisecond)
				m.Cancel(YtDlp)
			}
			if s := settle(t, m, YtDlp); s.Phase == Ready {
				t.Fatalf("finished: %v", s)
			}
			if !tc.cut {
				if _, err := os.Lstat(m.partPath(r)); err == nil {
					t.Error("Keepin's own partial stayed after Batal")
				}
			}
			m.Install(YtDlp)
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Fatalf("retry: %v %v", s, s.Err)
			}
			if k, _ := os.ReadDir(filepath.Join(e.dir, "staging", "kept")); len(k) > 0 {
				t.Errorf("Keepin's own file was set aside into staging\\kept: %s", k[0].Name())
			}
		})
	}
}

// Independent review of the RC4-01 fix: an extracted file that fails on
// its first read is left empty with nothing to prove it; the install's
// clean-up must still remove it, so no file of Keepin's stays in staging.
func TestExtractionFailingAtOnceLeavesNothing(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	bad := []byte("not deflate data at all, this is broken")
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "bin/ffmpeg.exe", Method: zip.Deflate, CRC32: 1,
		CompressedSize64: uint64(len(bad)), UncompressedSize64: 1000})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(bad)
	zw.Close()
	r := e.pub.zipRelease(buf.Bytes(), []File{{From: "bin/ffmpeg.exe", To: "ffmpeg.exe"}}, "ffmpeg.exe", "ffmpeg version 9.1")
	m := e.manager(t, r)
	m.Install(FFmpeg)
	if s := settle(t, m, FFmpeg); s.Phase == Ready || apperr.CodeOf(s.Err) != apperr.ToolIntegrity {
		t.Fatalf("broken entry: %v %v", s, s.Err)
	}
	var left []string
	filepath.WalkDir(filepath.Join(e.dir, "staging"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			left = append(left, p)
		}
		return nil
	})
	if len(left) != 0 {
		t.Errorf("files left in staging: %v", left)
	}
}

// Independent review of the B1-01 fix: closing Keepin during a package
// download stops it as the jobs stop, with exactly the bytes it confirmed
// on disk, so the next run goes on from them rather than keeping the file
// aside and starting over.
func TestCloseKeepsTheDownloadToGoOn(t *testing.T) {
	e := newEnv(t)
	content := []byte("1" + strings.Repeat(" tool body", 60000)) // 600 kB
	r := e.pub.exeRelease("1", content)
	h := &rangeHost{etag: `"v1"`}
	e.pub.serve = h.serve(content, "/v1/tool.exe")
	m := e.manager(t, r)
	const sent = 300 << 10 // past the first confirm, short of the next
	h.mu.Lock()
	h.answer = func(w http.ResponseWriter, req *http.Request) bool {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		w.WriteHeader(http.StatusOK)
		w.Write(content[:sent])
		w.(http.Flusher).Flush()
		<-req.Context().Done()
		return true
	}
	h.mu.Unlock()
	m.Install(YtDlp)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if st, err := os.Stat(m.partPath(r)); err == nil && st.Size() >= sent {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the download did not start")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if err := m.Install(YtDlp); err == nil {
		t.Error("an install started after Shutdown")
	}
	// The next run.
	h.mu.Lock()
	before := len(h.ranges)
	h.mu.Unlock()
	m2 := e.manager(t, r)
	m2.Install(YtDlp)
	if s := settle(t, m2, YtDlp); s.Phase != Ready {
		t.Fatalf("going on: %v %v", s, s.Err)
	}
	h.mu.Lock()
	asked := h.ranges[before:]
	h.mu.Unlock()
	if len(asked) != 1 || asked[0] != fmt.Sprintf("bytes=%d-", sent) {
		t.Errorf("asked %q, want one request going on from %d", asked, sent)
	}
	if k, _ := os.ReadDir(filepath.Join(e.dir, "staging", "kept")); len(k) > 0 {
		t.Errorf("Keepin's own download was set aside: %s", k[0].Name())
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, m2.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
		t.Error("the installed tool differs from the package")
	}
}

// probeHeld holds the version probe until the install is stopped.
type probeHeld struct{ started chan struct{} }

func (p *probeHeld) Run(ctx context.Context, c tool.Command) error {
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}

// Second independent review of the B1-01 fix: closing Keepin while a
// downloaded, verified package is checked keeps it, as a download is kept:
// the next run installs it without fetching it again. Batal still removes
// it (TestCancelInstall).
func TestCloseWhileCheckingKeepsThePackage(t *testing.T) {
	e := newEnv(t)
	archive := zipOf(t, map[string]string{"ff/bin/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame"})
	r := e.pub.zipRelease(archive, []File{{From: "ff/bin/ffmpeg.exe", To: "ffmpeg.exe"}}, "ffmpeg.exe", "libmp3lame")
	held := &probeHeld{started: make(chan struct{})}
	m := e.managerWith(t, held, r)
	m.Install(FFmpeg)
	select {
	case <-held.started:
	case <-time.After(20 * time.Second):
		t.Fatal("the probe never ran")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, err := os.Stat(m.partPath(r)); err != nil {
		t.Fatalf("the verified package is gone: %v", err)
	}
	before := e.pub.hit("/z/pkg.zip")
	m2 := e.manager(t, r)
	m2.Install(FFmpeg)
	if s := settle(t, m2, FFmpeg); s.Phase != Ready {
		t.Fatalf("next run: %v %v", s, s.Err)
	}
	if got := e.pub.hit("/z/pkg.zip") - before; got != 0 {
		t.Errorf("the package was fetched %d more times", got)
	}
	if _, err := os.Stat(m2.partPath(r)); err == nil {
		t.Error("the package stayed after the install")
	}
}

// Third independent review of the B1-01 fix: a plain executable is moved
// into the staging folder before its probe, so closing then leaves neither
// it nor its record behind: the next start downloads it again.
func TestCloseWhileCheckingAnExecutableLeavesNoRecord(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	held := &probeHeld{started: make(chan struct{})}
	m := e.managerWith(t, held, r)
	m.Install(YtDlp)
	select {
	case <-held.started:
	case <-time.After(20 * time.Second):
		t.Fatal("the probe never ran")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	for _, p := range []string{m.partPath(r), m.partPath(r) + ".json"} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s stayed", filepath.Base(p))
		}
	}
	m2 := e.manager(t, r)
	m2.Install(YtDlp)
	if s := settle(t, m2, YtDlp); s.Phase != Ready {
		t.Fatalf("next run: %v %v", s, s.Err)
	}
}
