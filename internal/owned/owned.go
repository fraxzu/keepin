// Package owned is the ledger of the files Keepin creates in its data
// folder, so that Keepin only ever removes what it can prove is its own
// (PRD 9.4, U18; Codex review RC2-01, RC2-02).
//
// A file is entered before it is created (open), sealed with its size and
// SHA-256 once complete, and forgotten once Keepin removes it or moves it
// out. A file is Keepin's only when the ledger holds it, it is reached
// without a link or junction, and its content proves it: the sealed size
// and hash; for an open file, the content it replaces, or the hash of the
// bytes Keepin confirmed writing (Checkpoint). A file's time proves it only
// while Keepin is writing it: once the writer closes it (Closed), or after
// a stop, a file put at the same path is not Keepin's (Codex reviews
// RC3-01, RC4-01). Anything else in the
// folder, whatever its name or type, is someone else's and is never
// removed. A folder goes only once it is empty.
//
// It is part of the shared core: plain files, no OS API.
package owned

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"keepin.my.id/desktop/internal/fsutil"
)

// File is the ledger's name in the data folder.
const File = "owned.json"

// ErrForeign marks a path where a file not entered in the ledger is in the
// way: it is not Keepin's, so it is neither used nor replaced.
var ErrForeign = errors.New("owned: a file that is not Keepin's is in the way")

// ErrLink is a link or junction on the way, which Keepin never follows.
var ErrLink = errors.New("owned: a link or junction")

// ErrNotRecorded marks bytes written and synced whose proof the ledger
// could not save: a state-file failure, not the data's.
var ErrNotRecorded = errors.New("owned: the bytes written could not be recorded")

// Entry is what the ledger knows of one file.
type Entry struct {
	// Open: entered, being written or not yet sealed.
	Open bool `json:"open,omitempty"`
	// Since is when it was entered; an open file changed before then is
	// not the one Keepin created.
	Since  time.Time `json:"since"`
	Size   int64     `json:"size,omitempty"`
	SHA256 string    `json:"sha256,omitempty"`
	// PrevSize and PrevSHA256 are the sealed content an open entry is
	// replacing: until the new content is sealed, either proves the file.
	PrevSize   int64  `json:"prevSize,omitempty"`
	PrevSHA256 string `json:"prevSha256,omitempty"`
	// PartSize and PartSHA256 are what Keepin confirmed writing to an open
	// file: its first PartSize bytes have this SHA-256. They prove the file
	// after a stop, so a download goes on, or goes, only when its bytes
	// are still Keepin's.
	PartSize   int64  `json:"partSize,omitempty"`
	PartSHA256 string `json:"partSha256,omitempty"`
}

type body struct {
	SchemaVersion int              `json:"schemaVersion"`
	Files         map[string]Entry `json:"files"`
}

// Ledger is the single writer of owned.json in its folder. Its methods
// are safe for concurrent use.
type Ledger struct {
	dir  string
	file fsutil.StateFile
	mu   sync.Mutex
	recs map[string]Entry
	// held: the ledger belongs to a newer Keepin or could not be read: it
	// is not overwritten, and only what this session entered is proven.
	held bool
	// session are the paths entered since Open.
	session map[string]bool
	// opened are the open entries this Keepin is writing: only their
	// files' time proves them, and only until the writer closes them
	// (RC3-01, RC4-01).
	opened map[string]bool
	now    func() time.Time
	// aside makes SetAside's choice of a free name and its move one step.
	aside sync.Mutex
}

// Open reads the ledger of dir. A damaged ledger is kept beside it as
// owned.json.damaged at the first save and a new one begins (PRD 10.2):
// what it held is no longer proven, so it stays on disk. A ledger of a
// newer Keepin, or one that could not be read, is never written over;
// only what this session enters is proven then.
func Open(dir string, replace func(src, dst string) error) *Ledger {
	l := &Ledger{dir: dir, recs: map[string]Entry{}, session: map[string]bool{}, opened: map[string]bool{}, now: time.Now,
		file: fsutil.StateFile{Path: filepath.Join(dir, File), Schema: 1, Replace: replace}}
	var b body
	switch err := l.file.Load(&b); {
	case err == nil:
		for k, e := range b.Files {
			rel, ok := clean(k)
			if !ok {
				continue
			}
			// An open entry whose file never came (a stop between Reserve
			// and the write) expires: a file put there later by someone
			// else must not count as Keepin's for its recent time.
			if e.Open {
				if _, serr := os.Lstat(l.abs(rel)); errors.Is(serr, fs.ErrNotExist) {
					continue
				}
			}
			l.recs[rel] = e
		}
	case errors.Is(err, fsutil.ErrDamagedFile):
		// A new ledger; the first save keeps the damaged one beside it.
	default:
		l.held = true
	}
	return l
}

