package lookup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/catalogue"
	"github.com/kevin-burns/staxdocs/internal/index"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

const base = "https://docs.stackit.cloud"

// request is one Get the site fetcher saw.
type request struct {
	url string
	v   *Validators
}

// siteFetcher serves testdata/site with real conditional-GET semantics, as the Python
// tests' SiteFetcher: ETag = first 16 hex digits of the body's sha256, a matching
// If-None-Match gets 304, a missing fixture file is a 404. fail maps URLs to a status that
// fails them after "retries". It records every request and the peak concurrency.
type siteFetcher struct {
	mu       sync.Mutex
	requests []request
	fail     map[string]int
	override map[string][]byte // URL -> body, instead of the fixture file
	alias    map[string]string // URL -> the URL it redirects to: that fixture is served, as that URL
	delay    time.Duration
	inFlight int
	peak     int
}

func (f *siteFetcher) Get(ctx context.Context, url string, v *Validators) (Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, request{url, v})
	f.inFlight++
	f.peak = max(f.peak, f.inFlight)
	status := f.fail[url]
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return Response{}, &FetchError{URL: url, Reason: ctx.Err().Error()}
		}
	}
	if status != 0 {
		return Response{}, &FetchError{URL: url, Reason: "HTTP 500 after 3 attempts", Status: status}
	}
	if final, ok := f.alias[url]; ok {
		url = final
	}
	body, ok := f.override[url]
	var err error
	if !ok {
		body, err = testsite.Fetch(url)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return Response{}, &FetchError{URL: url, Reason: "HTTP 404", Status: 404}
	}
	if err != nil {
		return Response{}, &FetchError{URL: url, Reason: err.Error()}
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:])[:16] + `"`
	if v != nil && v.ETag == etag {
		return Response{URL: url, Status: 304, Validators: *v}, nil
	}
	return Response{URL: url, Status: 200, Body: body, Validators: Validators{ETag: etag}}, nil
}

func (f *siteFetcher) urls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.requests))
	for _, r := range f.requests {
		out = append(out, r.url)
	}
	return out
}

func (f *siteFetcher) last() request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

// memStore is an in-memory Store.
type memStore struct {
	mu        sync.Mutex
	pages     map[string]Stored
	cat       *contract.Catalogue
	retrieved string
	crawl     *Crawl
	indexes   map[string]*index.Index
	putErr    error // returned by Put when set
}

func newMemStore() *memStore {
	return &memStore{pages: map[string]Stored{}, indexes: map[string]*index.Index{}}
}

// unsafe is the store's refusal, as internal/store: a "." or ".." segment.
func unsafe(path string) error {
	for _, seg := range strings.Split(path, "/") {
		if seg == "." || seg == ".." {
			return fmt.Errorf("%w %q", ErrUnsafePath, path)
		}
	}
	return nil
}

func (s *memStore) Get(path string) (*Stored, error) {
	if err := unsafe(path); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pages[path]; ok {
		return &p, nil
	}
	return nil, nil
}

func (s *memStore) Put(path string, p Stored) error {
	if err := unsafe(path); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.putErr != nil {
		return s.putErr
	}
	s.pages[path] = p
	return nil
}

func (s *memStore) All(lang string) ([]Stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var paths []string
	for p := range s.pages {
		if catalogue.LangOf(p) == lang {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	out := make([]Stored, 0, len(paths))
	for _, p := range paths {
		out = append(out, s.pages[p])
	}
	return out, nil
}

func (s *memStore) Catalogue() (*contract.Catalogue, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cat, s.retrieved, nil
}

func (s *memStore) PutCatalogue(cat contract.Catalogue, retrieved string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cat, s.retrieved = &cat, retrieved
	return nil
}

func (s *memStore) Crawl() (*Crawl, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.crawl == nil {
		return nil, nil
	}
	c := *s.crawl
	c.Langs = slices.Clone(c.Langs)
	return &c, nil
}

func (s *memStore) PutCrawl(c Crawl) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.crawl = &c
	return nil
}

func (s *memStore) Index(lang string) (*index.Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.indexes[lang], nil
}

func (s *memStore) PutIndex(ix *index.Index) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.indexes[ix.Lang] = ix
	return nil
}

func (s *memStore) DropIndex(lang string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.indexes, lang)
	return nil
}

// clock is the Python tests' Clock: 2026-12-15T09:00:00Z unless advanced.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// events collects emitted events, safe for concurrent use.
type events struct {
	mu   sync.Mutex
	list []Event
}

func (e *events) emit(ev Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = append(e.list, ev)
}

func (e *events) of(kind string) []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Event
	for _, ev := range e.list {
		if ev.Type == kind {
			out = append(out, ev)
		}
	}
	return out
}

type fixture struct {
	lib   *Library
	site  *siteFetcher
	store *memStore
	clock *clock
	ev    *events
}

// newFixture is the Python tests' `library` fixture: monotonic clock fixed at 0.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{site: &siteFetcher{}, store: newMemStore(),
		clock: &clock{t: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}, ev: &events{}}
	f.lib = New(f.store, f.site, Options{Emit: f.ev.emit, Now: f.clock.now,
		Monotonic: func() time.Duration { return 0 }})
	return f
}

// withSitemapEntries makes the fake site's sitemap list extra URLs after the fixture's own.
func (f *fixture) withSitemapEntries(t *testing.T, urls ...string) {
	t.Helper()
	body, err := testsite.Fetch(base + "/sitemap-0.xml")
	if err != nil {
		t.Fatal(err)
	}
	var extra strings.Builder
	for _, u := range urls {
		extra.WriteString("<url><loc>" + u + "</loc></url>")
	}
	if f.site.override == nil {
		f.site.override = map[string][]byte{}
	}
	f.site.override[base+"/sitemap-0.xml"] = []byte(strings.Replace(string(body), "</urlset>", extra.String()+"</urlset>", 1))
}
