package components

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/tool"
)

// fakeRunner "runs" an executable by printing its content, so a probe
// passes when the file says what the probe wants.
type fakeRunner struct{ runs atomic.Int64 }

func (r *fakeRunner) Run(ctx context.Context, c tool.Command) error {
	r.runs.Add(1)
	b, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	c.Stdout.Write(b)
	return nil
}

// decisions is an in-memory Decisions.
type decisions struct {
	mu sync.Mutex
	m  map[Name][2]string
}

func (d *decisions) Decision(n Name) (Decision, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.m[n]
	return Decision(v[0]), v[1]
}

func (d *decisions) SetDecision(n Name, dec Decision, pub string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.m == nil {
		d.m = map[Name][2]string{}
	}
	d.m[n] = [2]string{string(dec), pub}
	return nil
}

// publisher is a fake release host.
type publisher struct {
	t      *testing.T
	srv    *httptest.Server
	files  map[string][]byte
	hits   map[string]int
	mu     sync.Mutex
	entity *openpgp.Entity
	// serve overrides how a path is answered.
	serve func(w http.ResponseWriter, r *http.Request) bool
}

func newPublisher(t *testing.T) *publisher {
	t.Helper()
	p := &publisher{t: t, files: map[string][]byte{}, hits: map[string]int{}}
	e, err := openpgp.NewEntity("Test Publisher", "", "test@example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	p.entity = e
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.hits[r.URL.Path]++
		b, ok := p.files[r.URL.Path]
		serve := p.serve
		p.mu.Unlock()
		if serve != nil && serve(w, r) {
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		w.Write(b)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *publisher) put(path string, b []byte) {
	p.mu.Lock()
	p.files[path] = b
	p.mu.Unlock()
}

func (p *publisher) hit(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hits[path]
}

func (p *publisher) armoredKey() []byte {
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := p.entity.Serialize(w); err != nil {
		p.t.Fatal(err)
	}
	w.Close()
	return buf.Bytes()
}

func sign(t *testing.T, e *openpgp.Entity, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := openpgp.DetachSign(&buf, e, bytes.NewReader(data), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// exeRelease publishes a plain executable release, signed like yt-dlp's.
func (p *publisher) exeRelease(version string, content []byte) Release {
	dir := "/v" + version
	p.put(dir+"/tool.exe", content)
	sums := []byte(fmt.Sprintf("%s  other.zip\n%s  tool.exe\n", strings.Repeat("0", 64), sha(content)))
	p.put(dir+"/SUMS", sums)
	p.put(dir+"/SUMS.sig", sign(p.t, p.entity, sums))
	return Release{Name: YtDlp, Publisher: "test/tool", Version: version,
		URL: p.srv.URL + dir + "/tool.exe", Asset: "tool.exe", Size: int64(len(content)), SHA256: sha(content),
		Sums:  Sums{URL: p.srv.URL + dir + "/SUMS", Format: "gnu", Signature: p.srv.URL + dir + "/SUMS.sig", Key: "test.asc"},
		Files: []File{{From: "tool.exe", To: "tool.exe"}}, Exe: "tool.exe",
		Probes: []Probe{{Args: []string{"--version"}, Want: version}}, InstalledSize: int64(len(content))}
}

func zipOf(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	zw.Close()
	return buf.Bytes()
}

// zipRelease publishes an archive release with a GNU list, unsigned like
// FFmpeg's.
func (p *publisher) zipRelease(archive []byte, files []File, exe, want string) Release {
	p.put("/z/pkg.zip", archive)
	p.put("/z/checksums.sha256", []byte(sha(archive)+"  pkg.zip\n"))
	return Release{Name: FFmpeg, Publisher: "test/ffmpeg", Version: "9.1",
		URL: p.srv.URL + "/z/pkg.zip", Asset: "pkg.zip", Size: int64(len(archive)), SHA256: sha(archive),
		Sums: Sums{URL: p.srv.URL + "/z/checksums.sha256", Format: "gnu"}, Archive: "zip",
		Files: files, Exe: exe, Probes: []Probe{{Args: []string{"-version"}, Want: want}}}
}

type env struct {
	dir string
	run *fakeRunner
	dec *decisions
	pub *publisher
}

func (e *env) manager(t *testing.T, rels ...Release) *Manager {
	t.Helper()
	m, err := New(Config{Dir: e.dir, HTTP: e.pub.srv.Client(), Runner: e.run, Releases: rels, Decisions: e.dec,
		Keys: map[string][]byte{"test.asc": e.pub.armoredKey()}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func newEnv(t *testing.T) *env {
	return &env{dir: t.TempDir(), run: &fakeRunner{}, dec: &decisions{}, pub: newPublisher(t)}
}

// settle waits until no transaction runs.
// settle waits for name's transaction to end. Its limit only tells a hang
// from a slow runner: the race detector on a loaded CI machine has taken
// over 10 s for an install that takes 0.5 s locally.
func settle(t *testing.T, m *Manager, name Name) Status {
	t.Helper()
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if s := m.Status(name); s.Phase != Fetching && s.Phase != Checking {
			return s
		}
	}
	t.Fatal("transaction never ended")
	return Status{}
}

func TestInstallPlainExecutable(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("2026.12.12", []byte("yt-dlp 2026.12.12"))
	m := e.manager(t, rel)
	if s := m.Status(YtDlp); s.Phase != Absent || s.Decision != Undecided {
		t.Fatalf("before = %v", s)
	}
	if err := m.Install(YtDlp); err != nil {
		t.Fatal(err)
	}
	s := settle(t, m, YtDlp)
	if s.Phase != Ready || s.Err != nil || s.Decision != Granted || s.Installed.Version != "2026.12.12" {
		t.Fatalf("after = %v err=%v", s, s.Err)
	}
	l, err := m.Acquire(YtDlp)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if b, _ := os.ReadFile(l.Exe); string(b) != "yt-dlp 2026.12.12" || !filepath.IsAbs(l.Exe) {
		t.Errorf("lease %s holds %q", l.Exe, b)
	}
	// The record survives a restart, and nothing was left in staging.
	if again := e.manager(t, rel).Status(YtDlp); again.Phase != Ready {
		t.Errorf("after restart = %v", again)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "staging")); len(entries) != 0 {
		t.Errorf("staging holds %d entries", len(entries))
	}
}

func TestZipKeepsOnlyListedFiles(t *testing.T) {
	e := newEnv(t)
	archive := zipOf(t, map[string]string{
		"ff/bin/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame", "ff/bin/avcodec.dll": "dll",
		"ff/bin/ffplay.exe": "not wanted", "ff/doc/readme.html": "not wanted", "ff/LICENSE.txt": "LGPL",
	})
	rel := e.pub.zipRelease(archive, []File{{"ff/bin/ffmpeg.exe", "ffmpeg.exe"}, {"ff/bin/avcodec.dll", "avcodec.dll"}, {"ff/LICENSE.txt", "LICENSE.txt"}}, "ffmpeg.exe", "libmp3lame")
	m := e.manager(t, rel)
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	if s.Phase != Ready {
		t.Fatalf("install: %v %v", s, s.Err)
	}
	var names []string
	filepath.WalkDir(filepath.Join(e.dir, "bin"), func(p string, d os.DirEntry, err error) error {
		if !d.IsDir() {
			names = append(names, d.Name())
		}
		return nil
	})
	if strings.Join(names, ",") != "LICENSE.txt,avcodec.dll,ffmpeg.exe" {
		t.Errorf("installed %v", names)
	}
}

// failsBeforeDownload installs and expects tool_integrity with the package
// never requested and nothing run.
func failsBeforeDownload(t *testing.T, e *env, rel Release, why string) {
	t.Helper()
	m := e.manager(t, rel)
	m.Install(rel.Name)
	s := settle(t, m, rel.Name)
	if s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) {
		t.Fatalf("%s: %v err=%v", why, s, s.Err)
	}
	if n := e.pub.hit(strings.TrimPrefix(rel.URL, e.pub.srv.URL)); n != 0 {
		t.Errorf("%s: the package was requested %d times", why, n)
	}
	if e.run.runs.Load() != 0 {
		t.Errorf("%s: something ran", why)
	}
	if _, err := m.Acquire(rel.Name); !apperr.Is(err, apperr.ToolRequired) {
		t.Errorf("%s: Acquire = %v", why, err)
	}
}

func TestChecksumMissing(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	e.pub.mu.Lock()
	delete(e.pub.files, "/v1/SUMS")
	e.pub.mu.Unlock()
	failsBeforeDownload(t, e, rel, "missing list")
}

func TestSignatureFromAnotherKey(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	other, _ := openpgp.NewEntity("Someone Else", "", "x@example.invalid", nil)
	sums := e.pub.files["/v1/SUMS"]
	e.pub.put("/v1/SUMS.sig", sign(t, other, sums))
	failsBeforeDownload(t, e, rel, "foreign signature")
}

func TestSignedListAltered(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	sums := bytes.Clone(e.pub.files["/v1/SUMS"])
	sums[0] ^= 1
	e.pub.put("/v1/SUMS", sums)
	failsBeforeDownload(t, e, rel, "altered list")
}

func TestOfficialHashDiffersFromApproved(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	rel.SHA256 = strings.Repeat("a", 64)
	failsBeforeDownload(t, e, rel, "approved hash not the publisher's")
}

func TestOneByteChanged(t *testing.T) {
	e := newEnv(t)
	content := []byte("tool 1 with a body")
	rel := e.pub.exeRelease("1", content)
	bad := bytes.Clone(content)
	bad[3] ^= 0x20
	e.pub.put("/v1/tool.exe", bad)
	m := e.manager(t, rel)
	m.Install(YtDlp)
	s := settle(t, m, YtDlp)
	if s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) || e.run.runs.Load() != 0 {
		t.Fatalf("changed byte: %v err=%v runs=%d", s, s.Err, e.run.runs.Load())
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(e.dir, "bin", "yt-dlp"))
		if len(entries) != 0 {
			t.Error("a rejected package was placed")
		}
	}
}

func TestProbeMustReportTheVersion(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("2", []byte("tool version 1")) // says 1, approved 2
	m := e.manager(t, rel)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) {
		t.Fatalf("wrong version: %v %v", s, s.Err)
	}
}

func TestUnsafeArchive(t *testing.T) {
	for _, name := range []string{"../evil.exe", "/abs/ffmpeg.exe", `ff\..\evil.exe`, "C:/x.exe"} {
		e := newEnv(t)
		archive := zipOf(t, map[string]string{name: "x", "ff/ffmpeg.exe": "libmp3lame"})
		rel := e.pub.zipRelease(archive, []File{{"ff/ffmpeg.exe", "ffmpeg.exe"}}, "ffmpeg.exe", "libmp3lame")
		m := e.manager(t, rel)
		m.Install(FFmpeg)
		if s := settle(t, m, FFmpeg); s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) {
			t.Errorf("%q: %v %v", name, s, s.Err)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(e.dir), "evil.exe")); err == nil {
			t.Errorf("%q escaped the folder", name)
		}
	}
}

