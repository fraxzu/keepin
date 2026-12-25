package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/settings"
)

// hold opens p as a program that shares it with nobody does. A virus scanner
// may still have the file open from the moment before: hold waits for it.
func hold(t *testing.T, p string) (release func()) {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	for end := time.Now().Add(5 * time.Second); err == windows.ERROR_SHARING_VIOLATION && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
		h, err = syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	}
	if err != nil {
		t.Fatal(err)
	}
	return func() { syscall.CloseHandle(h) }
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
