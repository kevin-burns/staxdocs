package lookup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/catalogue"
	"github.com/kevin-burns/staxdocs/internal/extract"
	"github.com/kevin-burns/staxdocs/internal/index"
	"github.com/kevin-burns/staxdocs/internal/urlref"
)

const (
	// Deep is how many pages `find` fetches on demand while the index is partial (§7.3).
	Deep = 5
	// CatalogueMaxAge: a cached catalogue older than this is reloaded from the sitemap.
	CatalogueMaxAge = 24 * time.Hour
	// DefaultWorkers is the concurrent request limit of `index` (contract §6).
	DefaultWorkers = 4
	// MaxWorkers caps --workers so nobody can point a large pool at the site (contract §6).
	MaxWorkers = 8
	// ExtractorVersion is stamped on every stored page; pages of an older one are re-fetched
	// unconditionally. internal/extract owns the number.
	ExtractorVersion = extract.ExtractorVersion

	progressEvery = 500 * time.Millisecond
	partialHint   = "staxdocs index"
	stampLayout   = "2006-01-02T15:04:05-07:00" // as Python's isoformat(timespec="seconds")
)

// Error is a request that cannot be answered (exit 2 in the CLI), with its message.
// Any other error from Library is an I/O failure of the store or a cancelled context.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func fail(format string, a ...any) *Error { return &Error{fmt.Sprintf(format, a...)} }

// Options are the injectable parts of a Library. Zero values mean the defaults.
type Options struct {
	Emit      Emit                 // default: drop events
	Now       func() time.Time     // default: time.Now
	Monotonic func() time.Duration // elapsed time since an arbitrary start; default: wall monotonic clock
	Workers   int                  // BuildIndex's default concurrency; default DefaultWorkers
}

// Library holds the use cases of contract §4. It decides; Store and Fetcher do the I/O.
type Library struct {
	store     Store
	fetcher   Fetcher
	emit      Emit
	now       func() time.Time
	monotonic func() time.Duration
	workers   int
}

func New(store Store, fetcher Fetcher, opts Options) *Library {
	l := &Library{store: store, fetcher: fetcher, emit: opts.Emit, now: opts.Now,
		monotonic: opts.Monotonic, workers: opts.Workers}
	if l.emit == nil {
		l.emit = func(Event) {}
	}
	if l.now == nil {
		l.now = time.Now
	}
	if l.monotonic == nil {
		start := time.Now()
		l.monotonic = func() time.Duration { return time.Since(start) }
	}
	if l.workers <= 0 {
		l.workers = DefaultWorkers
	}
	return l
}

// -- catalogue ---------------------------------------------------------------------------------

// Catalogue is the cached catalogue while younger than CatalogueMaxAge (unless refresh),
// otherwise a fresh load. A failed reload falls back to the cached copy with an error event.
func (l *Library) Catalogue(ctx context.Context, refresh bool) (contract.Catalogue, error) {
	cached, retrieved, err := l.store.Catalogue()
	if err != nil {
		return contract.Catalogue{}, err
	}
	if cached != nil && !refresh {
		if t, perr := time.Parse(time.RFC3339, retrieved); perr == nil && l.now().Sub(t) < CatalogueMaxAge {
			return *cached, nil
		}
	}
	cat, err := catalogue.Load(func(u string) ([]byte, error) {
		resp, err := l.fetcher.Get(ctx, u, nil)
		if err != nil {
			return nil, err
		}
		return resp.Body, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return contract.Catalogue{}, ctx.Err()
		}
		if cached != nil { // stale beats nothing; say so
			l.emit(Event{Type: "error", Message: "catalogue refresh failed, using cached copy: " + err.Error()})
			return *cached, nil
		}
		return contract.Catalogue{}, fail("cannot load the sitemap: %v", err)
	}
	if err := l.store.PutCatalogue(cat, l.stamp()); err != nil {
		return contract.Catalogue{}, err
	}
	return cat, nil
}

