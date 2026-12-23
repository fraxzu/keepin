package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"keepin.my.id/desktop/cmd/keepin-mobile/python"
	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/hostexec"
	"keepin.my.id/desktop/internal/tool"
)

// ytdlpTool runs the yt-dlp that came with the app.
type ytdlpTool struct {
	unpack func() (string, error)
	libs   string
}

// newYtDlp returns nil when this build carries no yt-dlp.
func newYtDlp() *ytdlpTool {
	rt, err := python.NewRuntime()
	if err != nil {
		return nil
	}
	libs, err := rt.Libraries()
	if err != nil {
		return nil
	}
	t := &ytdlpTool{rt.Unpack, libs}
	if _, err = os.Stat(t.exe()); err != nil {
		return nil
	}
	return t
}

func (t *ytdlpTool) exe() string { return filepath.Join(t.libs, "libkeepinpy.so") }

func (t *ytdlpTool) jsRuntimes() []string {
	if t == nil {
		return nil
	}
	qjs := filepath.Join(filepath.Dir(t.exe()), "libqjs.so")
	if _, err := os.Stat(qjs); err != nil {
		return nil
	}
	return []string{"quickjs:" + qjs}
}

var versionLine = regexp.MustCompile(`(?m)^__version__ = ['"]([0-9.]+)['"]`)

func (t *ytdlpTool) version() string {
	if t == nil {
		return ""
	}
	code, err := t.unpack()
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(code, "yt_dlp", "version.py"))
	if m := versionLine.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

func (t *ytdlpTool) Acquire(name components.Name) (*components.Lease, error) {
	if name != components.YtDlp {
		return nil, apperr.NeedTool(string(name), "not part of the Android app")
	}
	return &components.Lease{Exe: t.exe()}, nil
}

func (t *ytdlpTool) Run(ctx context.Context, c tool.Command) error {
	code, err := t.unpack()
	if err != nil {
		return err
	}
	modules := filepath.Join(code, "modules")
	c.Args = append([]string{"-m", "yt_dlp"}, c.Args...)
	c.Env = append(c.Env, "LD_LIBRARY_PATH="+t.libs, "PYTHONHOME="+code, "PYTHONSAFEPATH=1",
		"PYTHONPATH="+code+string(os.PathListSeparator)+modules, "HOME="+code)
	if !slices.ContainsFunc(c.Env, func(v string) bool { return strings.HasPrefix(v, "TMPDIR=") }) {
		c.Env = append(c.Env, "TMPDIR="+os.TempDir())
	}
	return hostexec.Runner{}.Run(ctx, c)
}
