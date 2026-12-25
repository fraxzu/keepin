package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/selfupdate"
	"keepin.my.id/desktop/internal/update"
)

// repo stands in for Keepin's repository: updates/ on main and the assets of
// its releases, with manifests this tool signs using a key made for the test.
type repo struct {
	t     *testing.T
	srv   *httptest.Server
	dir   string
	key   keyPair
	keys  update.Keys
	clock time.Time
}

func newRepo(t *testing.T) *repo {
	r := &repo{t: t, dir: t.TempDir(), clock: time.Date(2026, 12, 23, 12, 17, 26, 0, time.UTC)}
	r.srv = httptest.NewTLSServer(http.FileServer(http.Dir(r.dir)))
	t.Cleanup(r.srv.Close)
	var err error
	if r.key, err = keygen(filepath.Join(t.TempDir(), "keys")); err != nil {
		t.Fatal(err)
	}
	if r.keys, err = update.ParseKeys(r.key.Public, "1"); err != nil {
		t.Fatal(err)
	}
	// The files are their own version: neither a program nor an APK.
	exe, apk := probe, probeAPK
	probe = func(app string) (string, error) { return answer(context.Background(), app) }
	probeAPK = probe
	t.Cleanup(func() { probe, probeAPK = exe, apk })
	return r
}

// answer is the version of a file release wrote.
func answer(_ context.Context, app string) (string, error) {
	b, err := os.ReadFile(app)
	return strings.TrimPrefix(string(b), "Keepin "), err
}