// Resolve maps a URL, a path, or a path without slashes to the catalogue entry it names.
func (l *Library) Resolve(ctx context.Context, ref, lang string) (contract.CatalogueEntry, error) {
	path := ref
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		path = urlref.Path(ref) // as written, as internal/catalogue stores paths
	}
	if trimmed := strings.Trim(path, "/"); trimmed != "" {
		path = "/" + trimmed + "/"
	} else {
		path = "/"
	}
	if lang == "de" && !strings.HasPrefix(path, "/de/") {
		path = "/de" + path
	}
	cat, err := l.Catalogue(ctx, false)
	if err != nil {
		return contract.CatalogueEntry{}, err
	}
	for _, e := range cat.Entries {
		if e.Path == path {
			return e, nil
		}
	}
	return contract.CatalogueEntry{}, fail("%s is not in the catalogue (not in the sitemap, or excluded by robots.txt)", path)
}

// -- one page ----------------------------------------------------------------------------------

// Page is the stored copy if retrieved today by the current extractor; otherwise a
// (conditional) fetch.
func (l *Library) Page(ctx context.Context, entry contract.CatalogueEntry) (Stored, error) {
	stored, err := l.store.Get(entry.Path)
	if err != nil {
		return Stored{}, err
	}
	if stored != nil && stored.Extractor == ExtractorVersion && date(stored.Retrieved) == l.today() {
		return *stored, nil
	}
	return l.fetchOne(ctx, entry, stored)
}

func current(stored *Stored) *Stored {
	if stored != nil && stored.Extractor == ExtractorVersion {
		return stored
	}
	return nil
}

func validatorsOf(cur *Stored) *Validators {
	if cur == nil {
		return nil
	}
	return &Validators{ETag: cur.ETag, LastModified: cur.LastModified}
}

func (l *Library) fetchOne(ctx context.Context, entry contract.CatalogueEntry, stored *Stored) (Stored, error) {
	cur := current(stored)
	resp, err := l.fetcher.Get(ctx, entry.URL, validatorsOf(cur))
	if err != nil {
		if ctx.Err() != nil {
			return Stored{}, ctx.Err()
		}
		return Stored{}, &Error{err.Error()}
	}
	next, err := l.absorb(entry, cur, resp)
	if err != nil {
		return Stored{}, err
	}
	// A page written outside `index` makes the prebuilt index of its lang stale (§7.3);
	// `find` rebuilds it from the stored pages.
	if err := l.store.DropIndex(entry.Lang); err != nil {
		return Stored{}, err
	}
	return next, nil
}

// absorb turns a response into the stored page: a 304 renews the current copy, a 200 is
// extracted. Unusable markup is an *Error; a store failure is returned as is.
func (l *Library) absorb(entry contract.CatalogueEntry, cur *Stored, resp Response) (Stored, error) {
	var next Stored
	if resp.Status == 304 && cur != nil {
		next = *cur
		next.Retrieved = l.stamp()
	} else {
		if !utf8.Valid(resp.Body) {
			return Stored{}, fail("%s: not UTF-8", entry.URL)
		}
		page, err := extract.Page(string(resp.Body), resp.URL)
		if err != nil {
			var xe *extract.Error
			if errors.As(err, &xe) {
				return Stored{}, &Error{xe.Error()} // already names the URL
			}
			return Stored{}, err
		}
		v := resp.Validators
		next = Stored{Page: page, Retrieved: l.stamp(), ETag: v.ETag, LastModified: v.LastModified,
			Extractor: ExtractorVersion}
	}
	if err := l.store.Put(entry.Path, next); err != nil {
		return Stored{}, err
	}
	return next, nil
}

