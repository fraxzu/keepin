package components

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// Phase 3 Revision 1: the component record, removal and metadata
// downloads (review P3-01, P3-03, P3-04). Codex's own reproductions are
// kept in review_p3_*_test.go.

// installed returns an env with release "1" of the test tool installed.
func installedEnv(t *testing.T) (*env, Release, *Manager, Status) {
	t.Helper()
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	if err := m.Install(YtDlp); err != nil {
		t.Fatal(err)
	}
	st := settle(t, m, YtDlp)
	if st.Phase != Ready {
		t.Fatalf("setup: %v %v", st, st.Err)
	}
	return e, r, m, st
}

func writeState(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// A newer Keepin's record is held: this one changes nothing on disk,
// neither the record, nor the folders it names, nor staging; it does not
// use the components, and refuses Install and Remove before any download.
func TestNewerRecordIsHeld(t *testing.T) {
	e, r, _, st := installedEnv(t)
	file := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
	other := filepath.Join(e.dir, "bin", "yt-dlp", "3.0") // a newer Keepin's version
	staging := filepath.Join(e.dir, "staging", "yt-dlp-newer")
	for _, d := range []string{other, staging} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(e.dir, stateFile))
	newer := bytes.Replace(raw, []byte(`"schemaVersion": 1`), []byte(`"schemaVersion": 2`), 1)
	writeState(t, e.dir, string(newer))

	m := e.manager(t, r)
	if err := m.Problem(); !errors.Is(err, ErrNewerState) {
		t.Fatalf("problem = %v", err)
	}
	s := m.Status(YtDlp)
	if s.Phase == Ready || !errors.Is(s.Err, ErrNewerState) {
		t.Errorf("status = %v %v", s, s.Err)
	}
	if _, err := m.Acquire(YtDlp); err == nil {
		t.Error("a component of a newer record was run")
	}
	before := e.pub.hit("/v1/SUMS")
	if err := m.Install(YtDlp); !errors.Is(err, ErrNewerState) {
		t.Errorf("Install = %v", err)
	}
	if err := m.Remove(YtDlp); !errors.Is(err, ErrNewerState) {
		t.Errorf("Remove = %v", err)
	}
	if e.pub.hit("/v1/SUMS") != before {
		t.Error("Install downloaded although it could not record the result")
	}
	if err := m.Later(YtDlp); err != nil {
		t.Errorf("Later touches only settings and stays possible: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(e.dir, stateFile))
	if !bytes.Equal(after, newer) {
		t.Error("the newer record was rewritten")
	}
	for _, p := range []string{file, other, staging} {
		if !exists(p) {
			t.Errorf("%s was removed", p)
		}
	}
}

// A record that cannot be read leaves the components absent and every
// file in place; the user's first change keeps a copy of the record.
func TestDamagedRecordKeepsFilesUntilRepaired(t *testing.T) {
	for _, body := range []string{`{"schemaVersion":1,"components":`, `{"components":{}}`, `{"schemaVersion":1}`, `[]`} {
		t.Run(body, func(t *testing.T) {
			e, r, _, st := installedEnv(t)
			file := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
			writeState(t, e.dir, body)
			m := e.manager(t, r)
			if err := m.Problem(); !errors.Is(err, ErrDamagedState) {
				t.Fatalf("problem = %v", err)
			}
			if s := m.Status(YtDlp); s.Phase == Ready {
				t.Errorf("status = %v", s)
			}
			if !exists(file) {
				t.Fatal("a damaged record led to removing the component")
			}
			// Repair by installing again: a copy of the damaged record stays.
			if err := m.Install(YtDlp); err != nil {
				t.Fatal(err)
			}
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Fatalf("reinstall = %v %v", s, s.Err)
			}
			if got, _ := os.ReadFile(filepath.Join(e.dir, stateFile+".damaged")); string(got) != body {
				t.Errorf("copy = %q", got)
			}
			if m.Problem() != nil {
				t.Errorf("problem after repair = %v", m.Problem())
			}
			if s := e.manager(t, r).Status(YtDlp); s.Phase != Ready {
				t.Errorf("after restart = %v", s)
			}
		})
	}
}

// A record that is incomplete, or names a folder other than its own
// version's, is broken, never Ready, and never decides what is removed:
// Hapus clears it from the record and deletes nothing outside bin\yt-dlp\.
func TestRecordOutsideItsFolderIsNeverUsed(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	records := map[string]string{
		"null":          `null`,
		"empty":         `{}`,
		"no folder":     `{"version":"1","publisher":"p","asset":"a","dir":"","files":{"tool.exe":"` + hash + `"}}`,
		"profile root":  `{"version":"1","publisher":"p","asset":"a","dir":".","files":{"tool.exe":"` + hash + `"}}`,
		"climbs out":    `{"version":"1","publisher":"p","asset":"a","dir":"bin/yt-dlp/../..","files":{"tool.exe":"` + hash + `"}}`,
		"other tool":    `{"version":"1","publisher":"p","asset":"a","dir":"bin/ffmpeg/1","files":{"tool.exe":"` + hash + `"}}`,
		"bad version":   `{"version":"..","publisher":"p","asset":"a","dir":"bin/yt-dlp/..","files":{"tool.exe":"` + hash + `"}}`,
		"no executable": `{"version":"1","publisher":"p","asset":"a","dir":"bin/yt-dlp/1","files":{"other.dll":"` + hash + `"}}`,
		"bad hash":      `{"version":"1","publisher":"p","asset":"a","dir":"bin/yt-dlp/1","files":{"tool.exe":"xyz"}}`,
		"unsafe file":   `{"version":"1","publisher":"p","asset":"a","dir":"bin/yt-dlp/1","files":{"tool.exe":"` + hash + `","../../keep.txt":"` + hash + `"}}`,
	}
	for name, rec := range records {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			r := e.pub.exeRelease("1", []byte("tool 1"))
			keep := []string{filepath.Join(e.dir, "keep.txt"), filepath.Join(e.dir, "bin", "ffmpeg", "1", "tool.exe"),
				filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")}
			for _, p := range keep {
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte("keep"), 0o600)
			}
			writeState(t, e.dir, `{"schemaVersion":1,"components":{"yt-dlp":`+rec+`}}`)
			m := e.manager(t, r)
			s := m.Status(YtDlp)
			if s.Phase != Broken || s.Installed != nil || !apperr.Is(s.Err, apperr.ToolIntegrity) {
				t.Fatalf("status = %v %v", s, s.Err)
			}
			if _, err := m.Acquire(YtDlp); err == nil {
				t.Fatal("an incomplete record was run")
			}
			if err := m.Remove(YtDlp); err != nil {
				t.Fatal(err)
			}
			if s := m.Status(YtDlp); s.Phase != Absent {
				t.Errorf("after Hapus = %v", s)
			}
			for _, p := range keep {
				if !exists(p) {
					t.Errorf("%s was removed", p)
				}
			}
			if s := e.manager(t, r).Status(YtDlp); s.Phase != Absent || s.Err != nil {
				t.Errorf("after restart = %v %v", s, s.Err)
			}
		})
	}
}

