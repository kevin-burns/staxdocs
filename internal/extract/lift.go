package extract

import "strconv"

// Contract §2.2: a heading with an id starts a section wherever it is nested, except
// inside a callout. Containers around it are split at the heading; each fragment keeps its
// tag and attributes, so a split tab panel repeats its label and a split <ol> continues
// its numbering through a `start` attribute.

type boundary struct {
	anchor, heading string
	level           int
}

func isAside(n *node) bool { return n.tag == "aside" && n.hasClass("astro-aside") }

func boundaryOf(n *node) (boundary, bool) {
	if lvl, ok := headings[n.tag]; ok && n.attr("id") != "" {
		return boundary{n.attr("id"), collapse(n.text()), lvl}, true
	}
	return boundary{}, false
}

func hasBoundary(n *node) bool {
	if _, ok := boundaryOf(n); ok {
		return true
	}
	if isAside(n) {
		return false
	}
	for _, c := range n.elements() {
		if hasBoundary(c) {
			return true
		}
	}
	return false
}

func boundaries(n *node) []boundary {
	if b, ok := boundaryOf(n); ok {
		return []boundary{b}
	}
	if isAside(n) {
		return nil
	}
	var out []boundary
	for _, c := range n.elements() {
		out = append(out, boundaries(c)...)
	}
	return out
}

func clone(n *node, extra map[string]string) *node {
	attrs := make(map[string]string, len(n.attrs)+len(extra))
	for k, v := range n.attrs {
		attrs[k] = v
	}
	for k, v := range extra {
		attrs[k] = v
	}
	return &node{tag: n.tag, attrs: attrs, parent: n.parent}
}

// hasContent: anything that would render. A heading wrapper's leftover after lifting is
// only its dropped anchor link, which must not count.
func hasContent(n *node) bool {
	for _, c := range n.children {
		switch v := c.(type) {
		case string:
			if trim(v) != "" {
				return true
			}
		case *node:
			if dropped(v) || v.attr("role") == "tablist" {
				continue
			}
			if len(v.children) == 0 || hasContent(v) {
				return true
			}
		}
	}
	return false
}

func trim(s string) string {
	for len(s) > 0 && isASCIISpace(s[0]) {
		s = s[1:]
	}
	for len(s) > 0 && isASCIISpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

func isASCIISpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// lift returns the pieces of one child: nodes, strings and boundaries, in document order.
func lift(c any) []any {
	n, ok := c.(*node)
	if !ok {
		return []any{c}
	}
	if b, ok := boundaryOf(n); ok {
		return []any{b}
	}
	if dropped(n) || !hasBoundary(n) {
		return []any{n}
	}
	if n.tag == "starlight-tabs" {
		return liftTabs(n)
	}
	var out []any
	cur := clone(n, nil)
	start := startOf(n)
	liCount := 0
	for _, child := range n.children {
		cn, isNode := child.(*node)
		isLI := isNode && cn.tag == "li"
		liIndex := liCount
		if isLI {
			liCount++
		}
		for _, piece := range lift(child) {
			if b, ok := piece.(boundary); ok {
				if hasContent(cur) {
					out = append(out, cur)
				}
				out = append(out, b)
				// The rest of a split <li> keeps that item's number.
				number := start + liCount
				if isLI {
					number = start + liIndex
				}
				var extra map[string]string
				if n.tag == "ol" {
					extra = map[string]string{"start": strconv.Itoa(number)}
				}
				cur = clone(n, extra)
			} else {
				cur.children = append(cur.children, piece)
			}
		}
	}
	if hasContent(cur) {
		out = append(out, cur)
	}
	return out
}

// liftTabs: in tabs that contain sections, every panel after the first also starts a
// section headed by its tab label; every fragment keeps the tab list so labels resolve.
func liftTabs(tabs *node) []any {
	var tablist []any
	var panels []*node
	for _, c := range tabs.elements() {
		if c.attr("role") == "tablist" || c.find(func(e *node) bool { return e.attr("role") == "tablist" }) != nil {
			tablist = append(tablist, c)
		}
		if c.attr("role") == "tabpanel" {
			panels = append(panels, c)
		}
	}
	labels := tabLabels(tabs)
	level := 6
	for _, p := range panels {
		for _, b := range boundaries(p) {
			level = min(level, b.level)
		}
	}
	fresh := func() *node {
		c := clone(tabs, nil)
		c.children = append(c.children, tablist...)
		return c
	}
	var out []any
	cur := fresh()
	for i, panel := range panels {
		pieces := lift(panel)
		if i > 0 {
			pieces = append([]any{boundary{panel.attr("id"), labels[panel.attr("aria-labelledby")], level}}, pieces...)
		}
		for _, piece := range pieces {
			if b, ok := piece.(boundary); ok {
				if hasContent(cur) {
					out = append(out, cur)
				}
				out = append(out, b)
				cur = fresh()
			} else {
				cur.children = append(cur.children, piece)
			}
		}
	}
	if hasContent(cur) {
		out = append(out, cur)
	}
	return out
}
