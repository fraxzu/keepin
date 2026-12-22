package youtube

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

func TestDiagnosticsRefusal(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Set-Cookie", "s=secret-cookie")
		if strings.HasSuffix(r.URL.Path, "/visitor_id") {
			fmt.Fprint(w, `{"responseContext":{"visitorData":"secret-visitor"}}`)
			return
		}
		fmt.Fprint(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"not a bot secret-reason"}}`)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	c := New()
	c.BaseURL, c.HTTP = srv.URL, srv.Client()
	ctx, d := WithDiagnostics(context.Background())
	_, err := c.Fetch(ctx, id)
	if apperr.RefusalOf(err) != apperr.VerifyHuman || calls.Load() != 2 {
		t.Fatalf("refusal %v, requests %d", err, calls.Load())
	}
	got := d.String()
	for _, want := range []string{"pengunjung baru", "Sesi · HTTP/2.0 200", "Player · HTTP/2.0 200", "TLS 1.", "IPv4", "LOGIN_REQUIRED"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, private := range []string{"secret", id, "127.0.0.1", "https:", "visitor_id", "not a bot"} {
		if strings.Contains(got, private) {
			t.Errorf("report contains %q", private)
		}
	}
}

func TestDiagnosticsSessionAndUnknownStatus(t *testing.T) {
	c, calls, _ := server(t, answer("OK", "", "first"), answer("SECRET_NEW_STATUS", "private", "second"))
	ctx, first := WithDiagnostics(context.Background())
	if _, err := c.Fetch(ctx, id); err != nil {
		t.Fatal(err)
	}
	ctx, next := WithDiagnostics(context.Background())
	if _, err := c.Fetch(ctx, id); err == nil {
		t.Fatal("unknown status accepted")
	}
	if calls.Load() != 2 || !strings.Contains(first.String(), "YouTube · OK") ||
		!strings.Contains(next.String(), "Sesi pengunjung dipakai lagi") ||
		strings.Contains(next.String(), "Sesi · HTTP") || strings.Contains(next.String(), "SECRET") {
		t.Fatalf("first %q, next %q", first, next)
	}
}

func TestDiagnosticsDNSAndNoResponse(t *testing.T) {
	_, d := WithDiagnostics(context.Background())
	req, _ := http.NewRequest(http.MethodPost, "https://example.invalid", nil)
	req, _ = d.observe(req, "player")
	trace := httptrace.ContextClientTrace(req.Context())
	trace.DNSDone(httptrace.DNSDoneInfo{Addrs: []net.IPAddr{
		{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("2001:db8::1")},
	}})
	if got := d.String(); got != "Player · tanpa respons\nDNS 1 IPv4, 1 IPv6" {
		t.Fatal(got)
	}
}