// Installing another component repairs a record with one unreadable
// entry: that component is then absent at once, as after a restart, and
// the interface hears it.
func TestRepairSettlesTheUnreadableEntry(t *testing.T) {
	e := newEnv(t)
	yt := e.pub.exeRelease("1", []byte("tool 1"))
	ff := e.pub.zipRelease(zipOf(t, map[string]string{"ff/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame"}),
		[]File{{"ff/ffmpeg.exe", "ffmpeg.exe"}}, "ffmpeg.exe", "libmp3lame")
	writeState(t, e.dir, `{"schemaVersion":1,"components":{"yt-dlp":{}}}`)
	m := e.manager(t, yt, ff)
	if s := m.Status(YtDlp); s.Phase != Broken {
		t.Fatal(s)
	}
	var heard []Name
	var mu sync.Mutex
	m.OnChange(func(s Status) {
		mu.Lock()
		if s.Name == YtDlp && s.Phase == Absent {
			heard = append(heard, s.Name)
		}
		mu.Unlock()
	})
	m.Install(FFmpeg)
	if s := settle(t, m, FFmpeg); s.Phase != Ready {
		t.Fatalf("%v %v", s, s.Err)
	}
	if s := m.Status(YtDlp); s.Phase != Absent || s.Err != nil {
		t.Errorf("in this session = %v %v", s, s.Err)
	}
	mu.Lock()
	if len(heard) == 0 {
		t.Error("the interface was not told")
	}
	mu.Unlock()
	if s := e.manager(t, yt, ff).Status(YtDlp); s.Phase != Absent {
		t.Errorf("after restart = %v", s)
	}
}

// Records of components this Keepin does not know survive its writes.
func TestUnknownComponentRecordIsKept(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	writeState(t, e.dir, `{"schemaVersion":1,"components":{"aria2":{"version":"1.37","dir":"bin/aria2/1.37"}}}`)
	m := e.manager(t, r)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatal(s)
	}
	raw, _ := os.ReadFile(filepath.Join(e.dir, stateFile))
	if !strings.Contains(string(raw), `"aria2"`) || !strings.Contains(string(raw), `bin/aria2/1.37`) {
		t.Errorf("record lost: %s", raw)
	}
}

