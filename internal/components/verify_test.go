package components

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// waitVerified waits for Verify to end.
func waitVerified(t *testing.T, m *Manager, name Name) Status {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if s := m.Status(name); !s.Verifying {
			return s
		}
	}
	t.Fatal("Verify never ended")
	return Status{}
}

// Verify checks the installed files at start, running no process, and is
// not usable meanwhile (PRD 4.3, U26): intact, it is usable; changed, it
// is Broken before anything may run.
func TestVerifyAtStart(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, rel)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	runs := e.run.runs.Load()

	m2 := e.manager(t, rel)
	var mu sync.Mutex
	var seen []Status
	m2.OnChange(func(s Status) { mu.Lock(); seen = append(seen, s); mu.Unlock() })
	m2.Verify(YtDlp)
	s := waitVerified(t, m2, YtDlp)
	if !s.Usable() || s.Err != nil {
		t.Fatalf("intact: %+v", s)
	}
	mu.Lock()
	if len(seen) == 0 || !seen[0].Verifying || seen[0].Usable() {
		t.Errorf("not shown as verifying first: %+v", seen)
	}
	mu.Unlock()
	if e.run.runs.Load() != runs {
		t.Error("Verify ran a process")
	}
	// Checked once: Acquire does not hash again, and Verify does nothing.
	m2.Verify(YtDlp)
	if m2.Status(YtDlp).Verifying {
		t.Error("verified twice")
	}

	os.WriteFile(filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe"), []byte("tool 1 but changed"), 0o755)
	m3 := e.manager(t, rel)
	m3.Verify(YtDlp)
	s = waitVerified(t, m3, YtDlp)
	if s.Phase != Broken || !apperr.Is(s.Err, apperr.ToolIntegrity) || s.Usable() {
		t.Fatalf("changed: %+v", s)
	}
}

// Nothing to verify: an absent component stays as it is.
func TestVerifyAbsentDoesNothing(t *testing.T) {
	e := newEnv(t)
	m := e.manager(t, e.pub.exeRelease("1", []byte("tool 1")))
	m.Verify(YtDlp)
	if s := m.Status(YtDlp); s.Verifying || s.Phase != Absent {
		t.Fatalf("%+v", s)
	}
}
