package main

import (
	"context"
	"os"
	"path/filepath"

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

// newYtDlp reports false when this build carries no yt-dlp.
func newYtDlp() (*ytdlpTool, bool) {
	rt, err := python.NewRuntime()
	if err != nil {
		return nil, false
	}
	libs, err := rt.Libraries()
	if err != nil {
		return nil, false
	}
	t := &ytdlpTool{rt.Unpack, libs}
	_, err = os.Stat(t.exe())
	return t, err == nil
}

func (t *ytdlpTool) exe() string { return filepath.Join(t.libs, "libkeepinpy.so") }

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
		"PYTHONPATH="+code+string(os.PathListSeparator)+modules, "HOME="+code, "TMPDIR="+os.TempDir())
	return hostexec.Runner{}.Run(ctx, c)
}
