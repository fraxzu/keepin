package youtube

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
)

type diagnosticKey struct{}

// Diagnostics observes one lookup. Only fixed labels and counts survive the
// callbacks. No address, visitor ID, URL, header, or free-form error is kept.
type Diagnostics struct {
	mu       sync.Mutex // transport hooks may run concurrently or after Do returns
	session  string
	status   string
	requests []*requestInfo
}

type requestInfo struct {
	stage    string
	dns      string
	route    string
	reused   bool
	response string
}

// WithDiagnostics attaches a fresh observer without changing the transport,
// issuing probe requests or sharing results with other lookups on this client.
func WithDiagnostics(ctx context.Context) (context.Context, *Diagnostics) {
	d := &Diagnostics{}
	return context.WithValue(ctx, diagnosticKey{}, d), d
}

func diagnostics(ctx context.Context) *Diagnostics {
	d, _ := ctx.Value(diagnosticKey{}).(*Diagnostics)
	return d
}

func (d *Diagnostics) visitor(reused bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.session = "baru"
	if reused {
		d.session = "dipakai lagi"
	}
}

func (d *Diagnostics) player(status string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch status {
	case "OK", "LOGIN_REQUIRED", "AGE_CHECK_REQUIRED", "AGE_VERIFICATION_REQUIRED",
		"CONTENT_CHECK_REQUIRED", "UNPLAYABLE", "ERROR":
		d.status = status
	default:
		d.status = "tidak dikenal"
	}
}

func (d *Diagnostics) observe(req *http.Request, endpoint string) (*http.Request, *requestInfo) {
	if d == nil {
		return req, nil
	}
	r := &requestInfo{stage: "Player", dns: "—", response: "tanpa respons"}
	if endpoint == "visitor_id" {
		r.stage = "Sesi"
	}
	d.mu.Lock()
	d.requests = append(d.requests, r)
	d.mu.Unlock()
	trace := &httptrace.ClientTrace{
		DNSDone: func(info httptrace.DNSDoneInfo) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if info.Err != nil {
				r.dns = "gagal"
				return
			}
			v4, v6 := 0, 0
			for _, addr := range info.Addrs {
				if addr.IP.To4() != nil {
					v4++
				} else if addr.IP.To16() != nil {
					v6++
				}
			}
			r.dns = fmt.Sprintf("%d IPv4, %d IPv6", v4, v6)
		},
		GotConn: func(info httptrace.GotConnInfo) {
			d.mu.Lock()
			defer d.mu.Unlock()
			r.reused = info.Reused
			if addr, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok {
				r.route = "IPv6"
				if addr.IP.To4() != nil {
					r.route = "IPv4"
				}
			}
		},
	}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace)), r
}

func (d *Diagnostics) received(r *requestInfo, res *http.Response) {
	if d == nil || res == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	r.response = fmt.Sprintf("HTTP/%d.%d %d", res.ProtoMajor, res.ProtoMinor, res.StatusCode)
	if res.TLS != nil {
		r.response += " · " + tls.VersionName(res.TLS.Version)
	}
}

// String returns the same local report for the phone and desktop CLI.
func (d *Diagnostics) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.requests) == 0 {
		return ""
	}
	var lines []string
	if d.session != "" {
		lines = append(lines, "Sesi pengunjung "+d.session)
	}
	for _, r := range d.requests {
		line := r.stage + " · " + r.response
		if r.route != "" {
			line += " · " + r.route
		}
		lines = append(lines, line)
		if r.reused {
			lines = append(lines, "Koneksi dipakai lagi")
		} else {
			lines = append(lines, "DNS "+r.dns)
		}
	}
	if d.status != "" {
		lines = append(lines, "YouTube · "+d.status)
	}
	return strings.Join(lines, "\n")
}