func TestArchiveMissingAListedFile(t *testing.T) {
	e := newEnv(t)
	archive := zipOf(t, map[string]string{"ff/ffmpeg.exe": "libmp3lame"})
	rel := e.pub.zipRelease(archive, []File{{"ff/ffmpeg.exe", "ffmpeg.exe"}, {"ff/avcodec.dll", "avcodec.dll"}}, "ffmpeg.exe", "libmp3lame")
	m := e.manager(t, rel)
	m.Install(FFmpeg)
	if s := settle(t, m, FFmpeg); s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) {
		t.Fatalf("%v %v", s, s.Err)
	}
}

// An update cut off by the network keeps the installed version usable
// (PRD U11).
func TestFailedUpdateKeepsTheOldVersion(t *testing.T) {
	e := newEnv(t)
	v1 := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, v1)
	m.Install(YtDlp)
	settle(t, m, YtDlp)

	v2 := e.pub.exeRelease("2", []byte("tool 2 with a longer body"))
	e.pub.serve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v2/tool.exe" {
			return false
		}
		w.Header().Set("Content-Length", fmt.Sprint(v2.Size))
		w.Write([]byte("tool 2"))
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close() // the connection drops mid-package
		return true
	}
	m2 := e.manager(t, v2)
	if s := m2.Status(YtDlp); s.Phase != Ready || !s.UpdateAvailable() {
		t.Fatalf("before update = %v", s)
	}
	m2.Install(YtDlp)
	s := settle(t, m2, YtDlp)
	if s.Phase != Ready || s.Installed.Version != "1" || s.Err == nil {
		t.Fatalf("after cut update = %v err=%v", s, s.Err)
	}
	l, err := m2.Acquire(YtDlp)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if b, _ := os.ReadFile(l.Exe); string(b) != "tool 1" {
		t.Errorf("old version gone: %q", b)
	}
	if again := e.manager(t, v2).Status(YtDlp); again.Installed == nil || again.Installed.Version != "1" {
		t.Errorf("components.json lost the old version: %v", again)
	}
}