// Outline is `get`: the page's section list, no bodies.
func (l *Library) Outline(ctx context.Context, ref, lang string) (contract.OutlineResult, error) {
	s, err := l.resolvePage(ctx, ref, lang)
	if err != nil {
		return contract.OutlineResult{}, err
	}
	p := s.Page
	alternates := make(map[string]string, len(p.Alternates))
	for k, v := range p.Alternates {
		alternates[k] = v
	}
	sections := make([]contract.OutlineEntry, 0, len(p.Sections))
	for _, x := range p.Sections {
		sections = append(sections, contract.OutlineEntry{Anchor: x.Anchor, Heading: x.Heading, Level: x.Level})
	}
	return contract.OutlineResult{Title: p.Title, URL: p.URL, Lang: p.Lang, LastUpdated: p.LastUpdated,
		Retrieved: date(s.Retrieved), Alternates: alternates, Sections: sections}, nil
}

// Section is `section`: one section by anchor or heading, with its subsections (§4.3).
func (l *Library) Section(ctx context.Context, ref, which, lang string) (contract.SectionResult, error) {
	s, err := l.resolvePage(ctx, ref, lang)
	if err != nil {
		return contract.SectionResult{}, err
	}
	secs := s.Page.Sections
	i := findSection(secs, which)
	if i < 0 {
		anchors := make([]string, 0, len(secs))
		for _, x := range secs {
			anchors = append(anchors, "#"+x.Anchor)
		}
		return contract.SectionResult{}, fail("no section %s; sections: %s", pyQuote(which), strings.Join(anchors, ", "))
	}
	head := secs[i]
	var parts []string
	if head.Markdown != "" {
		parts = append(parts, head.Markdown)
	}
	links := append([]string{}, head.Links...)
	for _, sub := range secs[i+1:] {
		if sub.Level <= head.Level {
			break
		}
		part := strings.Repeat("#", sub.Level) + " " + sub.Heading
		if sub.Markdown != "" {
			part += "\n\n" + sub.Markdown
		}
		parts = append(parts, part)
		var add []string // checked against links before this subsection, as the reference does
		for _, u := range sub.Links {
			if !contains(links, u) {
				add = append(add, u)
			}
		}
		links = append(links, add...)
	}
	return contract.SectionResult{Title: s.Page.Title, URL: anchorURL(s.Page, head), Section: head.Heading,
		Level: head.Level, Retrieved: date(s.Retrieved), LastUpdated: s.Page.LastUpdated, Markdown: strings.Join(parts, "\n\n"), Links: links}, nil
}

func (l *Library) resolvePage(ctx context.Context, ref, lang string) (Stored, error) {
	entry, err := l.Resolve(ctx, ref, lang)
	if err != nil {
		return Stored{}, err
	}
	return l.Page(ctx, entry)
}

// -- find --------------------------------------------------------------------------------------

// Find is `find`. With a complete crawl it ranks the prebuilt index of lang; while the index
// is partial it fetches the Deep best slug matches first and says so in a partial-index event.
func (l *Library) Find(ctx context.Context, query, lang string, limit int) (contract.FindResult, error) {
	if limit < 0 {
		return contract.FindResult{}, fail("limit must be 0 or more, not %d", limit)
	}
	cat, err := l.Catalogue(ctx, false)
	if err != nil {
		return contract.FindResult{}, err
	}
	var entries []contract.CatalogueEntry
	for _, e := range cat.Entries {
		if e.Lang == lang {
			entries = append(entries, e)
		}
	}
	crawl, err := l.store.Crawl()
	if err != nil {
		return contract.FindResult{}, err
	}
	// Complete = the latest crawl that covered lang ran to the end (§7.3). Not "every page
	// stored": a sitemap page that 404s for good would otherwise keep the index partial for
	// ever.
	complete := crawl != nil && contains(crawl.Langs, lang)
	var ix *index.Index
	if complete {
		if ix, err = l.completeIndex(lang); err != nil {
			return contract.FindResult{}, err
		}
	} else if ix, err = l.indexStored(ctx, query, lang, entries); err != nil {
		return contract.FindResult{}, err
	}
	ranked := ix.Rank(query, limit)
	hits := make([]contract.Hit, 0, len(ranked))
	for _, h := range ranked {
		hits = append(hits, contract.Hit{Title: h.Title, URL: h.URL, Section: h.Heading, Level: h.Level,
			Score: contract.Float(h.Score), Retrieved: h.Retrieved, Snippet: h.Snippet})
	}
	return contract.FindResult{Query: query, Lang: lang,
		Index: contract.IndexState{Complete: complete, Pages: len(ix.Pages), Catalogue: len(entries)},
		Hits:  hits}, nil
}