// A removal whose record cannot be written changes nothing but RemoveErr:
// the component stays installed and usable, with its files, the consent
// stays withdrawn, and a restart agrees. Trying again then removes it.
func TestFailedRemovalKeepsTheComponent(t *testing.T) {
	e, r, m, st := installedEnv(t)
	file := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
	m.cfg.Replace = func(src, dst string) error { return os.ErrPermission }
	if err := m.Remove(YtDlp); !apperr.Is(err, apperr.StateWriteFailed) {
		t.Fatalf("Remove = %v", err)
	}
	s := m.Status(YtDlp)
	if s.Phase != Ready || s.Installed == nil || !apperr.Is(s.RemoveErr, apperr.StateWriteFailed) || s.Decision != Undecided {
		t.Fatalf("after the failed removal = %v %v", s, s.RemoveErr)
	}
	if !exists(file) {
		t.Fatal("files removed although the record still names them")
	}
	l, err := m.Acquire(YtDlp)
	if err != nil {
		t.Fatalf("still installed, so still usable: %v", err)
	}
	l.Release()
	if again := e.manager(t, r).Status(YtDlp); again.Phase != s.Phase || again.Decision != s.Decision {
		t.Errorf("restart = %v, before = %v", again, s)
	}
	m.cfg.Replace = nil
	if err := m.Remove(YtDlp); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(YtDlp); s.Phase != Absent || s.RemoveErr != nil || exists(file) {
		t.Errorf("retry = %v %v", s, s.RemoveErr)
	}
}

// Hapus setelah selesai: when the record cannot be written as the last
// run ends, the component stays, says so, and new runs may use it again.
func TestFailedRemovalAfterTheRunShows(t *testing.T) {
	_, _, m, _ := installedEnv(t)
	l, err := m.Acquire(YtDlp)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(YtDlp); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(YtDlp); !s.RemoveWhenIdle {
		t.Fatal(s)
	}
	m.mu.Lock()
	m.cfg.Replace = func(src, dst string) error { return os.ErrPermission }
	m.mu.Unlock()
	var seen []Status
	m.OnChange(func(s Status) { seen = append(seen, s) })
	l.Release()
	s := m.Status(YtDlp)
	if s.Phase != Ready || s.RemoveWhenIdle || !apperr.Is(s.RemoveErr, apperr.StateWriteFailed) {
		t.Fatalf("after the run = %v %v", s, s.RemoveErr)
	}
	if len(seen) == 0 || seen[len(seen)-1].RemoveErr == nil {
		t.Error("the failure was not announced")
	}
	l2, err := m.Acquire(YtDlp)
	if err != nil {
		t.Fatalf("a component that stayed must run: %v", err)
	}
	l2.Release()
}

// A checksum list or signature that stops arriving during an update
// ends as offline, leaves staging empty and keeps the old version; Batal
// during it ends without an error.
func TestStalledMetadataKeepsTheOldVersion(t *testing.T) {
	for _, path := range []string{"/v2/SUMS", "/v2/SUMS.sig"} {
		for _, cancel := range []bool{false, true} {
			t.Run(path+map[bool]string{false: " stall", true: " cancel"}[cancel], func(t *testing.T) {
				e, _, _, _ := installedEnv(t)
				// Short only for the update under test, not for the setup
				// install before it (a slow CI runner stalled that one).
				defer setStall(200 * time.Millisecond)()
				r2 := e.pub.exeRelease("2", []byte("tool 2"))
				started := make(chan struct{})
				e.pub.serve = func(w http.ResponseWriter, q *http.Request) bool {
					if q.URL.Path != path {
						return false
					}
					w.Header().Set("Content-Length", "500")
					w.Write([]byte("a"))
					w.(http.Flusher).Flush()
					close(started)
					// Held until the client gives up: only the watchdog (or
					// Batal) ends it within settle's wait.
					select {
					case <-q.Context().Done():
					case <-time.After(30 * time.Second):
					}
					return true
				}
				m := e.manager(t, r2)
				if err := m.Install(YtDlp); err != nil {
					t.Fatal(err)
				}
				<-started
				if cancel {
					m.Cancel(YtDlp)
				}
				s := settle(t, m, YtDlp)
				if s.Phase != Ready || s.Installed == nil || s.Installed.Version != "1" {
					t.Fatalf("old version lost: %v", s)
				}
				switch {
				case cancel && s.Err != nil:
					t.Errorf("Batal reported %v", s.Err)
				case !cancel && !apperr.Is(s.Err, apperr.Offline):
					t.Errorf("want offline, got %v", s.Err)
				}
				if entries, _ := os.ReadDir(filepath.Join(e.dir, "staging")); len(entries) != 0 {
					t.Errorf("staging keeps %d entries", len(entries))
				}
				if l, err := m.Acquire(YtDlp); err != nil || l.Version != "1" {
					t.Errorf("old version not usable: %v", err)
				} else {
					l.Release()
				}
			})
		}
	}
}
