// Package webpage asks a platform's public page once, signed out and
// without cookies, for the readers that find a video in it. A page that
// refuses, or leads to a server its reader does not know, ends the lookup
// (PRD 6.1).
package webpage

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
)

// maxPage bounds a page or an answer; the largest seen is about 1 MB.
const maxPage = 12 << 20

// The browsers a page is asked as. Some sites give their phone page only
// to a phone.
const (
	Desktop = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	Phone   = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36"
	IPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
)

// Client returns an HTTP client that keeps no cookies and follows a
// redirect only to an address check accepts.
func Client(check func(*url.URL) error) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 6 {
			return apperr.New(apperr.Unavailable, "too many redirects")
		}
		return check(req.URL)
	}}
}

// OnHost reports an HTTPS address of one of domains or their subdomains,
// on the usual port.
func OnHost(u *url.URL, domains ...string) bool {
	if u.Scheme != "https" || u.Port() != "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// Resolve follows a short link, one redirect at a time and never past the
// servers hc accepts, until it names one media of l's platform. A redirect
// can carry the page's address in its redir parameter, as Shopee's does.
func Resolve(ctx context.Context, hc *http.Client, l link.Link, header map[string]string) (link.Link, error) {
	name := l.Platform.Name()
	step := *hc
	step.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	at := l.URL
	for range 6 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
		if err != nil {
			return l, apperr.New(apperr.InvalidLink, "the short link's address")
		}
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := step.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return l, ctx.Err()
			}
			return l, apperr.New(apperr.Offline, "%s did not answer", name)
		}
		res.Body.Close()
		if res.StatusCode < 300 || res.StatusCode > 399 {
			if err := status(name, res.StatusCode); err != nil {
				return l, err
			}
			// A page, not a redirect: it can be the site's own of an error.
			switch path := res.Request.URL.Path; {
			case strings.HasPrefix(path, "/404"):
				return l, apperr.New(apperr.Unavailable, "%s does not show the post", name)
			case strings.HasPrefix(path, "/login"):
				return l, apperr.New(apperr.Restricted, "%s asks to sign in", name)
			}
			break
		}
		next, err := res.Location()
		if err != nil {
			return l, apperr.New(apperr.Unavailable, "%s's short link leads nowhere", name)
		}
		for _, address := range []string{next.String(), next.Query().Get("redir")} {
			if to, err := link.Parse(address); err == nil && to.Platform == l.Platform && to.ID != "" {
				return to, nil
			}
		}
		// Short links still name plain HTTP now and then.
		if next.Scheme == "http" && next.Port() == "" {
			next.Scheme = "https"
		}
		if err := hc.CheckRedirect(&http.Request{URL: next}, nil); err != nil {
			return l, err
		}
		at = next.String()
	}
	return l, apperr.New(apperr.Unsupported, "the short link names no video")
}

// Allowed returns the first address of raws on one of domains, or "". Plain
// HTTP becomes HTTPS.
func Allowed(raws []string, domains ...string) string {
	for _, raw := range raws {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if u.Scheme == "http" && u.Port() == "" {
			u.Scheme = "https"
		}
		if OnHost(u, domains...) {
			return u.String()
		}
	}
	return ""
}

// Get returns the body at address and where its redirects ended. name is
// the site's, for the error's detail.
func Get(ctx context.Context, hc *http.Client, name, address string, header map[string]string) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.InvalidLink, err, "the page's address")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := hc.Do(req)
	if err != nil {
		var ae *apperr.Error
		switch {
		case ctx.Err() != nil:
			return nil, nil, ctx.Err()
		case errors.As(err, &ae):
			return nil, nil, ae
		}
		// The error's own text would name the address.
		return nil, nil, apperr.New(apperr.Offline, "%s did not answer", name)
	}
	defer res.Body.Close()
	if err := status(name, res.StatusCode); err != nil {
		return nil, nil, err
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, apperr.New(apperr.Offline, "%s's answer ended early", name)
	}
	return body, res.Request.URL, nil
}

func status(name string, code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusUnauthorized:
		return &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Unauthorized, Detail: name + " answered 401"}
	case code == http.StatusForbidden, code == http.StatusPreconditionFailed: // 412 is Bilibili's
		return &apperr.Error{Code: apperr.SourceRefused, Refusal: apperr.Forbidden, Detail: name + " refused"}
	case code == http.StatusTooManyRequests:
		return apperr.New(apperr.RateLimited, "%s answered 429", name)
	case code >= 500:
		return apperr.New(apperr.ServiceDown, "%s answered %d", name, code)
	}
	return apperr.New(apperr.Unavailable, "%s answered %d", name, code)
}

// Title is a caption on one line, at most 120 characters, or instead where
// there is none.
func Title(caption, instead string) string {
	t := strings.Join(strings.Fields(html.UnescapeString(caption)), " ")
	if t == "" {
		return instead
	}
	if r := []rune(t); len(r) > 120 {
		t = strings.TrimSpace(string(r[:119])) + "…"
	}
	return t
}
