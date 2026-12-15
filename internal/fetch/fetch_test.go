package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/internal/lookup"
)

const ua = "staxdocs/test (+https://github.com/kevin-burns/staxdocs; unofficial)"

type recorder struct {
	sleeps []time.Duration
	events []lookup.Event
}

func (r *recorder) client(attempts int) *Client {
	return New(Options{
		UserAgent: ua,
		Attempts:  attempts,
		Sleep: func(_ context.Context, d time.Duration) error {
			r.sleeps = append(r.sleeps, d)
			return nil
		},
		Emit: func(e lookup.Event) { r.events = append(r.events, e) },
	})
}

func fetchErr(t *testing.T, err error) *lookup.FetchError {
	t.Helper()
	var fe *lookup.FetchError
	if !errors.As(err, &fe) {
		t.Fatalf("error %v (%T) is not a *lookup.FetchError", err, err)
	}
	return fe
}

func TestUserAgent(t *testing.T) {
	want := "staxdocs/1.2.3 (+https://github.com/kevin-burns/staxdocs; unofficial)"
	if got := UserAgent("1.2.3"); got != want {
		t.Fatalf("UserAgent = %q, want %q", got, want)
	}
}

func TestGet200SendsHeadersAndReturnsValidators(t *testing.T) {
	var gotUA, gotAE, gotAccept, gotINM, gotIMS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotAE, gotAccept = r.Header.Get("User-Agent"), r.Header.Get("Accept-Encoding"), r.Header.Get("Accept")
		gotINM, gotIMS = r.Header.Get("If-None-Match"), r.Header.Get("If-Modified-Since")
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	var rec recorder
	resp, err := rec.client(0).Get(context.Background(), srv.URL+"/p?x=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || string(resp.Body) != "hello" || resp.URL != srv.URL+"/p?x=1" {
		t.Fatalf("response = %+v", resp)
	}
	if resp.Validators.ETag != `"abc"` || resp.Validators.LastModified != "Mon, 01 Jan 2024 00:00:00 GMT" {
		t.Fatalf("validators = %+v", resp.Validators)
	}
	if gotUA != ua {
		t.Errorf("User-Agent = %q, want %q", gotUA, ua)
	}
	if gotAE != "gzip" || gotAccept != accept {
		t.Errorf("Accept-Encoding=%q Accept=%q", gotAE, gotAccept)
	}
	if gotINM != "" || gotIMS != "" {
		t.Errorf("conditional headers sent without validators: %q %q", gotINM, gotIMS)
	}
}

func TestGetGzip(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte("zipped body"))
	_ = zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	var rec recorder
	resp, err := rec.client(1).Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "zipped body" {
		t.Fatalf("body = %q", resp.Body)
	}
}

func TestGetConditional304(t *testing.T) {
	var gotINM, gotIMS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotINM, gotIMS = r.Header.Get("If-None-Match"), r.Header.Get("If-Modified-Since")
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	v := &lookup.Validators{ETag: `"abc"`, LastModified: "Mon, 01 Jan 2024 00:00:00 GMT"}
	var rec recorder
	resp, err := rec.client(3).Get(context.Background(), srv.URL, v)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 304 || len(resp.Body) != 0 {
		t.Fatalf("response = %+v", resp)
	}
	if resp.Validators != *v {
		t.Errorf("validators = %+v, want the ones sent %+v", resp.Validators, *v)
	}
	if gotINM != v.ETag || gotIMS != v.LastModified {
		t.Errorf("sent If-None-Match=%q If-Modified-Since=%q", gotINM, gotIMS)
	}
}

