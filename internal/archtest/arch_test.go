// Package archtest guards the boundary between Keepin's shared core, which
// Windows and the planned Android app both build (PRD roadmap, Phase 6),
// and the OS- and UI-specific code around it.
package archtest

import (
	"go/build/constraint"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// core lists the shared packages, relative to internal/.
var core = []string{
	"apperr",
	"components",
	"diag",
	"engine",
	"fsutil",
	"history",
	"i18n",
	"jobs",
	"link",
	"media/mp3check",
	"media/mp4check",
	"media/mp4mux",
	"media/mp4probe",
	"media/mp4test",
	"media/mpegts",
	"media/webm",
	"pictures",
	"planner",
	"platform",
	"platform/bilibili",
	"platform/douyin",
	"platform/facebook",
	"platform/pinterest",
	"platform/rednote",
	"platform/shopee",
	"platform/threads",
	"platform/tikwm",
	"platform/webpage",
	"platform/youtube",
	"platform/ytdlp",
	"settings",
	"tool",
	"transfer",
	"update",
	"owned",
	"varfont",
}

// forbidden are imports the core must not take: OS-specific APIs, process
// management, the desktop storage layer, commands, and any UI framework.
// The core reaches the OS through interfaces (such as engine.Storage).
var forbidden = []string{
	"golang.org/x/sys/windows",
	"golang.org/x/sys/unix",
	"os/exec",
	"os/signal",
	"keepin.my.id/desktop/internal/hostfs",
	"keepin.my.id/desktop/cmd",
	"gioui.org",
	"github.com/egoist/mygo",
	"github.com/ebitengine/purego",
	"C",
}

func TestCoreStaysPortable(t *testing.T) {
	for _, pkg := range core {
		dir := filepath.Join("..", filepath.FromSlash(pkg))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		files := 0
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") {
				continue
			}
			files++
			path := filepath.Join(dir, name)
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			// The core is the same code on every system: no file of it is
			// selected by OS or architecture.
			for _, cg := range f.Comments {
				for _, c := range cg.List {
					if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
						t.Errorf("%s/%s has a build constraint; OS-specific code belongs outside the core", pkg, name)
					}
				}
			}
			if hasOSSuffix(name) {
				t.Errorf("%s/%s is selected by its file name suffix; OS-specific code belongs outside the core", pkg, name)
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, bad := range forbidden {
					if p == bad || strings.HasPrefix(p, bad+"/") {
						t.Errorf("%s/%s imports %s", pkg, name, p)
					}
				}
			}
		}
		if files == 0 {
			t.Errorf("%s has no Go files", pkg)
		}
	}
}

var goos = []string{"windows", "linux", "android", "darwin", "ios", "freebsd", "js", "wasip1"}

func hasOSSuffix(name string) bool {
	base := strings.TrimSuffix(strings.TrimSuffix(name, ".go"), "_test")
	for _, o := range goos {
		if strings.HasSuffix(base, "_"+o) || strings.Contains(base, "_"+o+"_") {
			return true
		}
	}
	return false
}
