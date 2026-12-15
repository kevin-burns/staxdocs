// Package index ranks sections (contract §7). It does no I/O: Build turns stored pages into
// an Index, which the store persists, so `find` scores without reading every page file.
package index

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kevin-burns/staxdocs/contract"
)

// tokenRE is an explicit class, not \w: \w matches "_" and differs between Python and Go.
var tokenRE = regexp.MustCompile(`[0-9a-zà-öø-ÿſß]+`)

var (
	suffixesEN = []string{"ations", "ation", "ings", "ing", "als", "al", "ed", "es", "s", "e"}
	suffixesDE = []string{"ungen", "ung", "en", "er", "es", "e", "n", "s"}
	stopwords  = loadStopwords()
)

func loadStopwords() map[string]map[string]bool {
	var lists map[string][]string
	if err := json.Unmarshal(contract.StopwordsJSON, &lists); err != nil {
		panic("contract/stopwords.json: " + err.Error()) // embedded at build time; tests cover it
	}
	out := map[string]map[string]bool{}
	for lang, words := range lists {
		out[lang] = map[string]bool{}
		for _, w := range words {
			out[lang][w] = true
		}
	}
	return out
}

// Stem strips the first matching suffix, keeping at least 3 (EN) or 4 (DE) code points.
func Stem(word, lang string) string {
	suffixes, keep := suffixesEN, 3
	if lang != "en" {
		suffixes, keep = suffixesDE, 4
	}
	n := utf8.RuneCountInString(word)
	for _, s := range suffixes {
		if strings.HasSuffix(word, s) && n-utf8.RuneCountInString(s) >= keep {
			return strings.TrimSuffix(word, s)
		}
	}
	return word
}

// Tokens is contract §7.1.
func Tokens(text, lang string) []string {
	stop := stopwords[lang]
	var out []string
	for _, t := range tokenRE.FindAllString(strings.ToLower(text), -1) {
		if !stop[t] {
			out = append(out, Stem(t, lang))
		}
	}
	return out
}

// PathTokens: the URL path with -, / and _ read as spaces, /de removed (contract §7.2).
func PathTokens(url, lang string) []string {
	path := url
	if _, rest, ok := strings.Cut(url, "://"); ok {
		path = "/"
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			path = rest[i:]
		}
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	if lang == "de" {
		path = strings.TrimPrefix(path, "/de")
	}
	return Tokens(strings.NewReplacer("-", " ", "/", " ", "_", " ").Replace(path), lang)
}
