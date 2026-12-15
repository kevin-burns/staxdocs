// Package catalogue turns the sitemap and robots.txt into the list of pages to index
// (contract §1). It does no I/O of its own: Load takes a fetch function.
package catalogue

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/urlref"
)

const (
	Base         = "https://docs.stackit.cloud"
	SitemapIndex = Base + "/sitemap-index.xml"
	RobotsURL    = Base + "/robots.txt"
)

// Fetch returns the body of a URL.
type Fetch func(url string) ([]byte, error)

// Load reads robots.txt, the sitemap index and every sitemap it names.
func Load(fetch Fetch) (contract.Catalogue, error) {
	cat := contract.Catalogue{Entries: []contract.CatalogueEntry{}, Excluded: []string{}}
	robotsBody, err := fetch(RobotsURL)
	if err != nil {
		return cat, err
	}
	robots := ParseRobots(string(robotsBody))
	indexBody, err := fetch(SitemapIndex)
	if err != nil {
		return cat, err
	}
	var index struct {
		Sitemaps []struct {
			Loc string `xml:"loc"`
		} `xml:"sitemap"`
	}
	if err := xml.Unmarshal(indexBody, &index); err != nil {
		return cat, fmt.Errorf("%s: %w", SitemapIndex, err)
	}
	for _, sm := range index.Sitemaps {
		body, err := fetch(strings.TrimSpace(sm.Loc))
		if err != nil {
			return cat, err
		}
		var set struct {
			URLs []struct {
				Loc string `xml:"loc"`
			} `xml:"url"`
		}
		if err := xml.Unmarshal(body, &set); err != nil {
			return cat, fmt.Errorf("%s: %w", sm.Loc, err)
		}
		for _, u := range set.URLs {
			loc := strings.TrimSpace(u.Loc)
			if loc == "" {
				continue
			}
			path := urlref.Path(loc) // as written: %-escapes are kept (contract §1.4)
			if path == "" {
				path = "/"
			}
			if robots.Allowed(path) {
				cat.Entries = append(cat.Entries, contract.CatalogueEntry{URL: loc, Path: path, Lang: LangOf(path)})
			} else {
				cat.Excluded = append(cat.Excluded, path)
			}
		}
	}
	return cat, nil
}

// LangOf is the URL locale: /de/... is German, everything else English.
func LangOf(path string) string {
	if strings.HasPrefix(path, "/de/") {
		return "de"
	}
	return "en"
}

type rule struct {
	prefix string
	allow  bool
}

// Robots holds the User-agent: * rules of a robots.txt (RFC 9309): plain prefixes, the
// longest match wins, a tie goes to Allow, blank lines do not end a group. Wildcards are
// not supported; docs.stackit.cloud uses none (measured 2026-12-15).
type Robots struct{ rules []rule }

func ParseRobots(text string) Robots {
	var r Robots
	var agents []string
	inRules := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line, _, _ := strings.Cut(raw, "#")
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "user-agent":
			if inRules {
				agents, inRules = nil, false
			}
			agents = append(agents, value)
		case "allow", "disallow":
			inRules = true
			if value != "" && contains(agents, "*") {
				r.rules = append(r.rules, rule{value, key == "allow"})
			}
		}
	}
	return r
}

func (r Robots) Allowed(path string) bool {
	best, verdict := -1, true
	for _, rl := range r.rules {
		if strings.HasPrefix(path, rl.prefix) && (len(rl.prefix) > best || (len(rl.prefix) == best && rl.allow)) {
			best, verdict = len(rl.prefix), rl.allow
		}
	}
	return verdict
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
