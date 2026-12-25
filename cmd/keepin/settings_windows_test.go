package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/settings"
)

// hold keeps p from being read, as another program can: it opens p without
// sharing it and locks its content. The lock is for CI's race detector, where
// p was read although it was open without sharing. release ends it, once.
func hold(t *testing.T, p string) (release func()) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	var h windows.Handle
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		h, err = windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != windows.ERROR_SHARING_VIOLATION || time.Now().After(end) {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() { windows.CloseHandle(h) })
	t.Cleanup(release)
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1<<20, 0, new(windows.Overlapped)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(p); err == nil {
		t.Fatal("the file can be read while it is held")
	}
	return release
}

// Another program holds settings.json as Keepin starts. For a moment, the
// start waits for it. For longer, the defaults are used, and the change made
// once it is free keeps what the file holds.
func TestHeldSettingsAreKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	body := `{"schemaVersion":1,"language":"en","theme":"light","quality":"720","maxActive":4,"seenVersion":"0.5.1"}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	release := hold(t, p)
	time.AfterFunc(20*time.Millisecond, release)
	if s, err := (&settings.Store{Path: p, Replace: hostfs.Replace}).Load(); err != nil || s.MaxActive != 4 {
		t.Errorf("held for a moment: %+v, %v", s, err)
	}

	release = hold(t, p)
	st := &settings.Store{Path: p, Replace: hostfs.Replace}
	if s, err := st.Load(); err == nil || s.MaxActive != 2 {
		t.Fatalf("held: %+v, %v", s, err)
	}
	dark := func(s *settings.Settings) { s.Theme = settings.ThemeDark }
	if _, err := st.Update(dark); err == nil {
		t.Error("saved over a file another program holds")
	}
	release()
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Fatalf("the held file is now %s", b)
	}
	if _, err := st.Update(dark); err != nil {
		t.Fatal(err)
	}
	s, err := (&settings.Store{Path: p}).Load()
	if err != nil || s.Theme != settings.ThemeDark || s.Language != "en" || s.Quality != "720" || s.MaxActive != 4 || s.SeenVersion != "0.5.1" {
		t.Errorf("read again: %+v, %v", s, err)
	}
}
