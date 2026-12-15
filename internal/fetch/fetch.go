// Package fetch implements lookup.Fetcher: polite HTTP for docs.stackit.cloud (contract §6).
// Honest User-Agent, conditional GETs, retries with exponential backoff honouring Retry-After,
// redirects kept on the same host. It mirrors python/staxdocs/fetch.py; it prints nothing and
// reports retries through Options.Emit.
package fetch

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/kevin-burns/staxdocs/internal/lookup"
)

const (
	timeout       = 30 * time.Second
	defaultTries  = 3
	maxRedirects  = 5
	maxRetryAfter = 60 * time.Second
	accept        = "text/html,application/xml,text/plain"
)

// UserAgent is the honest User-Agent of contract §6 for the given build version.
func UserAgent(version string) string {
	return "staxdocs/" + version + " (+https://github.com/kevin-burns/staxdocs; unofficial)"
}

// Options configures a Client. The zero value is usable except that UserAgent should be set.
type Options struct {
	UserAgent  string
	Emit       lookup.Emit
	Attempts   int                 // total tries per request; default 3
	Sleep      func(time.Duration) // backoff wait; default time.Sleep
	HTTPClient *http.Client        // optional; its redirect policy is replaced
}

// Client is a lookup.Fetcher. It is safe for concurrent use.
type Client struct {
	ua       string
	emit     lookup.Emit
	attempts int
	sleep    func(time.Duration)
	http     *http.Client
}

var _ lookup.Fetcher = (*Client)(nil)

// New builds a Client, filling defaults for the zero fields of opts.
func New(opts Options) *Client {
	c := &Client{ua: opts.UserAgent, emit: opts.Emit, attempts: opts.Attempts, sleep: opts.Sleep}
	if c.emit == nil {
		c.emit = func(lookup.Event) {}
	}
	if c.attempts <= 0 {
		c.attempts = defaultTries
	}
	if c.sleep == nil {
		c.sleep = time.Sleep
	}
	hc := &http.Client{Timeout: timeout}
	if opts.HTTPClient != nil {
		clone := *opts.HTTPClient
		hc = &clone
	}
	// Redirects are followed by hand so that each hop gets its own retries and the same-host rule.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = hc
	return c
}

// Get fetches rawURL, sending validators as a conditional GET when non-nil. A non-nil error is
// always a *lookup.FetchError.
func (c *Client) Get(ctx context.Context, rawURL string, v *lookup.Validators) (lookup.Response, error) {
	cur := rawURL
	for range maxRedirects + 1 {
		status, header, body, err := c.withRetries(ctx, cur, v)
		if err != nil {
			return lookup.Response{}, err
		}
		switch status {
		case 301, 302, 303, 307, 308:
			next, err := sameHost(cur, header.Get("Location"))
			if err != nil {
				return lookup.Response{}, err
			}
			cur = next
		case 304:
			var val lookup.Validators
			if v != nil {
				val = *v
			}
			return lookup.Response{URL: cur, Status: 304, Validators: val}, nil
		case 200:
			return lookup.Response{
				URL: cur, Status: 200, Body: body,
				Validators: lookup.Validators{ETag: header.Get("ETag"), LastModified: header.Get("Last-Modified")},
			}, nil
		default:
			return lookup.Response{}, &lookup.FetchError{URL: cur, Reason: fmt.Sprintf("HTTP %d", status), Status: status}
		}
	}
	return lookup.Response{}, &lookup.FetchError{URL: cur, Reason: fmt.Sprintf("more than %d redirects", maxRedirects)}
}

// sameHost resolves location against from and refuses a different hostname (port ignored,
// as in the Python reference).
func sameHost(from, location string) (string, error) {
	base, err := url.Parse(from)
	if err != nil {
		return "", &lookup.FetchError{URL: from, Reason: err.Error()}
	}
	ref, err := url.Parse(location)
	if err != nil {
		return "", &lookup.FetchError{URL: from, Reason: "bad redirect location: " + err.Error()}
	}
	target := base.ResolveReference(ref)
	if target.Hostname() != base.Hostname() {
		return "", &lookup.FetchError{URL: from, Reason: "redirect off-site to " + target.String()}
	}
	return target.String(), nil
}

func retryable(status int) bool {
	switch status {
	case 429, 500, 502, 503, 504:
		return true
	}
	return false
}

// retryDelay is Retry-After in its seconds form, capped; the HTTP-date form is ignored as in
// the Python reference. ok is false when the header does not apply.
func retryDelay(h string) (time.Duration, bool) {
	if h == "" {
		return 0, false
	}
	for _, r := range h {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	secs, err := strconv.ParseUint(h, 10, 64)
	if err != nil || secs >= uint64(maxRetryAfter/time.Second) {
		return maxRetryAfter, true
	}
	return time.Duration(secs) * time.Second, true
}

func (c *Client) withRetries(ctx context.Context, rawURL string, v *lookup.Validators) (int, http.Header, []byte, error) {
	reason := ""
	for attempt := 1; attempt <= c.attempts; attempt++ {
		delay := time.Duration(1<<(attempt-1)) * time.Second
		status, header, body, err := c.once(ctx, rawURL, v)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return 0, nil, nil, &lookup.FetchError{URL: rawURL, Reason: ctx.Err().Error()}
			}
			reason = err.Error()
		case !retryable(status):
			return status, header, body, nil
		default:
			reason = fmt.Sprintf("HTTP %d", status)
			if d, ok := retryDelay(header.Get("Retry-After")); ok {
				delay = d
			}
		}
		if attempt < c.attempts {
			c.emit(lookup.Event{Type: "retry", URL: rawURL, Attempt: attempt, Message: reason})
			c.sleep(delay)
		}
	}
	return 0, nil, nil, &lookup.FetchError{URL: rawURL, Reason: fmt.Sprintf("%s after %d attempts", reason, c.attempts)}
}

// once makes a single request. Gzip is negotiated by hand: setting Accept-Encoding ourselves
// turns off the transport's own decoding, so the Content-Encoding header stays visible.
func (c *Client) once(ctx context.Context, rawURL string, v *lookup.Validators) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Accept", accept)
	if v != nil && v.ETag != "" {
		req.Header.Set("If-None-Match", v.ETag)
	}
	if v != nil && v.LastModified != "" {
		req.Header.Set("If-Modified-Since", v.LastModified)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var r io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" && resp.StatusCode == http.StatusOK {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return 0, nil, nil, err
		}
		defer func() { _ = zr.Close() }()
		r = zr
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}
