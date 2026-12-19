package diag

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func newLog(t *testing.T) (*Log, *time.Time) {
	now := t0
	return &Log{Dir: filepath.Join(t.TempDir(), "logs"), Now: func() time.Time { return now }}, &now
}

func TestRecordsOnlyPlainWords(t *testing.T) {
	l, _ := newLog(t)
	if err := l.Record(Event{Kind: "job", Code: "offline", Platform: "youtube", Stage: "download", Version: "0.5.0-phase5"}); err != nil {
		t.Fatal(err)
	}
	// Free text of every kind is refused whole: a URL, a path, a title, a
	// token, a cookie, a message.
	for _, e := range []Event{
		{Kind: "job", Code: "https://rr1---sn.googlevideo.com/videoplayback?sig=abc"},
		{Kind: "job", Platform: `C:\Users\Anda\Downloads`},
		{Kind: "job", Stage: "Jalan sore di kota"},
		{Kind: "job", Code: "token=eyJhbGciOi"},
		{Kind: "job", Platform: "SID=31d4d96e407aad42; HSID"},
		{Kind: "job", Stage: "error: connection reset by peer"},
		{Kind: "Job"},
		{Kind: ""},
		{Kind: "job", Platform: "../../etc"},
		{Kind: "job", Code: strings.Repeat("a", 41)},
	} {
		if err := l.Record(e); !errors.Is(err, ErrField) {
			t.Errorf("%+v: %v", e, err)
		}
	}
	got, err := l.Events()
	if err != nil || len(got) != 1 || got[0].Code != "offline" || !got[0].At.Equal(t0) {
		t.Fatalf("%+v %v", got, err)
	}
	raw, _ := os.ReadFile(filepath.Join(l.Dir, current))
	for _, secret := range []string{"googlevideo", "Anda", "Jalan", "eyJ", "SID", "reset"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

// The files stay within MaxBytes together: the older half goes when the
// newer is full.
func TestStaysWithinItsSize(t *testing.T) {
	l, _ := newLog(t)
	l.Max = 20_000 // MaxBytes in small
	e := Event{Kind: "job", Code: "media_invalid", Platform: "facebook", Stage: "verify", Version: "0.5.0"}
	for i := 0; i < 600; i++ {
		if err := l.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	var total int64
	for _, n := range []string{current, previous} {
		st, err := os.Stat(filepath.Join(l.Dir, n))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		total += st.Size()
	}
	if total > l.Max {
		t.Errorf("%d bytes kept, over %d", total, l.Max)
	}
}

// Entries older than seven days are neither shown nor exported, and their
// files go.
func TestForgetsAfterSevenDays(t *testing.T) {
	l, now := newLog(t)
	l.Record(Event{Kind: "start", Version: "0.5.0"})
	old := filepath.Join(l.Dir, current)
	os.Chtimes(old, t0, t0)
	*now = t0.Add(MaxAge + time.Hour)
	if got, _ := l.Events(); len(got) != 0 {
		t.Errorf("an old entry is shown: %+v", got)
	}
	l.Record(Event{Kind: "start", Version: "0.5.1"})
	got, _ := l.Events()
	if len(got) != 1 || got[0].Version != "0.5.1" {
		t.Errorf("after the next entry: %+v", got)
	}
}

// An export holds what Events shows, and a line edited by hand into the
// file is neither shown nor exported.
func TestExportIsWhatIsShown(t *testing.T) {
	l, _ := newLog(t)
	l.Record(Event{Kind: "component", Code: "tool_integrity", Platform: "ffmpeg", Stage: "fetching"})
	f, _ := os.OpenFile(filepath.Join(l.Dir, current), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"at":"2026-12-19T12:00:00Z","kind":"job","stage":"https://example.com/secret"}` + "\n")
	f.WriteString("not json\n")
	f.Close()
	out := filepath.Join(t.TempDir(), "keepin-diagnostik.txt")
	if err := l.Export(out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if strings.Count(string(b), "\n") != 1 || strings.Contains(string(b), "secret") || !strings.Contains(string(b), "tool_integrity") {
		t.Errorf("export = %s", b)
	}
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Events(); len(got) != 0 {
		t.Error("cleared log still shows entries")
	}
}

func TestNoDirWritesNothing(t *testing.T) {
	var l *Log
	if err := l.Record(Event{Kind: "start"}); err != nil {
		t.Fatal(err)
	}
	if err := (&Log{}).Record(Event{Kind: "start"}); err != nil {
		t.Fatal(err)
	}
}
