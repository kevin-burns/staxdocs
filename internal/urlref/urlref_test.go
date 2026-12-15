package urlref

import (
	"strings"
	"testing"
)

const base = "https://docs.stackit.cloud"

func TestResolveKeepsCharactersAsWritten(t *testing.T) {
	page := base + "/de/products/x/how-tos/y/"
	for href, want := range map[string]string{
		"#schlüssel-rotieren":     page + "#schlüssel-rotieren",
		"/products/a/":            base + "/products/a/",
		"../z/":                   base + "/de/products/x/how-tos/z/",
		"./q?x=1#f":               page + "q?x=1#f",
		"mailto:a@b.c":            "mailto:a@b.c",
		"https://github.com/":     "https://github.com/",
		"//cdn.example/x":         "https://cdn.example/x",
		"":                        page,
		"/de/schlüssel rotieren/": base + "/de/schlüssel rotieren/",
		"/a/%2e%2E/b":             base + "/a/%2e%2E/b",
	} {
		if got := Resolve(page, href); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", href, got, want)
		}
	}
	if !strings.HasSuffix(Resolve(base+"/a/b", "c"), "/a/c") {
		t.Error("relative to a file path")
	}
}

func TestPathIsAsWritten(t *testing.T) {
	for u, want := range map[string]string{
		base + "/a/b/":                "/a/b/",
		base + "/a/%2E%2E/b/":         "/a/%2E%2E/b/",
		base + "/schl%C3%BCssel/?x#y": "/schl%C3%BCssel/",
		base + "/schlüssel/#f":        "/schlüssel/",
		base + "/a%zz/":               "/a%zz/",
		base:                          "",
		base + "?q=1":                 "",
		"https://user@host:8080/p/":   "/p/",
	} {
		if got := Path(u); got != want {
			t.Errorf("Path(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestHostname(t *testing.T) {
	for u, want := range map[string]string{
		base + "/a/":                       "docs.stackit.cloud",
		"https://Docs.STACKIT.cloud:8443/": "docs.stackit.cloud",
		"https://u:p@host/x":               "host",
		"https://[::1]:80/x":               "::1",
		"/relative":                        "",
	} {
		if got := Hostname(u); got != want {
			t.Errorf("Hostname(%q) = %q, want %q", u, got, want)
		}
	}
}
