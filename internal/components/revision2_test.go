package components

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Phase 3 Revision 2: a newer record of any shape, and the files a release
// requires (review P3-R1-01, P3-R1-02). Codex's own reproductions are kept
// in review_p3r1_audit_test.go.

// A newer record is held whatever shape its components have: nothing is
// used, installed, written or removed, and no publisher is contacted.
func TestNewerRecordOfAnyShapeIsHeld(t *testing.T) {
	for _, body := range []string{
		`{"schemaVersion":2,"components":[{"name":"yt-dlp","version":"3"}]}`,
		`{"schemaVersion":2,"components":"bin/elsewhere"}`,
		`{"schemaVersion":2,"components":null}`,
		`{"schemaVersion":2}`,
		`{"schemaVersion":2,"components":{"yt-dlp":["3",{"dir":"bin/yt-dlp/3"}]}}`,
		`{"schemaVersion":2,"components":{"yt-dlp":null}}`,
		`{"schemaVersion":1.5,"components":{}}`,
		`{"schemaVersion":1e999,"components":{}}`,
		`{"components":[],"schemaVersion":3,"layout":{"bin":"tools"}}`,
		"\xef\xbb\xbf" + `{"schemaVersion":2,"components":[]}`,
	} {
		t.Run(body, func(t *testing.T) {
			e, r, _, st := installedEnv(t)
			exe := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
			other := filepath.Join(e.dir, "bin", "yt-dlp", "3", "yt-dlp.exe") // the newer Keepin's
			staging := filepath.Join(e.dir, "staging", "yt-dlp-3")
			for _, d := range []string{filepath.Dir(other), staging} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(other, []byte("newer"), 0o644); err != nil {
				t.Fatal(err)
			}
			writeState(t, e.dir, body)
			hits := e.pub.hit("/v1/SUMS") + e.pub.hit("/v1/tool.exe")

			m := e.manager(t, r)
			if !errors.Is(m.Problem(), ErrNewerState) {
				t.Fatalf("problem = %v", m.Problem())
			}
			if s := m.Status(YtDlp); s.Phase == Ready || !errors.Is(s.Err, ErrNewerState) {
				t.Errorf("status = %v %v", s, s.Err)
			}
			if _, err := m.Acquire(YtDlp); err == nil {
				t.Error("a component of a newer record was run")
			}
			if err := m.Install(YtDlp); !errors.Is(err, ErrNewerState) {
				t.Errorf("Install = %v", err)
			}
			if err := m.Remove(YtDlp); !errors.Is(err, ErrNewerState) {
				t.Errorf("Remove = %v", err)
			}
			settle(t, m, YtDlp)
			if got := e.pub.hit("/v1/SUMS") + e.pub.hit("/v1/tool.exe"); got != hits {
				t.Error("the publisher was contacted")
			}
			if b, _ := os.ReadFile(filepath.Join(e.dir, stateFile)); string(b) != body {
				t.Errorf("the newer record was rewritten: %s", b)
			}
			if exists(filepath.Join(e.dir, stateFile+".damaged")) {
				t.Error("a newer record was treated as damaged")
			}
			for _, p := range []string{exe, other, staging} {
				if !exists(p) {
					t.Errorf("%s was removed", p)
				}
			}
			if s := e.manager(t, r).Status(YtDlp); !errors.Is(s.Err, ErrNewerState) {
				t.Errorf("after restart = %v %v", s, s.Err)
			}
		})
	}
}

// A schema that is missing, not a number, or below 1 is damage, not a
// newer Keepin: files stay until the user acts, and repairing keeps a copy.
func TestRecordWithoutANumericSchemaIsDamaged(t *testing.T) {
	for _, body := range []string{
		`{"schemaVersion":"2","components":{}}`,
		`{"schemaVersion":null,"components":{}}`,
		`{"schemaVersion":0,"components":{}}`,
		`{"schemaVersion":-1,"components":{}}`,
		`{"schemaVersion":1,"components":[]}`,
		`{"schemaVersion":1,"components":"x"}`,
		`[{"schemaVersion":2}]`,
	} {
		t.Run(body, func(t *testing.T) {
			e, r, _, st := installedEnv(t)
			exe := filepath.Join(e.dir, st.Installed.Dir, r.Exe)
			writeState(t, e.dir, body)
			m := e.manager(t, r)
			if !errors.Is(m.Problem(), ErrDamagedState) {
				t.Fatalf("problem = %v", m.Problem())
			}
			if !exists(exe) {
				t.Fatal("a damaged record led to removing the component")
			}
			if err := m.Install(YtDlp); err != nil {
				t.Fatal(err)
			}
			if s := settle(t, m, YtDlp); s.Phase != Ready {
				t.Fatalf("repair = %v %v", s, s.Err)
			}
			if b, _ := os.ReadFile(filepath.Join(e.dir, stateFile+".damaged")); string(b) != body {
				t.Errorf("copy = %q", b)
			}
		})
	}
}

