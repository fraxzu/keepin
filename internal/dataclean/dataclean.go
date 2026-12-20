// Package dataclean removes, on the user's request at uninstall, only the
// files Keepin is known to manage in its data folder (PRD 9.4, U18): its
// state files and what their atomic writes leave, the component files its
// own record lists, its logs, its update downloads and the yt-dlp cache's
// JSON. Any other file stays, media included, wherever it is in the
// folder; a folder goes only once it is empty. It never removes a tree by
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
	"regexp"
	"sort"
	"strings"

	"keepin.my.id/desktop/internal/components"
)

// stateFiles are the JSON files Keepin writes atomically, by folder
// relative to the data folder.
var stateFiles = map[string][]string{
	".":       {"settings.json", "history.json", "queue.json", "components.json"},
	"updates": {"update.json", "manifest.json", "apply.json"},
	"logs":    {"keepin.log", "keepin.1.log"},
}

// media are extensions no tool writes in its cache: kept wherever found.
var media = map[string]bool{".mp4": true, ".m4a": true, ".webm": true, ".mp3": true, ".mkv": true, ".mov": true,
	".avi": true, ".opus": true, ".ogg": true, ".flac": true, ".wav": true, ".jpg": true, ".jpeg": true, ".png": true,
	".gif": true, ".webp": true, ".txt": true, ".doc": true, ".docx": true, ".pdf": true}

// safeSegment reports one plain folder name: no separator, not . or ..
func safeSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\:`)
}

// download is an update kept in updates\ (Keepin-<16 hex>.exe[.part]).
var download = regexp.MustCompile(`^Keepin-[0-9a-f]{16}\.exe(\.part)?$`)

// Report says what was removed and what was kept because Keepin does not
// manage it.
type Report struct {
	Removed []string
	Kept    []string
}

// Remove deletes the managed files under dir and then the folders left
// empty, dir included. A file that cannot be removed is an error; the rest
// goes on.
func Remove(dir string) (Report, error) {
	var rep Report
	var errs []error
	managed := map[string]bool{}
	add := func(rel string) { managed[filepath.Clean(rel)] = true }

	for folder, names := range stateFiles {
		for _, n := range names {
			add(filepath.Join(folder, n))
			add(filepath.Join(folder, n+".damaged"))
		}
		// What an atomic write or a damaged copy's write leaves:
		// .<name>-<random> and .<name>.damaged-<random>.
		entries, _ := os.ReadDir(filepath.Join(dir, folder))
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			for _, n := range names {
				if strings.HasPrefix(e.Name(), "."+n+"-") || strings.HasPrefix(e.Name(), "."+n+".damaged-") {
					add(filepath.Join(folder, e.Name()))
				}
			}
			// The settings store's own temporary name: .settings-*.json.
			if folder == "." && strings.HasPrefix(e.Name(), ".settings-") && strings.HasSuffix(e.Name(), ".json") {
				add(e.Name())
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "updates")); err == nil {
		for _, e := range entries {
			if !e.IsDir() && download.MatchString(e.Name()) {
				add(filepath.Join("updates", e.Name()))
			}
		}
	}
	for _, rel := range componentFiles(dir) {
		add(rel)
	}
	// yt-dlp's and Deno's caches: folders Keepin gives each of them
	// (--cache-dir cache\yt-dlp, DENO_DIR cache\deno). A media or picture
	// file there is not theirs and stays.
	for _, tool := range []string{"yt-dlp", "deno"} {
		_ = filepath.WalkDir(filepath.Join(dir, "cache", tool), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !media[strings.ToLower(filepath.Ext(p))] {
				if rel, rerr := filepath.Rel(dir, p); rerr == nil {
					add(rel)
				}
			}
			return nil
		})
	}

	rels := make([]string, 0, len(managed))
	for rel := range managed {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		p := filepath.Join(dir, rel)
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || throughLink(dir, rel) {
			continue // absent, not a plain file, or reached through a link: never followed
		}
		if err := os.Remove(p); err != nil {
			errs = append(errs, err)
			continue
		}
		rep.Removed = append(rep.Removed, rel)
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

// componentFiles lists the component files Keepin installed: each file its
// record (components.json) lists in the folder it names, and, in a
// component's other version folders, the files the approved releases
// install. Paths are relative to dir.
func componentFiles(dir string) []string {
	var out []string
	known := map[string]map[string]bool{}    // component -> file names it installs
	unpacked := map[string]map[string]bool{} // component -> base names in its package
	if rels, err := components.Manifest(); err == nil {
		for _, r := range rels {
			names, base := map[string]bool{}, map[string]bool{r.Asset: true}
			for _, f := range r.Files {
				names[filepath.FromSlash(f.To)] = true
				base[filepath.Base(filepath.FromSlash(f.From))] = true
			}
			known[string(r.Name)], unpacked[string(r.Name)] = names, base
		}
	}
	var rec struct {
		Components map[string]struct {
			Dir   string            `json:"dir"`
			Files map[string]string `json:"files"`
		} `json:"components"`
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "components.json")); err == nil {
		_ = json.Unmarshal(raw, &rec)
	}
	for name, c := range rec.Components {
		// Only components Keepin knows, in their own bin\<name>\<version>
		// folder: a record pointing anywhere else is not followed.
		if _, ok := known[name]; !ok {
			continue
		}
		parts := strings.Split(c.Dir, "/")
		if len(parts) != 3 || parts[0] != "bin" || parts[1] != name || !safeSegment(parts[2]) {
			continue
		}
		folder := filepath.Join("bin", name, parts[2])
		for f := range c.Files {
			p := filepath.Join(folder, filepath.FromSlash(f))
			if inside(p, folder) {
				out = append(out, p)
			}
		}
	}
	for name, names := range known {
		versions, _ := os.ReadDir(filepath.Join(dir, "bin", name))
		for _, v := range versions {
			if !v.IsDir() {
				continue
			}
			for f := range names {
				out = append(out, filepath.Join("bin", name, v.Name(), f))
			}
		}
		// Staging: a package's .part, its record .part.json and what that
		// record's atomic write leaves, and the folders Keepin unpacks it in.
		// Read by name, not by pattern (a [ in the path is not a pattern).
		entries, _ := os.ReadDir(filepath.Join(dir, "staging"))
		for _, e := range entries {
			n := e.Name()
			switch {
			case e.IsDir() && strings.HasPrefix(n, name+"-"):
				_ = filepath.WalkDir(filepath.Join(dir, "staging", n), func(p string, d fs.DirEntry, err error) error {
					if err == nil && !d.IsDir() && unpacked[name][d.Name()] {
						if rel, rerr := filepath.Rel(dir, p); rerr == nil {
							out = append(out, rel)
						}
					}
					return nil
				})
			case !e.IsDir() && strings.HasPrefix(n, name+"-") && (strings.HasSuffix(n, ".part") || strings.HasSuffix(n, ".part.json")),
				!e.IsDir() && strings.HasPrefix(n, "."+name+"-") && strings.Contains(n, ".part.json-"):
				out = append(out, filepath.Join("staging", n))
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

// inside reports whether the relative path p stays within the relative
// folder base.
func inside(p, base string) bool {
	p, base = filepath.Clean(p), filepath.Clean(base)
	return p != base && strings.HasPrefix(p, base+string(filepath.Separator)) && !strings.Contains(p, "..")
}
