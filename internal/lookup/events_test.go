package lookup

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
)

func ptr[T any](v T) *T { return &v }

// The bytes the Python CLI writes for each event: json.dumps(event, ensure_ascii=False,
// separators=(",", ":")) over the dicts lookup.py and fetch.py emit.
func TestEncodeEventMatchesThePythonEmitter(t *testing.T) {
	cases := []struct {
		name string
		ev   Event
		want string
	}{
		{"progress", Event{Type: "progress", Lang: "en", Done: ptr(3), Total: ptr(7), Failed: ptr(0), ETASeconds: ptr(0.0)},
			`{"type":"progress","lang":"en","done":3,"total":7,"failed":0,"eta_seconds":0.0}`},
		{"progress without eta", Event{Type: "progress", Lang: "de", Done: ptr(0), Total: ptr(2), Failed: ptr(0)},
			`{"type":"progress","lang":"de","done":0,"total":2,"failed":0,"eta_seconds":null}`},
		{"progress eta", Event{Type: "progress", Lang: "en", Done: ptr(1), Total: ptr(9), Failed: ptr(1), ETASeconds: ptr(12.5)},
			`{"type":"progress","lang":"en","done":1,"total":9,"failed":1,"eta_seconds":12.5}`},
		{"retry", Event{Type: "retry", URL: "https://docs.stackit.cloud/a/", Attempt: 1, Message: "HTTP 503"},
			`{"type":"retry","url":"https://docs.stackit.cloud/a/","attempt":1,"message":"HTTP 503"}`},
		{"partial-index", Event{Type: "partial-index", Message: "index is partial (1 of 7 en pages); results may miss pages", Hint: "staxdocs index"},
			`{"type":"partial-index","message":"index is partial (1 of 7 en pages); results may miss pages","hint":"staxdocs index"}`},
		{"error keeps <>& and non-ASCII", Event{Type: "error", Message: "a <b> & ü"},
			`{"type":"error","message":"a <b> & ü"}`},
		{"error without message", Event{Type: "error"}, `{"type":"error","message":""}`},
		{"done", Event{Type: "done"}, `{"type":"done"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := EncodeEvent(c.ev)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// Python's float repr, which json.dumps writes for score, seconds and eta_seconds.
func TestFloatEncodesLikePython(t *testing.T) {
	cases := []struct {
		x    float64
		want string
	}{
		{3, "3.0"},
		{0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{2.005, "2.005"},
		{0.2877, "0.2877"},
		{0.0001, "0.0001"},
		{0.00001, "1e-05"},
		{1.5e-7, "1.5e-07"},
		{1e15, "1000000000000000.0"},
		{1e16, "1e+16"},
		{1.5e16, "1.5e+16"},
		{123456.7, "123456.7"},
		{0.30000000000000004, "0.30000000000000004"},
	}
	for _, c := range cases {
		got, err := json.Marshal(contract.Float(c.x))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("Float(%v) = %s, want %s", c.x, got, c.want)
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1)} {
		if _, err := json.Marshal(contract.Float(bad)); err == nil {
			t.Errorf("Float(%v) encoded", bad)
		}
	}
}

func TestPyQuote(t *testing.T) {
	cases := map[string]string{
		"#nope":     `'#nope'`,
		"it's":      `"it's"`,
		`a'b"c`:     `'a\'b"c'`,
		"tab\there": `'tab\there'`,
		"back\\":    `'back\\'`,
		"schlüssel": `'schlüssel'`,
		"nb\u00a0x": `'nb\xa0x'`,
		"\u200b":    `'\u200b'`,
	}
	for in, want := range cases {
		if got := pyQuote(in); got != want {
			t.Errorf("pyQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestFindSectionFoldsSharpS(t *testing.T) {
	secs := []contract.Section{{Anchor: "a", Heading: "Größe"}, {Anchor: "b", Heading: "STRASSE"}}
	for which, want := range map[string]int{"GRÖSSE": 0, "straße": 1, "#b": 1, "nope": -1} {
		if got := findSection(secs, which); got != want {
			t.Errorf("findSection(%q) = %d, want %d", which, got, want)
		}
	}
}

func TestRound1(t *testing.T) {
	for x, want := range map[float64]float64{0.25: 0.2, 0.35: 0.3, 2.45: 2.5, 1.04999: 1.0, 7: 7} {
		if got := round1(x); got != want {
			t.Errorf("round1(%v) = %v, want %v", x, got, want)
		}
	}
}
