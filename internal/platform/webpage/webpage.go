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
)

// maxPage bounds a page or an answer; the largest seen is about 1 MB.
const maxPage = 12 << 20

// The browsers a page is asked as. Some sites give their phone page only
// to a phone.
const (
	Desktop = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	Phone   = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36"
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