// Dir is the folder the ledger's paths are relative to.
func (l *Ledger) Dir() string { return l.dir }

// Rel turns an absolute path inside the ledger's folder into a ledger
// path; ok is false outside it.
func (l *Ledger) Rel(abs string) (string, bool) {
	r, err := filepath.Rel(l.dir, abs)
	if err != nil {
		return "", false
	}
	return clean(r)
}

// clean is a ledger path: slash-separated, relative, inside the folder.
func clean(p string) (string, bool) {
	p = filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if p == "." || p == "" || strings.HasPrefix(p, "../") || p == ".." || filepath.IsAbs(filepath.FromSlash(p)) || strings.Contains(p, ":") {
		return "", false
	}
	return p, true
}

func (l *Ledger) abs(rel string) string { return filepath.Join(l.dir, filepath.FromSlash(rel)) }

func (l *Ledger) saveLocked() error {
	if l.held {
		return nil
	}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return err
	}
	return l.file.Save(body{SchemaVersion: 1, Files: l.recs})
}

// Reserve enters rel before Keepin creates or rewrites it. A file already
// there that Keepin cannot prove is its own is someone else's: ErrForeign,
// and it is left as it is (SetAside moves it out of the way, whole). A
// sealed file Keepin rewrites stays proven by its old content until the
// new one is sealed.
func (l *Ledger) Reserve(rel string) error {
	rel, ok := clean(rel)
	if !ok {
		return fmt.Errorf("owned: %q is outside the data folder", rel)
	}
	var cur Entry
	if _, err := os.Lstat(l.abs(rel)); err == nil {
		l.mu.Lock()
		e, known := l.recs[rel]
		earlier := known && e.Open && !l.opened[rel] && !(l.held && !l.session[rel])
		l.mu.Unlock()
		if earlier {
			// Open since an earlier run: proven by its content in one
			// read, and that content proves it from here on, whatever
			// this run writes next (independent review of RC3-01).
			proven, n, sum := l.readProof(rel, e)
			if !proven {
				return fmt.Errorf("%w: %s", ErrForeign, rel)
			}
			cur = Entry{Size: n, SHA256: sum}
		} else if !l.Owns(rel) {
			return fmt.Errorf("%w: %s", ErrForeign, rel)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	writing := l.opened[rel]
	l.reserveLocked(rel, cur)
	if err := l.saveLocked(); err != nil {
		// Not entered: the caller does not write it, and its time proves
		// nothing; a writer already at it keeps its own (independent
		// review of RC4-01).
		if !writing {
			delete(l.opened, rel)
		}
		return err
	}
	return nil
}

func (l *Ledger) reserveLocked(rel string, cur Entry) {
	e, known := l.recs[rel]
	since := l.now().UTC().Add(-2 * time.Second)
	switch {
	case known && e.Open && l.opened[rel]:
		// Already open in this run (a download going on): kept as it is.
	case known && e.Open:
		// Open since an earlier run, and proven by its content (Reserve
		// checked): this run writes it from now on; what it confirmed
		// still proves it until the next checkpoint, and its content now
		// until it changes.
		e.Since = since
		if cur.SHA256 != "" {
			e.PrevSize, e.PrevSHA256 = cur.Size, cur.SHA256
		}
	case known:
		e = Entry{Open: true, Since: since, PrevSize: e.Size, PrevSHA256: e.SHA256}
	default:
		e = Entry{Open: true, Since: since}
	}
	l.recs[rel] = e
	l.session[rel] = true
	l.opened[rel] = true
}

// Closed records that Keepin closed the file rel it was writing: from now
// on, in this run too, its time proves nothing and only its content does,
// as after a stop. A writer confirms what it wrote before it closes
// (Codex review RC4-01).
func (l *Ledger) Closed(rel string) {
	rel, ok := clean(rel)
	if !ok {
		return
	}
	l.mu.Lock()
	delete(l.opened, rel)
	l.mu.Unlock()
}

// Checkpoint records that the first size bytes Keepin wrote to the open
// file rel have the SHA-256 sum, once they are on disk (synced): after a
// stop, they prove the file is Keepin's, to go on from or to remove. A file
// whose bytes differ is not Keepin's (Codex review RC3-01).
func (l *Ledger) Checkpoint(rel string, size int64, sum string) error {
	rel, ok := clean(rel)
	if !ok {
		return fmt.Errorf("owned: %q is outside the data folder", rel)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, known := l.recs[rel]
	if !known || !e.Open {
		return fmt.Errorf("owned: %s is not open", rel)
	}
	e.PartSize, e.PartSHA256 = size, sum
	if size <= 0 {
		e.PartSize, e.PartSHA256 = 0, ""
	}
	l.recs[rel] = e
	return l.saveLocked()
}

// Proof keeps the SHA-256 of what Keepin writes to an open file, from its
// first byte, and records it with Checkpoint once the bytes are synced.
type Proof struct {
	l   *Ledger
	rel string
	h   hash.Hash
	n   int64
}

// Prove starts the proof of the open file rel, of which f holds the first
// from bytes already (read back to hash them). The caller adds each write
// with Write and calls Confirm after each Sync.
func (l *Ledger) Prove(rel string, f io.ReaderAt, from int64) (*Proof, error) {
	p := &Proof{l: l, rel: rel, h: sha256.New()}
	if from > 0 {
		n, err := io.Copy(p.h, io.NewSectionReader(f, 0, from))
		if err != nil {
			return nil, err
		}
		if n != from {
			return nil, fmt.Errorf("owned: %s holds %d bytes, not %d", rel, n, from)
		}
		p.n = n
	}
	return p, p.Confirm()
}

// confirmFirst and confirmEvery are when a Writer records the bytes synced:
// once early, so a stop leaves little that nothing proves, then every few
// MB.
var confirmFirst, confirmEvery int64 = 256 << 10, 4 << 20

// Writer writes to f, adds what it writes to the proof, and syncs and
// confirms it once early and then every few MB.
type Writer struct {
	f         *os.File
	p         *Proof
	pending   int64
	confirmed bool
}

// Writer writes to f, the file p proves, from where the proof stands.
func (p *Proof) Writer(f *os.File) *Writer { return &Writer{f: f, p: p} }

func (w *Writer) Write(b []byte) (int, error) {
	n, err := w.f.Write(b)
	w.p.Write(b[:n])
	every := confirmEvery
	if !w.confirmed {
		every = confirmFirst
	}
	if w.pending += int64(n); err == nil && w.pending >= every {
		err = w.Confirm()
	}
	return n, err
}

// Confirm syncs the file and records the bytes written so far.
func (w *Writer) Confirm() error {
	if err := w.f.Sync(); err != nil {
		return err
	}
	w.pending, w.confirmed = 0, true
	if err := w.p.Confirm(); err != nil {
		return fmt.Errorf("%w: %v", ErrNotRecorded, err)
	}
	return nil
}

// Write adds bytes just written to the file, after the ones before.
func (p *Proof) Write(b []byte) (int, error) {
	p.h.Write(b)
	p.n += int64(len(b))
	return len(b), nil
}

// Confirm records the bytes written so far, once they are synced.
func (p *Proof) Confirm() error {
	return p.l.Checkpoint(p.rel, p.n, hex.EncodeToString(p.h.Sum(nil)))
}

// SetAside moves a file Keepin cannot prove is its own out of a path
// Keepin needs, whole, into staging/kept: it is never removed, and it no
// longer blocks Keepin (a file an earlier Keepin left there, or a changed
// copy). It returns where it went.
func (l *Ledger) SetAside(rel string) (string, error) {
	rel, ok := clean(rel)
	if !ok {
		return "", fmt.Errorf("owned: %q cannot be set aside", rel)
	}
	if l.throughLink(rel) {
		return "", fmt.Errorf("%w on the way to %s", ErrLink, rel)
	}
	st, err := os.Lstat(l.abs(rel))
	if err != nil {
		return "", err
	}
	if st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return "", fmt.Errorf("%w: %s", ErrLink, rel)
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a plain file", ErrForeign, rel)
	}
	// A free name, reached without a link or junction: Rename on Windows
	// would replace a file already there, and a junction would take the
	// file out of the data folder.
	l.aside.Lock()
	defer l.aside.Unlock()
	const kept = "staging/kept/x"
	if l.throughLink(kept) {
		return "", fmt.Errorf("%w: staging/kept", ErrLink)
	}
	if err := os.MkdirAll(filepath.Dir(l.abs(kept)), 0o755); err != nil {
		return "", err
	}
	if l.throughLink(kept) {
		return "", fmt.Errorf("%w: staging/kept", ErrLink)
	}
	var to string
	for try := 0; ; try++ {
		if try == 8 {
			return "", fmt.Errorf("owned: no free name in staging/kept for %s", rel)
		}
		var r [4]byte
		_, _ = rand.Read(r[:])
		to = fmt.Sprintf("staging/kept/%d-%s-%s", l.now().UnixNano(), hex.EncodeToString(r[:]), filepath.Base(l.abs(rel)))
		if _, err := os.Lstat(l.abs(to)); errors.Is(err, fs.ErrNotExist) {
			break
		}
	}
	if err := os.Rename(l.abs(rel), l.abs(to)); err != nil {
		return "", err
	}
	l.mu.Lock()
	delete(l.recs, rel)
	delete(l.opened, rel)
	_ = l.saveLocked()
	l.mu.Unlock()
	return to, nil
}

// Seal records rel's current size and hash: from now on it is Keepin's
// only while it keeps them.
func (l *Ledger) Seal(rel string) error {
	rel, ok := clean(rel)
	if !ok {
		return fmt.Errorf("owned: %q is outside the data folder", rel)
	}
	sum, n, err := hashFile(l.abs(rel))
	if err != nil {
		return err
	}
	return l.SealAs(rel, sum, n)
}

// SealIf records rel as Keepin's when it has exactly the size and hash
// another of Keepin's records gives it (the component record): a file
// installed before the ledger existed is proven so. It reports whether it
// was.
func (l *Ledger) SealIf(rel, sha string, size int64) bool {
	rel, ok := clean(rel)
	if !ok || l.throughLink(rel) {
		return false
	}
	st, err := os.Lstat(l.abs(rel))
	if err != nil || !st.Mode().IsRegular() || (size >= 0 && st.Size() != size) {
		return false
	}
	sum, n, err := hashFile(l.abs(rel))
	if err != nil || sum != sha {
		return false
	}
	return l.SealAs(rel, sum, n) == nil
}

// SealAs records rel as Keepin's with the size and hash Keepin just read
// from it.
func (l *Ledger) SealAs(rel, sum string, n int64) error {
	rel, ok := clean(rel)
	if !ok {
		return fmt.Errorf("owned: %q is outside the data folder", rel)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs[rel] = Entry{Since: l.now().UTC(), Size: n, SHA256: sum}
	l.session[rel] = true
	return l.saveLocked()
}

// Forget drops rel's entry: Keepin removed the file, or it is not there.
func (l *Ledger) Forget(rel string) {
	rel, ok := clean(rel)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.opened, rel)
	if _, known := l.recs[rel]; known {
		delete(l.recs, rel)
		_ = l.saveLocked()
	}
}

// Owns reports whether rel is Keepin's now.
func (l *Ledger) Owns(rel string) bool {
	rel, ok := clean(rel)
	if !ok {
		return false
	}
	l.mu.Lock()
	e, known := l.recs[rel]
	unproven := l.held && !l.session[rel]
	opened := l.opened[rel]
	l.mu.Unlock()
	if !known || unproven || l.throughLink(rel) {
		return false
	}
	st, err := os.Lstat(l.abs(rel))
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	same := func(size int64, sha string) bool {
		if sha == "" || st.Size() != size {
			return false
		}
		sum, _, err := hashFile(l.abs(rel))
		return err == nil && sum == sha
	}
	if e.Open {
		// Written since this Keepin entered it, while it still writes it;
		// still the content it replaces; or still beginning with the
		// bytes Keepin confirmed. Once the writer closed it, or after a
		// stop, the time proves nothing: another file may have been put
		// there since (RC3-01, RC4-01).
		if opened && !st.ModTime().Before(e.Since) {
			return true
		}
		return same(e.PrevSize, e.PrevSHA256) || l.begins(rel, st.Size(), e.PartSize, e.PartSHA256)
	}
	return same(e.Size, e.SHA256)
}

// readProof reads the file of the open entry e once: whether its content
// proves it (the content it replaces, or the bytes Keepin confirmed), and
// its size and SHA-256.
func (l *Ledger) readProof(rel string, e Entry) (proven bool, size int64, sum string) {
	if l.throughLink(rel) {
		return false, 0, ""
	}
	st, err := os.Lstat(l.abs(rel))
	if err != nil || !st.Mode().IsRegular() {
		return false, 0, ""
	}
	f, err := os.Open(l.abs(rel))
	if err != nil {
		return false, 0, ""
	}
	defer f.Close()
	h := sha256.New()
	part := ""
	if e.PartSize > 0 && e.PartSHA256 != "" {
		n, _ := io.CopyN(h, f, e.PartSize)
		size = n
		if n == e.PartSize {
			part = hex.EncodeToString(h.Sum(nil))
		}
	}
	n, err := io.Copy(h, f)
	if err != nil {
		return false, 0, ""
	}
	size += n
	sum = hex.EncodeToString(h.Sum(nil))
	proven = (part != "" && part == e.PartSHA256) ||
		(e.PrevSHA256 != "" && size == e.PrevSize && sum == e.PrevSHA256)
	return proven, size, sum
}

// begins reports whether the file rel, of size have, begins with size bytes
// of the SHA-256 sum: the bytes Keepin confirmed writing to it.
func (l *Ledger) begins(rel string, have, size int64, sum string) bool {
	if size <= 0 || sum == "" || have < size {
		return false
	}
	f, err := os.Open(l.abs(rel))
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, size)); err != nil || n != size {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == sum
}

// Remove deletes rel when it is Keepin's, and forgets it when it is gone.
// A file that is not Keepin's stays, and its entry is dropped: removed
// reports what happened.
func (l *Ledger) Remove(rel string) (removed bool, err error) {
	rel, ok := clean(rel)
	if !ok {
		return false, nil
	}
	if !l.Owns(rel) {
		l.mu.Lock()
		_, known := l.recs[rel]
		l.mu.Unlock()
		if known {
			if _, serr := os.Lstat(l.abs(rel)); serr != nil || !l.held {
				l.Forget(rel) // gone, or replaced by someone else's file
			}
		}
		return false, nil
	}
	if err := os.Remove(l.abs(rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	l.Forget(rel)
	return true, nil
}

// Rename moves Keepin's file or folder from one ledger path to another,
// carrying the entries below it. The target must not hold anything.
func (l *Ledger) Rename(from, to string) error {
	from, ok1 := clean(from)
	to, ok2 := clean(to)
	if !ok1 || !ok2 {
		return fmt.Errorf("owned: rename outside the data folder")
	}
	if l.throughLink(from) || l.throughLink(to) {
		return fmt.Errorf("%w on the way: %s or %s", ErrLink, from, to)
	}
	if _, err := os.Lstat(l.abs(to)); err == nil {
		return fmt.Errorf("%w: %s", ErrForeign, to)
	}
	if err := os.MkdirAll(filepath.Dir(l.abs(to)), 0o755); err != nil {
		return err
	}
	// The target's entries are saved before the move, so a stop in between
	// leaves the moved files proven (a rename keeps their content and
	// times); the source's go after.
	l.mu.Lock()
	moved := map[string]Entry{}
	for k, e := range l.recs {
		switch {
		case k == from:
			moved[to] = e
		case strings.HasPrefix(k, from+"/"):
			moved[to+strings.TrimPrefix(k, from)] = e
		}
	}
	for k, e := range moved {
		l.recs[k] = e
		l.session[k] = true
	}
	if len(moved) > 0 {
		if err := l.saveLocked(); err != nil {
			for k := range moved {
				delete(l.recs, k)
			}
			l.mu.Unlock()
			return err
		}
	}
	l.mu.Unlock()
	if err := os.Rename(l.abs(from), l.abs(to)); err != nil {
		l.mu.Lock()
		for k := range moved {
			delete(l.recs, k)
		}
		_ = l.saveLocked()
		l.mu.Unlock()
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// Opened in this run goes with the file, once it has moved.
	var carried []string
	for k := range l.opened {
		if k == from || strings.HasPrefix(k, from+"/") {
			carried = append(carried, k)
		}
	}
	for _, k := range carried {
		delete(l.opened, k)
		l.opened[to+strings.TrimPrefix(k, from)] = true
	}
	for k := range l.recs {
		if k == from || strings.HasPrefix(k, from+"/") {
			delete(l.recs, k)
		}
	}
	if len(moved) > 0 {
		return l.saveLocked()
	}
	return nil
}

// RemoveTree removes, under the folder rel, every file that is Keepin's
// and then the folders left empty, rel included. Links and junctions are
// not followed. It returns the files kept, which are not Keepin's.
func (l *Ledger) RemoveTree(rel string) (kept []string, err error) {
	rel, ok := clean(rel)
	if !ok {
		return nil, nil
	}
	root := l.abs(rel)
	if st, serr := os.Lstat(root); serr != nil || !st.IsDir() || l.throughLink(rel) {
		l.forgetUnder(rel)
		return nil, nil
	}
	var dirs []string
	var errs []error
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		r, ok := l.Rel(p)
		if !ok {
			return nil
		}
		switch {
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type()&fs.ModeSymlink != 0 || d.Type()&fs.ModeIrregular != 0:
			kept = append(kept, r) // a link: never followed or removed
		default:
			if removed, rerr := l.Remove(r); rerr != nil {
				errs = append(errs, rerr)
				kept = append(kept, r)
			} else if !removed {
				kept = append(kept, r)
			}
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d) // only an empty folder goes
	}
	l.forgetUnder(rel)
	return kept, errors.Join(errs...)
}

// forgetUnder drops the entries under rel whose files are gone.
func (l *Ledger) forgetUnder(rel string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	for k := range l.recs {
		if k == rel || strings.HasPrefix(k, rel+"/") {
			if _, err := os.Lstat(l.abs(k)); err != nil {
				delete(l.recs, k)
				delete(l.opened, k)
				changed = true
			}
		}
	}
	if changed {
		_ = l.saveLocked()
	}
}

// WriteFile writes data to rel atomically, entering both rel and the new
// copy before they exist: a small file Keepin owns whole, such as a
// partial download's record.
func (l *Ledger) WriteFile(rel string, data []byte, replace func(src, dst string) error) error {
	rel, ok := clean(rel)
	if !ok {
		return fmt.Errorf("owned: %q is outside the data folder", rel)
	}
	tmp := rel + ".new"
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if err := l.Reserve(tmp); err != nil {
		if !errors.Is(err, ErrForeign) {
			return err
		}
		if _, aerr := l.SetAside(tmp); aerr != nil {
			return err
		}
		if err := l.Reserve(tmp); err != nil {
			return err
		}
	}
	// Once written, or not, only their content proves them (RC4-01).
	defer l.Closed(tmp)
	// The target is entered (open, its old content still proving it)
	// before it is replaced: a stop in between leaves it proven.
	if err := l.Reserve(rel); err != nil {
		if !errors.Is(err, ErrForeign) {
			return err
		}
		if _, aerr := l.SetAside(rel); aerr != nil {
			return err
		}
		if err := l.Reserve(rel); err != nil {
			return err
		}
	}
	defer l.Closed(rel)
	// Both prove themselves by the content about to be written, should
	// Keepin stop before the seal (RC3-01).
	if err := l.Checkpoint(tmp, int64(len(data)), want); err != nil {
		return err
	}
	if err := l.Checkpoint(rel, int64(len(data)), want); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.abs(tmp)), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.abs(tmp), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_, _ = l.Remove(tmp)
		return werr
	}
	if err := fsutil.Replace(replace, l.abs(tmp), l.abs(rel)); err != nil {
		_, _ = l.Remove(tmp)
		return err
	}
	l.mu.Lock()
	delete(l.recs, tmp)
	delete(l.opened, tmp)
	l.recs[rel] = Entry{Since: l.now().UTC(), Size: int64(len(data)), SHA256: want}
	l.session[rel] = true
	err = l.saveLocked()
	l.mu.Unlock()
	return err
}

// Paths lists the ledger's entries.
func (l *Ledger) Paths() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.recs))
	for k := range l.recs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// throughLink reports a folder on the way to rel that is a link or a
// junction, which could lead outside the data folder.
func (l *Ledger) throughLink(rel string) bool {
	p := l.dir
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err != nil {
			return false // not there: nothing to follow
		}
		if st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !st.IsDir() {
			return true
		}
	}
	return false
}

func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
