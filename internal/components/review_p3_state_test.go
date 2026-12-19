package components

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewNewerStatePreserved(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	if err := m.Install(YtDlp); err != nil {
		t.Fatal(err)
	}
	st := settle(t, m, YtDlp)
	if st.Phase != Ready {
		t.Fatal(st)
	}
	f := filepath.Join(e.dir, stateFile)
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	later := strings.Replace(string(b), `"schemaVersion": 1`, `"schemaVersion": 2`, 1)
	if later == string(b) {
		t.Fatal("fixture")
	}
	if err := os.WriteFile(f, []byte(later), 0600); err != nil {
		t.Fatal(err)
	}
	_, _ = New(Config{Dir: e.dir, Releases: []Release{r}})
	if _, err := os.Stat(file); err != nil {
		t.Error("opening older build deleted files belonging to a newer schema")
	}
}
func TestReviewIncompleteState(t *testing.T) {
	for _, record := range []string{"null", "{}"} {
		t.Run(record, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("unexpected startup panic: %v", p)
				}
			}()
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, stateFile), []byte(`{"schemaVersion":1,"components":{"yt-dlp":`+record+`}}`), 0600); err != nil {
				t.Fatal(err)
			}
			m, err := New(Config{Dir: d})
			if err != nil {
				return
			}
			if m.Status(YtDlp).Phase == Ready {
				t.Error("incomplete entry reported Ready")
			}
		})
	}
}
func TestReviewRemovalWriteFailure(t *testing.T) {
	e := newEnv(t)
	r := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, r)
	if err := m.Install(YtDlp); err != nil {
		t.Fatal(err)
	}
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatal(s)
	}
	m.cfg.Replace = func(src, dst string) error { return os.ErrPermission }
	if err := m.Remove(YtDlp); err == nil {
		t.Fatal("expected write error")
	}
	s := m.Status(YtDlp)
	again := e.manager(t, r).Status(YtDlp)
	if s.Phase != again.Phase {
		t.Errorf("after failed removal UI=%s, restart=%s, decision=%q", s.Phase, again.Phase, s.Decision)
	}
}
