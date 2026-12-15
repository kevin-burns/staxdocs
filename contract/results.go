package contract

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The command results of contract §4.2. As in contract.go, field order is key order in the
// output and must follow "properties" in staxdocs.schema.json; slices and maps must never be
// nil when encoded (internal/lookup builds them non-nil, and its tests encode every one).

// Float is a JSON number written as the Python reference writes a float: the shortest repr
// that round-trips, always with a decimal point or an exponent (3.0, not 3), and exponent
// form outside 1e-4 <= |x| < 1e16 (1e-05, 1e+16). Score and seconds use it (contract §7.2).
type Float float64

// MarshalJSON is Python's float.__repr__, which json.dumps uses.
func (f Float) MarshalJSON() ([]byte, error) {
	x := float64(f)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil, fmt.Errorf("contract: %v is not a JSON number", x)
	}
	return []byte(pyRepr(x)), nil
}

func pyRepr(x float64) string {
	sci := strconv.FormatFloat(x, 'e', -1, 64) // shortest digits, e.g. "1.5e-05"
	exp, err := strconv.Atoi(sci[strings.IndexByte(sci, 'e')+1:])
	if err == nil && (exp < -4 || exp >= 16) {
		return sci // Python and Go both write at least two exponent digits with a sign
	}
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.ContainsRune(s, '.') {
		s += ".0"
	}
	return s
}

type IndexState struct {
	Complete  bool `json:"complete"`
	Pages     int  `json:"pages"`
	Catalogue int  `json:"catalogue"`
}

type Hit struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Section   string `json:"section"`
	Level     int    `json:"level"`
	Score     Float  `json:"score"`
	Retrieved string `json:"retrieved"`
	Snippet   string `json:"snippet"`
}

type FindResult struct {
	Query string     `json:"query"`
	Lang  string     `json:"lang"`
	Index IndexState `json:"index"`
	Hits  []Hit      `json:"hits"`
}

type OutlineEntry struct {
	Anchor  string `json:"anchor"`
	Heading string `json:"heading"`
	Level   int    `json:"level"`
}

type OutlineResult struct {
	Title       string            `json:"title"`
	URL         string            `json:"url"`
	Lang        string            `json:"lang"`
	LastUpdated *string           `json:"last_updated"`
	Retrieved   string            `json:"retrieved"`
	Alternates  map[string]string `json:"alternates"`
	Sections    []OutlineEntry    `json:"sections"`
}

type SectionResult struct {
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Section     string   `json:"section"`
	Level       int      `json:"level"`
	Retrieved   string   `json:"retrieved"`
	LastUpdated *string  `json:"last_updated"`
	Markdown    string   `json:"markdown"`
	Links       []string `json:"links"`
}

// Failure is one page of an `index` run that failed for a reason other than missing.
type Failure struct {
	URL   string `json:"url"`
	Error string `json:"error"`
}

type IndexResult struct {
	Langs     []string  `json:"langs"`
	Catalogue int       `json:"catalogue"`
	Fetched   int       `json:"fetched"`
	Unchanged int       `json:"unchanged"`
	Skipped   int       `json:"skipped"`
	Missing   []string  `json:"missing"`
	Failed    []Failure `json:"failed"`
	Seconds   Float     `json:"seconds"`
}
