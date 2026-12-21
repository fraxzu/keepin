package components

import (
	"bytes"
	"fmt"
	"io/fs"
	"keepin.my.id/desktop/internal/apperr"
	"os"
	"path/filepath"
	"testing"
)

func TestRC4RetryInSameSession(t *testing.T) {
	for _, extra := range []int{0, 70000} {
		t.Run(fmt.Sprint("extra ", extra), func(t *testing.T) {
			e, r, h, _ := cutEnv(t, 50000)
			m := e.manager(t, r)
			m.Install(YtDlp)
			settle(t, m, YtDlp)
			size, pt := readPart(t, m, r)
			if pt == nil || pt.Stored == 0 {
				t.Fatalf("no partial to go on from: %d %+v", size, pt)
			}
			// Transfer idle, app still running. Another file of the same size or longer is put there.
			other := bytes.Repeat([]byte("milik pengguna "), (int(size)+extra)/15+1)[:int(size)+extra]
			if err := os.Remove(m.partPath(r)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(m.partPath(r), other, 0o644); err != nil {
				t.Fatal(err)
			}
			// No restart. Retry in the same running process.
			if b, err := os.ReadFile(m.partPath(r)); err != nil || !bytes.Equal(b, other) {
				t.Fatal("replacement was not written as expected")
			}
			before := len(h.ranges)
			m.Install(YtDlp)
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Errorf("install: %v %v", s, s.Err)
			}
			h.mu.Lock()
			asked := h.ranges[before:]
			h.mu.Unlock()
			for _, rg := range asked {
				if rg != "" {
					t.Errorf("went on from the other file: Range %q", rg)
				}
			}
			kept, _ := os.ReadDir(filepath.Join(e.dir, "staging", "kept"))
			found := false
			for _, k := range kept {
				if b, _ := os.ReadFile(filepath.Join(e.dir, "staging", "kept", k.Name())); bytes.Equal(b, other) {
					found = true
				}
			}
			ncopy := 0
			if err := filepath.WalkDir(e.dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.Type().IsRegular() {
					contents, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if bytes.Equal(contents, other) {
						ncopy++
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if ncopy == 0 {
				t.Error("zero byte-identical copies left anywhere in test profile")
			}
			if !found {
				t.Error("the other file was not kept whole in staging\\kept")
			}
		})
	}
}

func TestRC4IntactRetryInSameSession(t *testing.T) {
	e, r, h, content := cutEnv(t, 50000)
	m := e.manager(t, r)
	m.Install(YtDlp)
	s := settle(t, m, YtDlp)
	if s.Phase != Absent || apperr.CodeOf(s.Err) != apperr.Offline {
		t.Fatalf("after the cut: %v %v", s, s.Err)
	}
	size, pt := readPart(t, m, r)
	if pt == nil || pt.Stored == 0 || pt.Stored > 50000 || size < pt.Stored || pt.ETag != `"v1"` {
		t.Fatalf("partial = %d bytes, %+v", size, pt)
	}
	stored := pt.Stored
	// Retry while the same Keepin instance is open.

	before := h.sentBytes()
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("going on: %v %v", s, s.Err)
	}
	h.mu.Lock()
	last, ifr := h.ranges[len(h.ranges)-1], h.ifRange[len(h.ifRange)-1]
	h.mu.Unlock()
	if last != fmt.Sprintf("bytes=%d-", stored) || ifr != `"v1"` {
		t.Errorf("asked Range %q If-Range %q", last, ifr)
	}
	if got := h.sentBytes() - before; got != int64(len(content))-stored {
		t.Errorf("going on downloaded %d bytes; %d were left", got, int64(len(content))-stored)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, m.Status(YtDlp).Installed.Dir, r.Exe)); !bytes.Equal(b, content) {
		t.Error("the installed tool differs from the package")
	}
	if _, pt := readPart(t, m, r); pt != nil {
		t.Error("the partial download stayed after the install")
	}
}
