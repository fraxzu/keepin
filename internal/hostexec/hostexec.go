// Package hostexec is the desktop's tool.Runner: it starts a component's
// verified executable with separate arguments, no shell, no console window
// and a minimal environment, and ends the process and all it started when
// the job is canceled or the tool is done (PRD 7.2). On Windows every run
// gets its own Job Object, assigned before the tool's first instruction
// runs, so no process a tool starts can outlive it or Keepin.
//
// It is OS-specific and not part of the shared core, which reaches it only
// through tool.Runner.
package hostexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"keepin.my.id/desktop/internal/tool"
)

// Runner runs tools.
type Runner struct{}

// waitDelay bounds the wait for a tool's output pipes after it exits or is
// ended, should a process it started still hold them.
const waitDelay = 3 * time.Second

// Run implements tool.Runner.
func (Runner) Run(ctx context.Context, c tool.Command) error {
	if !filepath.IsAbs(c.Path) {
		return errors.New("hostexec: the tool path must be absolute")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env = append(baseEnv(), c.Env...)
	cmd.Dir = c.Dir
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	cmd.WaitDelay = waitDelay
	err := run(ctx, cmd)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &tool.ExitError{Code: exit.ExitCode()}
	}
	return err
}

// passed are the variables of Keepin's environment a tool may see: what
// the system and its network settings need, nothing that configures or
// extends a program.
var passed = []string{
	"SystemRoot", "SystemDrive", "windir", "TEMP", "TMP", "USERPROFILE",
	"NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PATHEXT",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
}

func baseEnv() []string {
	var env []string
	for _, k := range passed {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "PATH="+systemPath())
}
