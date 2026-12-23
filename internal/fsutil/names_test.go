package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"Pagi di Pasar Beringharjo":        "Pagi di Pasar Beringharjo",
		`a/b\c:d*e?f"g<h>i|j`:              "a-b-c-d e f'g h i-j",
		"Ends with dots...":                "Ends with dots",
		"  spaced   out  ":                 "spaced out",
		"CON":                              "CON_",
		"con.mp4 copy":                     "con.mp4 copy_",
		"LPT1":                             "LPT1_",
		"COM¹":                             "COM¹_",
		"Console":                          "Console",
		"":                                 "youtube-abc",
		"...":                              "youtube-abc",
		"tab\there\nnewline":               "tab here newline",
		"日本語のタイトル 🎵":                       "日本語のタイトル 🎵",
		"Lagu Indonesia — Versi Akustik ✨": "Lagu Indonesia — Versi Akustik ✨",
		"zero​width":                       "zerowidth",
	}
	for in, want := range cases {
		if got := SafeName(in, "youtube-abc"); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("ä", 300)
	if got := SafeName(long, "x"); utf8.RuneCountInString(got) != maxNameRunes || !utf8.ValidString(got) {
		t.Errorf("long title cut to %d runes", utf8.RuneCountInString(got))
	}
	// Android's file systems count bytes: 255 for the whole name.
	for _, r := range []string{"動", "ก", "🎵", "a動"} {
		got := SafeName(strings.Repeat(r, 120), "x")
		if len(got+" (9999).webm") > 255 || len(got) < 200-3 && r != "a動" || !utf8.ValidString(got) {
			t.Errorf("%q cut to %d bytes", r, len(got))
		}
	}
}

func TestClaimNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "Judul.mp4")
	os.WriteFile(existing, []byte("old"), 0o644)
	var mu sync.Mutex
	got := map[string]bool{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := Claim(dir, "Judul", ".mp4")
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if got[p] {
				t.Errorf("name %s claimed twice", p)
			}
			got[p] = true
		}()
	}
	wg.Wait()
	if b, _ := os.ReadFile(existing); string(b) != "old" {
		t.Fatal("existing file was overwritten")
	}
	if !got[filepath.Join(dir, "Judul (2).mp4")] || !got[filepath.Join(dir, "Judul (9).mp4")] || len(got) != 8 {
		t.Fatalf("claimed %v", got)
	}
}
