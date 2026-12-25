package update

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/dataclean"
	"keepin.my.id/desktop/internal/owned"
)

// bigApp is more than what a download confirms first (256 KiB), and stalls
// after stallAt bytes where a test cuts it, the last of them unconfirmed.
var bigApp = []byte(strings.Repeat("Keepin 0.5.0 ", 80000))

const stallAt = 600 << 10

// inData is a checker with its folder in the data folder, as Keepin has it.
func inData(h *host, s signer, data string, at time.Time) *Checker {
	return New(Config{URL: h.srv.URL + "/manifest.json", Keys: Keys{Public: map[string]ed25519.PublicKey{KeyID(s.pub): s.pub}, Threshold: 1},
		Running: "0.4.0", Dir: filepath.Join(data, "updates"), HTTP: h.srv.Client(), Now: func() time.Time { return at }, Owned: owned.Open(data, nil)})
}

// cutting starts the download of bigApp and returns once stallAt bytes of it
// are on disk, with the part's path and what the download ends with.
func cutting(t *testing.T, h *host, c *Checker) (part string, ended <-chan error) {
	t.Helper()
	h.mu.Lock()
	h.stall = stallAt
	h.mu.Unlock()
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	end := make(chan error, 1)
	go func() {
		_, err := c.Download(ctx, nil)
		end <- err
	}()
	part = filepath.Join(c.cfg.Dir, c.downloadName(*c.State().Available)+".part")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if fi, err := os.Stat(part); err == nil && fi.Size() == stallAt {
			return part, end
		}
		if time.Now().After(deadline) {
			t.Fatal("the download never got to where it stalls")
		}
	}
}

func files(t *testing.T, dir string) (names []string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, d.Name())
		}
		return nil
	})
	return names
}

// Keepin closes during the download of an update: it stops, nothing of it
// stays, nothing more is asked of the server, and removing the data at
// uninstall leaves no file.
func TestClosingDuringADownloadLeavesNothing(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", bigApp)
	c := inData(h, s, data, now)
	part, ended := cutting(t, h, c)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, err := os.Lstat(part); err == nil {
		t.Error("the part stayed")
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the stopped download finished")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the download goes on")
	}
	if _, _, ok := c.ReadyToApply(); ok {
		t.Error("a cut download is ready")
	}
	if _, err := c.Download(context.Background(), nil); err == nil || h.served != 1 {
		t.Errorf("a download after closing: %v, served %d", err, h.served)
	}
	before := c.State()
	if _, err := c.Check(context.Background()); err == nil || c.State().Failure != "" || !c.State().CheckedAt.Equal(before.CheckedAt) {
		t.Errorf("a check cut by closing is kept as failed: %v, %+v", err, c.State())
	}
	if _, err := dataclean.Remove(data); err != nil {
		t.Error(err)
	}
	if left := files(t, data); len(left) != 0 {
		t.Errorf("after an uninstall: %q", left)
	}
}