func TestUpdateReplacesTheVersion(t *testing.T) {
	e := newEnv(t)
	v1 := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, v1)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	v2 := e.pub.exeRelease("2", []byte("tool 2"))
	m2 := e.manager(t, v2)
	m2.Install(YtDlp)
	if s := settle(t, m2, YtDlp); s.Phase != Ready || s.Installed.Version != "2" || s.UpdateAvailable() {
		t.Fatalf("after update = %v %v", s, s.Err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp", "1")); err == nil {
		t.Error("the old version stayed")
	}
}

// Twenty tasks needing the component share one transaction (PRD 9.2.3).
func TestOneTransactionForManyTasks(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	gate := make(chan struct{})
	e.pub.serve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/tool.exe" {
			<-gate
		}
		return false
	}
	m := e.manager(t, rel)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() { defer wg.Done(); m.Install(YtDlp) }()
	}
	wg.Wait()
	close(gate)
	if s := settle(t, m, YtDlp); s.Phase != Ready {
		t.Fatalf("%v %v", s, s.Err)
	}
	if n := e.pub.hit("/v1/tool.exe"); n != 1 {
		t.Errorf("package downloaded %d times", n)
	}
}

func TestCancelInstall(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte(strings.Repeat("x", 1<<20)+"1"))
	started := make(chan struct{})
	e.pub.serve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/tool.exe" {
			return false
		}
		w.Header().Set("Content-Length", fmt.Sprint(rel.Size))
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		return true
	}
	m := e.manager(t, rel)
	m.Install(YtDlp)
	<-started
	for m.Status(YtDlp).Done == 0 {
		time.Sleep(time.Millisecond)
	}
	m.Cancel(YtDlp)
	s := settle(t, m, YtDlp)
	if s.Phase != Absent || s.Err != nil {
		t.Fatalf("after cancel = %v err=%v", s, s.Err)
	}
	// The consent stays; nothing restarts by itself.
	if s.Decision != Granted || e.pub.hit("/v1/tool.exe") != 1 {
		t.Errorf("decision %q, package requests %d", s.Decision, e.pub.hit("/v1/tool.exe"))
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "staging")); len(entries) != 0 {
		t.Error("staging not cleared")
	}
}

