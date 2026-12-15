package cli

import (
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The argument grammar of python/staxdocs/cli.py, which is argparse's: options may come
// before, between or after positionals; long options may be abbreviated to any unique prefix;
// a token that looks like a negative number is a positional; "--" ends the options. Each
// command owns a flag.FlagSet for its flags and their values. The FlagSet's own Parse is not
// used, because it stops at the first positional and accepts -single-dash long flags.

// args is one parsed command line.
type args struct {
	command string
	json    bool
	lang    string
	cache   string
	words   []string // find
	page    string   // get, section
	section string   // section
	limit   int      // find
	all     bool     // index
	workers int      // index
}

// usageError is a bad command line: exit 2 with "usage: <message>" (contract §4.1).
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, a ...any) *usageError { return &usageError{fmt.Sprintf(format, a...)} }

var commands = []string{"find", "get", "section", "index", "mcp"}

// slot is one positional argument; many is argparse's nargs="+".
type slot struct {
	name string
	many bool
	set  func([]string)
}

// command is one subcommand: its flags (in definition order, for "ambiguous option"
// messages), its positionals and its help text.
type command struct {
	fs    *flag.FlagSet
	order []string
	slots []slot
	help  string
}

// choice is a flag restricted to a fixed set of values, like argparse's choices=.
type choice struct {
	target  *string
	choices []string
}

func (c *choice) String() string {
	if c.target == nil {
		return ""
	}
	return *c.target
}

func (c *choice) Set(v string) error {
	if !slices.Contains(c.choices, v) {
		quoted := make([]string, len(c.choices))
		for i, x := range c.choices {
			quoted[i] = pyQuote(x)
		}
		return fmt.Errorf("invalid choice: %s (choose from %s)", pyQuote(v), strings.Join(quoted, ", "))
	}
	*c.target = v
	return nil
}

// integer is argparse's type=int: surrounding whitespace allowed, as int() allows it.
type integer struct{ target *int }

func (n *integer) String() string {
	if n.target == nil {
		return "0"
	}
	return strconv.Itoa(*n.target)
}

func (n *integer) Set(v string) error {
	i, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("invalid int value: %s", pyQuote(v))
	}
	*n.target = i
	return nil
}