// completeIndex is the prebuilt index of lang. A page written since `index` dropped it
// (DropIndex), in which case it is rebuilt from the stored pages and stored again.
func (l *Library) completeIndex(lang string) (*index.Index, error) {
	ix, err := l.store.Index(lang)
	if err != nil || ix != nil {
		return ix, err
	}
	all, err := l.store.All(lang)
	if err != nil {
		return nil, err
	}
	ix = buildIndex(lang, newPageSet(all))
	return ix, l.store.PutIndex(ix)
}

// indexStored builds an in-memory index of the stored pages of lang, after fetching the
// Deep best slug matches among the unstored ones: the index is partial.
func (l *Library) indexStored(ctx context.Context, query, lang string, entries []contract.CatalogueEntry,
) (*index.Index, error) {
	all, err := l.store.All(lang)
	if err != nil {
		return nil, err
	}
	stored := newPageSet(all)
	indexed := map[string]bool{}
	for _, s := range stored.list() {
		indexed[urlref.Path(s.Page.URL)] = true
	}
	var missing []contract.CatalogueEntry
	for _, e := range entries {
		if !indexed[e.Path] {
			missing = append(missing, e)
		}
	}
	for _, entry := range index.RankSlugs(query, missing, lang, Deep) {
		s, err := l.fetchOne(ctx, entry, nil)
		if err != nil {
			var le *Error
			if !errors.As(err, &le) {
				return nil, err
			}
			l.emit(Event{Type: "error", Message: le.Error()})
			continue
		}
		stored.put(s)
	}
	l.emit(Event{
		Type: "partial-index",
		Message: fmt.Sprintf("index is partial (%d of %d %s pages); results may miss pages",
			stored.len(), len(entries), lang),
		Hint: partialHint,
	})
	return buildIndex(lang, stored), nil
}

// pageSet is the stored pages keyed by page URL, in the order each URL first appeared with
// the last value winning: the reference's `{s.page.url: s for s in ...}`. Two catalogue
// paths that redirect to one URL are one page.
type pageSet struct {
	order []string
	by    map[string]Stored
}

func newPageSet(all []Stored) *pageSet {
	p := &pageSet{by: make(map[string]Stored, len(all))}
	for _, s := range all {
		p.put(s)
	}
	return p
}

func (p *pageSet) put(s Stored) {
	if _, ok := p.by[s.Page.URL]; !ok {
		p.order = append(p.order, s.Page.URL)
	}
	p.by[s.Page.URL] = s
}

func (p *pageSet) len() int { return len(p.order) }

func (p *pageSet) list() []Stored {
	out := make([]Stored, 0, len(p.order))
	for _, u := range p.order {
		out = append(out, p.by[u])
	}
	return out
}

// buildIndex is the one way an index is made from stored pages, whether prebuilt by `index`,
// rebuilt by `find` or built in memory while partial.
func buildIndex(lang string, pages *pageSet) *index.Index {
	inputs := make([]index.Input, 0, pages.len())
	for _, s := range pages.list() {
		inputs = append(inputs, index.Input{Page: s.Page, Retrieved: date(s.Retrieved)})
	}
	return index.Build(lang, inputs)
}

// -- time --------------------------------------------------------------------------------------

func (l *Library) stamp() string { return l.now().UTC().Format(stampLayout) }

func (l *Library) today() string { return l.now().UTC().Format(time.DateOnly) }