func TestGetHTTPErrors(t *testing.T) {
	tests := []struct {
		status  int
		missing bool
	}{
		{403, true}, {404, true}, {410, true}, {400, false}, {401, false}, {501, false},
	}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()

			var rec recorder
			_, err := rec.client(3).Get(context.Background(), srv.URL+"/gone", nil)
			fe := fetchErr(t, err)
			if fe.Status != tc.status || fe.Missing() != tc.missing {
				t.Errorf("status=%d missing=%v, want %d %v", fe.Status, fe.Missing(), tc.status, tc.missing)
			}
			if hits.Load() != 1 || len(rec.sleeps) != 0 || len(rec.events) != 0 {
				t.Errorf("hits=%d sleeps=%v events=%v: a non-retryable status must not retry", hits.Load(), rec.sleeps, rec.events)
			}
		})
	}
}

func TestRetryAfterThenOK(t *testing.T) {
	tests := []struct {
		name       string
		retryAfter string
		want       time.Duration
	}{
		{"seconds", "7", 7 * time.Second},
		{"capped", "600", 60 * time.Second},
		{"huge", "99999999999999999999999", 60 * time.Second},
		{"date form ignored", "Wed, 21 Oct 2026 07:28:00 GMT", time.Second},
		{"absent", "", time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if hits.Add(1) == 1 {
					if tc.retryAfter != "" {
						w.Header().Set("Retry-After", tc.retryAfter)
					}
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				_, _ = w.Write([]byte("ok"))
			}))
			defer srv.Close()

			var rec recorder
			resp, err := rec.client(3).Get(context.Background(), srv.URL+"/p", nil)
			if err != nil {
				t.Fatal(err)
			}
			if string(resp.Body) != "ok" || hits.Load() != 2 {
				t.Fatalf("body=%q hits=%d", resp.Body, hits.Load())
			}
			if len(rec.sleeps) != 1 || rec.sleeps[0] != tc.want {
				t.Errorf("sleeps = %v, want [%v]", rec.sleeps, tc.want)
			}
			wantEv := lookup.Event{Type: "retry", URL: srv.URL + "/p", Attempt: 1, Message: "HTTP 429"}
			if len(rec.events) != 1 || rec.events[0] != wantEv {
				t.Errorf("events = %+v, want [%+v]", rec.events, wantEv)
			}
		})
	}
}

func TestServerErrorExhausted(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	var rec recorder
	_, err := rec.client(3).Get(context.Background(), srv.URL+"/p", nil)
	fe := fetchErr(t, err)
	if fe.Reason != "HTTP 503 after 3 attempts" || fe.Status != 0 || fe.Missing() {
		t.Errorf("error = %+v", fe)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3", hits.Load())
	}
	// Exponential backoff 1s, 2s; no sleep after the last attempt; one event per retry.
	if len(rec.sleeps) != 2 || rec.sleeps[0] != time.Second || rec.sleeps[1] != 2*time.Second {
		t.Errorf("sleeps = %v", rec.sleeps)
	}
	if len(rec.events) != 2 || rec.events[0].Attempt != 1 || rec.events[1].Attempt != 2 {
		t.Errorf("events = %+v", rec.events)
	}
}

func TestConnectionErrorRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	target := srv.URL
	srv.Close() // nothing listens any more

	var rec recorder
	_, err := rec.client(2).Get(context.Background(), target+"/p", nil)
	fe := fetchErr(t, err)
	if !strings.HasSuffix(fe.Reason, " after 2 attempts") || fe.Status != 0 {
		t.Errorf("error = %+v", fe)
	}
	if len(rec.sleeps) != 1 || len(rec.events) != 1 || rec.events[0].Type != "retry" {
		t.Errorf("sleeps=%v events=%+v", rec.sleeps, rec.events)
	}
}