func newCommand(name string, a *args) *command {
	fs := flag.NewFlagSet("staxdocs "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	a.lang = "en"
	if name == "mcp" { // Go only (contract §4.4): the protocol fixes the output and the language is per call
		fs.StringVar(&a.cache, "cache", "", "cache directory (default: platform cache dir)")
		return &command{fs: fs, order: []string{"help", "cache"}, help: helpMCP}
	}
	c := &command{fs: fs, order: []string{"help", "json", "lang", "cache"}}
	fs.BoolVar(&a.json, "json", false, "JSON on stdout, JSON Lines events on stderr")
	fs.Var(&choice{&a.lang, []string{"en", "de"}}, "lang", "")
	fs.StringVar(&a.cache, "cache", "", "cache directory (default: platform cache dir)")
	switch name {
	case "find":
		a.limit = 5
		fs.Var(&integer{&a.limit}, "limit", "")
		c.order = append(c.order, "limit")
		c.slots = []slot{{"words", true, func(v []string) { a.words = v }}}
		c.help = helpFind
	case "get":
		c.slots = []slot{{"page", false, func(v []string) { a.page = v[0] }}}
		c.help = helpGet
	case "section":
		c.slots = []slot{
			{"page", false, func(v []string) { a.page = v[0] }},
			{"section", false, func(v []string) { a.section = v[0] }},
		}
		c.help = helpSection
	case "index":
		fs.BoolVar(&a.all, "all", false, "both languages (default: --lang only)")
		a.workers = defaultWorkers
		fs.Var(&integer{&a.workers}, "workers", "")
		c.order = append(c.order, "all", "workers")
		c.help = helpIndex
	}
	return c
}

// parse reads argv. A non-empty out is text for stdout (help or version) and ends the run
// with exit 0; a non-nil error is a usage error.
func parse(argv []string) (a args, out string, err error) {
	var extras []string
	i := 0
	for ; i < len(argv); i++ {
		t := argv[i]
		if t == "--" || !looksLikeOption(t) {
			break
		}
		name, value, hasValue, err := resolve(t, []string{"help", "version"})
		if err != nil {
			return a, "", err
		}
		switch {
		case name == "":
			extras = append(extras, t)
		case hasValue:
			return a, "", usagef("argument %s: ignored explicit argument %s", display(name), pyQuote(value))
		case name == "help":
			return a, helpTop, nil
		default:
			return a, "staxdocs " + versionString() + "\n", nil
		}
	}
	if i < len(argv) && argv[i] == "--" {
		i++
	}
	if i == len(argv) {
		return a, "", usagef("the following arguments are required: command")
	}
	a.command = argv[i]
	if !slices.Contains(commands, a.command) {
		quoted := make([]string, len(commands))
		for j, c := range commands {
			quoted[j] = pyQuote(c)
		}
		return a, "", usagef("argument command: invalid choice: %s (choose from %s)",
			pyQuote(a.command), strings.Join(quoted, ", "))
	}
	c := newCommand(a.command, &a)
	help, subExtras, err := c.parse(argv[i+1:])
	if err != nil {
		return a, "", err
	}
	if help {
		return a, c.help, nil
	}
	if extras = append(extras, subExtras...); len(extras) > 0 {
		return a, "", usagef("unrecognized arguments: %s", strings.Join(extras, " "))
	}
	if a.command == "index" && (a.workers < 1 || a.workers > maxWorkers) { // contract §6
		return a, "", usagef("argument --workers: must be from 1 to %d, not %d", maxWorkers, a.workers)
	}
	if a.cache == "" && wasSet(c.fs, "cache") {
		a.cache = "." // pathlib.Path("") is "."
	}
	return a, "", nil
}

func wasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// parse walks one command's tokens in order, as argparse does: an option is acted on when it
// is met (so -h wins over a later error), and each run of positionals between two options
// fills the remaining slots. Leftovers are returned as extras.
func (c *command) parse(tokens []string) (help bool, extras []string, err error) {
	next := 0 // next slot to fill
	var run []string
	flush := func() {
		for len(run) > 0 && next < len(c.slots) {
			s := c.slots[next]
			n := 1
			if s.many {
				n = len(run)
			}
			s.set(run[:n])
			run = run[n:]
			next++
		}
		extras = append(extras, run...)
		run = nil
	}
	positionalOnly := false
	for len(tokens) > 0 {
		t := tokens[0]
		tokens = tokens[1:]
		if !positionalOnly && t == "--" {
			positionalOnly = true // argparse keeps the run going across "--"
			continue
		}
		if positionalOnly || !looksLikeOption(t) {
			run = append(run, t)
			continue
		}
		flush()
		name, value, hasValue, err := resolve(t, c.order)
		if err != nil {
			return false, nil, err
		}
		if name == "" {
			extras = append(extras, t)
			continue
		}
		if name == "help" {
			if hasValue {
				return false, nil, usagef("argument %s: ignored explicit argument %s", display(name), pyQuote(value))
			}
			return true, nil, nil
		}
		f := c.fs.Lookup(name)
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			if hasValue {
				return false, nil, usagef("argument --%s: ignored explicit argument %s", name, pyQuote(value))
			}
			value = "true"
		} else if !hasValue {
			v, rest, ok := takeValue(tokens)
			if !ok {
				return false, nil, usagef("argument --%s: expected one argument", name)
			}
			value, tokens = v, rest
		}
		if err := c.fs.Set(name, value); err != nil {
			return false, nil, usagef("argument --%s: %v", name, err)
		}
	}
	flush()
	if next < len(c.slots) {
		var missing []string
		for _, s := range c.slots[next:] {
			missing = append(missing, s.name)
		}
		return false, nil, usagef("the following arguments are required: %s", strings.Join(missing, ", "))
	}
	return false, extras, nil
}

// takeValue is an option's value from the next token, unless that token is "--" or itself
// looks like an option (argparse's "expected one argument").
func takeValue(tokens []string) (value string, rest []string, ok bool) {
	if len(tokens) == 0 || tokens[0] == "--" || looksLikeOption(tokens[0]) {
		return "", tokens, false
	}
	return tokens[0], tokens[1:], true
}

var negativeNumber = regexp.MustCompile(`^-\d+$|^-\d*\.\d+$`)

// looksLikeOption is argparse's test for an optional: starts with "-", is not "-" alone,
// not a negative number and has no space in it.
func looksLikeOption(t string) bool {
	return len(t) > 1 && t[0] == '-' && !negativeNumber.MatchString(t) && !strings.Contains(t, " ")
}

// resolve maps an option token to a known option name (without dashes), allowing a unique
// prefix of a long option, and splits off an "=value". name is "" for an unknown option.
func resolve(t string, known []string) (name, value string, hasValue bool, err error) {
	if rest, ok := strings.CutPrefix(t, "-h"); ok && !strings.HasPrefix(t, "--") {
		value = strings.TrimPrefix(rest, "=") // argparse reads -hX and -h=X as -h with X
		return "help", value, value != "", nil
	}
	if !strings.HasPrefix(t, "--") {
		return "", "", false, nil
	}
	key := t[2:]
	if k, v, ok := strings.Cut(key, "="); ok {
		key, value, hasValue = k, v, true
	}
	if slices.Contains(known, key) {
		return key, value, hasValue, nil
	}
	var matches []string
	for _, k := range known {
		if strings.HasPrefix(k, key) {
			matches = append(matches, k)
		}
	}
	switch len(matches) {
	case 0:
		return "", "", false, nil
	case 1:
		return matches[0], value, hasValue, nil
	}
	shown := make([]string, len(matches))
	for i, m := range matches {
		shown[i] = "--" + m
	}
	return "", "", false, usagef("ambiguous option: %s could match %s", t, strings.Join(shown, ", "))
}

func display(name string) string {
	if name == "help" {
		return "-h/--help"
	}
	return "--" + name
}
