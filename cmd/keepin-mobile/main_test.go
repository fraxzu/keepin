package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

func TestNativeOptions(t *testing.T) {
	stream := []platform.Stream{{}}
	got := available([]planner.Option{{Tool: "ffmpeg", Streams: stream}, {}, {Streams: stream, Class: 720}})
	if len(got) != 1 || got[0].Class != 720 {
		t.Fatalf("options = %+v", got)
	}
}
func TestLibrary(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"video.mp4": "ok", ".partial": "unfinished", "claimed.mp4": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".keepin-01"), 0700); err != nil {
		t.Fatal(err)
	}
	a := newApp(dir)
	files := a.files.Peek()
	if len(files) != 1 || files[0].Name() != "video.mp4" {
		t.Fatalf("files = %v", files)
	}
}
func TestPhoneInput(t *testing.T) {
	a := newApp(t.TempDir())
	tt := ui.NewTester(a.view, 320, 640)
	defer tt.Close()
	if err := tt.Click("Cek tautan"); err != nil {
		t.Fatal(err)
	}
	if a.busy.Peek() || a.status.Peek() == "" {
		t.Fatal("missing invalid link feedback")
	}
	a.input.Set("https://www.instagram.com/reel/ABC123/")
	a.check()
	if a.busy.Peek() || !strings.Contains(a.status.Peek(), "YouTube") {
		t.Fatal(a.status.Peek())
	}
}
func TestStatus(t *testing.T) {
	if !strings.Contains(progressText(engine.Progress{Done: 1, Total: 4}), "25%") {
		t.Fatal("incorrect progress")
	}
	if strings.Contains(progressText(engine.Progress{Done: 2}), "%") {
		t.Fatal("unknown length has percentage")
	}
	if message(context.Canceled) != "Dibatalkan." {
		t.Fatal("unexpected cancellation")
	}
	if !strings.Contains(message(apperr.NeedTool("yt-dlp", "required")), "Android") {
		t.Fatal("desktop component prompt")
	}
}
