package extract

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// node is a small mutable tree built from the HTML5 parse. Lifting section headings out of
// their containers (lift.go) clones containers with a subset of their children, which is
// awkward on html.Node's sibling links, so the parse is copied into this shape first.
// A child is either a *node or a text string.
type node struct {
	tag      string
	attrs    map[string]string
	children []any
	parent   *node
}

func (n *node) attr(k string) string { return n.attrs[k] }

func (n *node) has(k string) bool { _, ok := n.attrs[k]; return ok }

func (n *node) hasClass(c string) bool {
	for _, x := range strings.Fields(n.attrs["class"]) {
		if x == c {
			return true
		}
	}
	return false
}

func (n *node) elements() []*node {
	var out []*node
	for _, c := range n.children {
		if e, ok := c.(*node); ok {
			out = append(out, e)
		}
	}
	return out
}

// walk visits every descendant element in document order; fn returning false stops.
func (n *node) walk(fn func(*node) bool) bool {
	for _, e := range n.elements() {
		if !fn(e) || !e.walk(fn) {
			return false
		}
	}
	return true
}

func (n *node) find(pred func(*node) bool) *node {
	var hit *node
	n.walk(func(e *node) bool {
		if pred(e) {
			hit = e
			return false
		}
		return true
	})
	return hit
}

func (n *node) all(pred func(*node) bool) []*node {
	var out []*node
	n.walk(func(e *node) bool {
		if pred(e) {
			out = append(out, e)
		}
		return true
	})
	return out
}

func (n *node) text() string {
	var b strings.Builder
	for _, c := range n.children {
		switch v := c.(type) {
		case string:
			b.WriteString(v)
		case *node:
			b.WriteString(v.text())
		}
	}
	return b.String()
}

func parse(r io.Reader) (*node, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	root := &node{tag: "#document", attrs: map[string]string{}}
	copyChildren(doc, root)
	return root, nil
}

func copyChildren(src *html.Node, dst *node) {
	for c := src.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			dst.children = append(dst.children, c.Data)
		case html.ElementNode:
			e := &node{tag: c.Data, attrs: make(map[string]string, len(c.Attr)), parent: dst}
			for _, a := range c.Attr {
				if a.Namespace == "" {
					e.attrs[a.Key] = a.Val
				}
			}
			dst.children = append(dst.children, e)
			copyChildren(c, e)
		}
	}
}
