package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "cache")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, dir
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	b, err := root.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sample(url, lang string) lookup.Stored {
	updated := "2026-01-02"
	return lookup.Stored{
		Page: contract.Page{
			URL: url, Lang: lang, Title: "Rotate <keys> & café", LastUpdated: &updated,
			Alternates: map[string]string{"en": url, "de": url + "de"},
			Sections: []contract.Section{
				{Anchor: "_top", Heading: "Rotate", Level: 1, Markdown: "a < b\n", Links: nil},
				{Anchor: "x", Heading: "X", Level: 2, Markdown: "text", Links: []string{"https://example.test/"}},
			},
		},
		Retrieved: "2026-12-15T10:00:00Z", ETag: `"abc"`, LastModified: "", Extractor: 3,
	}
}

// Byte-for-byte what python/staxdocs/store.py writes for the same data (checked by running
// dumps() on the equivalent Python objects): key order, null validators, [] never null,
// no HTML escaping, two-space indent, trailing newline.
const wantPageFile = `{
  "page": {
    "url": "https://docs.stackit.cloud/a/",
    "lang": "en",
    "title": "Rotate <keys> & café",
    "last_updated": "2026-01-02",
    "alternates": {
      "de": "https://docs.stackit.cloud/a/de",
      "en": "https://docs.stackit.cloud/a/"
    },
    "sections": [
      {
        "anchor": "_top",
        "heading": "Rotate",
        "level": 1,
        "markdown": "a < b\n",
        "links": []
      },
      {
        "anchor": "x",
        "heading": "X",
        "level": 2,
        "markdown": "text",
        "links": [
          "https://example.test/"
        ]
      }
    ]
  },
  "retrieved": "2026-12-15T10:00:00Z",
  "etag": "\"abc\"",
  "last_modified": null,
  "extractor": 3
}
`

func TestPutWritesPythonBytes(t *testing.T) {
	s, dir := open(t)
	if err := s.Put("/a/", sample("https://docs.stackit.cloud/a/", "en")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "pages/a/index.json"); got != wantPageFile {
		t.Errorf("page file differs from Python's:\n%s\nwant:\n%s", got, wantPageFile)
	}
}

