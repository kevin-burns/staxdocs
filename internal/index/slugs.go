package index

import (
	"sort"

	"github.com/kevin-burns/staxdocs/contract"
)

// RankSlugs is contract §7.3: for a partial index, which unfetched pages to fetch first,
// by how many query tokens their path tokens contain, then fewer path tokens, then path.
func RankSlugs(query string, entries []contract.CatalogueEntry, lang string, limit int) []contract.CatalogueEntry {
	q := map[string]bool{}
	for _, t := range Tokens(query, lang) {
		q[t] = true
	}
	type scored struct {
		hits, words int
		e           contract.CatalogueEntry
	}
	var out []scored
	for _, e := range entries {
		words := PathTokens(e.URL, lang)
		hits := 0
		for _, w := range words {
			if q[w] {
				hits++
			}
		}
		if hits > 0 {
			out = append(out, scored{hits, len(words), e})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.hits != c.hits {
			return a.hits > c.hits
		}
		if a.words != c.words {
			return a.words < c.words
		}
		return a.e.Path < c.e.Path
	})
	if len(out) > limit {
		out = out[:limit]
	}
	res := make([]contract.CatalogueEntry, 0, len(out))
	for _, s := range out {
		res = append(res, s.e)
	}
	return res
}
