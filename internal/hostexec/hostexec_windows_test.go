//go:build windows

package hostexec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"keepin.my.id/desktop/internal/tool"
)

// The test binary doubles as the tool: KEEPIN_FAKE_TOOL selects its act.
func TestMain(m *testing.M) {
	switch os.Getenv("KEEPIN_FAKE_TOOL") {
	case "":
		os.Exit(m.Run())
	case "env":
		for _, kv := range os.Environ() {
			fmt.Println(kv)
		}
		os.Exit(3)
	case "parent":
		// Start a grandchild that outlives us unless the job ends it, write
		// its PID, then wait (or leave at once with "parent-exit").
		self, _ := os.Executable()
		c := exec.Command(self)
		c.Env = append(os.Environ(), "KEEPIN_FAKE_TOOL=sleep")
		if err := c.Start(); err != nil {
			os.Exit(9)
		}
		os.WriteFile(os.Getenv("KEEPIN_PID_FILE"), []byte(strconv.Itoa(c.Process.Pid)), 0o644)
		fmt.Println("started")
		if os.Getenv("KEEPIN_PARENT_EXIT") != "" {
			os.Exit(0)
		}
		time.Sleep(time.Minute)
	case "sleep":
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

func fake(t *testing.T, act string, env ...string) tool.Command {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return tool.Command{Path: self, Env: append([]string{"KEEPIN_FAKE_TOOL=" + act}, env...)}
}

// alive reports whether a process still runs.
func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if !alive(pid) {
			return
		}
	}
	t.Errorf("process %d still runs", pid)
}

func TestMinimalEnvironmentAndExitCode(t *testing.T) {
	t.Setenv("KEEPIN_PRIVATE_TEST", "secret")
	t.Setenv("PYTHONPATH", `C:\elsewhere`)
	var out bytes.Buffer
	c := fake(t, "env")
	c.Stdout = &out
	err := Runner{}.Run(context.Background(), c)
	var exit *tool.ExitError
	if !errors.As(err, &exit) || exit.Code != 3 {
		t.Fatalf("Run = %v, want exit code 3", err)
	}
	env := out.String()
	for _, leak := range []string{"KEEPIN_PRIVATE_TEST", "PYTHONPATH"} {
		if strings.Contains(env, leak+"=") {
			t.Errorf("the tool saw %s", leak)
		}
	}
	for _, line := range strings.Split(env, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "PATH="); ok && strings.Count(p, ";") != 1 {
			t.Errorf("PATH = %q, want Windows' two folders", p)
		}
	}
	if !strings.Contains(env, "SystemRoot=") {
		t.Error("SystemRoot missing")
	}
}

func TestCancelEndsTheWholeTree(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	c := fake(t, "parent", "KEEPIN_PID_FILE="+pidFile)
	c.Stdout = writerFunc(func(p []byte) {
		select {
		case <-started:
		default:
			close(started)
		}
	})
	errc := make(chan error, 1)
	go func() { errc <- Runner{}.Run(ctx, c) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the tool never started")
	}
	pid := readPID(t, pidFile)
	if !alive(pid) {
		t.Fatal("grandchild not running")
	}
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want canceled", err)
	}
	waitGone(t, pid)
}

func TestNothingOutlivesTheTool(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	c := fake(t, "parent", "KEEPIN_PID_FILE="+pidFile, "KEEPIN_PARENT_EXIT=1")
	if err := (Runner{}).Run(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	waitGone(t, readPID(t, pidFile))
}

func TestRelativePathRefused(t *testing.T) {
	if err := (Runner{}).Run(context.Background(), tool.Command{Path: "yt-dlp.exe"}); err == nil {
		t.Fatal("a relative path ran")
	}
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			n, _ := strconv.Atoi(string(b))
			return n
		}
	}
	t.Fatal("no PID written")
	return 0
}

type writerFunc func([]byte)

func (f writerFunc) Write(p []byte) (int, error) { f(p); return len(p), nil }
