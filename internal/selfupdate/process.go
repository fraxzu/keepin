package selfupdate

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// probeTimeout bounds a probe: a version that does not answer in it did
// not start.
var probeTimeout = 20 * time.Second

// RunProbe runs exe with ProbeArg and returns the first line it printed.
func RunProbe(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, ProbeArg)
	cmd.WaitDelay = time.Second // a child that keeps the pipe open is not waited for
	var out bytes.Buffer
	cmd.Stdout = &limited{w: &out, n: 256}
	if err := cmd.Run(); err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(out.String(), "\n")
	return strings.TrimSpace(line), nil
}

// Launch starts exe with args and lets it run on its own.
func Launch(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// WaitFor waits up to d for the process pid to end, as WaitArg asks.
func WaitFor(pid int, d time.Duration) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return // already gone
	}
	done := make(chan struct{})
	go func() {
		_, _ = p.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
	}
}

// limited keeps the first n bytes written to it and drops the rest.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}
