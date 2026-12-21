package components

import (
	"bytes"
	"fmt"
	"os"
	"testing"
)

// A file added externally after the transfer has stopped can share a short
// header, or contain the previous partial plus unrelated new bytes.
func TestBeta1LongerReplacement(t *testing.T) {
	for _, cut := range []int{1, 50000} {
		t.Run(fmt.Sprint(cut), func(t *testing.T) {
			e, r, h, _ := cutEnv(t, cut)
			m := e.manager(t, r)
			m.Install(YtDlp)
			settle(t, m, YtDlp)
			_, pt := readPart(t, m, r)
			if pt == nil || pt.Stored != int64(cut) {
				t.Fatalf("setup: %v", pt)
			}
			p := m.partPath(r)
			first, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(p); err != nil {
				t.Fatal(err)
			}
			other := append(bytes.Clone(first), []byte(" external notes 2026")...)
			if err = os.WriteFile(p, other, 0600); err != nil {
				t.Fatal(err)
			}
			m.Install(YtDlp)
			s := settle(t, m, YtDlp)
			if s.Phase != Ready {
				t.Fatalf("retry: %v", s)
			}
			h.mu.Lock()
			rg := h.ranges[len(h.ranges)-1]
			h.mu.Unlock()
			if copiesOf(t, e.dir, other) == 0 {
				t.Errorf("confirmed=%d replacement=%d last range=%q: no intact replacement left", cut, len(other), rg)
			}
		})
	}
}

func TestBeta1PreserveLongerAfterStop(t *testing.T) {
	cut := 1
	for _, action := range []string{"Hapus", "Nanti", "RetryAfterRestart"} {
		t.Run(action, func(t *testing.T) {
			e, r, _, _ := cutEnv(t, cut)
			m := e.manager(t, r)
			m.Install(YtDlp)
			settle(t, m, YtDlp)
			_, pt := readPart(t, m, r)
			if pt == nil || pt.Stored != int64(cut) {
				t.Fatalf("setup: %v", pt)
			}
			p := m.partPath(r)
			first, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(p); err != nil {
				t.Fatal(err)
			}
			other := append(bytes.Clone(first), []byte(" external notes 2026")...)
			if err = os.WriteFile(p, other, 0600); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "Hapus":
				if err := m.Remove(YtDlp); err != nil {
					t.Fatal(err)
				}
			case "Nanti":
				m.Later(YtDlp)
			case "RetryAfterRestart":
				m = e.manager(t, r)
				m.Install(YtDlp)
				if s := settle(t, m, YtDlp); s.Phase != Ready {
					t.Fatalf("retry failed: %v", s)
				}
			}
			if copiesOf(t, e.dir, other) == 0 {
				t.Errorf("replacement missing after %s", action)
			}
		})
	}
}