func TestStalledDownloadEnds(t *testing.T) {
	defer setStall(200 * time.Millisecond)()
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1 body"))
	e.pub.serve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/tool.exe" {
			return false
		}
		w.Header().Set("Content-Length", fmt.Sprint(rel.Size))
		w.Write([]byte("to"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return true
	}
	m := e.manager(t, rel)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Absent || !apperr.Is(s.Err, apperr.Offline) {
		t.Fatalf("stall: %v %v", s, s.Err)
	}
}

func TestDecisions(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, rel)
	m.Later(YtDlp)
	if s := m.Status(YtDlp); s.Decision != Later || s.Phase != Absent {
		t.Fatalf("Nanti: %v", s)
	}
	if e.pub.hit("/v1/tool.exe")+e.pub.hit("/v1/SUMS") != 0 {
		t.Error("Nanti touched the network")
	}
	// A decision given for another publisher counts as none.
	e.dec.SetDecision(YtDlp, Granted, "someone/else")
	if s := m.Status(YtDlp); s.Decision != Undecided {
		t.Errorf("foreign publisher's consent = %q", s.Decision)
	}
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	if err := m.Remove(YtDlp); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(YtDlp); s.Phase != Absent || s.Decision != Undecided || s.Installed != nil {
		t.Fatalf("after Hapus = %v", s)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "yt-dlp", "1")); err == nil {
		t.Error("files stayed")
	}
}

