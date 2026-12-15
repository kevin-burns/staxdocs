package contract

import (
	"encoding/json"
	"io"
)

// Field order is key order in the output (contract §3): keep it in step with the order of
// "properties" in staxdocs.schema.json. Slices and maps must never be nil when encoded:
// the contract writes [] and {}, never null.

type CatalogueEntry struct {
	URL  string `json:"url"`
	Path string `json:"path"`
	Lang string `json:"lang"`
}

type Catalogue struct {
	Entries  []CatalogueEntry `json:"entries"`
	Excluded []string         `json:"excluded"`
}

type Section struct {
	Anchor   string   `json:"anchor"`
	Heading  string   `json:"heading"`
	Level    int      `json:"level"`
	Markdown string   `json:"markdown"`
	Links    []string `json:"links"`
}

type Page struct {
	URL         string            `json:"url"`
	Lang        string            `json:"lang"`
	Title       string            `json:"title"`
	LastUpdated *string           `json:"last_updated"`
	Alternates  map[string]string `json:"alternates"`
	Sections    []Section         `json:"sections"`
}

// Encode writes v as contract §3 JSON: UTF-8 as-is, no HTML escaping, two-space indent,
// one trailing newline. encoding/json sorts map keys, as the contract requires for
// alternates, and always escapes U+2028 and U+2029, which the contract adopts.
func Encode(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
