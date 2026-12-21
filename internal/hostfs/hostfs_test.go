package hostfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceAndFreeSpace(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	os.WriteFile(src, []byte("new"), 0o644)
	os.WriteFile(dst, nil, 0o644)
	if err := Replace(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Fatal("not replaced")
	}
	if free, err := FreeSpace(dir); err != nil || free == 0 {
		t.Fatalf("FreeSpace = %d, %v", free, err)
	}
	if d, err := DownloadsDir(); err != nil || d == "" {
		t.Fatalf("DownloadsDir = %q, %v", d, err)
	}
}

func TestPublishNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Judul.mp4"), []byte("old"), 0o644)
	src := filepath.Join(dir, "work.mp4")
	os.WriteFile(src, []byte("new"), 0o644)
	p, err := Local{}.Publish(src, dir, "Judul", ".mp4")
	if err != nil || filepath.Base(p) != "Judul (2).mp4" {
		t.Fatalf("Publish = %q, %v", p, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Judul.mp4")); string(b) != "old" {
		t.Fatal("existing file replaced")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source left behind")
	}
}

func TestOpenURLOnlyHTTPS(t *testing.T) {
	for _, u := range []string{"http://github.com/fraxzu/keepin", "file:///C:/Windows/System32/calc.exe", "C:\\Windows\\notepad.exe", "https://user@github.com/", "javascript:alert(1)", ""} {
		if err := OpenURL(u); err == nil {
			t.Errorf("opened %q", u)
		}
	}
}