func TestRedirects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("elsewhere"))
	}))
	defer other.Close()
	var loops atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
		case "/new":
			_, _ = w.Write([]byte("new"))
		case "/off":
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		case "/loop":
			loops.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	}))
	defer srv.Close()

	var rec recorder
	c := rec.client(3)

	resp, err := c.Get(context.Background(), srv.URL+"/old", nil)
	if err != nil || string(resp.Body) != "new" || resp.URL != srv.URL+"/new" {
		t.Fatalf("same-host redirect: resp=%+v err=%v", resp, err)
	}

	// Start from "localhost"; the server redirects to 127.0.0.1, a different hostname.
	_, err = c.Get(context.Background(), strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)+"/off", nil)
	fe := fetchErr(t, err)
	if !strings.HasPrefix(fe.Reason, "redirect off-site to ") || fe.Status != 0 {
		t.Errorf("off-site error = %+v", fe)
	}

	_, err = c.Get(context.Background(), srv.URL+"/loop", nil)
	fe = fetchErr(t, err)
	if fe.Reason != "more than 5 redirects" || loops.Load() != 6 {
		t.Errorf("loop: reason=%q hits=%d", fe.Reason, loops.Load())
	}
}

func TestContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var rec recorder
	_, err := rec.client(3).Get(ctx, srv.URL, nil)
	fe := fetchErr(t, err)
	if fe.Reason != context.Canceled.Error() || len(rec.sleeps) != 0 {
		t.Errorf("error = %+v sleeps=%v", fe, rec.sleeps)
	}
}

func TestNilEmitAndDefaults(t *testing.T) {
	c := New(Options{UserAgent: ua})
	if c.attempts != 3 || c.sleep == nil || c.emit == nil || c.http.Timeout != 30*time.Second {
		t.Fatalf("defaults not applied: %+v", c)
	}
	c.emit(lookup.Event{}) // must not panic
}

func TestCustomHTTPClientKeepsRedirectPolicyOff(t *testing.T) {
	custom := &http.Client{Timeout: time.Minute}
	c := New(Options{UserAgent: ua, HTTPClient: custom})
	if c.http == custom || c.http.Timeout != time.Minute || custom.CheckRedirect != nil {
		t.Fatalf("custom client mutated or ignored: same=%v timeout=%v", c.http == custom, c.http.Timeout)
	}
}

func TestRedirectLocationKeptAsWritten(t *testing.T) {
	const raw = "/de/schlüssel rotieren/%2e/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("Location", raw)
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	var rec recorder
	resp, err := rec.client(1).Get(context.Background(), srv.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	// net/url would have rewritten this to /de/schl%C3%BCssel%20rotieren/%2e/ (contract §2.4).
	if want := srv.URL + raw; resp.URL != want {
		t.Errorf("page URL = %q, want %q", resp.URL, want)
	}
}

func TestCancelDuringBackoffReturnsPromptly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	retried := make(chan struct{})
	var once sync.Once
	c := New(Options{UserAgent: ua, Attempts: 3, Emit: func(e lookup.Event) {
		if e.Type == "retry" {
			once.Do(func() { close(retried) }) // the client is about to sleep 60 s
		}
	}})

	done := make(chan error, 1)
	go func() {
		_, err := c.Get(ctx, srv.URL, nil)
		done <- err
	}()
	<-retried
	cancel()
	select {
	case err := <-done:
		fe := fetchErr(t, err)
		if fe.Reason != context.Canceled.Error() {
			t.Errorf("reason = %q, want %q", fe.Reason, context.Canceled.Error())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Get still sleeping 5 s after cancel")
	}
}

func TestDefaultTransportKeepsAsManyIdleConnectionsAsWorkers(t *testing.T) {
	tr, ok := New(Options{UserAgent: ua}).http.Transport.(*http.Transport)
	if !ok || tr.MaxIdleConnsPerHost != lookup.DefaultWorkers {
		t.Errorf("default transport = %T %+v, want MaxIdleConnsPerHost %d", tr, tr, lookup.DefaultWorkers)
	}
	tr, ok = New(Options{UserAgent: ua, Workers: 9}).http.Transport.(*http.Transport)
	if !ok || tr.MaxIdleConnsPerHost != 9 {
		t.Errorf("Workers 9: MaxIdleConnsPerHost = %d", tr.MaxIdleConnsPerHost)
	}
	if shared, _ := http.DefaultTransport.(*http.Transport); shared != nil && shared.MaxIdleConnsPerHost != 0 {
		t.Error("http.DefaultTransport was modified instead of cloned")
	}
}
