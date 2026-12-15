package cli

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/kevin-burns/staxdocs/contract"
)

// text is a result without --json: the same fields as the JSON shape, as python/staxdocs/cli.py
// prints them (contract §4).
func text(result any) (string, error) {
	switch r := result.(type) {
	case contract.FindResult:
		var lines []string
		for _, h := range r.Hits {
			lines = append(lines, h.Title+" — "+h.Section, "  "+h.URL, "  "+h.Snippet, "")
		}
		if len(r.Hits) == 0 {
			lines = append(lines, fmt.Sprintf("no match for %s in %d indexed %s pages",
				pyQuote(r.Query), r.Index.Pages, r.Lang))
		}
		return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n", nil
	case contract.OutlineResult:
		lines := []string{r.Title, "url: " + r.URL, "retrieved: " + r.Retrieved}
		if r.LastUpdated != nil && *r.LastUpdated != "" {
			lines = append(lines, "last updated: "+*r.LastUpdated)
		}
		lines = append(lines, "")
		for _, s := range r.Sections {
			lines = append(lines, strings.Repeat("  ", max(s.Level-1, 0))+s.Heading+"  #"+s.Anchor)
		}
		return strings.Join(lines, "\n") + "\n", nil
	case contract.SectionResult:
		lines := []string{"title: " + r.Title, "url: " + r.URL, "section: " + r.Section,
			"retrieved: " + r.Retrieved}
		if r.LastUpdated != nil && *r.LastUpdated != "" {
			lines = append(lines, "last updated: "+*r.LastUpdated)
		}
		for _, u := range r.Links {
			lines = append(lines, "link: "+u)
		}
		lines = append(lines, "", r.Markdown)
		return strings.Join(lines, "\n") + "\n", nil
	case contract.IndexResult:
		seconds, err := r.Seconds.MarshalJSON() // Python's str(float), as the reference prints it
		if err != nil {
			return "", err
		}
		lines := []string{fmt.Sprintf(
			"%s: %d pages, %d fetched, %d unchanged, %d excluded by robots.txt, %d missing, %d failed, %ss",
			strings.Join(r.Langs, "+"), r.Catalogue, r.Fetched, r.Unchanged, r.Skipped,
			len(r.Missing), len(r.Failed), seconds)}
		for _, u := range r.Missing {
			lines = append(lines, "missing: "+u)
		}
		for _, f := range r.Failed {
			lines = append(lines, "failed: "+f.URL+": "+f.Error)
		}
		return strings.Join(lines, "\n") + "\n", nil
	}
	return "", fmt.Errorf("cli: no text form for %T", result)
}

// pyQuote is Python's repr() of a str, as the reference's {query!r} and argparse's messages
// print it. A copy of internal/lookup's unexported helper of the same name.
func pyQuote(s string) string {
	q := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(q):
			b.WriteByte('\\')
			b.WriteByte(q)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == ' ' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte(q)
	return b.String()
}
