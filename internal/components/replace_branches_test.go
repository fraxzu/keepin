package components

// Written by the third independent review of Revision 2: each failure
// branch of replacing a folder of the same version.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"keepin.my.id/desktop/internal/tool"
)

type hookRunner struct {
	inner *fakeRunner
	hook  func(exe string)
}

func (h *hookRunner) Run(ctx context.Context, c tool.Command) error {
	err := h.inner.Run(ctx, c)
	if h.hook != nil {
		h.hook(c.Path)
	}
	return err
}

func (e *env) managerWith(t *testing.T, run tool.Runner, rels ...Release) *Manager {
	t.Helper()
	m, err := New(Config{Dir: e.dir, HTTP: e.pub.srv.Client(), Runner: run, Releases: rels, Decisions: e.dec,
		Keys: map[string][]byte{"test.asc": e.pub.armoredKey()}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func useOK(t *testing.T, m *Manager) bool {
	l, err := m.Acquire(FFmpeg)
	if err != nil {
		return false
	}
	defer l.Release()
	return exists(l.Exe)
}

// place -> final rename fails (file of the new folder held at probe time).
func TestReplacementWhenTheNewFolderCannotMoveIn(t *testing.T) {
	e, r, st := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	marker := filepath.Join(e.dir, st.Installed.Dir, "marker.txt")
	os.WriteFile(marker, []byte("x"), 0o644)
	var held *os.File
	run := &hookRunner{inner: e.run, hook: func(exe string) {
		held, _ = os.Open(filepath.Join(filepath.Dir(exe), "avcodec.dll"))
	}}
	m := e.managerWith(t, run, r)
	if !useOK(t, m) {
		t.Fatal("setup use")
	}
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	if held != nil {
		held.Close()
	}
	t.Logf("status %v err %v asset %s marker %v", s, s.Err, s.Installed.Asset, exists(marker))
	if s.Phase == Ready && (!exists(marker) || !useOK(t, m)) {
		t.Error("Ready but the old folder is not back")
	}
}

// final -> aside rename fails (a file of the folder in use held).
func TestReplacementWhenTheFolderInUseCannotMoveAside(t *testing.T) {
	e, r, st := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	dir := filepath.Join(e.dir, st.Installed.Dir)
	held, err := os.Open(filepath.Join(dir, "avutil.dll"))
	if err != nil {
		t.Fatal(err)
	}
	m := e.manager(t, r)
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	held.Close()
	t.Logf("status %v err %v asset %s", s, s.Err, s.Installed.Asset)
	if s.Phase == Ready && !useOK(t, m) {
		t.Error("Ready but unusable")
	}
}

// Record write fails and a file of the aside folder is held, so it cannot
// come back.
func TestReplacementWhenTheFolderInUseCannotComeBack(t *testing.T) {
	e, r, _ := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	m := e.manager(t, r)
	if !useOK(t, m) {
		t.Fatal("setup")
	}
	var held *os.File
	m.cfg.Replace = func(src, dst string) error {
		ms, _ := filepath.Glob(filepath.Join(e.dir, "staging", "ffmpeg-*", "previous", "avutil.dll"))
		if len(ms) == 1 && held == nil {
			held, _ = os.Open(ms[0])
		}
		return os.ErrPermission
	}
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	if held != nil {
		held.Close()
	} else {
		t.Log("could not hold the aside file")
	}
	t.Logf("status %v err %v", s, s.Err)
	if s.Phase == Ready && !useOK(t, m) {
		t.Error("Ready but unusable")
	}
	m.cfg.Replace = nil
	m.Install(FFmpeg)
	if s := settle(t, m, FFmpeg); s.Phase != Ready || !useOK(t, m) {
		t.Errorf("retry: %v %v", s, s.Err)
	}
	// restart sees the same
	m2 := e.manager(t, r)
	if !useOK(t, m2) {
		t.Errorf("after restart: %v", m2.Status(FFmpeg))
	}
}

// Fresh install over a leftover folder of the same version, record write
// fails: Absent, nothing of the leftover is a reason for Broken.
func TestFreshInstallOverALeftoverWhenTheRecordFails(t *testing.T) {
	e, r, st := ffmpegEnv(t)
	// forget the record, keep the folder
	writeState(t, e.dir, `{"schemaVersion":1,"components":{}}`)
	_ = st
	m := e.manager(t, r)
	// New sweeps unused version folders; recreate a leftover after New.
	left := filepath.Join(e.dir, "bin", "ffmpeg", r.Version)
	os.MkdirAll(left, 0o755)
	os.WriteFile(filepath.Join(left, "junk"), []byte("j"), 0o644)
	m.cfg.Replace = func(src, dst string) error { return os.ErrPermission }
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	t.Logf("status %v err %v leftover back %v", s, s.Err, exists(filepath.Join(left, "junk")))
	if s.Phase != Absent || s.Err == nil {
		t.Errorf("status %v %v", s, s.Err)
	}
}
