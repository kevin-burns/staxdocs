package index

import (
	"encoding/json"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

func page(t *testing.T, golden string) contract.Page {
	t.Helper()
	raw, err := testsite.Golden("extract/" + golden)
	if err != nil {
		t.Fatal(err)
	}
	var p contract.Page
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

type goldenHit struct {
	Title, URL, Section, Retrieved, Snippet string
	Level                                   int
	Score                                   float64
}

func hits(t *testing.T, golden string) (string, []goldenHit) {
	t.Helper()
	raw, err := testsite.Golden("cli/" + golden)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Query string
		Hits  []goldenHit
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r.Query, r.Hits
}

// The find goldens were produced by the Python reference; Go must rank the same pages to
// the same hits, scores included (contract §7.4).
func TestRankMatchesFindGoldens(t *testing.T) {
	cases := []struct {
		lang, pageGolden, findGolden string
		limit                        int
	}{
		{"en", "en-manage-notebooks.json", "find-en-create-a-notebook.json", 3},
		{"de", "de-rotate-notes-keys.json", "find-de-schluessel-rotieren.json", 2},
	}
	for _, c := range cases {
		t.Run(c.findGolden, func(t *testing.T) {
			ix := Build(c.lang, []Input{{Page: page(t, c.pageGolden), Retrieved: "2026-12-15"}})
			query, want := hits(t, c.findGolden)
			got := ix.Rank(query, c.limit)
			if len(got) != len(want) {
				t.Fatalf("%d hits, want %d: %+v", len(got), len(want), got)
			}
			for i, w := range want {
				g := got[i]
				if g.URL != w.URL || g.Heading != w.Section || g.Score != w.Score || g.Snippet != w.Snippet ||
					g.Level != w.Level || g.Title != w.Title || g.Retrieved != w.Retrieved {
					t.Errorf("hit %d\n got %+v\nwant %+v", i, g, w)
				}
			}
		})
	}
}

func TestStemCountsCodePoints(t *testing.T) {
	// "schlüs" + "sel": 9 code points, 10 bytes. "ungen" leaves "rechn" (5) >= 4.
	for word, want := range map[string]string{"sicherung": "sicher", "rechnungen": "rechn", "kosten": "kost", "über": "über"} {
		if got := Stem(word, "de"); got != want {
			t.Errorf("Stem(%q) = %q, want %q", word, got, want)
		}
	}
	if got := Stem("backups", "en"); got != "backup" {
		t.Errorf("Stem(backups) = %q", got)
	}
}

func TestSnippetCutsAtCodePoints(t *testing.T) {
	long := ""
	for len([]rune(long)) < 300 {
		long += "ü word "
	}
	s := Snippet(long)
	if n := len([]rune(s)); n > 242 {
		t.Errorf("snippet has %d code points", n)
	}
}