func TestGetReadsPythonFile(t *testing.T) {
	_, dir := open(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll("pages/a", dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("pages/a/index.json", []byte(wantPageFile), filePerm); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.Get("/a")
	if err != nil || got == nil {
		t.Fatalf("Get = %v, %v", got, err)
	}
	if got.ETag != `"abc"` || got.LastModified != "" || got.Extractor != 3 || got.Page.Sections[1].Links[0] != "https://example.test/" {
		t.Errorf("got %+v", got)
	}
}

func TestRoundTripAndAbsent(t *testing.T) {
	s, _ := open(t)
	if got, err := s.Get("/nope/"); got != nil || err != nil {
		t.Fatalf("absent page = %v, %v; want nil, nil", got, err)
	}
	in := sample("https://docs.stackit.cloud/a/", "en")
	if err := s.Put("/a/", in); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("/a/")
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if got.Page.Sections[0].Links == nil || len(got.Page.Sections[0].Links) != 0 {
		t.Errorf("nil links must come back as empty, got %#v", got.Page.Sections[0].Links)
	}
	if got.ETag != in.ETag || got.Retrieved != in.Retrieved || *got.Page.LastUpdated != "2026-01-02" || got.Page.Title != in.Page.Title {
		t.Errorf("round trip lost data: %+v", got)
	}
	// "/a" and "/a/" are one page.
	if g2, _ := s.Get("/a"); g2 == nil || g2.Page.URL != in.Page.URL {
		t.Errorf("/a and /a/ differ")
	}
}

func TestNilCollectionsEncodeEmpty(t *testing.T) {
	s, dir := open(t)
	if err := s.Put("/e/", lookup.Stored{Page: contract.Page{URL: "u", Lang: "en", Title: "t"}}); err != nil {
		t.Fatal(err)
	}
	got := read(t, dir, "pages/e/index.json")
	for _, bad := range []string{"\"alternates\": null", "\"sections\": null"} {
		if strings.Contains(got, bad) {
			t.Errorf("contains %q:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, `"alternates": {}`) || !strings.Contains(got, `"sections": []`) {
		t.Errorf("want {} and []:\n%s", got)
	}
}

func TestPathSafety(t *testing.T) {
	s, dir := open(t)
	for _, p := range []string{"", "a/b", "/a/../b", "/..", "/a/./b", "/./", `/a\b`, "/a/.."} {
		if err := s.Put(p, lookup.Stored{}); !errors.Is(err, lookup.ErrUnsafePath) {
			t.Errorf("Put(%q) = %v, want lookup.ErrUnsafePath", p, err)
		}
		if _, err := s.Get(p); !errors.Is(err, lookup.ErrUnsafePath) {
			t.Errorf("Get(%q) = %v, want lookup.ErrUnsafePath", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "b")); err == nil {
		t.Error("something was written outside the store")
	}
}

// Paths are raw, as in the sitemap: %2E%2E is a directory name, not a traversal.
func TestPercentEncodedDotsAreAnOrdinaryName(t *testing.T) {
	s, dir := open(t)
	if err := s.Put("/a/%2E%2E/b/", lookup.Stored{Retrieved: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "a", "%2E%2E", "b", "index.json")); err != nil {
		t.Error(err)
	}
	if got, err := s.Get("/a/%2E%2E/b/"); err != nil || got == nil || got.Retrieved != "x" {
		t.Errorf("Get = %+v, %v", got, err)
	}
}

func TestSymlinkCannotEscape(t *testing.T) {
	s, dir := open(t)
	outside := filepath.Join(filepath.Dir(dir), "outside")
	if err := os.Mkdir(outside, dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pages"), dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../outside", filepath.Join(dir, "pages", "evil")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if err := s.Put("/evil/", sample("u", "en")); err == nil {
		t.Error("Put through an escaping symlink succeeded")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote outside the store: %v", entries)
	}
}

func TestAllByURLLocaleSortedIncludingRoot(t *testing.T) {
	s, _ := open(t)
	put := func(p, url, contentLang string) {
		t.Helper()
		if err := s.Put(p, sample(url, contentLang)); err != nil {
			t.Fatal(err)
		}
	}
	put("/", "root", "en")
	put("/b/", "en-b", "en")
	put("/a/b/", "en-a-b", "en")
	put("/a-b/", "en-a-dash-b", "en")
	put("/a/", "en-a", "en")
	put("/de/", "de-root", "de")
	put("/de/x/", "de-x", "de")
	put("/de/fallback/", "de-fallback-english", "en") // content en, URL de: belongs to de
	put("/deutsch/", "en-deutsch", "en")              // prefix lookalike, not /de/

	urls := func(lang string) []string {
		t.Helper()
		all, err := s.All(lang)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, st := range all {
			out = append(out, st.Page.URL)
		}
		return out
	}
	// Path order, component by component, as the Python reference's sorted(rglob): a directory
	// "b" sorts before the file "index.json" beside it, so "/a/b/" comes before "/a/", the
	// whole "/a/" subtree before "/a-b/", and the root page ("index.json" in pages/) after
	// every directory whose name sorts below "index.json".
	wantEN := "en-a-b,en-a,en-a-dash-b,en-b,en-deutsch,root"
	if got := strings.Join(urls("en"), ","); got != wantEN {
		t.Errorf("en = %s\nwant %s", got, wantEN)
	}
	wantDE := "de-fallback-english,de-root,de-x"
	if got := strings.Join(urls("de"), ","); got != wantDE {
		t.Errorf("de = %s\nwant %s", got, wantDE)
	}
}

// Python once built "/./" for the root page and failed to read it back.
func TestRootPage(t *testing.T) {
	s, dir := open(t)
	if err := s.Put("/", sample("https://docs.stackit.cloud/", "en")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "pages/index.json"); !strings.Contains(got, `"url": "https://docs.stackit.cloud/"`) {
		t.Errorf("root page not at pages/index.json:\n%s", got)
	}
	if got, err := s.Get("/"); err != nil || got == nil {
		t.Fatalf("Get(/) = %v, %v", got, err)
	}
	if all, err := s.All("en"); err != nil || len(all) != 1 {
		t.Fatalf("All(en) = %v, %v", all, err)
	}
}

func TestAllEmptyStore(t *testing.T) {
	s, _ := open(t)
	if all, err := s.All("en"); err != nil || len(all) != 0 {
		t.Errorf("All on empty store = %v, %v", all, err)
	}
}

func TestCatalogueAndCrawl(t *testing.T) {
	s, dir := open(t)
	if c, r, err := s.Catalogue(); c != nil || r != "" || err != nil {
		t.Fatalf("absent catalogue = %v %q %v", c, r, err)
	}
	if c, err := s.Crawl(); c != nil || err != nil {
		t.Fatalf("absent crawl = %v %v", c, err)
	}
	cat := contract.Catalogue{
		Entries:  []contract.CatalogueEntry{{URL: "https://docs.stackit.cloud/a/", Path: "/a/", Lang: "en"}},
		Excluded: nil,
	}
	if err := s.PutCatalogue(cat, "2026-12-15T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.PutCrawl(lookup.Crawl{Started: "2026-12-15T10:00:00Z", Complete: true, Langs: []string{"de", "en"}}); err != nil {
		t.Fatal(err)
	}
	wantCat := `{
  "retrieved": "2026-12-15T10:00:00Z",
  "entries": [
    {
      "url": "https://docs.stackit.cloud/a/",
      "path": "/a/",
      "lang": "en"
    }
  ],
  "excluded": []
}
`
	if got := read(t, dir, "catalogue.json"); got != wantCat {
		t.Errorf("catalogue.json:\n%s", got)
	}
	wantCrawl := "{\n  \"started\": \"2026-12-15T10:00:00Z\",\n  \"complete\": true,\n  \"langs\": [\n    \"de\",\n    \"en\"\n  ]\n}\n"
	if got := read(t, dir, "crawl.json"); got != wantCrawl {
		t.Errorf("crawl.json:\n%s", got)
	}
	gotCat, retrieved, err := s.Catalogue()
	if err != nil || gotCat == nil || retrieved != "2026-12-15T10:00:00Z" || len(gotCat.Entries) != 1 || gotCat.Entries[0] != cat.Entries[0] {
		t.Errorf("catalogue = %+v %q %v", gotCat, retrieved, err)
	}
	if c, err := s.Crawl(); err != nil || c == nil || !c.Complete || c.Started != "2026-12-15T10:00:00Z" || !slices.Equal(c.Langs, []string{"de", "en"}) {
		t.Errorf("crawl = %+v %v", c, err)
	}
}

func TestCrawlWithoutLangsEncodesEmptyList(t *testing.T) {
	s, dir := open(t)
	if err := s.PutCrawl(lookup.Crawl{Started: "t"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, "crawl.json"); !strings.Contains(got, `"langs": []`) {
		t.Errorf("crawl.json:\n%s", got)
	}
}

// A crawl.json written before langs existed still reads, and covers no language.
func TestCrawlFromBeforeLangsReadsAsCoveringNone(t *testing.T) {
	s, dir := open(t)
	old := "{\n  \"started\": \"2026-12-15T10:00:00Z\",\n  \"complete\": true\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "crawl.json"), []byte(old), filePerm); err != nil {
		t.Fatal(err)
	}
	c, err := s.Crawl()
	if err != nil || c == nil || !c.Complete || len(c.Langs) != 0 {
		t.Errorf("crawl = %+v %v", c, err)
	}
}

func TestCorruptFileIsAnError(t *testing.T) {
	s, dir := open(t)
	if err := os.WriteFile(filepath.Join(dir, "crawl.json"), []byte("{nope"), filePerm); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Crawl(); err == nil || c != nil {
		t.Errorf("corrupt crawl.json = %v, %v; want an error", c, err)
	}
}

func TestFailedWriteLeavesNoTempFileAndKeepsOld(t *testing.T) {
	s, dir := open(t)
	// pages/x/index.json is a non-empty directory, so the final rename must fail.
	blocker := filepath.Join(dir, "pages", "x", "index.json")
	if err := os.MkdirAll(blocker, dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocker, "keep"), nil, filePerm); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("/x/", sample("u", "en")); err == nil {
		t.Fatal("Put over a directory succeeded")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "pages", "x"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("temp file %s left behind", e.Name())
		}
	}
}

func TestSuccessfulWriteLeavesNoTempFile(t *testing.T) {
	s, dir := open(t)
	if err := s.Put("/a/", sample("u", "en")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "pages", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "index.json" {
		t.Errorf("dir holds %v", entries)
	}
}

func TestConcurrentPuts(t *testing.T) {
	s, _ := open(t)
	const n = 64
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Siblings share the parent dir "/shared/"; every goroutine also rewrites one hot page.
			p := fmt.Sprintf("/shared/p%02d/", i)
			errs <- s.Put(p, sample("u-"+p, "en"))
			errs <- s.Put("/shared/hot/", sample("hot", "en"))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	all, err := s.All("en")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != n+1 {
		t.Errorf("All = %d pages, want %d", len(all), n+1)
	}
}

func TestDefaultRoot(t *testing.T) {
	t.Setenv("STAXDOCS_CACHE", "/explicit/cache")
	if got, err := DefaultRoot(); err != nil || got != "/explicit/cache" {
		t.Errorf("STAXDOCS_CACHE: %q %v", got, err)
	}

	// Expected paths are built with filepath.Join: Windows uses `\\` and reads the home
	// directory from USERPROFILE, not HOME (seen on the first windows-latest CI run).
	home := filepath.Join(string(filepath.Separator), "home", "u")
	xdg := filepath.Join(string(filepath.Separator), "xdg")
	t.Setenv("STAXDOCS_CACHE", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", xdg)
	want := filepath.Join(xdg, "staxdocs")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(home, "Library", "Caches", "staxdocs") // macOS ignores XDG, as the Python does
	}
	if got, err := DefaultRoot(); err != nil || got != want {
		t.Errorf("with XDG: %q %v; want %q", got, err, want)
	}

	t.Setenv("XDG_CACHE_HOME", "")
	want = filepath.Join(home, ".cache", "staxdocs")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(home, "Library", "Caches", "staxdocs")
	}
	if got, err := DefaultRoot(); err != nil || got != want {
		t.Errorf("without XDG: %q %v; want %q", got, err, want)
	}
}

func TestOpenFailsOnFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, filePerm); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f); err == nil {
		t.Error("Open on a regular file succeeded")
	}
}