func TestRemoveWaitsForRuns(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, rel)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	l, err := m.Acquire(YtDlp)
	if err != nil {
		t.Fatal(err)
	}
	m.Remove(YtDlp)
	s := m.Status(YtDlp)
	if !s.RemoveWhenIdle || s.Users != 1 || s.Phase != Ready {
		t.Fatalf("while in use = %v", s)
	}
	if _, err := m.Acquire(YtDlp); !apperr.Is(err, apperr.ToolRequired) {
		t.Errorf("a new run started on a departing component: %v", err)
	}
	if _, err := os.Stat(l.Exe); err != nil {
		t.Fatal("removed under a running task")
	}
	l.Release()
	if s := m.Status(YtDlp); s.Phase != Absent || s.RemoveWhenIdle {
		t.Errorf("after the run = %v", s)
	}
	if _, err := os.Stat(l.Exe); err == nil {
		t.Error("files stayed after the run")
	}
	l.Release() // a second release is harmless
}

func TestTamperedInstallIsNeverRun(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	m := e.manager(t, rel)
	m.Install(YtDlp)
	settle(t, m, YtDlp)
	exe := filepath.Join(e.dir, "bin", "yt-dlp", "1", "tool.exe")
	os.WriteFile(exe, []byte("tool 1 but changed"), 0o755)
	m2 := e.manager(t, rel) // a new session checks before the first run
	if _, err := m2.Acquire(YtDlp); !apperr.Is(err, apperr.ToolIntegrity) {
		t.Fatalf("Acquire = %v", err)
	}
	if s := m2.Status(YtDlp); s.Phase != Broken {
		t.Errorf("status = %v", s)
	}
	os.Remove(exe)
	if s := e.manager(t, rel).Status(YtDlp); s.Phase != Broken {
		t.Errorf("missing file: %v", s)
	}
	// Coba lagi reinstalls it.
	m3 := e.manager(t, rel)
	m3.Install(YtDlp)
	if s := settle(t, m3, YtDlp); s.Phase != Ready {
		t.Errorf("reinstall: %v %v", s, s.Err)
	}
}

