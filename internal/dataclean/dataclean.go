// Package dataclean removes, on the user's request at uninstall, only the
// files Keepin can prove are its own in its data folder (PRD 9.4, U18;
// Codex review RC2-02):
//
//   - its state files, by their fixed names (PRD 10.1), and the copies
//     their atomic writes leave beside them that prove themselves by
//     their content (Codex review RC3-02);
//   - every file its ledger (owned.json) proves Keepin made: component
//     files, partial downloads and their records, update downloads;
//   - component files its own record (components.json) lists, when they
//     still have the recorded hash (installed before the ledger existed).
//
// Any other file stays, whatever its name, type or folder; nothing in
// cache\ is proven, so nothing there goes. A folder goes only once it is
// empty, and no link or junction is followed. It never removes a tree by
// its name.
//
// It is a host package: it knows Keepin's file layout on disk.
package dataclean

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/fsutil"
	"keepin.my.id/desktop/internal/owned"
)

// stateFiles are the JSON files Keepin writes atomically, by folder
// relative to the data folder.
var stateFiles = map[string][]string{
	".":       {"settings.json", "history.json", "queue.json", "components.json", "window.json", owned.File},
	"updates": {"update.json", "manifest.json", "manifest-beta.json", "apply.json"},
	"logs":    {"keepin.log", "keepin.1.log"},
}

// safeSegment reports one plain folder name: no separator, not . or ..
func safeSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\:`)
}

// Report says what was removed and what was kept because Keepin cannot
// prove it is its own.
type Report struct {
	Removed []string
	Kept    []string
}

// Remove deletes Keepin's own files under dir and then the folders left
// empty, dir included. A file that cannot be removed is an error; the rest
// goes on.
func Remove(dir string) (Report, error) {
	var rep Report
	var errs []error
	ledger := owned.Open(dir, nil)

	// Component files from before the ledger, proven by their record.
	for _, f := range recordFiles(dir) {
		if !ledger.Owns(f.rel) {
			ledger.SealIf(f.rel, f.sha, -1)
		}
	}
	for _, rel := range ledger.Paths() {
		removed, err := ledger.Remove(rel)
		switch {
		case err != nil:
			errs = append(errs, err)
		case removed:
			rep.Removed = append(rep.Removed, filepath.FromSlash(rel))
		}
	}

	// The state files, the ledger last.
	var state []string
	for folder, names := range stateFiles {
		entries, _ := os.ReadDir(filepath.Join(dir, folder))
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			for _, n := range names {
				// The file and its damaged copy by their exact names, and a
				// copy an atomic write of either left only when its content
				// proves it: a name alike alone is the user's (RC3-02).
				if e.Name() == n || e.Name() == n+".damaged" ||
					fsutil.OwnTemp(filepath.Join(dir, folder), e.Name(), n) ||
					fsutil.OwnTemp(filepath.Join(dir, folder), e.Name(), n+".damaged") {
					state = append(state, filepath.Join(folder, e.Name()))
				}
			}
		}
	}
	// The ledger goes last: it proves the rest until then.
	sort.SliceStable(state, func(i, j int) bool {
		return filepath.Base(state[i]) != owned.File && filepath.Base(state[j]) == owned.File
	})
	for _, rel := range state {
		p := filepath.Join(dir, rel)
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || throughLink(dir, rel) {
			continue
		}
		if err := os.Remove(p); err != nil {
			errs = append(errs, err)
			continue
		}
		rep.Removed = append(rep.Removed, filepath.Clean(rel))
	}

	// Folders left empty, deepest first, and dir itself; what still holds
	// a file the user put there stays, with that file.
	var dirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		} else if rel, rerr := filepath.Rel(dir, p); rerr == nil {
			rep.Kept = append(rep.Kept, rel)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d) // only succeeds when empty
	}
	return rep, errors.Join(errs...)
}

type recorded struct{ rel, sha string }

// recordFiles lists the component files Keepin's record names: only
// components Keepin knows, each in its own bin/<name>/<version> folder.
func recordFiles(dir string) []recorded {
	known := map[string]bool{}
	if rels, err := components.Manifest(); err == nil {
		for _, r := range rels {
			known[string(r.Name)] = true
		}
	}
	var rec struct {
		Components map[string]struct {
			Dir   string            `json:"dir"`
			Files map[string]string `json:"files"`
		} `json:"components"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "components.json"))
	if err != nil || json.Unmarshal(raw, &rec) != nil {
		return nil
	}
	var out []recorded
	for name, c := range rec.Components {
		parts := strings.Split(c.Dir, "/")
		if !known[name] || len(parts) != 3 || parts[0] != "bin" || parts[1] != name || !safeSegment(parts[2]) {
			continue // a record pointing anywhere else is not followed
		}
		for f, sha := range c.Files {
			rel := c.Dir + "/" + f
			if inside(rel, c.Dir) {
				out = append(out, recorded{rel: rel, sha: sha})
			}
		}
	}
	return out
}

// throughLink reports whether a folder on the way from dir to rel is a
// symbolic link or a junction, which could lead outside the data folder.
func throughLink(dir, rel string) bool {
	parts := strings.Split(filepath.Dir(rel), string(filepath.Separator))
	p := dir
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !st.IsDir() {
			return true
		}
	}
	return false
}

// inside reports whether the slash path p stays within the slash folder
// base.
func inside(p, base string) bool {
	p, base = filepath.ToSlash(filepath.Clean(filepath.FromSlash(p))), filepath.ToSlash(filepath.Clean(filepath.FromSlash(base)))
	return p != base && strings.HasPrefix(p, base+"/") && !strings.Contains(p, "..")
}
