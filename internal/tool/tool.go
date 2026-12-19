// Package tool is how the shared core runs Keepin's optional components
// (yt-dlp, FFmpeg, Deno; PRD 7.2): through a Runner the host supplies. The
// core never starts processes itself, so it stays portable; the Windows
// host starts each tool in its own Job Object, so that canceling a job, or
// Keepin exiting, ends the tool and every process it started.
package tool

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
)

// Command is one run of a component's executable.
type Command struct {
	// Path is the absolute path of an executable the component manager
	// verified. Runners refuse a relative path.
	Path string
	// Args are passed as separate arguments, never through a shell.
	Args []string
	// Env adds variables to the runner's minimal environment ("NAME=value").
	// The user's own environment is not passed on: a tool sees no PATH entry
	// of another program, no configuration variable and no plugin folder.
	Env []string
	// Dir is the working directory; empty for the runner's choice.
	Dir string
	// Stdout and Stderr receive the output; nil discards it.
	Stdout io.Writer
	Stderr io.Writer
}

// Runner runs commands.
type Runner interface {
	// Run starts cmd and waits for it. When ctx ends first, it ends the
	// process and all it started, and returns ctx's error. A nonzero exit
	// is an *ExitError.
	Run(ctx context.Context, cmd Command) error
}

// ExitError reports a tool that ended with a nonzero code.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string { return fmt.Sprintf("tool exited with code %d", e.Code) }

// Limited is a writer that keeps the first Max bytes of what it receives
// and counts the rest, so a tool's output never grows without bound in
// memory. It is safe for concurrent use.
type Limited struct {
	Max int
	mu  sync.Mutex
	buf bytes.Buffer
	n   int64
}

// Write keeps what fits and never fails, so the tool is not blocked.
func (l *Limited) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n += int64(len(p))
	if room := l.Max - l.buf.Len(); room > 0 {
		l.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// Bytes returns what was kept.
func (l *Limited) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Clone(l.buf.Bytes())
}

// Overflow reports whether more arrived than was kept.
func (l *Limited) Overflow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n > int64(l.buf.Len())
}
