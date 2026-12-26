package webpage_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/platform/webpage"
	"keepin.my.id/desktop/internal/platform/webpage/webpagetest"
)

func only(domains ...string) *http.Client {
	return webpage.Client(func(u *url.URL) error {
		if webpage.OnHost(u, domains...) {
			return nil
		}
		return apperr.New(apperr.Unsupported, "led away")
	})
}

func TestOnHost(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://pinimg.com/a":              true,
		"https://v1.PINIMG.com/a":           true,
		"http://v1.pinimg.com/a":            false,
		"https://v1.pinimg.com:8443/a":      false,
		"https://u@v1.pinimg.com/a":         false,
		"https://evilpinimg.com/a":          false,
		"https://pinimg.com.evil.example/a": false,
		"https://127.0.0.1/a":               false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if webpage.OnHost(u, "pinimg.com") != want {
			t.Errorf("%s: want %v", raw, want)
		}
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		raws []string
		want string
	}{
		{[]string{"", "::", "https://evil.example/a", "http://a.pinimg.com/x.mp4?k=1"}, "https://a.pinimg.com/x.mp4?k=1"},
		{[]string{"http://a.pinimg.com:8080/x"}, ""},
		{[]string{"ftp://a.pinimg.com/x"}, ""},
		{nil, ""},
	} {
		if got := webpage.Allowed(c.raws, "pinimg.com"); got != c.want {
			t.Errorf("%v: %q, want %q", c.raws, got, c.want)
		}
	}
}

func TestTitle(t *testing.T) {
	if got := webpage.Title("  Satu\n\tdua &amp; tiga ", "x"); got != "Satu dua & tiga" {
		t.Errorf("%q", got)
	}
	if got := webpage.Title(" \n ", "Pinterest 1"); got != "Pinterest 1" {
		t.Errorf("%q", got)
	}
	long := []rune(webpage.Title(strings.Repeat("長", 500), "x"))
	if len(long) != 120 || long[119] != '…' {
		t.Errorf("%d runes", len(long))
	}
}

func TestGet(t *testing.T) {
	ctx := context.Background()
	hc := only("pinterest.com")
	s := webpagetest.Serve(t, hc, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to":
			http.Redirect(w, r, "https://pinterest.com/page", http.StatusFound)
		case "/away":
			http.Redirect(w, r, "https://evil.example/page", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/page":
			w.Write([]byte(r.Header.Get("User-Agent")))
		case "/401":
			w.WriteHeader(401)
		case "/403":
			w.WriteHeader(403)
		case "/412":
			w.WriteHeader(412)
		case "/429":
			w.WriteHeader(429)
		case "/502":
			w.WriteHeader(502)
		default:
			http.NotFound(w, r)
		}
	})
	body, end, err := webpage.Get(ctx, hc, "Pinterest", "https://www.pinterest.com/to", map[string]string{"User-Agent": "me"})
	if err != nil || string(body) != "me" || end.Host != "pinterest.com" || end.Path != "/page" {
		t.Fatalf("%q %v %v", body, end, err)
	}
	for path, want := range map[string]struct {
		code    apperr.Code
		refusal apperr.Refusal
	}{
		"/401":  {code: apperr.SourceRefused, refusal: apperr.Unauthorized},
		"/403":  {code: apperr.SourceRefused, refusal: apperr.Forbidden},
		"/412":  {code: apperr.SourceRefused, refusal: apperr.Forbidden},
		"/429":  {code: apperr.RateLimited},
		"/502":  {code: apperr.ServiceDown},
		"/404":  {code: apperr.Unavailable},
		"/away": {code: apperr.Unsupported},
		"/loop": {code: apperr.Unavailable},
	} {
		_, _, err := webpage.Get(ctx, hc, "Pinterest", "https://www.pinterest.com"+path, nil)
		if apperr.CodeOf(err) != want.code || apperr.RefusalOf(err) != want.refusal {
			t.Errorf("%s: %v (refusal %d)", path, err, apperr.RefusalOf(err))
		}
	}
	if s.Hosts()["evil.example"] {
		t.Error("the redirect to a foreign host was followed")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := webpage.Get(canceled, hc, "Pinterest", "https://www.pinterest.com/page", nil); err != context.Canceled {
		t.Errorf("canceled: %v", err)
	}
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	const pin = "https://www.pinterest.com/pin/123/"
	for _, c := range []struct {
		name string
		// to is what each path of pin.it leads to.
		to   map[string]string
		code apperr.Code
		want string
	}{
		{name: "one step", to: map[string]string{"/ab": "https://id.pinterest.com/pin/123/sent/?x=1"}, want: pin},
		{name: "plain http on the way", to: map[string]string{"/ab": "http://api.pinterest.com/go", "/go": "https://www.pinterest.com/pin/123/"}, want: pin},
		{name: "in the redir parameter", to: map[string]string{"/ab": "https://www.pinterest.com/universal?redir=" + url.QueryEscape(pin)}, want: pin},
		{name: "away", to: map[string]string{"/ab": "https://evil.example/pin/123/"}, code: apperr.Unsupported},
		{name: "another platform in redir", to: map[string]string{"/ab": "https://evil.example/?redir=https%3A%2F%2Fx.com%2Fa%2Fstatus%2F1"}, code: apperr.Unsupported},
		{name: "a page instead", to: nil, code: apperr.Unsupported},
		{name: "for ever", to: map[string]string{"/ab": "https://pin.it/ab"}, code: apperr.Unsupported},
	} {
		t.Run(c.name, func(t *testing.T) {
			hc := only("pin.it", "pinterest.com")
			s := webpagetest.Serve(t, hc, func(w http.ResponseWriter, r *http.Request) {
				if to := c.to[r.URL.Path]; to != "" {
					http.Redirect(w, r, to, http.StatusFound)
				}
			})
			l, err := link.Parse("https://pin.it/ab")
			if err != nil {
				t.Fatal(err)
			}
			got, err := webpage.Resolve(ctx, hc, l, nil)
			if apperr.CodeOf(err) != c.code || err == nil && (got.URL != c.want || got.ID != "123") {
				t.Errorf("%+v %v", got, err)
			}
			if s.Hosts()["evil.example"] || s.Hosts()["x.com"] {
				t.Error("a foreign host was asked")
			}
		})
	}
	for status, want := range map[int]apperr.Code{403: apperr.SourceRefused, 429: apperr.RateLimited, 500: apperr.ServiceDown, 404: apperr.Unavailable} {
		hc := only("pin.it")
		webpagetest.Serve(t, hc, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		l, _ := link.Parse("https://pin.it/ab")
		if _, err := webpage.Resolve(ctx, hc, l, nil); apperr.CodeOf(err) != want {
			t.Errorf("%d: %v", status, err)
		}
	}
}
