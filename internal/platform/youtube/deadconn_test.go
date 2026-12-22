package youtube

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// blackhole forwards connections until cut, then swallows what the open
// ones send without closing them: a phone's connection after it slept, or
// after its router forgot it. Connections opened later work.
type blackhole struct {
	net.Listener
	mu    sync.Mutex
	gates []chan struct{}
}

func newBlackhole(t *testing.T, target string) *blackhole {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &blackhole{Listener: l}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", target)
			if err != nil {
				in.Close()
				continue
			}
			cut := make(chan struct{})
			b.mu.Lock()
			b.gates = append(b.gates, cut)
			b.mu.Unlock()
			pipe := func(dst, src net.Conn) {
				defer dst.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					select {
					case <-cut:
						io.Copy(io.Discard, src)
						return
					default:
					}
					if n > 0 {
						dst.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}
			go pipe(out, in)
			go pipe(in, out)
		}
	}()
	return b
}

func (b *blackhole) cut() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, g := range b.gates {
		close(g)
	}
	b.gates = nil
}

func (b *blackhole) opened() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.gates) }

// deadClient returns a client of New whose connections go through b to a
// YouTube that answers every video with an ordinary unavailability.
func deadClient(t *testing.T) (*Client, *blackhole) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "visitor_id") {
			io.WriteString(w, `{"responseContext":{"visitorData":"synthetic"}}`)
			return
		}
		io.WriteString(w, `{"playabilityStatus":{"status":"ERROR","reason":"gone"}}`)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	b := newBlackhole(t, srv.Listener.Addr().String())
	c := New()
	tr := c.HTTP.Transport.(*http.Transport)
	t.Cleanup(tr.CloseIdleConnections)
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	c.BaseURL = "https://" + b.Addr().String()
	return c, b
}

// lookup asks once and returns how long the ordinary answer took.
func lookup(t *testing.T, c *Client) time.Duration {
	t.Helper()
	at := time.Now()
	if _, err := c.Fetch(context.Background(), "aaaaaaaaaaa"); apperr.CodeOf(err) != apperr.Unavailable {
		t.Fatalf("after %v: %v", time.Since(at), err)
	}
	return time.Since(at)
}

// A connection that died while in use is found by a ping, and the retry
// opens another. Before, every retry went down the dead one: 70 seconds,
// then "offline".
func TestDeadConnectionIsReplaced(t *testing.T) {
	c, b := deadClient(t)
	h2 := c.HTTP.Transport.(*http.Transport).HTTP2
	if h2 == nil || h2.SendPingTimeout <= 0 || h2.SendPingTimeout+h2.PingTimeout >= c.HTTP.Timeout {
		t.Fatalf("HTTP/2 health check %+v must end before the request's timeout", h2)
	}
	h2.SendPingTimeout, h2.PingTimeout = 200*time.Millisecond, 200*time.Millisecond
	c.Backoff = []time.Duration{time.Millisecond}
	lookup(t, c)
	b.cut()
	if took := lookup(t, c); took > 5*time.Second {
		t.Fatalf("recovered in %v", took)
	}
}

// After the phone slept, the first check starts on a new connection rather
// than wait for the old one to be found dead.
func TestConnectionIsNotKeptThroughSleep(t *testing.T) {
	c, b := deadClient(t)
	now := time.Now()
	c.Now = func() time.Time { return now }
	c.Backoff = nil
	lookup(t, c)
	b.cut()
	now = now.Add(10 * time.Minute)
	if took := lookup(t, c); took > 3*time.Second {
		t.Fatalf("answered in %v", took)
	}
}

// Requests close together share a connection, as before.
func TestConnectionIsShared(t *testing.T) {
	c, b := deadClient(t)
	lookup(t, c)
	lookup(t, c)
	if n := b.opened(); n != 1 {
		t.Fatalf("%d connections, want 1", n)
	}
}
