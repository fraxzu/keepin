package releasenotes

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The shipped notes read, name each version once, and say the same in
// both languages.
func TestShippedNotes(t *testing.T) {
	var rs []Release
	if err := json.Unmarshal(raw, &rs); err != nil {
		t.Fatalf("notes.json: %v", err)
	}
	if len(rs) == 0 || len(All()) != len(rs) {
		t.Fatalf("%d notes, %d read", len(rs), len(All()))
	}
	seen := map[string]bool{}
	for _, r := range rs {
		if seen[r.Version] {
			t.Errorf("%s twice", r.Version)
		}
		seen[r.Version] = true
		if _, err := time.Parse("2006-01-02", r.Date); err != nil {
			t.Errorf("%s: date %q", r.Version, r.Date)
		}
		id, en := r.Notes["id"], r.Notes["en"]
		if len(id) == 0 || len(id) != len(en) || len(r.Notes) != 2 {
			t.Errorf("%s: %d Indonesian and %d English lines, languages %d", r.Version, len(id), len(en), len(r.Notes))
		}
		for _, l := range append(append([]string{}, id...), en...) {
			if strings.TrimSpace(l) == "" {
				t.Errorf("%s: an empty line", r.Version)
			}
		}
	}
}

// Every version the app shows notes for is in CHANGELOG.md, and every
// version CHANGELOG.md lists has notes in the app.
func TestChangelogInStep(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^## \[([^\]]+)\] - \d{4}-\d{2}-\d{2}`).FindAllStringSubmatch(string(b), -1) {
		listed[m[1]] = true
	}
	for _, r := range All() {
		if !listed[r.Version] {
			t.Errorf("%s has notes but is not in CHANGELOG.md", r.Version)
		}
		delete(listed, r.Version)
	}
	for v := range listed {
		t.Errorf("CHANGELOG.md lists %s, which has no notes in the app", v)
	}
}

func with(t *testing.T, notes string) {
	t.Helper()
	old := all
	all = parse([]byte(notes))
	if all == nil {
		t.Fatal("test notes do not read")
	}
	t.Cleanup(func() { all = old })
}

const sample = `[
 {"version":"0.5.0-beta.1","date":"2026-12-21","notes":{"en":["one"],"id":["satu"]}},
 {"version":"0.6.0","date":"2027-02-01","notes":{"en":["three"],"id":["tiga"]}},
 {"version":"0.5.0-beta.2","date":"2027-01-10","notes":{"en":["two"],"id":["dua"]}}
]`

func versions(rs []Release) string {
	var v []string
	for _, r := range rs {
		v = append(v, r.Version)
	}
	return strings.Join(v, " ")
}

func TestSince(t *testing.T) {
	with(t, sample)
	if got := versions(All()); got != "0.6.0 0.5.0-beta.2 0.5.0-beta.1" {
		t.Errorf("All: %s", got)
	}
	for _, tc := range []struct{ prev, running, want string }{
		{"0.5.0-beta.1", "0.6.0", "0.6.0 0.5.0-beta.2"},  // two releases skipped
		{"0.5.0-beta.1", "0.5.0-beta.2", "0.5.0-beta.2"}, // the next one
		{"0.5.0-beta.2", "0.5.0-beta.2", ""},             // same version
		{"0.6.0", "0.5.0-beta.2", ""},                    // taken back to an older one
		{"", "0.5.0-beta.2", "0.5.0-beta.2"},             // no record kept: its own
		{"", "0.7.0-dev", ""},                            // a build without notes
		{"0.4.0-phase4", "0.5.0-beta.1", "0.5.0-beta.1"}, // an older development build
		{"0.5.0-phase5-dev", "0.5.0-beta.1", ""},         // SemVer: phase5-dev sorts after beta
	} {
		if got := versions(Since(tc.prev, tc.running)); got != tc.want {
			t.Errorf("Since(%q, %q) = %q, want %q", tc.prev, tc.running, got, tc.want)
		}
	}
}

func TestLinesAndCopies(t *testing.T) {
	with(t, `[{"version":"1.0.0","date":"2027-03-01","notes":{"en":["English only"]}}]`)
	r, ok := Get("1.0.0")
	if !ok {
		t.Fatal("not found")
	}
	if got := r.Lines("id"); len(got) != 1 || got[0] != "English only" {
		t.Errorf("Indonesian falls back to English: %q", got)
	}
	if got := r.Lines("zh-CN"); len(got) != 1 || got[0] != "English only" {
		t.Errorf("a further language falls back to English: %q", got)
	}
	r.Notes["en"][0] = "changed"
	if again, _ := Get("1.0.0"); again.Notes["en"][0] != "English only" {
		t.Error("a caller changed the shipped notes")
	}
	if _, ok := Get("9.9.9"); ok {
		t.Error("found a version without notes")
	}
	if parse([]byte(`[{"version":"not a version"}]`)) != nil || parse([]byte(`{`)) != nil {
		t.Error("notes that do not read gave some")
	}
}

// 0.5.3 was never released: what it changed came with 0.5.4, and no notes may
// name a version nobody could have had.
func TestNoUnreleasedVersion(t *testing.T) {
	if _, ok := Get("0.5.3"); ok {
		t.Error("the notes name 0.5.3")
	}
	if got := versions(Since("0.5.2", "0.5.5")); got != "0.5.5 0.5.4" {
		t.Errorf("from 0.5.2 to 0.5.5: %q", got)
	}
}
