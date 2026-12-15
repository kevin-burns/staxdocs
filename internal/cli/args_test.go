package cli

import (
	"reflect"
	"strings"
	"testing"
)

// Every want below is what argparse did with python/staxdocs/cli.py's parser on Python 3.13
// (measured 2026-12-15), messages included.
func TestParseMatchesArgparse(t *testing.T) {
	base := func(command string) args { // the defaults each command's FlagSet sets
		a := args{command: command, lang: "en"}
		switch command {
		case "find":
			a.limit = 5
		case "index":
			a.workers = defaultWorkers
		}
		return a
	}
	with := func(a args, f func(*args)) args { f(&a); return a }
	cases := []struct {
		argv string
		want args
		err  string
	}{
		{argv: "find x", want: with(base("find"), func(a *args) { a.words = []string{"x"} })},
		{argv: "find create a notebook --limit 3 --json",
			want: with(base("find"), func(a *args) { a.words = []string{"create", "a", "notebook"}; a.limit = 3; a.json = true })},
		{argv: "find --json --lang de a b",
			want: with(base("find"), func(a *args) { a.words = []string{"a", "b"}; a.json = true; a.lang = "de" })},
		{argv: "find x --lim 3 --la de", // unique prefixes
			want: with(base("find"), func(a *args) { a.words = []string{"x"}; a.limit = 3; a.lang = "de" })},
		{argv: "find x --j", want: with(base("find"), func(a *args) { a.words = []string{"x"}; a.json = true })},
		{argv: "find x --lang=de", want: with(base("find"), func(a *args) { a.words = []string{"x"}; a.lang = "de" })},
		{argv: "find x --limit 2 --limit 3", want: with(base("find"), func(a *args) { a.words = []string{"x"}; a.limit = 3 })},
		{argv: "find x --limit -2", want: with(base("find"), func(a *args) { a.words = []string{"x"}; a.limit = -2 })},
		{argv: "find -5 x", want: with(base("find"), func(a *args) { a.words = []string{"-5", "x"} })},
		{argv: "find -- --json", want: with(base("find"), func(a *args) { a.words = []string{"--json"} })},
		{argv: "find a -- b", want: with(base("find"), func(a *args) { a.words = []string{"a", "b"} })},
		{argv: "find a --json b", err: "unrecognized arguments: b"}, // nargs="+" is one run
		{argv: "find a b --limit 2 c", err: "unrecognized arguments: c"},
		{argv: "get --cache /x p", want: with(base("get"), func(a *args) { a.page = "p"; a.cache = "/x" })},
		{argv: "get p --cache=", want: with(base("get"), func(a *args) { a.page = "p"; a.cache = "." })},
		{argv: "section --json p s", want: with(base("section"), func(a *args) { a.page = "p"; a.section = "s"; a.json = true })},
		{argv: "section p --json s", want: with(base("section"), func(a *args) { a.page = "p"; a.section = "s"; a.json = true })},
		{argv: "section p -- s", want: with(base("section"), func(a *args) { a.page = "p"; a.section = "s" })},
		{argv: "index --workers=2 --all --all", want: with(base("index"), func(a *args) { a.workers = 2; a.all = true })},
		{argv: "", err: "the following arguments are required: command"},
		{argv: "-x", err: "the following arguments are required: command"},
		{argv: "find", err: "the following arguments are required: words"},
		{argv: "find --json", err: "the following arguments are required: words"},
		{argv: "get", err: "the following arguments are required: page"},
		{argv: "section", err: "the following arguments are required: page, section"},
		{argv: "get a b", err: "unrecognized arguments: b"},
		{argv: "--json find x", err: "unrecognized arguments: --json"},
		{argv: "index x", err: "unrecognized arguments: x"},
		{argv: "find x --version", err: "unrecognized arguments: --version"},
		{argv: "find x -z", err: "unrecognized arguments: -z"},
		// argparse lists the four commands; mcp is Go only (contract §4.4), so Go lists five.
		{argv: "frob", err: "argument command: invalid choice: 'frob' (choose from 'find', 'get', 'section', 'index', 'mcp')"},
		// mcp takes --cache and nothing else.
		{argv: "mcp", want: base("mcp")},
		{argv: "mcp --cache /x", want: with(base("mcp"), func(a *args) { a.cache = "/x" })},
		{argv: "mcp --c=", want: with(base("mcp"), func(a *args) { a.cache = "." })},
		{argv: "mcp --json", err: "unrecognized arguments: --json"},
		{argv: "mcp --lang de", err: "unrecognized arguments: --lang de"},
		{argv: "mcp x", err: "unrecognized arguments: x"},
		{argv: "mcp --cache", err: "argument --cache: expected one argument"},
		{argv: "find x --l en", err: "ambiguous option: --l could match --lang, --limit"},
		{argv: "find x --l=en", err: "ambiguous option: --l=en could match --lang, --limit"},
		{argv: "find x --=3", err: "ambiguous option: --=3 could match --help, --json, --lang, --cache, --limit"},
		{argv: "find x --json=1", err: "argument --json: ignored explicit argument '1'"},
		{argv: "find x --js=1", err: "argument --json: ignored explicit argument '1'"},
		{argv: "find x --help=1", err: "argument -h/--help: ignored explicit argument '1'"},
		{argv: "find x -h=1", err: "argument -h/--help: ignored explicit argument '1'"},
		{argv: "--vers=2", err: "argument --version: ignored explicit argument '2'"},
		{argv: "find x --limit", err: "argument --limit: expected one argument"},
		{argv: "find x --lang", err: "argument --lang: expected one argument"},
		{argv: "find --limit -- x", err: "argument --limit: expected one argument"},
		{argv: "find x --cache -z", err: "argument --cache: expected one argument"},
		{argv: "find x --limit abc", err: "argument --limit: invalid int value: 'abc'"},
		{argv: "find x --limit 1.5", err: "argument --limit: invalid int value: '1.5'"},
		{argv: "find x --lang fr", err: "argument --lang: invalid choice: 'fr' (choose from 'en', 'de')"},
		// Contract §6: 1 to 8 workers, checked after parsing in both implementations.
		{argv: "index --workers 0", err: "argument --workers: must be from 1 to 8, not 0"},
		{argv: "index --workers 9", err: "argument --workers: must be from 1 to 8, not 9"},
		{argv: "index --workers -1", err: "argument --workers: must be from 1 to 8, not -1"},
	}
	for _, c := range cases {
		t.Run(c.argv, func(t *testing.T) {
			a, out, err := parse(strings.Fields(c.argv))
			if out != "" {
				t.Fatalf("unexpected help/version output %q", out)
			}
			if c.err != "" {
				if err == nil || err.Error() != c.err {
					t.Fatalf("error %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, c.want) {
				t.Fatalf("got %+v\nwant %+v", a, c.want)
			}
		})
	}
}

func TestParseHelpAndVersion(t *testing.T) {
	cases := []struct{ argv, want string }{
		{"--help", helpTop},
		{"--he", helpTop},
		{"-h", helpTop},
		{"--version", "staxdocs " + versionString() + "\n"},
		{"--vers", "staxdocs " + versionString() + "\n"},
		{"--version --help", "staxdocs " + versionString() + "\n"}, // acted on in order
		{"find -h", helpFind},
		{"find x --limit 3 --help", helpFind},
		{"get -h", helpGet},
		{"section --h", helpSection},
		{"index --help", helpIndex},
		{"mcp -h", helpMCP},
		{"mcp --cache /x --help", helpMCP},
	}
	for _, c := range cases {
		_, out, err := parse(strings.Fields(c.argv))
		if err != nil || out != c.want {
			t.Errorf("%q: out %q err %v", c.argv, out, err)
		}
	}
	if _, _, err := parse([]string{"find", "x", "--limit", "abc", "-h"}); err == nil {
		t.Error("an error before -h must win, as argparse acts on options in order")
	}
}

func TestLooksLikeOption(t *testing.T) {
	cases := map[string]bool{"--json": true, "-z": true, "-h": true, "--": true, "-": false, "x": false,
		"-5": false, "-.5": false, "-1.5": false, "-5x": true, "-a b": false}
	for tok, want := range cases {
		if got := looksLikeOption(tok); got != want {
			t.Errorf("looksLikeOption(%q) = %v, want %v", tok, got, want)
		}
	}
}
