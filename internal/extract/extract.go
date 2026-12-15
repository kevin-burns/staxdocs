// Package extract turns a docs.stackit.cloud page (Starlight HTML) into a contract.Page
// (contract §2). It is the only package that knows STACKIT's markup; a site redesign
// should break this package and nothing else. When this code and contract/README.md
// disagree, the contract wins.
package extract

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/urlref"
)

// Error is a page that does not have the shape contract §2 describes.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func fail(format string, a ...any) error { return &Error{fmt.Sprintf(format, a...)} }

// ASCII whitespace only (contract §2.4): U+00A0 is not whitespace.
var ws = regexp.MustCompile(`[ \t\n\r\f]+`)

const asciiWS = " \t\n\r\f"

func collapse(s string) string { return strings.Trim(ws.ReplaceAllString(s, " "), asciiWS) }

var (
	droppedTags = set("script", "style", "svg", "link", "template", "button")
	inlineTags  = set("a", "strong", "b", "em", "i", "code", "span", "time", "kbd", "abbr", "sup", "sub",
		"small", "mark", "s", "del", "ins", "u", "q", "cite", "dfn", "var", "samp", "br", "img",
		"starlight-image-zoom-zoomable")
	headings    = map[string]int{"h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}
	layoutLists = []string{"release-note-list", "release-note-group-list", "faq-group-list"}
	alerts      = [][2]string{{"astro-aside--warning", "WARNING"}, {"astro-aside--danger", "CAUTION"}, {"astro-aside--success", "TIP"}}
	alignments  = [][2]string{{"left", ":---"}, {"center", ":---:"}, {"right", "---:"}}
)

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// Page extracts one page. url is the page URL after redirects.
func Page(markup string, url string) (contract.Page, error) {
	doc, err := parse(strings.NewReader(markup))
	if err != nil {
		return contract.Page{}, fail("%s: %v", url, err)
	}
	main := doc.find(func(n *node) bool { return n.tag == "main" })
	var content *node
	if main != nil {
		// Inside <main> only: live pages carry two more of these in feedback modals.
		content = main.find(func(n *node) bool { return n.tag == "div" && n.hasClass("sl-markdown-content") })
	}
	if content == nil {
		return contract.Page{}, fail("%s: no div.sl-markdown-content inside <main>", url)
	}
	h1 := main.find(func(n *node) bool { return n.tag == "h1" && n.attr("id") == "_top" })
	if h1 == nil {
		return contract.Page{}, fail("%s: no h1#_top", url)
	}
	lang := main.attr("lang")
	if lang != "en" && lang != "de" {
		return contract.Page{}, fail("%s: <main lang=%q>, expected en or de", url, lang)
	}
	title := collapse(h1.text())
	var lastUpdated *string
	if p := main.find(func(n *node) bool { return n.tag == "p" && n.hasClass("last-updated") }); p != nil {
		if t := p.find(func(n *node) bool { return n.tag == "time" }); t != nil && t.has("datetime") {
			v := t.attr("datetime")
			lastUpdated = &v
		}
	}
	alternates := map[string]string{}
	for _, l := range doc.all(func(n *node) bool { return n.tag == "link" && n.attr("rel") == "alternate" }) {
		if hl := l.attr("hreflang"); l.has("hreflang") && hl != "x-default" {
			alternates[hl] = l.attr("href")
		}
	}
	return contract.Page{
		URL: url, Lang: lang, Title: title, LastUpdated: lastUpdated, Alternates: alternates,
		Sections: sections(content, url, title),
	}, nil
}

func sections(content *node, url, title string) []contract.Section {
	releaseNotes(content)
	type group struct {
		b     boundary
		nodes []any
	}
	groups := []*group{{b: boundary{"_top", title, 1}}}
	for _, child := range content.children {
		for _, piece := range lift(child) {
			if b, ok := piece.(boundary); ok {
				groups = append(groups, &group{b: b})
			} else {
				g := groups[len(groups)-1]
				g.nodes = append(g.nodes, piece)
			}
		}
	}
	out := make([]contract.Section, 0, len(groups))
	for _, g := range groups {
		r := &renderer{pageURL: url, links: []string{}}
		out = append(out, contract.Section{
			Anchor: g.b.anchor, Heading: g.b.heading, Level: g.b.level,
			Markdown: strings.Join(r.blocks(g.nodes), "\n\n"), Links: r.links,
		})
	}
	return out
}

// releaseNotes moves a release note's badges and date to a first line after its heading,
// `*feature · 2026-11-20*` (contract §2.2), so they are filed with the note.
func releaseNotes(content *node) {
	for _, art := range content.all(func(n *node) bool { return n.tag == "article" && n.hasClass("release-note") }) {
		top := art.find(func(n *node) bool { return n.hasClass("release-note__top") })
		if top == nil {
			continue
		}
		badges := top.find(func(n *node) bool { return n.hasClass("release-note__badges") })
		date := top.find(func(n *node) bool { return n.tag == "time" && n.hasClass("release-note__date") })
		var words []string
		if badges != nil {
			for _, b := range badges.elements() {
				words = append(words, collapse(b.text()))
			}
		}
		if date != nil && date.attr("datetime") != "" {
			d := date.attr("datetime")
			if len(d) > 10 {
				d = d[:10]
			}
			words = append(words, d)
		}
		for _, n := range []*node{badges, date} {
			if n != nil {
				remove(n)
			}
		}
		var kept []string
		for _, w := range words {
			if w != "" {
				kept = append(kept, w)
			}
		}
		if len(words) > 0 {
			line := &node{tag: "p", attrs: map[string]string{}, parent: top}
			line.children = []any{&node{tag: "em", attrs: map[string]string{}, children: []any{strings.Join(kept, " · ")}, parent: line}}
			top.children = append(top.children, line)
		}
	}
}

func remove(n *node) {
	p := n.parent
	for i, c := range p.children {
		if c == any(n) {
			p.children = append(p.children[:i], p.children[i+1:]...)
			return
		}
	}
}

func dropped(n *node) bool {
	return droppedTags[n.tag] || n.hasClass("sr-only") || n.has("data-pagefind-ignore") ||
		(n.tag == "a" && n.hasClass("sl-anchor-link"))
}

func indent(block string, width int) string {
	pad := strings.Repeat(" ", width)
	lines := strings.Split(block, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

func startOf(n *node) int {
	if v, err := strconv.Atoi(n.attr("start")); err == nil && v != 0 {
		return v
	}
	return 1
}

// ---- markdown ---------------------------------------------------------------------------

type renderer struct {
	pageURL string
	links   []string
}

func (r *renderer) blocks(nodes []any) []string {
	var out []string
	var inline strings.Builder
	flush := func() {
		if t := collapse(inline.String()); t != "" {
			out = append(out, t)
		}
		inline.Reset()
	}
	for _, c := range nodes {
		switch v := c.(type) {
		case string:
			inline.WriteString(v)
		case *node:
			switch {
			case dropped(v):
			case inlineTags[v.tag]:
				inline.WriteString(r.inline(v))
			default:
				flush()
				out = append(out, r.block(v)...)
			}
		}
	}
	flush()
	return out
}

func (r *renderer) block(n *node) []string {
	if _, ok := headings[n.tag]; ok || n.tag == "h1" {
		// Not a section boundary (no id, or inside a callout): bold text in place.
		if t := collapse(r.inlineChildren(n)); t != "" {
			return []string{"**" + t + "**"}
		}
		return nil
	}
	if n.tag == "ul" || n.tag == "ol" {
		for _, c := range layoutLists {
			if n.hasClass(c) {
				var out []string
				for _, li := range n.elements() {
					out = append(out, r.blocks(li.children)...)
				}
				return out
			}
		}
		return []string{r.list(n)}
	}
	switch {
	case n.tag == "table":
		return []string{r.table(n)}
	case n.tag == "div" && n.hasClass("expressive-code"):
		return []string{r.code(n)}
	case n.tag == "aside" && n.hasClass("astro-aside"):
		return []string{r.alert(n)}
	case n.tag == "starlight-tabs":
		return r.tabs(n)
	}
	return r.blocks(n.children)
}

func (r *renderer) inline(n *node) string {
	if dropped(n) {
		return ""
	}
	switch n.tag {
	case "code":
		return "`" + n.text() + "`"
	case "br":
		return "<br>"
	case "img":
		return "![" + collapse(n.attr("alt")) + "](" + urlref.Resolve(r.pageURL, n.attr("src")) + ")"
	}
	inner := r.inlineChildren(n)
	switch {
	case n.tag == "strong" || n.tag == "b":
		return "**" + inner + "**"
	case n.tag == "em" || n.tag == "i":
		return "*" + inner + "*"
	case n.tag == "a" && n.has("href"):
		href := urlref.Resolve(r.pageURL, n.attr("href"))
		if !containsStr(r.links, href) {
			r.links = append(r.links, href)
		}
		return "[" + collapse(inner) + "](" + href + ")"
	}
	return inner
}

// inlineChildren separates block elements inside inline context with spaces, so a link
// card's title and description do not run together.
func (r *renderer) inlineChildren(n *node) string {
	var b strings.Builder
	for _, c := range n.children {
		switch v := c.(type) {
		case string:
			b.WriteString(v)
		case *node:
			switch {
			case inlineTags[v.tag]:
				b.WriteString(r.inline(v))
			case !dropped(v):
				b.WriteString(" " + r.inlineChildren(v) + " ")
			}
		}
	}
	return b.String()
}

func (r *renderer) list(n *node) string {
	var items [][]string
	for _, li := range n.elements() {
		if li.tag == "li" {
			items = append(items, r.blocks(li.children))
		}
	}
	tight := true
	rendered := make([]string, 0, len(items))
	for i, item := range items {
		if len(item) > 1 {
			tight = false
		}
		marker := "- "
		if n.tag == "ol" {
			marker = strconv.Itoa(startOf(n)+i) + ". "
		}
		if len(item) == 0 {
			item = []string{""}
		}
		parts := []string{marker + indent(item[0], len(marker))[len(marker):]}
		if item[0] == "" {
			parts[0] = marker
		}
		for _, b := range item[1:] {
			parts = append(parts, indent(b, len(marker)))
		}
		rendered = append(rendered, strings.Join(parts, "\n\n"))
	}
	if tight {
		return strings.Join(rendered, "\n")
	}
	return strings.Join(rendered, "\n\n")
}

func (r *renderer) table(n *node) string {
	rows := n.all(func(e *node) bool { return e.tag == "tr" })
	if len(rows) == 0 {
		return ""
	}
	head := rows[0]
	for _, tr := range rows {
		if tr.parent != nil && tr.parent.tag == "thead" {
			head = tr
			break
		}
	}
	cells := func(tr *node) []*node {
		var out []*node
		for _, c := range tr.elements() {
			if c.tag == "th" || c.tag == "td" {
				out = append(out, c)
			}
		}
		return out
	}
	headerCells := cells(head)
	width := len(headerCells)
	row := func(cs []string) string {
		for len(cs) < width {
			cs = append(cs, "")
		}
		return "| " + strings.Join(cs, " | ") + " |"
	}
	var header, sep []string
	for _, c := range headerCells {
		header = append(header, r.cell(c))
		style := strings.ReplaceAll(c.attr("style"), " ", "")
		a := "---"
		for _, al := range alignments {
			if strings.Contains(style, "text-align:"+al[0]) {
				a = al[1]
				break
			}
		}
		sep = append(sep, a)
	}
	out := []string{row(header), row(sep)}
	for _, tr := range rows {
		if tr == head {
			continue
		}
		var cs []string
		for _, c := range cells(tr) {
			cs = append(cs, r.cell(c))
		}
		out = append(out, row(cs))
	}
	return strings.Join(out, "\n")
}

func (r *renderer) cell(n *node) string {
	bs := r.blocks(n.children)
	for i, b := range bs {
		bs[i] = strings.ReplaceAll(b, "\n", "<br>")
	}
	return strings.ReplaceAll(strings.Join(bs, "<br>"), "|", `\|`)
}

func (r *renderer) code(n *node) string {
	lang := ""
	if pre := n.find(func(e *node) bool { return e.tag == "pre" }); pre != nil {
		lang = pre.attr("data-language")
	}
	if lang == "plaintext" {
		lang = ""
	}
	lines := []string{"```" + lang}
	for _, line := range n.all(func(e *node) bool { return e.tag == "div" && e.hasClass("ec-line") }) {
		text := ""
		if c := line.find(func(e *node) bool { return e.tag == "div" && e.hasClass("code") }); c != nil {
			text = c.text()
		}
		lines = append(lines, strings.TrimSuffix(text, "\n"))
	}
	return strings.Join(append(lines, "```"), "\n")
}

func (r *renderer) alert(n *node) string {
	kind := "NOTE"
	for _, a := range alerts {
		if n.hasClass(a[0]) {
			kind = a[1]
			break
		}
	}
	out := []string{"> [!" + kind + "]"}
	for _, line := range strings.Split(strings.Join(r.blocks(n.children), "\n\n"), "\n") {
		if line == "" {
			out = append(out, ">")
		} else {
			out = append(out, "> "+line)
		}
	}
	return strings.Join(out, "\n")
}

func (r *renderer) tabs(n *node) []string {
	labels := tabLabels(n)
	var out []string
	for _, panel := range n.all(func(e *node) bool { return e.attr("role") == "tabpanel" }) {
		out = append(out, "**Tab: "+labels[panel.attr("aria-labelledby")]+"**")
		out = append(out, r.blocks(panel.children)...)
	}
	return out
}

func tabLabels(n *node) map[string]string {
	labels := map[string]string{}
	for _, t := range n.all(func(e *node) bool { return e.attr("role") == "tab" }) {
		labels[t.attr("id")] = collapse(t.text())
	}
	return labels
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
