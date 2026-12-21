// Package releasenotes holds the notes of each released version of
// Keepin, in Indonesian and English, as the app shows them: once in What's
// New after an update, and in Settings > Riwayat pembaruan. They ship
// inside Keepin.exe, so they read offline and cannot be changed by a
// server. CHANGELOG.md says the same for the repository (a test keeps the
// two in step).
//
// It is part of the shared core: no file system, network or OS.
package releasenotes

import (
	_ "embed"
	"encoding/json"
	"sort"

	"keepin.my.id/desktop/internal/update"
)

//go:embed notes.json
var raw []byte

// Release is one released version's notes.
type Release struct {
	Version string `json:"version"`
	// Date is the release date, YYYY-MM-DD.
	Date string `json:"date"`
	// Notes are the changes, by language ("id", "en").
	Notes map[string][]string `json:"notes"`
}

// Lines are r's changes in lang, or in English when lang has none.
func (r Release) Lines(lang string) []string {
	if l := r.Notes[lang]; len(l) > 0 {
		return append([]string(nil), l...)
	}
	return append([]string(nil), r.Notes["en"]...)
}

var all = parse(raw)

// parse reads the notes, newest first. Notes that do not read leave none,
// rather than wrong ones (a test keeps them reading).
func parse(b []byte) []Release {
	var rs []Release
	if json.Unmarshal(b, &rs) != nil {
		return nil
	}
	for _, r := range rs {
		if _, err := update.CompareVersions(r.Version, r.Version); err != nil {
			return nil
		}
	}
	sort.SliceStable(rs, func(i, j int) bool {
		c, _ := update.CompareVersions(rs[i].Version, rs[j].Version)
		return c > 0
	})
	return rs
}

// All returns every release's notes, newest first.
func All() []Release { return clone(all) }

// Get returns version's notes.
func Get(version string) (Release, bool) {
	for _, r := range all {
		if c, err := update.CompareVersions(r.Version, version); err == nil && c == 0 {
			return clone([]Release{r})[0], true
		}
	}
	return Release{}, false
}

// Since returns the notes of the versions after prev up to running, newest
// first: what changed since prev ran. With no prev (a Keepin that kept no
// record), only running's own; none when running is not newer than prev.
func Since(prev, running string) []Release {
	if prev == "" {
		if r, ok := Get(running); ok {
			return []Release{r}
		}
		return nil
	}
	var out []Release
	for _, r := range all {
		after, err1 := update.CompareVersions(r.Version, prev)
		upTo, err2 := update.CompareVersions(r.Version, running)
		if err1 == nil && err2 == nil && after > 0 && upTo <= 0 {
			out = append(out, r)
		}
	}
	return clone(out)
}

func clone(rs []Release) []Release {
	out := make([]Release, len(rs))
	for i, r := range rs {
		n := make(map[string][]string, len(r.Notes))
		for k, v := range r.Notes {
			n[k] = append([]string(nil), v...)
		}
		out[i] = Release{Version: r.Version, Date: r.Date, Notes: n}
	}
	return out
}
