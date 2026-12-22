package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/fsutil"
)

func entry(i int) Entry {
	return Entry{Key: fmt.Sprintf("k%04d", i), Title: fmt.Sprintf("Klip %d", i), Platform: "youtube", Format: "MP4 · 1080p",
		Ext: ".mp4", Size: int64(i), Path: fmt.Sprintf(`C:\x\Klip %d.mp4`, i), At: time.Date(2026, 12, 19, 9, i%60, 0, 0, time.UTC)}
}

// One job, one entry: adding it again changes nothing (PRD 10.2, U16).
func TestOneEntryPerJob(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	s := New(p, nil)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Add(entry(1)); err != nil {
			t.Fatal(err)
		}
	}
	s.Add(entry(2))
	if s.Len() != 2 {
		t.Fatalf("%d entries for two jobs", s.Len())
	}
	again := New(p, nil)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	got := again.Entries()
	if len(got) != 2 || got[0].Key != "k0002" || got[1].Key != "k0001" {
		t.Fatalf("entries = %+v", got)
	}
	if err := s.Add(Entry{Title: "no key"}); err == nil {
		t.Error("an entry without its job's key was taken")
	}
}

func TestKeepsTheNewestFiveHundred(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	s := New(p, nil)
	s.Load()
	for i := 1; i <= Limit+20; i++ {
		if err := s.Add(entry(i)); err != nil {
			t.Fatal(err)
		}
	}
	again := New(p, nil)
	again.Load()
	got := again.Entries()
	if len(got) != Limit || got[0].Key != fmt.Sprintf("k%04d", Limit+20) || got[Limit-1].Key != "k0021" {
		t.Fatalf("%d entries, first %s, last %s", len(got), got[0].Key, got[len(got)-1].Key)
	}
}

// Removing entries never touches the media (PRD 5.5); clearing also
// removes the copy of a damaged history (PRD 10.3).
func TestRemoveAndClearKeepTheMedia(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "Klip.mp4")
	os.WriteFile(media, []byte("media"), 0o644)
	p := filepath.Join(dir, "history.json")
	os.WriteFile(p, []byte(`{"schemaVersion":1,"entries":[`), 0o644)
	s := New(p, nil)
	if err := s.Load(); !errors.Is(err, fsutil.ErrDamagedFile) {
		t.Fatalf("damaged: %v", err)
	}
	e := entry(1)
	e.Path = media
	s.Add(e)
	s.Add(entry(2))
	if _, err := os.Stat(p + ".damaged"); err != nil {
		t.Fatal("no copy of the damaged history")
	}
	if err := s.Remove("k0001"); err != nil || s.Len() != 1 {
		t.Fatalf("remove: %v, %d left", err, s.Len())
	}
	if err := s.Clear(); err != nil || s.Len() != 0 {
		t.Fatalf("clear: %v", err)
	}
	for _, gone := range []string{p, p + ".damaged"} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s stayed after clearing", filepath.Base(gone))
		}
	}
	if _, err := os.Stat(media); err != nil {
		t.Error("the media went with the history")
	}
	again := New(p, nil)
	if again.Load(); again.Len() != 0 {
		t.Error("the cleared history came back")
	}
}

func TestNewerHistoryIsNeverWritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	newer := `{"schemaVersion":2,"entries":{"by":"date"}}`
	os.WriteFile(p, []byte(newer), 0o644)
	s := New(p, nil)
	if err := s.Load(); !errors.Is(err, fsutil.ErrNewerFile) {
		t.Fatalf("newer: %v", err)
	}
	if err := s.Add(entry(1)); !errors.Is(err, fsutil.ErrNewerFile) {
		t.Errorf("add: %v", err)
	}
	if err := s.Clear(); !errors.Is(err, fsutil.ErrNewerFile) {
		t.Errorf("clear: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != newer {
		t.Fatal("newer history rewritten")
	}
}

func TestMatch(t *testing.T) {
	e := Entry{Title: "Jalan Sore di Kota", Platform: "tiktok"}
	for _, tc := range []struct {
		q, p string
		want bool
	}{{"", "", true}, {"sore", "", true}, {" KOTA ", "tiktok", true}, {"pagi", "", false}, {"", "youtube", false}} {
		if got := e.Match(tc.q, tc.p); got != tc.want {
			t.Errorf("Match(%q, %q) = %v", tc.q, tc.p, got)
		}
	}
}

// Each change tells the listener, after the store's lock is let go: it
// may read the history at once (second review of Phase 4).
func TestChangesAreAnnounced(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "history.json"), nil)
	s.Load()
	var seen []int
	s.OnChange(func() { seen = append(seen, s.Len()) })
	s.Add(entry(1))
	s.Add(entry(1)) // no change
	s.Add(entry(2))
	s.Remove("k0001")
	s.Clear()
	if fmt.Sprint(seen) != "[1 2 1 0]" {
		t.Errorf("announced lengths %v", seen)
	}
}

// Change edits one entry and keeps its key; older files have no creator.
func TestChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s := New(path, nil)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		if err := s.Add(Entry{Key: k, Title: "Video " + k}); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	s.OnChange(func() { calls++ })
	if err := s.Change("a", func(e *Entry) { e.Key, e.Author, e.Seconds = "x", "Dapur Kita", 75 }); err != nil {
		t.Fatal(err)
	}
	_ = s.Change("a", func(*Entry) {})
	_ = s.Change("none", func(e *Entry) { e.Title = "?" })
	if calls != 1 {
		t.Errorf("%d changes told, want 1", calls)
	}
	again := New(path, nil)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	got := again.Entries()
	if len(got) != 2 || got[1].Key != "a" || got[1].Seconds != 75 || !got[1].Match("dapur", "") || got[0].Match("dapur", "") {
		t.Fatalf("entries %+v", got)
	}
}
