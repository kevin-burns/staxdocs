// Package urlref reads and joins URL references the way Python's urlsplit and urljoin do:
// by hand, without adding or removing percent-encoding (contract §1.4, §2.4). net/url
// decodes Path and its String() re-encodes, so neither keeps a URL as written. It has no
// dependencies and no I/O.
package urlref

import (
	"regexp"
	"strings"
)

var schemeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*:`)

// Resolve joins href onto base by RFC 3986 §5.2 without adding or removing percent-
// encoding (contract §2.4). net/url's String() would encode `#schlüssel-rotieren`, and
// the Python reference (urljoin) keeps it as written; the goldens are shared.
func Resolve(base, href string) string {
	if href == "" {
		return base
	}
	if schemeRE.MatchString(href) {
		return href
	}
	scheme, rest, _ := strings.Cut(base, "://")
	authority, path := rest, "/"
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	switch {
	case strings.HasPrefix(href, "//"):
		return scheme + ":" + href
	case href[0] == '#':
		b, _, _ := strings.Cut(base, "#")
		return b + href
	case href[0] == '?':
		return scheme + "://" + authority + path + href
	}
	refPath, suffix := href, ""
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		refPath, suffix = href[:i], href[i:]
	}
	if !strings.HasPrefix(refPath, "/") {
		refPath = path[:strings.LastIndexByte(path, '/')+1] + refPath
	}
	return scheme + "://" + authority + removeDotSegments(refPath) + suffix
}

// removeDotSegments is RFC 3986 §5.2.4.
func removeDotSegments(p string) string {
	var out []string
	segs := strings.Split(p, "/")
	for i, s := range segs {
		last := i == len(segs)-1
		switch s {
		case ".":
			if last {
				out = append(out, "")
			}
		case "..":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}

// Path is the path of rawURL as written, percent-encoding kept (Python's urlsplit(u).path):
// "" when there is none. Everything after the authority up to the first ? or #.
func Path(rawURL string) string {
	_, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		rest = rawURL
	}
	i := strings.IndexByte(rest, '/')
	if i < 0 {
		return ""
	}
	p := rest[i:]
	if j := strings.IndexAny(p, "?#"); j >= 0 {
		p = p[:j]
	}
	return p
}

// Hostname is the host of rawURL without port or userinfo, lower-cased.
func Hostname(rawURL string) string {
	_, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		rest = rest[i+1:]
	}
	if strings.HasPrefix(rest, "[") { // IPv6 literal
		if i := strings.IndexByte(rest, ']'); i >= 0 {
			return strings.ToLower(rest[1:i])
		}
	}
	if i := strings.LastIndexByte(rest, ':'); i >= 0 {
		rest = rest[:i]
	}
	return strings.ToLower(rest)
}