// Keepin ended by force during the download leaves a part whose last bytes
// nothing proves. It is set aside, and goes once the same release is
// downloaded and verified; a file the user put in its place stays.
func TestADownloadCutByForceGoesWithTheNext(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", bigApp)
	c := inData(h, s, data, now)
	part, _ := cutting(t, h, c)
	// The data folder as the end of the process leaves it.
	killed, changed := t.TempDir(), t.TempDir()
	for _, to := range []string{killed, changed} {
		if err := os.CopyFS(to, os.DirFS(data)); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.stall = 0
	h.mu.Unlock()
	os.WriteFile(filepath.Join(changed, "updates", filepath.Base(part)), []byte("milik pengguna"), 0o644)

	for _, dir := range []string{killed, changed} {
		next := inData(h, s, dir, now.Add(25*time.Hour))
		if _, err := next.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := next.Download(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		left, _ := filepath.Glob(filepath.Join(dir, "staging", "kept", "*"))
		if dir == killed && len(left) != 0 {
			t.Errorf("the cut download stayed: %q", left)
		}
		if dir == changed {
			if len(left) != 1 {
				t.Fatalf("the user's file is gone: %q", left)
			}
			if b, _ := os.ReadFile(left[0]); string(b) != "milik pengguna" {
				t.Errorf("the user's file holds %q", b)
			}
		}
		if _, _, ok := next.ReadyToApply(); !ok {
			t.Error("the download is not ready")
		}
	}
	if _, err := dataclean.Remove(killed); err != nil {
		t.Error(err)
	}
	if left := files(t, killed); len(left) != 0 {
		t.Errorf("after an uninstall: %q", left)
	}
}

// A download that fails, is cut by closing or by the end of the process is
// due again an hour after it began, across starts too, and no check with its
// own download comes sooner. One that finished is not, nor a release that
// was only found.
func TestACutDownloadIsDueAgainAfterAnHour(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", bigApp)
	c := inData(h, s, data, now)
	_, ended := cutting(t, h, c)
	killed := t.TempDir()
	if err := os.CopyFS(killed, os.DirFS(data)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	<-ended
	h.mu.Lock()
	h.stall = 0
	h.mu.Unlock()
	for _, dir := range []string{data, killed} {
		if inData(h, s, dir, now.Add(retryAfter-time.Minute)).DownloadDue() {
			t.Error("due again within the hour")
		}
		later := inData(h, s, dir, now.Add(retryAfter))
		if !later.DownloadDue() || later.Due() {
			t.Fatalf("an hour later: download due %v, check due %v", later.DownloadDue(), later.Due())
		}
		// The server fails: again an hour later, not before.
		h.mu.Lock()
		good := h.app
		h.app = []byte("something else")
		h.mu.Unlock()
		if _, err := later.Download(context.Background(), nil); err == nil {
			t.Fatal("another content was taken")
		}
		h.mu.Lock()
		h.app = good
		h.mu.Unlock()
		if later.DownloadDue() {
			t.Error("due again right after it failed")
		}
		last := inData(h, s, dir, now.Add(2*retryAfter))
		if !last.DownloadDue() {
			t.Fatal("not due an hour after it failed")
		}
		if _, err := last.Download(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if last.DownloadDue() || inData(h, s, dir, now.Add(9*retryAfter)).DownloadDue() {
			t.Error("due again once it is ready")
		}
	}
}

func TestDownloadDue(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", []byte("Keepin 0.5.0"))
	at := now
	c := inData(h, s, data, now)
	c.cfg.Now = func() time.Time { return at }
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if at = now.Add(2 * retryAfter); c.DownloadDue() {
		t.Error("a release that was only found is downloaded by itself")
	}
	fail := func() {
		t.Helper()
		h.mu.Lock()
		h.app = []byte("something else")
		h.mu.Unlock()
		if _, err := c.Download(context.Background(), nil); err == nil {
			t.Fatal("another content was taken")
		}
	}
	// The day's check, which downloads too, waits out the hour as well.
	at = now.Add(Every - 10*time.Minute)
	fail()
	if at = now.Add(Every); c.Due() {
		t.Error("the day's check is due minutes after a download that failed")
	}
	if at = now.Add(Every + retryAfter); !c.Due() || !c.DownloadDue() {
		t.Error("nothing is due an hour after it")
	}
	// Tried while the clock was years ahead.
	if at = now.AddDate(-4, 0, 0); !c.DownloadDue() {
		t.Error("a download in the future stops the next")
	}
	// Another release found since was not tried.
	at = now.Add(Every)
	h.publish(t, s, 8, "0.6.0", []byte("Keepin 0.6.0"))
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if at = now.Add(Every + 2*retryAfter); c.DownloadDue() {
		t.Error("another release is downloaded by itself")
	}
	// State that cannot be saved: the server is not asked for the app.
	served := h.served
	c.cfg.Replace, c.file.Replace = nil, func(string, string) error { return os.ErrPermission }
	if _, err := c.Download(context.Background(), nil); err == nil || h.served != served {
		t.Errorf("downloaded what could not be recorded: %v, served %d", err, h.served-served)
	}
}

// A download that never finishes is tried again by itself maxRetries times,
// across starts and later days too, and from then on only with the day's
// check. Another release, and one that finished, start over.
func TestADownloadThatNeverFinishesIsLeftToTheDaysCheck(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", bigApp)
	serve := func(app []byte) {
		h.mu.Lock()
		h.app = app
		h.mu.Unlock()
	}
	serve([]byte("something else"))
	// Keepin starts every hour for three days, as cmd/keepin runs it.
	hours := func(from, to int) (at []int) {
		for i := from; i < to; i++ {
			c := inData(h, s, data, now.Add(time.Duration(i)*time.Hour))
			before := h.served
			if c.Due() {
				if _, err := c.Check(context.Background()); err != nil {
					t.Fatal(err)
				}
				_, _ = c.Download(context.Background(), nil)
			} else if c.DownloadDue() {
				_, _ = c.Download(context.Background(), nil)
			}
			if h.served != before {
				at = append(at, i)
			}
		}
		return at
	}
	if got, want := hours(0, 72), []int{0, 1, 2, 24, 48}; !slices.Equal(got, want) {
		t.Errorf("downloaded at the hours %v, want %v", got, want)
	}
	h.publish(t, s, 8, "0.6.0", bigApp)
	serve([]byte("something else"))
	if got, want := hours(72, 96), []int{72, 73, 74}; !slices.Equal(got, want) {
		t.Errorf("another release at the hours %v, want %v", got, want)
	}
	serve(bigApp)
	if got, want := hours(96, 120), []int{96}; !slices.Equal(got, want) {
		t.Errorf("once it is whole at the hours %v, want %v", got, want)
	}
	if st := inData(h, s, data, now.Add(120*time.Hour)).State(); st.Ready == "" || st.Tries != 0 {
		t.Errorf("after it finished: %+v", st)
	}
}

// The host looks once an hour, and a download begins a moment after it did,
// once the check has answered: the next look still finds it due, as it does
// a check that failed.
func TestAFailureIsTriedAgainAtTheNextHourlyLook(t *testing.T) {
	h, s := newHost(t), newSigner(t)
	h.publish(t, s, 7, "0.5.0", bigApp)
	h.app = []byte("something else")
	at := now
	c := inData(h, s, t.TempDir(), now)
	c.cfg.Now = func() time.Time { return at }
	var got []int
	for i := range 4 {
		at = now.Add(time.Duration(i) * time.Hour)
		check, download := c.Due(), c.DownloadDue()
		if check {
			at = at.Add(40 * time.Second) // a slow answer
			if _, err := c.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if check || download {
			at = at.Add(3 * time.Millisecond)
			_, _ = c.Download(context.Background(), nil)
			got = append(got, i)
		}
	}
	if want := []int{0, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("downloaded at the hours %v, want %v", got, want)
	}

	at = now
	c = inData(h, s, t.TempDir(), now)
	c.cfg.Now = func() time.Time { return at }
	h.srv.Close()
	at = now.Add(40 * time.Second)
	if _, err := c.Check(context.Background()); err == nil {
		t.Fatal("checked without a server")
	}
	if at = now.Add(time.Hour); !c.Due() {
		t.Error("a failed check is not due at the next look")
	}
}

// A build that follows another channel than the one kept checks it at once,
// whatever download the other had going.
func TestACutDownloadOfAnotherChannelHoldsNothingUp(t *testing.T) {
	h, s, data := newHost(t), newSigner(t), t.TempDir()
	h.publish(t, s, 7, "0.5.0", bigApp)
	c := inData(h, s, data, now)
	h.mu.Lock()
	h.app = []byte("something else")
	h.mu.Unlock()
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Download(context.Background(), nil); err == nil {
		t.Fatal("another content was taken")
	}
	cfg := c.cfg
	cfg.Running = "0.4.0-beta.1"
	if b := New(cfg); b.Channel() != ChannelBeta || !b.Due() || b.DownloadDue() {
		t.Errorf("on %s: check due %v, download due %v", b.Channel(), b.Due(), b.DownloadDue())
	}
}
