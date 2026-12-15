package cli

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
)

func TestText(t *testing.T) {
	updated := "2026-11-02"
	empty := ""
	cases := []struct {
		name   string
		result any
		want   string
	}{
		{"find hits", contract.FindResult{Query: "q", Lang: "en", Hits: []contract.Hit{
			{Title: "T1", Section: "S1", URL: "u1", Snippet: "one"},
			{Title: "T2", Section: "S2", URL: "u2", Snippet: "two\n"},
		}}, "T1 — S1\n  u1\n  one\n\nT2 — S2\n  u2\n  two\n"},
		{"find no hit", contract.FindResult{Query: "it's", Lang: "de", Index: contract.IndexState{Pages: 7},
			Hits: []contract.Hit{}}, "no match for \"it's\" in 7 indexed de pages\n"},
		{"outline", contract.OutlineResult{Title: "Page", URL: "u", Retrieved: "2026-12-15", LastUpdated: &updated,
			Sections: []contract.OutlineEntry{{Anchor: "_top", Heading: "Page", Level: 1}, {Anchor: "a", Heading: "A", Level: 2},
				{Anchor: "b", Heading: "B", Level: 3}}},
			"Page\nurl: u\nretrieved: 2026-12-15\nlast updated: 2026-11-02\n\nPage  #_top\n  A  #a\n    B  #b\n"},
		{"outline without last updated", contract.OutlineResult{Title: "P", URL: "u", Retrieved: "r", LastUpdated: &empty},
			"P\nurl: u\nretrieved: r\n\n"}, // "\n".join(head + [""] + []) + "\n"
		{"section", contract.SectionResult{Title: "T", URL: "u#a", Section: "A", Retrieved: "r",
			Markdown: "body", Links: []string{"l1", "l2"}},
			"title: T\nurl: u#a\nsection: A\nretrieved: r\nlink: l1\nlink: l2\n\nbody\n"},
		{"section with last updated", contract.SectionResult{Title: "T", URL: "u#a", Section: "A", Retrieved: "r",
			LastUpdated: &updated, Markdown: "body", Links: []string{"l1"}},
			"title: T\nurl: u#a\nsection: A\nretrieved: r\nlast updated: 2026-11-02\nlink: l1\n\nbody\n"},
		{"index", contract.IndexResult{Langs: []string{"en", "de"}, Catalogue: 9, Fetched: 3, Unchanged: 2, Skipped: 1,
			Missing: []string{"m1"}, Failed: []contract.Failure{{URL: "f1", Error: "HTTP 500 after 3 attempts"}}, Seconds: 12},
			"en+de: 9 pages, 3 fetched, 2 unchanged, 1 excluded by robots.txt, 1 missing, 1 failed, 12.0s\n" +
				"missing: m1\nfailed: f1: HTTP 500 after 3 attempts\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := text(c.result)
			if err != nil || got != c.want {
				t.Fatalf("got %q (%v)\nwant %q", got, err, c.want)
			}
		})
	}
	if _, err := text(42); err == nil {
		t.Fatal("text of an unknown result must fail")
	}
}

func TestPyQuote(t *testing.T) {
	cases := map[string]string{"a": "'a'", "it's": `"it's"`, `'"`: `'\'"'`, "a\\b": `'a\\b'`, "a\nb": `'a\nb'`,
		"Schlüssel": "'Schlüssel'", "\x01": `'\x01'`}
	for in, want := range cases {
		if got := pyQuote(in); got != want {
			t.Errorf("pyQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func ip(n int) *int { return &n }

func fp(f float64) *float64 { return &f }

func TestEmitterText(t *testing.T) {
	progress := func(done int, eta *float64) lookup.Event {
		return lookup.Event{Type: "progress", Lang: "en", Done: ip(done), Total: ip(10), Failed: ip(1), ETASeconds: eta}
	}
	cases := []struct {
		name string
		tty  bool
		evs  []lookup.Event
		want string
	}{
		{"progress", false, []lookup.Event{progress(2, nil), progress(3, fp(0)), progress(4, fp(5.9)), progress(5, fp(75))},
			"fetched 2/10 en, 1 failed\nfetched 3/10 en, 1 failed\nfetched 4/10 en, 1 failed, ~5s left\n" +
				"fetched 5/10 en, 1 failed, ~1m15s left\n"},
		{"tty redraws, then ends the line", true, []lookup.Event{progress(2, nil), progress(3, fp(60)), {Type: "done"}},
			"\r\x1b[Kfetched 2/10 en, 1 failed\r\x1b[Kfetched 3/10 en, 1 failed, ~1m00s left\n"},
		{"tty line ended before another event", true, []lookup.Event{progress(2, nil), {Type: "error", Message: "boom"}},
			"\r\x1b[Kfetched 2/10 en, 1 failed\nerror: boom\n"},
		{"events", false, []lookup.Event{
			{Type: "partial-index", Message: "index is partial (3 of 9 pages)", Hint: "staxdocs index"},
			{Type: "retry", URL: "u", Attempt: 2, Message: "HTTP 429"},
			{Type: "skipped"},
			{Type: "done"},
		}, "note: index is partial (3 of 9 pages). Build the full index with: staxdocs index\n" +
			"retry 2: u: HTTP 429\nskipped: \n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			em := newEmitter(&b, false, c.tty)
			for _, ev := range c.evs {
				em.emit(ev)
			}
			if b.String() != c.want {
				t.Fatalf("got %q\nwant %q", b.String(), c.want)
			}
		})
	}
}

func TestEmitterJSONIsJSONLinesAndIgnoresTTY(t *testing.T) {
	var b bytes.Buffer
	em := newEmitter(&b, true, true)
	em.emit(lookup.Event{Type: "progress", Lang: "de", Done: ip(1), Total: ip(2), Failed: ip(0)})
	em.emit(lookup.Event{Type: "error", Message: "a <b> & c"})
	em.emit(lookup.Event{Type: "done"})
	want := `{"type":"progress","lang":"de","done":1,"total":2,"failed":0,"eta_seconds":null}` + "\n" +
		`{"type":"error","message":"a <b> & c"}` + "\n" + `{"type":"done"}` + "\n"
	if b.String() != want {
		t.Fatalf("got %q\nwant %q", b.String(), want)
	}
}

func TestEmitterIsSafeForConcurrentUse(t *testing.T) {
	var b bytes.Buffer
	em := newEmitter(&b, true, false)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { em.emit(lookup.Event{Type: "retry", URL: "u", Attempt: 1, Message: "HTTP 503"}) })
	}
	wg.Wait()
	if lines := strings.Count(b.String(), `{"type":"retry","url":"u","attempt":1,"message":"HTTP 503"}`+"\n"); lines != 50 {
		t.Fatalf("%d whole lines, want 50", lines)
	}
}
