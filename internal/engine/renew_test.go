package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/planner"
)

// Stream URLs hold for one network address. After a phone changes networks,
// or once a waiting job's URLs expire, those of both tracks are refused at
// once: one player request renews them all.
func TestOneLookupRenewsBothTracks(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, err := planner.Choose(lk.Options, planner.Auto)
	if err != nil || len(opt.Streams) != 2 {
		t.Fatalf("option %+v, %v", opt, err)
	}
	// From here on only URLs handed out by a new player answer are served.
	var fresh atomic.Bool
	f.edit = func(ans map[string]any) {
		fresh.Store(true)
		for _, a := range ans["streamingData"].(map[string]any)["adaptiveFormats"].([]any) {
			m := a.(map[string]any)
			m["url"] = fmt.Sprint(m["url"], "&fresh=1")
		}
	}
	inner := f.srv.Config.Handler
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/videoplayback/") && r.URL.Query().Get("fresh") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		inner.ServeHTTP(w, r)
	})
	before := f.players.Load()
	res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.players.Load() - before; got != 1 || !fresh.Load() {
		t.Fatalf("%d player requests to renew two tracks, want 1", got)
	}
	if res.Refreshes != 2 {
		t.Fatalf("renewed %d stream URLs, want 2", res.Refreshes)
	}
}

// A renewal the source refuses ends the job: the other track must not ask
// again.
func TestRefusedRenewalIsNotRepeated(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Choose(lk.Options, planner.Auto)
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
	f.refuse403.Store(100)
	before := f.players.Load()
	_, err = e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir(), Key: NewKey()}, nil)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.SourceRefused || ae.Refusal != apperr.VerifyHuman {
		t.Fatalf("error %v", err)
	}
	if got := f.players.Load() - before; got != 1 {
		t.Fatalf("%d player requests, want 1", got)
	}
}

// Both tracks refused at once, the second waiting for the first's renewal:
// the refusal it gets is the second's answer too.
func TestRefusedRenewalServesBothTracks(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	f.status, f.reason = "LOGIN_REQUIRED", "Sign in to confirm you're not a bot"
	renew := e.renewer(lk.Media, nil)
	before := f.players.Load()
	for _, s := range lk.Media.Streams[:2] {
		if _, err := renew(context.Background(), s, s.URL); apperr.RefusalOf(err) != apperr.VerifyHuman {
			t.Fatalf("error %v", err)
		}
	}
	if got := f.players.Load() - before; got != 1 {
		t.Fatalf("%d player requests, want 1", got)
	}
}

// A renewal made on the network the device left is not handed out.
func TestRenewalEndsWithTheNetwork(t *testing.T) {
	f := newFake(t)
	e := newEngine(f)
	lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
	if err != nil {
		t.Fatal(err)
	}
	renew := e.renewer(lk.Media, nil)
	before := f.players.Load()
	renew(context.Background(), lk.Media.Streams[0], "old")
	renew(context.Background(), lk.Media.Streams[1], "old")
	if got := f.players.Load() - before; got != 1 {
		t.Fatalf("%d player requests, want 1", got)
	}
	e.NetworkChanged()
	renew(context.Background(), lk.Media.Streams[1], "old")
	if got := f.players.Load() - before; got != 2 {
		t.Fatalf("%d player requests, want 2", got)
	}
}
