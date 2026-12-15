package catalogue

import (
	"bytes"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

func TestCatalogueMatchesGolden(t *testing.T) {
	cat, err := Load(testsite.Fetch)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := contract.Encode(&got, cat); err != nil {
		t.Fatal(err)
	}
	want, err := testsite.Golden("catalogue/site.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Fatalf("catalogue differs from golden\n got: %s\nwant: %s", got.Bytes(), want)
	}
}

func TestRobots(t *testing.T) {
	cases := []struct {
		name, robots, path string
		allowed            bool
	}{
		{"prefix blocks longer path", "User-agent: *\nDisallow: /platform/cost-and-billing/labels\n", "/platform/cost-and-billing/labels-overview/", false},
		{"prefix does not block sibling", "User-agent: *\nDisallow: /platform/cost-and-billing/labels\n", "/platform/cost-and-billing/label-free-reports/", true},
		{"longest match beats earlier allow", "User-agent: *\nAllow: /\nDisallow: /partials\n", "/partials/x/", false},
		{"blank line does not end group", "User-agent: *\n\nAllow: /\n\nDisallow: /partials\n", "/partials/", false},
		{"tie goes to allow", "User-agent: *\nDisallow: /a/\nAllow: /a/\n", "/a/b/", true},
		{"other agents ignored", "User-agent: badbot\nDisallow: /\n\nUser-agent: *\nDisallow: /x\n", "/products/", true},
	}
	for _, c := range cases {
		if got := ParseRobots(c.robots).Allowed(c.path); got != c.allowed {
			t.Errorf("%s: Allowed(%q) = %v, want %v", c.name, c.path, got, c.allowed)
		}
	}
}

func TestLangOf(t *testing.T) {
	for path, want := range map[string]string{"/de/": "de", "/de/products/": "de", "/": "en", "/design/": "en"} {
		if got := LangOf(path); got != want {
			t.Errorf("LangOf(%q) = %q, want %q", path, got, want)
		}
	}
}