// The embedded manifest names the owner's approved builds, and the key
// embedded for yt-dlp verifies the publisher's real signature.
func TestEmbeddedManifestAndRealPublisherFiles(t *testing.T) {
	rels, err := Manifest()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[Name]Release{}
	for _, r := range rels {
		byName[r.Name] = r
	}
	if len(byName) != 3 {
		t.Fatalf("manifest has %d components", len(byName))
	}
	k, err := key(byName[YtDlp].Sums.Key)
	if err != nil {
		t.Fatal(err)
	}
	read := func(n string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	sums := read("yt-dlp-2026.12.12-SHA2-256SUMS")
	if err := checkSignature(sums, read("yt-dlp-2026.12.12-SHA2-256SUMS.sig"), k); err != nil {
		t.Fatalf("yt-dlp's real signature: %v", err)
	}
	altered := bytes.Clone(sums)
	altered[10] ^= 1
	if err := checkSignature(altered, read("yt-dlp-2026.12.12-SHA2-256SUMS.sig"), k); err == nil {
		t.Error("an altered list verified")
	}
	for _, c := range []struct {
		name Name
		file string
	}{{YtDlp, "yt-dlp-2026.12.12-SHA2-256SUMS"}, {FFmpeg, "ffmpeg-autobuild-2026-11-30-12-45-checksums.sha256"}, {Deno, "deno-2.9.9.zip.sha256sum"}} {
		r := byName[c.name]
		h, err := officialHash(read(c.file), r.Sums.Format, r.Asset)
		if err != nil || h != r.SHA256 {
			t.Errorf("%s: official %s, approved %s (%v)", c.name, h, r.SHA256, err)
		}
	}
	if r := byName[FFmpeg]; !strings.Contains(r.URL, "autobuild-2026-11-30-12-45") || !strings.Contains(r.Asset, "win64-lgpl-shared") {
		t.Errorf("FFmpeg is not the owner's build: %s", r.URL)
	}
}

func TestOfficialHashFormats(t *testing.T) {
	h := strings.Repeat("ab", 32)
	if _, err := officialHash([]byte(h+"  a.exe\n"+h+"  a.exe\n"), "gnu", "a.exe"); err == nil {
		t.Error("a doubly listed asset was accepted")
	}
	if _, err := officialHash([]byte(h+"  a.exe.bak\n"), "gnu", "a.exe"); err == nil {
		t.Error("a near name was accepted")
	}
	if got, _ := officialHash([]byte(h+" *a.exe\r\n"), "gnu", "a.exe"); got != h {
		t.Errorf("binary-mode line = %q", got)
	}
	ps := "\r\nAlgorithm : SHA256\r\nHash      : " + strings.ToUpper(h) + "\r\nPath      : C:\\build\\a.zip\r\n"
	if got, err := officialHash([]byte(ps), "powershell", "a.zip"); got != h || err != nil {
		t.Errorf("powershell = %q %v", got, err)
	}
	if _, err := officialHash([]byte(strings.Replace(ps, "SHA256", "MD5", 1)), "powershell", "a.zip"); err == nil {
		t.Error("an MD5 list was accepted")
	}
}

func TestManifestRules(t *testing.T) {
	good := Release{Name: YtDlp, Publisher: "p/r", Version: "1", URL: "https://h/x/a.exe", Asset: "a.exe", Size: 1,
		SHA256: strings.Repeat("a", 64), Sums: Sums{URL: "https://h/x/S", Format: "gnu"},
		Files: []File{{"a.exe", "a.exe"}}, Exe: "a.exe", Probes: []Probe{{Want: "1"}}}
	if err := good.validate(); err != nil {
		t.Fatal(err)
	}
	for what, mutate := range map[string]func(*Release){
		"http":         func(r *Release) { r.URL = "http://h/x/a.exe" },
		"name":         func(r *Release) { r.Asset = "b.exe" },
		"upper hash":   func(r *Release) { r.SHA256 = strings.Repeat("A", 64) },
		"escape":       func(r *Release) { r.Files[0].To = "../a.exe" },
		"no probe":     func(r *Release) { r.Probes = nil },
		"sig, no key":  func(r *Release) { r.Sums.Signature = "https://h/s.sig" },
		"not exe":      func(r *Release) { r.Exe = "a.dll" },
		"http sums":    func(r *Release) { r.Sums.URL = "http://h/S" },
		"extra plain":  func(r *Release) { r.Files = append(r.Files, File{"b", "b"}) },
		"exe unlisted": func(r *Release) { r.Exe = "c.exe" },
	} {
		r := good
		r.Files = append([]File(nil), good.Files...)
		mutate(&r)
		if r.validate() == nil {
			t.Errorf("%s accepted", what)
		}
	}
}

func TestRedirectMustStayHTTPS(t *testing.T) {
	e := newEnv(t)
	rel := e.pub.exeRelease("1", []byte("tool 1"))
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("tool 1")) }))
	defer plain.Close()
	e.pub.serve = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/tool.exe" {
			http.Redirect(w, r, plain.URL+"/tool.exe", http.StatusFound)
			return true
		}
		return false
	}
	m := e.manager(t, rel)
	m.Install(YtDlp)
	if s := settle(t, m, YtDlp); s.Phase != Absent || !apperr.Is(s.Err, apperr.ToolIntegrity) {
		t.Fatalf("%v %v", s, s.Err)
	}
}

// Third independent review of RC3-01: what is recorded and run is what was
// written: a staged file changed between its extraction and the check is
// refused, and nothing is activated.
func TestStagedFileChangedAfterExtractionIsRefused(t *testing.T) {
	e := newEnv(t)
	archive := zipOf(t, map[string]string{"ff/bin/ffmpeg.exe": "ffmpeg version 9.1 libmp3lame", "ff/bin/avcodec.dll": "dll"})
	rel := e.pub.zipRelease(archive, []File{{"ff/bin/ffmpeg.exe", "ffmpeg.exe"}, {"ff/bin/avcodec.dll", "avcodec.dll"}}, "ffmpeg.exe", "libmp3lame")
	afterPlace = func(place string) { os.WriteFile(filepath.Join(place, "avcodec.dll"), []byte("changed"), 0o644) }
	t.Cleanup(func() { afterPlace = nil })
	m := e.manager(t, rel)
	m.Install(FFmpeg)
	s := settle(t, m, FFmpeg)
	if s.Phase == Ready || apperr.CodeOf(s.Err) != apperr.ToolIntegrity {
		t.Fatalf("a changed staged file was installed: %v %v", s, s.Err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bin", "ffmpeg")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(e.dir, "bin", "ffmpeg"))
		if len(entries) > 0 {
			t.Error("something was activated")
		}
	}
}
