package lookup

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/kevin-burns/staxdocs/contract"
)

// date is the YYYY-MM-DD part of a stored RFC 3339 datetime.
func date(stamp string) string {
	if len(stamp) < 10 {
		return stamp
	}
	return stamp[:10]
}

// round1 is Python's round(x, 1): correct decimal rounding of the binary value.
func round1(x float64) float64 {
	v, err := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
	if err != nil {
		return x // unreachable: FormatFloat output always parses
	}
	return v
}

func urlPath(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return parsed.Path
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func anchorURL(p contract.Page, s contract.Section) string {
	if s.Anchor == "_top" {
		return p.URL
	}
	return p.URL + "#" + s.Anchor
}

// findSection: an anchor (with or without #) first, then a heading, case-insensitively.
func findSection(secs []contract.Section, which string) int {
	want := strings.TrimPrefix(which, "#")
	for i, s := range secs {
		if s.Anchor == want {
			return i
		}
	}
	folded := fold(want)
	for i, s := range secs {
		if strings.EqualFold(fold(s.Heading), folded) {
			return i
		}
	}
	return -1
}

// fold approximates Python's str.casefold for EqualFold: simple folding plus ß -> ss, the
// full folding German headings need. Other full foldings (ligatures, İ) are not applied.
func fold(s string) string { return strings.NewReplacer("ß", "ss", "ẞ", "ss").Replace(s) }

// pyQuote is Python's repr() of a str, as the reference's {which!r} prints it.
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