// Schema 1 written as 1.0 is still this Keepin's own.
func TestSchemaOneWrittenAsAFraction(t *testing.T) {
	e, r, _, _ := installedEnv(t)
	raw, err := os.ReadFile(filepath.Join(e.dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["schemaVersion"] = json.RawMessage("1.0")
	b, _ := json.Marshal(doc)
	writeState(t, e.dir, string(b))
	m := e.manager(t, r)
	if m.Problem() != nil {
		t.Fatalf("problem = %v", m.Problem())
	}
	if s := m.Status(YtDlp); s.Phase != Ready {
		t.Errorf("status = %v %v", s, s.Err)
	}
}

// ffmpegEnv installs a synthetic FFmpeg of an executable and two DLLs.
func ffmpegEnv(t *testing.T) (*env, Release, Status) {
	t.Helper()
	e := newEnv(t)
	archive := zipOf(t, map[string]string{
		"ff/bin/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame", "ff/bin/avcodec.dll": "codec", "ff/bin/avutil.dll": "util"})
	r := e.pub.zipRelease(archive, []File{
		{"ff/bin/ffmpeg.exe", "ffmpeg.exe"}, {"ff/bin/avcodec.dll", "avcodec.dll"}, {"ff/bin/avutil.dll", "avutil.dll"}},
		"ffmpeg.exe", "libmp3lame")
	m := e.manager(t, r)
	if err := m.Install(FFmpeg); err != nil {
		t.Fatal(err)
	}
	st := settle(t, m, FFmpeg)
	if st.Phase != Ready {
		t.Fatalf("setup: %v %v", st, st.Err)
	}
	return e, r, st
}

// editRecord changes FFmpeg's entry in components.json.
func editRecord(t *testing.T, dir string, edit func(*Installed)) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SchemaVersion int                 `json:"schemaVersion"`
		Components    map[Name]*Installed `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	edit(doc.Components[FFmpeg])
	b, _ = json.Marshal(doc)
	writeState(t, dir, string(b))
}

// A record of the approved release that leaves out a file the manifest
// keeps is broken even when the file is on disk: it was never verified.
// Acquire refuses it, and installing again repairs it.
func TestRecordWithoutARequiredFileIsBroken(t *testing.T) {
	for _, onDisk := range []bool{true, false} {
		name := map[bool]string{true: "file_present", false: "file_absent"}[onDisk]
		t.Run(name, func(t *testing.T) {
			e, r, st := ffmpegEnv(t)
			editRecord(t, e.dir, func(inst *Installed) { delete(inst.Files, "avutil.dll") })
			if !onDisk {
				os.Remove(filepath.Join(e.dir, st.Installed.Dir, "avutil.dll"))
			}
			m := e.manager(t, r)
			s := m.Status(FFmpeg)
			if s.Phase != Broken || s.Err == nil {
				t.Errorf("status = %v %v", s, s.Err)
			}
			if l, err := m.Acquire(FFmpeg); err == nil {
				l.Release()
				t.Error("an incomplete installation was run")
			}
			if err := m.Install(FFmpeg); err != nil {
				t.Fatal(err)
			}
			if s := settle(t, m, FFmpeg); s.Phase != Ready || len(s.Installed.Files) != 3 {
				t.Fatalf("repair = %v %v", s, s.Err)
			}
			l, err := e.manager(t, r).Acquire(FFmpeg)
			if err != nil {
				t.Fatalf("after repair and restart: %v", err)
			}
			l.Release()
		})
	}
}

// The check also holds for a record changed after it was read: Acquire's
// first verification refuses what lacks a required file.
func TestAcquireChecksTheRequiredFiles(t *testing.T) {
	e, r, _ := ffmpegEnv(t)
	m := e.manager(t, r)
	m.mu.Lock()
	delete(m.items[FFmpeg].inst.Files, "avcodec.dll")
	m.mu.Unlock()
	if l, err := m.Acquire(FFmpeg); err == nil {
		l.Release()
		t.Fatal("an incomplete installation was run")
	}
	if s := m.Status(FFmpeg); s.Phase != Broken {
		t.Errorf("status = %v", s)
	}
}

// An earlier version, kept until its update succeeds, is checked against
// its own record: a later manifest's different file list does not break
// it, so it stays usable as the fallback (review P3-R1-02).
func TestEarlierVersionKeepsItsOwnFileList(t *testing.T) {
	e, r, _ := ffmpegEnv(t)
	later := r
	later.Version = "9.2"
	later.Files = append(append([]File(nil), r.Files...), File{"ff/bin/swresample.dll", "swresample.dll"})
	m := e.manager(t, later)
	s := m.Status(FFmpeg)
	if s.Phase != Ready || !s.UpdateAvailable() {
		t.Fatalf("status = %v %v", s, s.Err)
	}
	l, err := m.Acquire(FFmpeg)
	if err != nil {
		t.Fatalf("the earlier version is refused: %v", err)
	}
	l.Release()

	// Its record is still checked: a missing listed file breaks it.
	e2, r2, st2 := ffmpegEnv(t)
	later2 := r2
	later2.Version = "9.2"
	os.Remove(filepath.Join(e2.dir, st2.Installed.Dir, "avcodec.dll"))
	if s := e2.manager(t, later2).Status(FFmpeg); s.Phase != Broken {
		t.Errorf("earlier version without a listed file = %v", s)
	}
}

// The executable must be listed for every version.
func TestEveryVersionNeedsItsExecutable(t *testing.T) {
	e, r, _ := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { delete(inst.Files, "ffmpeg.exe") })
	later := r
	later.Version = "9.2"
	if s := e.manager(t, later).Status(FFmpeg); s.Phase != Broken {
		t.Errorf("status = %v", s)
	}
}

// The approved release is one definition everywhere: a record of the
// approved version from another publisher or asset is not it, so it must
// not pass the required-file check while Install takes it as current
// (independent review of Revision 2).
func TestApprovedVersionFromAnotherSourceIsNotCurrent(t *testing.T) {
	for _, field := range []string{"publisher", "asset"} {
		t.Run(field, func(t *testing.T) {
			e, r, st := ffmpegEnv(t)
			editRecord(t, e.dir, func(inst *Installed) {
				delete(inst.Files, "avutil.dll")
				if field == "publisher" {
					inst.Publisher = "someone/else"
				} else {
					inst.Asset = "other.zip"
				}
			})
			os.Remove(filepath.Join(e.dir, st.Installed.Dir, "avutil.dll"))
			m := e.manager(t, r)
			if s := m.Status(FFmpeg); s.Phase == Ready && !s.UpdateAvailable() {
				t.Errorf("shown as the approved release: %v", s)
			}
			if l, err := m.Acquire(FFmpeg); err == nil {
				l.Release()
				t.Errorf("an incomplete installation was run")
			}
			hits := e.pub.hit("/z/pkg.zip")
			if err := m.Install(FFmpeg); err != nil {
				t.Fatal(err)
			}
			s := settle(t, m, FFmpeg)
			if e.pub.hit("/z/pkg.zip") == hits {
				t.Fatalf("Install did nothing: %v", s)
			}
			if s.Phase != Ready || s.UpdateAvailable() || s.Installed.Publisher != r.Publisher || len(s.Installed.Files) != 3 {
				t.Errorf("after Install = %v %+v", s, s.Installed)
			}
		})
	}
}

// A complete record of the approved version from another source is
// usable, and offered as an update to the approved release.
func TestCompleteRecordFromAnotherSourceIsAnUpdate(t *testing.T) {
	e, r, _ := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	m := e.manager(t, r)
	s := m.Status(FFmpeg)
	if s.Phase != Ready || !s.UpdateAvailable() {
		t.Fatalf("status = %v", s)
	}
	l, err := m.Acquire(FFmpeg)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

// The schema key is matched as encoding/json matches it, ignoring case and
// taking the last one, so a newer record keyed in another case is held.
func TestNewerRecordKeyedInAnotherCaseIsHeld(t *testing.T) {
	for _, body := range []string{
		`{"SchemaVersion":2,"components":{}}`,
		`{"SCHEMAVERSION":2,"components":[]}`,
		`{"schemaVersion":1,"SchemaVersion":2,"components":{}}`,
	} {
		t.Run(body, func(t *testing.T) {
			e, r, _, _ := installedEnv(t)
			writeState(t, e.dir, body)
			m := e.manager(t, r)
			if !errors.Is(m.Problem(), ErrNewerState) {
				t.Fatalf("problem = %v", m.Problem())
			}
			if err := m.Install(YtDlp); !errors.Is(err, ErrNewerState) {
				t.Errorf("Install = %v", err)
			}
			settle(t, m, YtDlp)
			if b, _ := os.ReadFile(filepath.Join(e.dir, stateFile)); string(b) != body {
				t.Errorf("rewritten: %s", b)
			}
		})
	}
}

// Replacing an installation of the same version moves it aside first:
// when the record cannot be written, it comes back as it was, still
// matches its record, and stays usable (independent review of Revision 2).
func TestFailedReplacementOfTheSameVersionKeepsIt(t *testing.T) {
	e, r, st := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	// A file only the installation in use has: it is back afterwards, so
	// what returned is that folder, not the new one left in place.
	marker := filepath.Join(e.dir, st.Installed.Dir, "marker.txt")
	if err := os.WriteFile(marker, []byte("in use"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := e.manager(t, r)
	m.cfg.Replace = func(src, dst string) error { return os.ErrPermission }
	if err := m.Install(FFmpeg); err != nil {
		t.Fatal(err)
	}
	s := settle(t, m, FFmpeg)
	if !exists(marker) {
		t.Error("the folder in use did not come back")
	}
	if s.Err == nil || s.Phase != Ready || s.Installed.Asset != "other.zip" {
		t.Fatalf("after the failed replacement = %v %+v %v", s, s.Installed, s.Err)
	}
	for _, f := range []string{"ffmpeg.exe", "avcodec.dll", "avutil.dll"} {
		if !exists(filepath.Join(e.dir, st.Installed.Dir, f)) {
			t.Errorf("%s is gone", f)
		}
	}
	l, err := m.Acquire(FFmpeg)
	if err != nil {
		t.Fatalf("the kept installation is refused: %v", err)
	}
	l.Release()
	if s := e.manager(t, r).Status(FFmpeg); s.Phase != Ready || s.Installed.Asset != "other.zip" {
		t.Errorf("after restart = %v", s)
	}
	m.cfg.Replace = nil
	if err := m.Install(FFmpeg); err != nil {
		t.Fatal(err)
	}
	if s := settle(t, m, FFmpeg); s.Phase != Ready || s.UpdateAvailable() || s.Err != nil {
		t.Errorf("retry = %v %v", s, s.Err)
	}
}

// When the folder in use cannot come back whole, because Windows holds a
// file of the new one, the component is broken and not run on the
// strength of its earlier check; Coba lagi installs it anew (second review
// of Revision 2).
func TestLostReplacementIsBrokenNotReady(t *testing.T) {
	e, r, st := ffmpegEnv(t)
	editRecord(t, e.dir, func(inst *Installed) { inst.Asset = "other.zip" })
	dir := filepath.Join(e.dir, st.Installed.Dir)
	m := e.manager(t, r)
	l, err := m.Acquire(FFmpeg) // checked
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
	var held *os.File
	m.cfg.Replace = func(src, dst string) error {
		if held == nil {
			held, _ = os.Open(filepath.Join(dir, "avcodec.dll")) // a file of the new folder
		}
		return os.ErrPermission
	}
	if err := m.Install(FFmpeg); err != nil {
		t.Fatal(err)
	}
	s := settle(t, m, FFmpeg)
	if held != nil {
		held.Close()
	}
	whole := exists(filepath.Join(dir, "ffmpeg.exe")) && exists(filepath.Join(dir, "avutil.dll"))
	if l, err := m.Acquire(FFmpeg); err == nil {
		ok := exists(l.Exe)
		l.Release()
		if !whole || !ok {
			t.Fatalf("Ready and run with the folder gone: %v", s)
		}
	} else if s.Phase != Broken || s.Err == nil {
		t.Errorf("status = %v %v", s, s.Err)
	}
	m.cfg.Replace = nil
	if err := m.Install(FFmpeg); err != nil {
		t.Fatal(err)
	}
	if s := settle(t, m, FFmpeg); s.Phase != Ready || s.UpdateAvailable() {
		t.Errorf("Coba lagi = %v %v", s, s.Err)
	}
	l, err = m.Acquire(FFmpeg)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

// A failed first check while a transaction runs leaves the phase to it,
// falls back to Broken should it fail, and ignores a record that has
// replaced the one checked, even of the same folder.
func TestFailedCheckDuringATransaction(t *testing.T) {
	bad := errors.New("changed")
	rec := &Installed{Dir: "bin/ffmpeg/9.1"}
	it := &item{inst: rec, phase: Fetching, prev: Ready, checked: true}
	it.failCheck(rec, bad)
	if it.phase != Fetching || it.prev != Broken || it.checked {
		t.Errorf("during a transaction: %+v", it)
	}
	it = &item{inst: rec, phase: Ready, checked: true}
	it.failCheck(rec, bad)
	if it.phase != Broken || it.err != bad || it.checked {
		t.Errorf("idle: %+v", it)
	}
	it = &item{inst: &Installed{Dir: rec.Dir}, phase: Ready, checked: true}
	it.failCheck(rec, bad)
	if it.phase != Ready || !it.checked {
		t.Errorf("a newer record of the same folder was marked: %+v", it)
	}
}

// A null schemaVersion changes nothing, as in encoding/json: the newer
// one before it still counts.
func TestNewerRecordWithANullDuplicateIsHeld(t *testing.T) {
	e, r, _, _ := installedEnv(t)
	body := `{"schemaVersion":2,"components":[],"schemaVersion":null}`
	writeState(t, e.dir, body)
	m := e.manager(t, r)
	if !errors.Is(m.Problem(), ErrNewerState) {
		t.Fatalf("problem = %v", m.Problem())
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, stateFile)); string(b) != body {
		t.Error("rewritten")
	}
}