// release signs version for channels, checks each as docs/RELEASING.md
// tells, and puts them on "main" in place of the last ones.
func (r *repo) release(version string, channels ...string) {
	r.t.Helper()
	for _, ch := range channels {
		name := "Keepin.exe"
		if strings.HasPrefix(ch, "android-") {
			name = "keepin-" + version + ".apk"
		}
		app := filepath.Join(r.dir, "releases", "v"+version, name)
		if err := os.MkdirAll(filepath.Dir(app), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(app, []byte("Keepin "+version), 0o644); err != nil {
			r.t.Fatal(err)
		}
		now := func() time.Time { return r.clock }
		out := filepath.Join(r.t.TempDir(), ch+".json")
		if err := run([]string{"sign", "-channel", ch, "-key", r.key.Private, "-app", app, "-version", version,
			"-url", r.srv.URL + "/releases/v" + version + "/" + name, "-out", out}, new(bytes.Buffer), now); err != nil {
			r.t.Fatalf("sign %s on %s: %v", version, ch, err)
		}
		if err := run([]string{"verify", "-channel", ch, "-manifest", out, "-keys", r.key.Public, "-threshold", "1", "-app", app},
			new(bytes.Buffer), now); err != nil {
			r.t.Fatalf("verify %s on %s: %v", version, ch, err)
		}
		raw, err := os.ReadFile(out)
		if err == nil {
			err = os.WriteFile(filepath.Join(r.dir, ch+".json"), raw, 0o644)
		}
		if err != nil {
			r.t.Fatal(err)
		}
	}
}

// profile is one user's data folder and, on Windows, Keepin.exe.
type profile struct {
	*repo
	product, chosen, updates, exe string
}

func (r *repo) profile(product, chosen, version string) *profile {
	dir := r.t.TempDir()
	p := &profile{repo: r, product: product, chosen: chosen, updates: filepath.Join(dir, "updates"), exe: filepath.Join(dir, "Keepin.exe")}
	if err := os.WriteFile(p.exe, []byte("Keepin "+version), 0o755); err != nil {
		r.t.Fatal(err)
	}
	return p
}

// start is the updates of version as its app starts them, with the channel
// kept in settings.json, "" when the user never chose one.
func (p *profile) start(version string) *update.Checker {
	u := p.updater(version)
	return update.New(update.Config{URL: p.srv.URL + "/{channel}.json", Keys: p.keys, Product: p.product, Channel: p.chosen, Running: version,
		Dir: p.updates, HTTP: p.srv.Client(), Now: func() time.Time { return p.clock }, Skip: func(a update.Artifact) bool { return u.Refused(a.SHA256) }})
}

func (p *profile) updater(version string) *selfupdate.Updater {
	return selfupdate.New(selfupdate.Config{Exe: p.exe, Dir: p.updates, Running: version, Probe: answer,
		Launch: func(string, ...string) error { return nil }})
}

// install checks as from, which must be offered to, and puts it in place:
// Android's installer is not here, so there the app is only replaced.
func (p *profile) install(from, to string) {
	p.t.Helper()
	c := p.start(from)
	a, err := c.Check(context.Background())
	if err != nil || a == nil || a.Version != to {
		p.t.Fatalf("%s is offered %+v, %v; want %s", from, a, err, to)
	}
	if _, err := c.Download(context.Background(), nil); err != nil {
		p.t.Fatal(err)
	}
	ready, a, ok := c.ReadyToApply()
	if !ok {
		p.t.Fatalf("%s is not ready", to)
	}
	if p.product != "" {
		return
	}
	if err := p.updater(from).Apply(context.Background(), ready, *a); err != nil {
		p.t.Fatal(err)
	}
	if v, _ := answer(context.Background(), p.exe); v != to {
		p.t.Fatalf("Keepin.exe is %q, want %s", v, to)
	}
}

// current checks as version, which must be told it is the newest, and that
// nothing of its own installation stays.
func (p *profile) current(version, channel string) {
	p.t.Helper()
	c := p.start(version)
	if c.Channel() != channel {
		p.t.Errorf("%s follows %s, want %s", version, c.Channel(), channel)
	}
	if left, _ := filepath.Glob(filepath.Join(p.updates, "Keepin-*")); len(left) != 0 {
		p.t.Errorf("%s keeps %q", version, left)
	}
	a, err := c.Check(context.Background())
	if st := c.State(); err != nil || a != nil || st.Failure != "" || st.CheckedAt.IsZero() || st.Channel != channel {
		p.t.Errorf("%s on %s: offered %+v, %v, %+v", version, channel, a, err, st)
	}
}

// The way from the last pre-release to plain versions: everybody on
// 0.5.0-beta.4, whatever channel they chose, gets 0.5.0 and then 0.5.1, when
// each is published on both channels of both apps.
func TestFromTheLastBetaToPlainVersions(t *testing.T) {
	all := []string{"stable", "beta", "android-stable", "android-beta"}
	for _, product := range []string{"", update.Android} {
		for chosen, after := range map[string]string{"": "stable", "stable": "stable", "beta": "beta"} {
			t.Run(product+" chose "+chosen, func(t *testing.T) {
				r := newRepo(t)
				r.release("0.5.0-beta.4", "beta", "android-beta")
				p := r.profile(product, chosen, "0.5.0-beta.4")
				if chosen == "stable" { // as today: nothing is there yet
					c := p.start("0.5.0-beta.4")
					if _, err := c.Check(context.Background()); err == nil || c.State().Failure != "none" {
						t.Errorf("Stable without a release: %v, %+v", err, c.State())
					}
				} else {
					p.current("0.5.0-beta.4", "beta")
				}

				r.clock = r.clock.Add(48 * time.Hour)
				r.release("0.5.0", all...)
				p.install("0.5.0-beta.4", "0.5.0")
				if c := p.start("0.5.0"); chosen == "" && !c.Due() {
					t.Error("0.5.0, now on Stable, waits a day for its first check")
				}
				p.current("0.5.0", after)
				if product == "" {
					u := p.updater("0.5.0")
					if exit, notice := u.Begin(); exit || notice != nil {
						t.Fatalf("0.5.0 starts: exit %v, %+v", exit, notice)
					}
					u.MarkHealthy()
				}

				before, err := os.ReadFile(filepath.Join(r.dir, update.Served(product, after)+".json"))
				if err != nil {
					t.Fatal(err)
				}
				r.clock = r.clock.Add(7 * 24 * time.Hour)
				r.release("0.5.1", all...)
				p.install("0.5.0", "0.5.1")
				p.current("0.5.1", after)

				// The manifest of 0.5.0, served again, is a replay.
				if err := os.WriteFile(filepath.Join(r.dir, update.Served(product, after)+".json"), before, 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := p.start("0.5.1").Check(context.Background()); !errors.Is(err, update.ErrRollback) {
					t.Errorf("a replay: %v", err)
				}
			})
		}
	}
}

// A final version on one channel alone leaves the users of the other behind.
func TestAPlainVersionOnOneChannelLeavesUsersBehind(t *testing.T) {
	r := newRepo(t)
	r.release("0.5.0-beta.4", "beta")
	r.clock = r.clock.Add(48 * time.Hour)
	r.release("0.5.0", "stable")
	p := r.profile("", "", "0.5.0-beta.4")
	p.current("0.5.0-beta.4", "beta") // never told of 0.5.0
	r.clock = r.clock.Add(90 * 24 * time.Hour)
	c := p.start("0.5.0-beta.4")
	if _, err := c.Check(context.Background()); !errors.Is(err, update.ErrExpired) || c.State().Failure != "refused" {
		t.Errorf("once Beta's manifest expired: %v, %+v", err, c.State())
	}

	r = newRepo(t)
	r.release("0.5.0", "beta")
	p = r.profile("", "", "0.5.0-beta.4")
	p.install("0.5.0-beta.4", "0.5.0")
	c = p.start("0.5.0") // on Stable, which has no manifest
	if _, err := c.Check(context.Background()); err == nil || c.State().Failure != "none" {
		t.Errorf("without a Stable manifest: %v, %+v", err, c.State())
	}
}

// 0.5.0 that does not start goes back to the pre-release, which is not
// offered it again, on either channel, and takes 0.5.1.
func TestAPlainVersionTakenBack(t *testing.T) {
	r := newRepo(t)
	r.release("0.5.0", "stable", "beta")
	p := r.profile("", "", "0.5.0-beta.4")
	p.install("0.5.0-beta.4", "0.5.0")
	for i := range selfupdate.MaxStarts + 1 {
		exit, _ := p.updater("0.5.0").Begin()
		if want := i == selfupdate.MaxStarts; exit != want {
			t.Fatalf("start %d: taken back %v", i+1, exit)
		}
	}
	if v, _ := answer(context.Background(), p.exe); v != "0.5.0-beta.4" {
		t.Fatalf("Keepin.exe is %q", v)
	}
	if _, n := p.updater("0.5.0-beta.4").Begin(); n == nil || n.Failed != "0.5.0" || n.Back != "0.5.0-beta.4" {
		t.Errorf("told %+v", n)
	}
	p.current("0.5.0-beta.4", "beta")
	p.chosen = "stable"
	p.current("0.5.0-beta.4", "stable")
	p.chosen = ""
	r.clock = r.clock.Add(24 * time.Hour)
	r.release("0.5.1", "stable", "beta")
	p.install("0.5.0-beta.4", "0.5.1")
}

// 0.5.2 no longer offers a channel to choose: whatever was chosen in 0.5.1,
// it follows Stable and gets 0.5.3 there. Should it not start, 0.5.1 is back,
// with its choice or without the one 0.5.2 left out of settings.json, is not
// offered 0.5.2 again, and gets 0.5.3 too.
func TestTheChannelChoiceEnds(t *testing.T) {
	all := []string{"stable", "beta", "android-stable", "android-beta"}
	for _, product := range []string{"", update.Android} {
		for _, chosen := range []string{"", "stable", "beta"} {
			t.Run(product+" chose "+chosen, func(t *testing.T) {
				r := newRepo(t)
				r.release("0.5.2", all...)
				p := r.profile(product, chosen, "0.5.1")
				p.install("0.5.1", "0.5.2")
				p.chosen = ""
				p.current("0.5.2", "stable")
				r.clock = r.clock.Add(24 * time.Hour)
				r.release("0.5.3", all...)
				p.install("0.5.2", "0.5.3")
				p.current("0.5.3", "stable")
			})
		}
	}
	for _, chosen := range []string{"stable", "beta"} {
		for _, kept := range []string{chosen, ""} {
			t.Run("taken back chose "+chosen+" kept "+kept, func(t *testing.T) {
				r := newRepo(t)
				r.release("0.5.2", all...)
				p := r.profile("", chosen, "0.5.1")
				p.install("0.5.1", "0.5.2")
				for range selfupdate.MaxStarts + 1 {
					p.updater("0.5.2").Begin()
				}
				if v, _ := answer(context.Background(), p.exe); v != "0.5.1" {
					t.Fatalf("Keepin.exe is %q", v)
				}
				p.chosen = ""
				p.start("0.5.2") // it had moved to Stable before it failed
				p.chosen = kept
				p.updater("0.5.1").Begin()
				p.current("0.5.1", cmp.Or(kept, "stable"))
				r.clock = r.clock.Add(24 * time.Hour)
				r.release("0.5.3", all...)
				p.install("0.5.1", "0.5.3")
			})
		}
	}
}

// A version installed by hand from its release page, minutes before the
// manifests name it, is current: they verified, and only have nothing newer.
func TestAVersionAheadOfItsManifestIsCurrent(t *testing.T) {
	r := newRepo(t)
	r.release("0.5.0", "stable", "beta", "android-stable", "android-beta")
	for _, product := range []string{"", update.Android} {
		for _, ch := range []string{"stable", "beta"} {
			p := r.profile(product, ch, "0.5.1")
			p.current("0.5.1", ch)
			p.current("0.6.0-beta.1", ch)
		}
	}
}
