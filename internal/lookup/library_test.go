package lookup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

const (
	enPath = "/products/demo/notes/how-tos/rotate-notes-keys/"
	en     = base + enPath
	// escapedPath is in the sitemap fixture as written: percent-encoded (contract §1.4).
	escapedPath = "/products/demo/notes/how-tos/schl%C3%BCssel-rotieren/"
)

var ctx = context.Background()

func encode(t *testing.T, v any) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := contract.Encode(&b, v); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func golden(t *testing.T, rel string) []byte {
	t.Helper()
	raw, err := testsite.Golden(rel)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// must(f())(t) is f's value, failing t on f's error.
func must[T any](v T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// wantLookupError fails unless err is an *Error (exit 2 in the CLI) containing substr.
func wantLookupError(t *testing.T, err error, substr string) {
	t.Helper()
	var le *Error
	if !errors.As(err, &le) {
		t.Fatalf("error %v (%T), want *lookup.Error", err, err)
	}
	if !strings.Contains(le.Error(), substr) {
		t.Fatalf("error %q does not contain %q", le.Error(), substr)
	}
}

// The CLI goldens, produced by the Python reference from the same library state and clock
// (python/tests/test_cli.py): contract.Encode of the result must be byte-identical.
func TestResultsMatchCLIGoldens(t *testing.T) {
	cases := []struct {
		golden string
		run    func(f *fixture) (any, error)
	}{
		{"cli/get-en-rotate-notes-keys.json", func(f *fixture) (any, error) {
			return f.lib.Outline(ctx, enPath, "en")
		}},
		{"cli/section-en-rotate-the-key.json", func(f *fixture) (any, error) {
			return f.lib.Section(ctx, enPath, "#rotate-the-key", "en")
		}},
		{"cli/find-en-create-a-notebook.json", func(f *fixture) (any, error) {
			return f.lib.Find(ctx, "create a notebook", "en", 3) // cold cache: partial index
		}},
		{"cli/find-de-schluessel-rotieren.json", func(f *fixture) (any, error) {
			if _, err := f.lib.BuildIndex(ctx, []string{"en", "de"}, 0); err != nil {
				return nil, err
			}
			return f.lib.Find(ctx, "Sicherung Schlüssel rotieren", "de", 2) // prebuilt index
		}},
	}
	for _, c := range cases {
		t.Run(c.golden, func(t *testing.T) {
			result, err := c.run(newFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			got := encode(t, result)
			if want := golden(t, c.golden); !bytes.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestResolveAcceptsURLPathAndBarePath(t *testing.T) {
	f := newFixture(t)
	for _, ref := range []string{en, enPath, "products/demo/notes/how-tos/rotate-notes-keys"} {
		if got := must(f.lib.Resolve(ctx, ref, "en"))(t); got.URL != en {
			t.Errorf("Resolve(%q) = %q, want %q", ref, got.URL, en)
		}
	}
}

func TestResolveWithLangDEPrefixesDE(t *testing.T) {
	f := newFixture(t)
	if got := must(f.lib.Resolve(ctx, enPath, "de"))(t); got.Path != "/de"+enPath {
		t.Errorf("path %q", got.Path)
	}
}

func TestRobotsExcludedPageIsRefusedWithTheReason(t *testing.T) {
	_, err := newFixture(t).lib.Resolve(ctx, "/platform/cost-and-billing/labels/", "en")
	wantLookupError(t, err, "robots.txt")
}

func countOf(urls []string, u string) int {
	n := 0
	for _, x := range urls {
		if x == u {
			n++
		}
	}
	return n
}

func TestPageUsesTheStoredCopyOnTheSameDay(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	before := countOf(f.site.urls(), en)
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	if after := countOf(f.site.urls(), en); after != before || before != 1 {
		t.Errorf("page fetched %d then %d times, want 1 and 1", before, after)
	}
}

func TestNextDayRevalidatesWithAConditionalGET(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	f.clock.advance(24 * time.Hour)
	result := must(f.lib.Outline(ctx, enPath, "en"))(t)
	last := f.site.last()
	if last.url != en || last.v == nil || last.v.ETag == "" {
		t.Errorf("last request %+v, want a conditional GET of %s", last, en)
	}
	if result.Retrieved != "2026-12-16" {
		t.Errorf("retrieved %q", result.Retrieved)
	}
}

func TestOlderExtractorVersionIsRefetchedUnconditionally(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	stored := must(f.store.Get(enPath))(t)
	stored.Extractor = ExtractorVersion - 1
	if err := f.store.Put(enPath, *stored); err != nil {
		t.Fatal(err)
	}
	must(f.lib.Outline(ctx, enPath, "en"))(t) // same day, but an older extractor
	last := f.site.last()
	if last.url != en || last.v != nil {
		t.Errorf("last request %+v, want an unconditional GET of %s", last, en)
	}
	if got := must(f.store.Get(enPath))(t); got.Extractor != ExtractorVersion {
		t.Errorf("stored extractor %d", got.Extractor)
	}
}

func TestSection(t *testing.T) {
	f := newFixture(t)
	cases := []struct{ which, section string }{
		{"delete OLD keys", "Delete old keys"}, // heading, case-insensitive
		{"#prerequisites", "Prerequisites"},
		{"prerequisites", "Prerequisites"}, // anchor without #
	}
	for _, c := range cases {
		if got := must(f.lib.Section(ctx, enPath, c.which, "en"))(t); got.Section != c.section {
			t.Errorf("Section(%q) = %q, want %q", c.which, got.Section, c.section)
		}
	}
}

func TestSectionCarriesThePageLastUpdated(t *testing.T) {
	f := newFixture(t)
	outline := must(f.lib.Outline(ctx, enPath, "en"))(t)
	section := must(f.lib.Section(ctx, enPath, "#rotate-the-key", "en"))(t)
	if outline.LastUpdated == nil || section.LastUpdated == nil || *section.LastUpdated != *outline.LastUpdated ||
		*section.LastUpdated != "2026-11-02T10:00:00.000Z" {
		t.Errorf("section last_updated %v, outline %v, want both 2026-11-02T10:00:00.000Z", section.LastUpdated, outline.LastUpdated)
	}
}

func TestSectionLastUpdatedIsNullWhenThePageHasNoDate(t *testing.T) {
	got := must(newFixture(t).lib.Section(ctx, "/products/demo/notes/reference/limits/", "#plans", "en"))(t)
	if got.LastUpdated != nil {
		t.Fatalf("last_updated %q, want nil", *got.LastUpdated)
	}
	if enc := string(encode(t, got)); !strings.Contains(enc, `"retrieved": "2026-12-15",`+"\n"+`  "last_updated": null,`) {
		t.Errorf("encoded result lacks last_updated null right after retrieved:\n%s", enc)
	}
}

func TestUnknownSectionListsTheAnchors(t *testing.T) {
	_, err := newFixture(t).lib.Section(ctx, enPath, "#nope", "en")
	wantLookupError(t, err, "no section '#nope'; sections: #_top, #prerequisites, #rotate-the-key")
}

func TestTopSectionIsTheWholePage(t *testing.T) {
	md := must(newFixture(t).lib.Section(ctx, enPath, "_top", "en"))(t).Markdown
	for _, want := range []string{"## Prerequisites", "### Verify the rotation", "## Delete old keys"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
}

func TestFindOnEmptyIndexFetchesTopSlugsAndSaysPartial(t *testing.T) {
	f := newFixture(t)
	result := must(f.lib.Find(ctx, "rotate notes keys", "en", 3))(t)
	if result.Index.Complete || len(result.Hits) == 0 || !strings.HasPrefix(result.Hits[0].URL, en) {
		t.Fatalf("result %+v", result)
	}
	partial := f.ev.of("partial-index")
	if len(partial) != 1 || partial[0].Hint != "staxdocs index" {
		t.Fatalf("partial-index events %+v", partial)
	}
	if want := "index is partial (4 of 8 en pages); results may miss pages"; partial[0].Message != want {
		t.Errorf("message %q, want %q", partial[0].Message, want)
	}
}

func TestFindGermanOnColdCacheFindsNothingAndSaysWhy(t *testing.T) {
	// DE pages keep English slugs, so German words cannot rank them by URL.
	f := newFixture(t)
	result := must(f.lib.Find(ctx, "Schlüssel rotieren", "de", 3))(t)
	if len(result.Hits) != 0 || result.Index.Complete || len(f.ev.of("partial-index")) != 1 {
		t.Errorf("result %+v, events %+v", result, f.ev.list)
	}
	if !bytes.Contains(encode(t, result), []byte(`"hits": []`)) {
		t.Error("no hits must encode as []")
	}
}

func TestFindGermanOnceThePageIsStored(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Outline(ctx, enPath, "de"))(t)
	result := must(f.lib.Find(ctx, "Schlüssel rotieren", "de", 3))(t)
	if want := base + "/de" + enPath + "#schlüssel-rotieren"; len(result.Hits) == 0 || result.Hits[0].URL != want {
		t.Errorf("hits %+v, want first %s", result.Hits, want)
	}
}

func TestFindWithoutMatchReturnsNoHits(t *testing.T) {
	if hits := must(newFixture(t).lib.Find(ctx, "kubernetes", "en", 3))(t).Hits; hits == nil || len(hits) != 0 {
		t.Errorf("hits %#v, want empty and non-nil", hits)
	}
}

func TestFindFetchesAtMostDeepPages(t *testing.T) {
	f := newFixture(t)
	// "notes" matches the slug of every Demo Notes page; "demo" too.
	must(f.lib.Find(ctx, "demo notes", "en", 3))(t)
	pages := 0
	for _, u := range f.site.urls() {
		if strings.HasSuffix(u, "/") {
			pages++
		}
	}
	if pages == 0 || pages > Deep {
		t.Errorf("fetched %d pages, want 1..%d", pages, Deep)
	}
}

func TestIndexReportsFetchedFailedAndRobotsSkips(t *testing.T) {
	f := newFixture(t)
	result := must(f.lib.BuildIndex(ctx, []string{"en"}, 2))(t)
	want := contract.IndexResult{
		Langs: []string{"en"}, Catalogue: 8, Fetched: 4, Unchanged: 0, Skipped: 2,
		// 404s in the sitemap are missing pages, not failures: they must not make index exit 2.
		Missing: []string{base + "/", base + "/cookie-notice/", base + "/platform/cost-and-billing/label-free-reports/",
			base + escapedPath},
		Failed: []contract.Failure{}, Seconds: 0,
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("got %+v\nwant %+v", result, want)
	}
	progress := f.ev.of("progress")
	if len(progress) == 0 || *progress[len(progress)-1].Done != 8 || *progress[len(progress)-1].Total != 8 {
		t.Errorf("progress %+v", progress)
	}
	if bytes.Contains(encode(t, result), []byte("null")) {
		t.Error("index result encodes a null")
	}
}

func TestIndexListsNonMissingFetchErrorsAsFailed(t *testing.T) {
	f := newFixture(t)
	f.site.fail = map[string]int{en: 503}
	result := must(f.lib.BuildIndex(ctx, []string{"en"}, 2))(t)
	want := []contract.Failure{{URL: en, Error: "HTTP 500 after 3 attempts"}}
	if !reflect.DeepEqual(result.Failed, want) || result.Fetched != 3 {
		t.Errorf("failed %+v, fetched %d", result.Failed, result.Fetched)
	}
	if p := f.ev.of("progress"); *p[len(p)-1].Failed != 1 {
		t.Errorf("progress failed %d, want 1", *p[len(p)-1].Failed)
	}
	if c := must(f.store.Crawl())(t); !c.Complete {
		t.Error("a crawl with failures still ran to the end")
	}
}

func TestSecondIndexRunIsAll304ForStoredPages(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en", "de"}, 2))(t)
	result := must(f.lib.BuildIndex(ctx, []string{"en", "de"}, 2))(t)
	if result.Fetched != 0 || result.Unchanged != 5 {
		t.Errorf("fetched %d unchanged %d", result.Fetched, result.Unchanged)
	}
}

func TestInterruptedCrawlResumesWithoutRefetchingDonePages(t *testing.T) {
	f := newFixture(t)
	if err := f.store.PutCrawl(Crawl{Started: "2026-12-15T09:00:00+00:00"}); err != nil {
		t.Fatal(err)
	}
	must(f.lib.Outline(ctx, enPath, "en"))(t) // stored during this crawl
	before := len(f.site.urls())
	must(f.lib.BuildIndex(ctx, []string{"en"}, 2))(t)
	if n := countOf(f.site.urls()[before:], en); n != 0 {
		t.Errorf("re-fetched %s %d times", en, n)
	}
}

func TestIndexIsCompleteOnceACrawlRanToTheEndEvenWith404s(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	result := must(f.lib.Find(ctx, "rotate", "en", 1))(t)
	if !result.Index.Complete || len(f.ev.of("partial-index")) != 0 {
		t.Errorf("index %+v, partial-index events %d", result.Index, len(f.ev.of("partial-index")))
	}
	if result.Index.Pages != 4 {
		t.Errorf("pages %d, want 4", result.Index.Pages)
	}
}

func TestIndexIsPartialWhileACrawlIsUnfinished(t *testing.T) {
	f := newFixture(t)
	if err := f.store.PutCrawl(Crawl{Started: "2026-12-15T09:00:00+00:00"}); err != nil {
		t.Fatal(err)
	}
	if must(f.lib.Find(ctx, "rotate", "en", 1))(t).Index.Complete {
		t.Error("complete while the crawl is unfinished")
	}
}

func TestBuildIndexStoresOneIndexPerLang(t *testing.T) {
	f := newFixture(t)
	f.clock.advance(3 * time.Hour)
	must(f.lib.BuildIndex(ctx, []string{"en", "de"}, 0))(t)
	for lang, pages := range map[string]int{"en": 4, "de": 1} {
		ix := f.store.indexes[lang]
		if ix == nil || len(ix.Pages) != pages {
			t.Fatalf("%s index %+v, want %d pages", lang, ix, pages)
		}
		if got := ix.Pages[0].Retrieved; got != "2026-12-15" {
			t.Errorf("%s retrieved %q", lang, got)
		}
	}
}

// Find uses the prebuilt index of a complete crawl, not the stored pages: proven by a
// stored page the index does not know about.
func TestFindUsesThePrebuiltIndexWhenComplete(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 0))(t)
	delete(f.store.pages, enPath)
	if hits := must(f.lib.Find(ctx, "rotate", "en", 1))(t).Hits; len(hits) == 0 || !strings.HasPrefix(hits[0].URL, en) {
		t.Errorf("hits %+v, want the indexed page", hits)
	}
	delete(f.store.indexes, "en") // no prebuilt index: fall back to the stored pages
	if hits := must(f.lib.Find(ctx, "rotate", "en", 1))(t).Hits; len(hits) != 0 && strings.HasPrefix(hits[0].URL, en) {
		t.Errorf("hits %+v from a page no longer stored", hits)
	}
}

func TestCatalogue(t *testing.T) {
	t.Run("cached copy younger than a day", func(t *testing.T) {
		f := newFixture(t)
		must(f.lib.Catalogue(ctx, false))(t)
		n := len(f.site.urls())
		f.clock.advance(23 * time.Hour)
		must(f.lib.Catalogue(ctx, false))(t)
		if len(f.site.urls()) != n {
			t.Error("reloaded a catalogue younger than a day")
		}
		must(f.lib.Catalogue(ctx, true))(t)
		if len(f.site.urls()) == n {
			t.Error("refresh did not reload")
		}
	})
	t.Run("reloaded after a day", func(t *testing.T) {
		f := newFixture(t)
		must(f.lib.Catalogue(ctx, false))(t)
		n := len(f.site.urls())
		f.clock.advance(24 * time.Hour)
		must(f.lib.Catalogue(ctx, false))(t)
		if len(f.site.urls()) == n {
			t.Error("kept a catalogue a day old")
		}
		if f.store.retrieved != "2026-12-16T09:00:00+00:00" {
			t.Errorf("retrieved %q", f.store.retrieved)
		}
	})
	t.Run("failed reload falls back to the cached copy", func(t *testing.T) {
		f := newFixture(t)
		want := must(f.lib.Catalogue(ctx, false))(t)
		f.site.fail = map[string]int{base + "/robots.txt": 503}
		got := must(f.lib.Catalogue(ctx, true))(t)
		if !reflect.DeepEqual(got, want) {
			t.Error("fallback is not the cached copy")
		}
		errs := f.ev.of("error")
		if len(errs) != 1 || !strings.HasPrefix(errs[0].Message, "catalogue refresh failed, using cached copy: "+base+"/robots.txt: ") {
			t.Errorf("error events %+v", errs)
		}
	})
	t.Run("no cached copy is a lookup error", func(t *testing.T) {
		f := newFixture(t)
		f.site.fail = map[string]int{base + "/robots.txt": 503}
		_, err := f.lib.Catalogue(ctx, false)
		wantLookupError(t, err, "cannot load the sitemap: "+base+"/robots.txt: HTTP 500")
	})
}

func TestBuildIndexIsBoundedAndRaceFree(t *testing.T) {
	for _, workers := range []int{1, 2, 4} {
		f := newFixture(t)
		f.site.delay = 5 * time.Millisecond
		result := must(f.lib.BuildIndex(ctx, []string{"en", "de"}, workers))(t)
		if f.site.peak > workers {
			t.Errorf("workers %d: peak concurrency %d", workers, f.site.peak)
		}
		if workers > 1 && f.site.peak < 2 {
			t.Errorf("workers %d: peak concurrency %d, want concurrent fetches", workers, f.site.peak)
		}
		if result.Fetched != 5 || len(result.Missing) != 5 {
			t.Errorf("workers %d: %+v", workers, result)
		}
	}
}

func TestCancelledCrawlStaysResumable(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Catalogue(ctx, false))(t)
	f.site.delay = 50 * time.Millisecond
	c, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := f.lib.BuildIndex(c, []string{"en"}, 2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v, want the context's", err)
	}
	if cr := must(f.store.Crawl())(t); cr == nil || cr.Complete {
		t.Errorf("crawl %+v, want incomplete", cr)
	}
}

func TestStoreFailureStopsTheCrawl(t *testing.T) {
	f := newFixture(t)
	f.store.putErr = errors.New("disk full")
	_, err := f.lib.BuildIndex(ctx, []string{"en"}, 2)
	var le *Error
	if err == nil || errors.As(err, &le) || err.Error() != "disk full" {
		t.Fatalf("error %v, want the store's, not a lookup error", err)
	}
	if cr := must(f.store.Crawl())(t); cr.Complete {
		t.Error("crawl marked complete after a store failure")
	}
}

func TestProgressThrottleAndETA(t *testing.T) {
	f := newFixture(t)
	var tick time.Duration
	f.lib.monotonic = func() time.Duration { tick += 300 * time.Millisecond; return tick }
	result := must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	// What the Python reference emits with the same clock (monotonic += 0.3 per call).
	want := []string{
		`{"type":"progress","lang":"en","done":2,"total":8,"failed":0,"eta_seconds":1.8}`,
		`{"type":"progress","lang":"en","done":4,"total":8,"failed":0,"eta_seconds":1.2}`,
		`{"type":"progress","lang":"en","done":6,"total":8,"failed":0,"eta_seconds":0.6}`,
		`{"type":"progress","lang":"en","done":8,"total":8,"failed":0,"eta_seconds":0.0}`,
	}
	var got []string
	for _, ev := range f.ev.list {
		line, err := EncodeEvent(ev)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(line))
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if result.Seconds != 2.7 {
		t.Errorf("seconds %v, want 2.7", result.Seconds)
	}
}

// Subsection links merge after the section's own, in order, without duplicates (§4.3).
func TestSectionMergesLinksWithoutDuplicates(t *testing.T) {
	f := newFixture(t)
	must(f.lib.Catalogue(ctx, false))(t)
	page := contract.Page{URL: en, Lang: "en", Title: "T", Alternates: map[string]string{}, Sections: []contract.Section{
		{Anchor: "_top", Heading: "T", Level: 1, Links: []string{}},
		{Anchor: "a", Heading: "A", Level: 2, Markdown: "a", Links: []string{"u1", "u2"}},
		{Anchor: "b", Heading: "B", Level: 3, Links: []string{"u2", "u3"}},
		{Anchor: "c", Heading: "C", Level: 4, Markdown: "c", Links: []string{"u3", "u1", "u4"}},
		{Anchor: "d", Heading: "D", Level: 2, Markdown: "d", Links: []string{"u5"}},
	}}
	stored := Stored{Page: page, Retrieved: "2026-12-15T09:00:00+00:00", Extractor: ExtractorVersion}
	if err := f.store.Put(enPath, stored); err != nil {
		t.Fatal(err)
	}
	got := must(f.lib.Section(ctx, enPath, "#a", "en"))(t)
	if want := []string{"u1", "u2", "u3", "u4"}; !reflect.DeepEqual(got.Links, want) {
		t.Errorf("links %v, want %v", got.Links, want)
	}
	if want := "a\n\n### B\n\n#### C\n\nc"; got.Markdown != want {
		t.Errorf("markdown %q, want %q", got.Markdown, want)
	}
	if got.URL != en+"#a" || got.Retrieved != "2026-12-15" {
		t.Errorf("url %q retrieved %q", got.URL, got.Retrieved)
	}
}

// -- review fixes: dedupe, unsafe paths, raw paths, per-language completeness, stale index -----

const (
	aliasPath = "/products/demo/notes/how-tos/rotate-notes-keys-old/"
	alias     = base + aliasPath
)

// Two catalogue paths that redirect to one final URL are one page, in the prebuilt index as
// in the in-memory one (the reference keys stored pages by page.url).
func TestTwoPathsRedirectingToOneURLAreOnePageInThePrebuiltIndex(t *testing.T) {
	f := newFixture(t)
	f.withSitemapEntries(t, alias)
	f.site.alias = map[string]string{alias: en}
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	if _, ok := f.store.pages[aliasPath]; !ok {
		t.Fatal("the alias path was not stored: the test does not exercise two stored copies")
	}
	prebuilt := must(f.lib.Find(ctx, "rotate", "en", 50))(t)
	if prebuilt.Index.Pages != 4 {
		t.Errorf("prebuilt index counts %d pages, want 4", prebuilt.Index.Pages)
	}
	seen := map[string]bool{}
	for _, h := range prebuilt.Hits {
		if seen[h.URL] {
			t.Errorf("hit %s appears twice", h.URL)
		}
		seen[h.URL] = true
	}
	delete(f.store.indexes, "en") // the rebuilt one must agree
	if rebuilt := must(f.lib.Find(ctx, "rotate", "en", 50))(t); !reflect.DeepEqual(rebuilt, prebuilt) {
		t.Errorf("rebuilt %+v\nprebuilt %+v", rebuilt, prebuilt)
	}
}

// Sitemap paths are untrusted: one the store refuses fails that page only (contract §4.3).
func TestUnsafeSitemapPathFailsThatPageAndTheCrawlCompletes(t *testing.T) {
	f := newFixture(t)
	const unsafeURL, encodedURL = base + "/a/../b/", base + "/a/%2E%2E/c/"
	f.withSitemapEntries(t, unsafeURL, encodedURL)
	f.site.alias = map[string]string{encodedURL: base + "/products/demo/notes/how-tos/manage-notebooks/"}
	result := must(f.lib.BuildIndex(ctx, []string{"en"}, 2))(t)
	if want := []contract.Failure{{URL: unsafeURL, Error: "unsafe page path"}}; !reflect.DeepEqual(result.Failed, want) {
		t.Errorf("failed %+v, want %+v", result.Failed, want)
	}
	// 4 fixture pages and the %2E%2E one: raw, it is an ordinary path, not a traversal.
	if _, ok := f.store.pages["/a/%2E%2E/c/"]; !ok || result.Fetched != 5 {
		t.Errorf("fetched %d, %%2E%%2E page stored: %v", result.Fetched, ok)
	}
	if _, ok := f.store.pages[enPath]; !ok {
		t.Error("the good page was not fetched")
	}
	if cr := must(f.store.Crawl())(t); !cr.Complete {
		t.Error("the crawl did not run to the end")
	}
	for _, u := range f.site.urls() {
		if u == unsafeURL {
			t.Error("fetched the unsafe URL")
		}
	}
}

// The store can also refuse at Put time (a port that validates late): still one failure.
func TestStoreRefusingAPageOnPutIsAPerPageFailure(t *testing.T) {
	f := newFixture(t)
	f.store.putErr = fmt.Errorf("%w %q", ErrUnsafePath, "/x/")
	result := must(f.lib.BuildIndex(ctx, []string{"en"}, 2))(t)
	if result.Fetched != 0 || len(result.Failed) != 4 || result.Failed[0].Error != "unsafe page path" {
		t.Errorf("result %+v", result)
	}
	if cr := must(f.store.Crawl())(t); !cr.Complete {
		t.Error("the crawl did not run to the end")
	}
}

// Catalogue paths are as written in the sitemap (contract §1.4), and so is what Resolve takes.
func TestResolveTakesThePathAsWritten(t *testing.T) {
	f := newFixture(t)
	for _, ref := range []string{base + escapedPath, escapedPath, "products/demo/notes/how-tos/schl%C3%BCssel-rotieren"} {
		if e := must(f.lib.Resolve(ctx, ref, "en"))(t); e.Path != escapedPath || e.URL != base+escapedPath {
			t.Errorf("Resolve(%q) = %+v", ref, e)
		}
	}
	_, err := f.lib.Resolve(ctx, "/products/demo/notes/how-tos/schlüssel-rotieren/", "en")
	wantLookupError(t, err, "is not in the catalogue")
}

func TestIndexCompleteOnlyForTheLangsOfTheCrawl(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	if cr := must(f.store.Crawl())(t); !reflect.DeepEqual(cr.Langs, []string{"en"}) {
		t.Errorf("crawl langs %v, want [en]", cr.Langs)
	}
	if !must(f.lib.Find(ctx, "rotate", "en", 1))(t).Index.Complete {
		t.Error("en not complete after an en crawl")
	}
	de := must(f.lib.Find(ctx, "Schlüssel", "de", 1))(t)
	if de.Index.Complete || len(f.ev.of("partial-index")) != 1 {
		t.Errorf("de after an en crawl: %+v, partial-index events %d", de.Index, len(f.ev.of("partial-index")))
	}
}

func TestCrawlRecordsSortedLangs(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en", "de", "en"}, 1))(t)
	if cr := must(f.store.Crawl())(t); !reflect.DeepEqual(cr.Langs, []string{"de", "en"}) {
		t.Errorf("crawl langs %v, want [de en]", cr.Langs)
	}
}

// completeLangs is what Find reports for en and de: which languages have a complete index.
func completeLangs(t *testing.T, f *fixture) map[string]bool {
	t.Helper()
	return map[string]bool{
		"en": must(f.lib.Find(ctx, "rotate", "en", 1))(t).Index.Complete,
		"de": must(f.lib.Find(ctx, "Schlüssel", "de", 1))(t).Index.Complete,
	}
}

// interrupt makes the next crawl stop part way: its first page write fails.
func interrupt(t *testing.T, f *fixture, langs ...string) {
	t.Helper()
	f.store.putErr = errors.New("disk full")
	if _, err := f.lib.BuildIndex(ctx, langs, 1); err == nil {
		t.Fatalf("crawl of %v ran to the end, want it interrupted", langs)
	}
	f.store.putErr = nil
}

// A lang is complete when the latest crawl that covered it ran to the end (§7.3).
func TestIndexEnThenDeLeavesBothComplete(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	must(f.lib.BuildIndex(ctx, []string{"de"}, 1))(t)
	if got := completeLangs(t, f); !got["en"] || !got["de"] {
		t.Errorf("complete %v, want en and de", got)
	}
	if cr := must(f.store.Crawl())(t); !reflect.DeepEqual(cr.Langs, []string{"de", "en"}) {
		t.Errorf("crawl langs %v, want [de en]", cr.Langs)
	}
}

func TestInterruptedDeLeavesCompleteEnComplete(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	interrupt(t, f, "de")
	if got := completeLangs(t, f); !got["en"] || got["de"] {
		t.Errorf("complete %v, want en only", got)
	}
}

func TestInterruptedEnAfterAllLeavesDeComplete(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en", "de"}, 1))(t)
	interrupt(t, f, "en")
	if got := completeLangs(t, f); got["en"] || !got["de"] {
		t.Errorf("complete %v, want de only", got)
	}
}

// The interrupted crawl resumes, and finishing it makes its lang complete again.
func TestResumedCrawlCompletesItsLang(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	interrupt(t, f, "de")
	must(f.lib.BuildIndex(ctx, []string{"de"}, 1))(t)
	if got := completeLangs(t, f); !got["en"] || !got["de"] {
		t.Errorf("complete %v, want en and de", got)
	}
}

// A crawl.json from before langs were recorded does not say what it covered.
func TestCompleteCrawlWithoutLangsIsNotComplete(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	if err := f.store.PutCrawl(Crawl{Started: "2026-12-15T09:00:00+00:00", Complete: true}); err != nil {
		t.Fatal(err)
	}
	if must(f.lib.Find(ctx, "rotate", "en", 1))(t).Index.Complete {
		t.Error("complete without recorded langs")
	}
}

// A page written outside `index` makes the prebuilt index stale: it is dropped, and the next
// find rebuilds it from the stored pages, so retrieved dates agree with `get` and `section`.
func TestOnDemandFetchDropsTheIndexAndFindRebuildsIt(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en"}, 1))(t)
	if f.store.indexes["en"] == nil {
		t.Fatal("no prebuilt index to go stale")
	}
	f.clock.advance(24 * time.Hour) // the stored copies are from yesterday: get refreshes one
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	if f.store.indexes["en"] != nil {
		t.Fatal("the index of en survived a page written outside `index`")
	}
	got := must(f.lib.Find(ctx, "rotate", "en", 50))(t)
	if !got.Index.Complete || f.store.indexes["en"] == nil {
		t.Errorf("index %+v, stored again: %v", got.Index, f.store.indexes["en"] != nil)
	}
	if len(got.Hits) == 0 || got.Hits[0].Retrieved != "2026-12-16" {
		t.Errorf("hits %+v, want the refreshed page first, retrieved 2026-12-16", got.Hits)
	}
}

func TestOnDemandFetchLeavesTheIndexOfTheOtherLang(t *testing.T) {
	f := newFixture(t)
	must(f.lib.BuildIndex(ctx, []string{"en", "de"}, 1))(t)
	f.clock.advance(24 * time.Hour)
	must(f.lib.Outline(ctx, enPath, "en"))(t)
	if f.store.indexes["de"] == nil {
		t.Error("fetching an en page dropped the de index")
	}
}
