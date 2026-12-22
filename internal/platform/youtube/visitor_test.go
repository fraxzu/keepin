package youtube

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"keepin.my.id/desktop/internal/apperr"
)

type visitorTransport func(*http.Request) (*http.Response, error)

func (f visitorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConcurrentVisitors(t *testing.T) {
	for _, mode := range []string{"success", "refusal", "cancel owner", "cancel waiter"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sent atomic.Int32
				release := make(chan struct{})
				c := New()
				c.HTTP.Transport = visitorTransport(func(r *http.Request) (*http.Response, error) {
					sent.Add(1)
					select {
					case <-r.Context().Done():
						return nil, r.Context().Err()
					case <-release:
					}
					status := 200
					if mode == "refusal" {
						status = 403
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"responseContext":{"visitorData":"fixture"}}`))}, nil
				})
				start := func() (context.CancelFunc, <-chan error) {
					ctx, cancel := context.WithCancel(context.Background())
					done := make(chan error, 1)
					go func() {
						id, err := c.visitorID(ctx)
						if err == nil && id != "fixture" {
							err = errors.New("missing visitor")
						}
						done <- err
					}()
					synctest.Wait()
					return cancel, done
				}
				cancelOwner, owner := start()
				defer cancelOwner()
				cancelWaiter, waiter := start()
				defer cancelWaiter()
				if sent.Load() != 1 {
					t.Fatal("concurrent session requests")
				}
				want := int32(1)
				switch mode {
				case "cancel owner":
					cancelOwner()
					want = 2
				case "cancel waiter":
					cancelWaiter()
				}
				synctest.Wait()
				close(release)
				first, second := <-owner, <-waiter
				if sent.Load() != want {
					t.Fatalf("requests %d, want %d", sent.Load(), want)
				}
				if mode == "refusal" {
					if !apperr.Is(first, apperr.SourceRefused) || !apperr.Is(second, apperr.SourceRefused) {
						t.Fatalf("refusal lost: %v %v", first, second)
					}
					return
				}
				if (mode == "cancel owner" && first != context.Canceled) || (mode != "cancel owner" && first != nil) ||
					(mode == "cancel waiter" && second != context.Canceled) || (mode != "cancel waiter" && second != nil) {
					t.Fatalf("unexpected session results: %v %v", first, second)
				}
			})
		})
	}
}
