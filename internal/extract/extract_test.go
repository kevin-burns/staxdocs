package extract

import (
	"bytes"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

const base = "https://docs.stackit.cloud"

func TestPagesMatchGoldens(t *testing.T) {
	cases := map[string]string{
		"/products/demo/notes/how-tos/rotate-notes-keys/":    "extract/en-rotate-notes-keys.json",
		"/de/products/demo/notes/how-tos/rotate-notes-keys/": "extract/de-rotate-notes-keys.json",
		"/products/demo/notes/how-tos/manage-notebooks/":     "extract/en-manage-notebooks.json",
		"/products/demo/notes/release-notes/":                "extract/en-release-notes.json",
		"/products/demo/notes/reference/limits/":             "extract/en-limits.json",
	}
	for path, golden := range cases {
		t.Run(golden, func(t *testing.T) {
			body, err := testsite.Fetch(base + path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := Page(string(body), base+path)
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			if err := contract.Encode(&got, page); err != nil {
				t.Fatal(err)
			}
			want, err := testsite.Golden(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("differs from golden\n got: %s\nwant: %s", got.Bytes(), want)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	for name, markup := range map[string]string{
		"no content": "<main lang='en'><h1 id='_top'>X</h1></main>",
		"no title":   "<main lang='en'><div class='sl-markdown-content'></div></main>",
		"bad lang":   "<main lang='fr'><h1 id='_top'>X</h1><div class='sl-markdown-content'></div></main>",
	} {
		if _, err := Page(markup, base+"/x/"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestNbspKeptAsciiWhitespaceCollapses(t *testing.T) {
	p, err := Page("<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'><p>a \t\n b&nbsp;c</p></div></main>", base+"/x/")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Sections[0].Markdown; got != "a b c" {
		t.Errorf("got %q", got)
	}
}
