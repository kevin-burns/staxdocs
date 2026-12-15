package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/store"
	"github.com/kevin-burns/staxdocs/internal/testsite"
	"github.com/kevin-burns/staxdocs/internal/version"
)

const enPath = "/products/demo/notes/how-tos/rotate-notes-keys/"

// siteFetcher serves testdata/site with conditional GETs, as the Python tests' SiteFetcher:
// ETag = first 16 hex digits of the body's sha256, a matching If-None-Match gets 304, a
// missing fixture file is a 404, and fail[url] fails a URL with that status.
type siteFetcher struct {
	mu    sync.Mutex
	fail  map[string]int
	extra []string // URLs the sitemap lists after the fixture's own
}

func (f *siteFetcher) Get(ctx context.Context, url string, v *lookup.Validators) (lookup.Response, error) {
	if err := ctx.Err(); err != nil {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: err.Error()}
	}
	f.mu.Lock()
	status := f.fail[url]
	f.mu.Unlock()
	if status != 0 {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: fmt.Sprintf("HTTP %d after 3 attempts", status)}
	}
	body, err := testsite.Fetch(url)
	if errors.Is(err, fs.ErrNotExist) {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: "HTTP 404", Status: 404}
	}
	if err != nil {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: err.Error()}
	}
	if url == "https://docs.stackit.cloud/sitemap-0.xml" && len(f.extra) > 0 {
		var more strings.Builder
		for _, u := range f.extra {
			more.WriteString("<url><loc>" + u + "</loc></url>")
		}
		body = []byte(strings.Replace(string(body), "</urlset>", more.String()+"</urlset>", 1))
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:])[:16] + `"`
	if v != nil && v.ETag == etag {
		return lookup.Response{URL: url, Status: 304, Validators: *v}, nil
	}
	return lookup.Response{URL: url, Status: 200, Body: body, Validators: lookup.Validators{ETag: etag}}, nil
}

// env is the Python tests' `library` fixture: one cache directory and fetcher shared by
// every run of a test, the clock fixed at 2026-12-15T09:00:00Z, monotonic time standing still.
type env struct {
	t       *testing.T
	stdin   io.Reader // Deps.Stdin
	dir     string
	site    *siteFetcher
	caches  []string // the cache argument of every Open
	workers []int    // the workers argument of every Open
	tty     bool
	quiet   bool // the Library's events are dropped, as test_cli.py's library.emit = no-op
}

func newEnv(t *testing.T) *env {
	return &env{t: t, dir: t.TempDir(), site: &siteFetcher{}}
}

func (e *env) deps() Deps {
	return Deps{StderrTTY: e.tty, Stdin: e.stdin, Open: func(cache string, workers int, emit lookup.Emit) (*lookup.Library, func() error, error) {
		e.caches = append(e.caches, cache)
		e.workers = append(e.workers, workers)
		st, err := store.Open(e.dir)
		if err != nil {
			return nil, nil, err
		}
		libEmit := emit
		if e.quiet {
			libEmit = func(lookup.Event) {}
		}
		lib := lookup.New(st, e.site, lookup.Options{Emit: libEmit,
			Now:       func() time.Time { return time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC) },
			Monotonic: func() time.Duration { return 0 }})
		return lib, st.Close, nil
	}}
}

func (e *env) run(argv ...string) (code int, stdout, stderr string) {
	return e.runCtx(context.Background(), argv...)
}

func (e *env) runCtx(ctx context.Context, argv ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(ctx, argv, &out, &errb, e.deps())
	return code, out.String(), errb.String()
}

func golden(t *testing.T, rel string) string {
	t.Helper()
	raw, err := testsite.Golden(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// events decodes stderr's JSON Lines, failing on a line that is not one JSON object.
func events(t *testing.T, stderr string) []map[string]any {
	t.Helper()
	var evs []map[string]any
	for _, line := range strings.Split(strings.TrimSuffix(stderr, "\n"), "\n") {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("stderr line %q is not a JSON object: %v", line, err)
		}
		evs = append(evs, ev)
	}
	return evs
}

// The four CLI goldens of python/tests/test_cli.py, byte for byte through Run with --json.
func TestJSONMatchesGoldens(t *testing.T) {
	cases := []struct {
		golden string
		before []string // a run that sets up the cache first
		argv   []string
	}{
		{"cli/get-en-rotate-notes-keys.json", nil, []string{"get", enPath, "--json"}},
		{"cli/section-en-rotate-the-key.json", nil, []string{"section", enPath, "#rotate-the-key", "--json"}},
		// Partial index: slug ranking picks the pages to fetch (contract §7.3), then BM25 (§7.2).
		{"cli/find-en-create-a-notebook.json", nil,
			[]string{"find", "create", "a", "notebook", "--limit", "3", "--json"}},
		// German stemming (Sicherung), nbsp kept in the snippet, the 240-character snippet cut.
		{"cli/find-de-schluessel-rotieren.json", []string{"index", "--all", "--json"},
			[]string{"find", "Sicherung", "Schlüssel", "rotieren", "--lang", "de", "--limit", "2", "--json"}},
	}
	for _, c := range cases {
		t.Run(c.golden, func(t *testing.T) {
			e := newEnv(t)
			if c.before != nil {
				if code, _, stderr := e.run(c.before...); code != ExitOK {
					t.Fatalf("setup %v: exit %d, stderr %s", c.before, code, stderr)
				}
			}
			code, out, stderr := e.run(c.argv...)
			if code != ExitOK {
				t.Fatalf("exit %d, stderr %s", code, stderr)
			}
			if want := golden(t, c.golden); out != want {
				t.Errorf("stdout\n%s\nwant\n%s", out, want)
			}
		})
	}
}

func TestFindNoMatchExits1AndStillPrintsWhatWasSearched(t *testing.T) {
	code, out, _ := newEnv(t).run("find", "kubernetes", "--json")
	if code != ExitNoMatch {
		t.Fatalf("exit %d, want 1", code)
	}
	var r struct {
		Query string `json:"query"`
		Hits  []any  `json:"hits"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Query != "kubernetes" || r.Hits == nil || len(r.Hits) != 0 {
		t.Fatalf("result %+v, want query kubernetes and hits []", r)
	}
}

func TestFailureExits2WithJSONErrorOnStderrAndEmptyStdout(t *testing.T) {
	code, out, stderr := newEnv(t).run("get", "/no/such/page/", "--json")
	if code != ExitFail || out != "" {
		t.Fatalf("exit %d stdout %q, want 2 and empty", code, out)
	}
	evs := events(t, stderr)
	last := evs[len(evs)-1]
	if last["type"] != "error" || !strings.Contains(fmt.Sprint(last["message"]), "not in the catalogue") {
		t.Fatalf("last event %v", last)
	}
}

func TestUsageErrorExits2WithoutOpeningTheLibrary(t *testing.T) {
	e := newEnv(t)
	code, out, stderr := e.run("find", "--json")
	if code != ExitFail || out != "" {
		t.Fatalf("exit %d stdout %q", code, out)
	}
	want := `{"type":"error","message":"usage: the following arguments are required: words"}` + "\n"
	if stderr != want {
		t.Fatalf("stderr %q, want %q", stderr, want)
	}
	if len(e.caches) != 0 {
		t.Fatal("a usage error opened the library")
	}
}

func TestUsageErrorWithoutJSONIsAPlainLine(t *testing.T) {
	code, out, stderr := newEnv(t).run("find", "x", "--lang", "fr")
	want := "error: usage: argument --lang: invalid choice: 'fr' (choose from 'en', 'de')\n"
	if code != ExitFail || out != "" || stderr != want {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
	}
}

func TestSuccessfulJSONRunEndsWithDoneEvent(t *testing.T) {
	for _, quiet := range []bool{true, false} { // with and without the Library's own events
		e := newEnv(t)
		e.quiet = quiet
		code, _, stderr := e.run("find", "rotate", "--json")
		if code != ExitOK {
			t.Fatalf("quiet=%v: exit %d", quiet, code)
		}
		lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
		if last := lines[len(lines)-1]; last != `{"type":"done"}` {
			t.Fatalf("quiet=%v: last stderr line %q", quiet, last)
		}
		if !quiet && len(lines) < 2 {
			t.Fatalf("the partial-index event is missing: %q", stderr)
		}
	}
}

func TestTextSectionCarriesCitationFields(t *testing.T) {
	code, out, stderr := newEnv(t).run("section", enPath, "prerequisites")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if !strings.HasPrefix(out, "title: Rotate the Demo Notes key\nurl: https://docs.stackit.cloud") {
		t.Fatalf("stdout starts %q", out[:min(len(out), 80)])
	}
	if !strings.Contains(out, "link: https://docs.stackit.cloud/products/demo/notes/how-tos/create-a-notes-project/") {
		t.Fatalf("no link line in %q", out)
	}
	if strings.Contains(stderr, "{") {
		t.Fatalf("text mode wrote JSON to stderr: %q", stderr)
	}
}

func TestIndexWithOnlyMissingPagesExits0AndListsThem(t *testing.T) {
	code, out, _ := newEnv(t).run("index", "--all", "--json")
	var r struct {
		Failed  []any    `json:"failed"`
		Missing []string `json:"missing"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	// /, /cookie-notice/, /de/, label-free-reports, the %-escaped path
	if code != ExitOK || r.Failed == nil || len(r.Failed) != 0 || len(r.Missing) != 5 {
		t.Fatalf("exit %d, result %+v", code, r)
	}
}

// A sitemap path the store refuses (contract §4.3) fails that page, not the run: the good
// pages are stored, the crawl completes, and the exit code is the contract's for a failure.
func TestUnsafeSitemapPathIsAPerPageFailureAndTheCrawlCompletes(t *testing.T) {
	e := newEnv(t)
	const bad = "https://docs.stackit.cloud/a/../b/"
	e.site.extra = []string{bad}
	code, out, stderr := e.run("index", "--json")
	var r struct {
		Fetched int `json:"fetched"`
		Failed  []struct{ URL, Error string }
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("stdout %q: %v", out, err)
	}
	if code != ExitFail || r.Fetched != 4 || len(r.Failed) != 1 || r.Failed[0].URL != bad || r.Failed[0].Error != "unsafe page path" {
		t.Fatalf("exit %d, result %+v, stderr %s", code, r, stderr)
	}
	crawl, err := os.ReadFile(filepath.Join(e.dir, "crawl.json"))
	if err != nil || !strings.Contains(string(crawl), `"complete": true`) || !strings.Contains(string(crawl), `"en"`) {
		t.Errorf("crawl.json %q, %v", crawl, err)
	}
	if got := events(t, stderr); got[len(got)-1]["type"] != "done" {
		t.Errorf("last event %v, want done", got[len(got)-1])
	}
	// The good pages are usable afterwards.
	if code, _, stderr := e.run("get", enPath); code != ExitOK {
		t.Errorf("get after the crawl: exit %d, stderr %s", code, stderr)
	}
}

func TestIndexText(t *testing.T) {
	code, out, _ := newEnv(t).run("index", "--lang", "de")
	lines := strings.Split(out, "\n")
	if code != ExitOK || !strings.HasPrefix(lines[0], "de: ") || !strings.HasSuffix(lines[0], " failed, 0.0s") {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	if !strings.Contains(out, "\nmissing: https://docs.stackit.cloud/de/") {
		t.Fatalf("no missing line in %q", out)
	}
}

func TestIndexWithAFailedPageExits2(t *testing.T) {
	e := newEnv(t)
	url := "https://docs.stackit.cloud" + enPath
	e.site.fail = map[string]int{url: 500}
	code, out, stderr := e.run("index", "--workers", "1")
	if code != ExitFail {
		t.Fatalf("exit %d, want 2; stderr %s", code, stderr)
	}
	if !strings.Contains(out, "\nfailed: "+url+": HTTP 500 after 3 attempts\n") {
		t.Fatalf("stdout %q", out)
	}
}

func TestInterruptedRunExits130(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, out, stderr := newEnv(t).runCtx(ctx, "get", enPath, "--json")
	if code != ExitInterrupted || out != "" || stderr != `{"type":"error","message":"interrupted"}`+"\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
	}
}

func TestOpenFailureExits2(t *testing.T) {
	var out, errb bytes.Buffer
	deps := Deps{Open: func(string, int, lookup.Emit) (*lookup.Library, func() error, error) {
		return nil, nil, errors.New("mkdir /nope: permission denied")
	}}
	code := Run(context.Background(), []string{"get", enPath}, &out, &errb, deps)
	if code != ExitFail || out.Len() != 0 || errb.String() != "error: mkdir /nope: permission denied\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
	}
}

func TestCacheFlagReachesOpen(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"find", "x"}, ""}, // the platform default
		{[]string{"find", "x", "--cache", "/tmp/c"}, "/tmp/c"},
		{[]string{"find", "x", "--cache="}, "."}, // pathlib.Path("") is "."
	}
	for _, c := range cases {
		e := newEnv(t)
		e.run(c.argv...)
		if len(e.caches) != 1 || e.caches[0] != c.want {
			t.Errorf("%v: Open got %q, want %q", c.argv, e.caches, c.want)
		}
	}
}

func TestWorkersFlagReachesOpen(t *testing.T) {
	cases := []struct {
		argv []string
		want int
	}{
		{[]string{"index", "--workers", "7"}, 7},
		{[]string{"index"}, defaultWorkers},
		{[]string{"find", "x"}, 0}, // only `index` takes --workers
	}
	for _, c := range cases {
		e := newEnv(t)
		e.run(c.argv...)
		if len(e.workers) != 1 || e.workers[0] != c.want {
			t.Errorf("%v: Open got workers %v, want %d", c.argv, e.workers, c.want)
		}
	}
}

func TestHelpAndVersionGoToStdout(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"--version"}, "staxdocs " + version.Version + "\n"},
		{[]string{"--help"}, helpTop},
		{[]string{"-h", "find"}, helpTop},
		{[]string{"find", "-h"}, helpFind},
		{[]string{"get", "--help"}, helpGet},
		{[]string{"section", "--he"}, helpSection},
		{[]string{"index", "-h", "--limit", "x"}, helpIndex}, // help acts when met
		{[]string{"mcp", "--help"}, helpMCP},
	}
	for _, c := range cases {
		e := newEnv(t)
		code, out, stderr := e.run(c.argv...)
		if code != ExitOK || out != c.want || stderr != "" || len(e.caches) != 0 {
			t.Errorf("%v: exit %d stdout %q stderr %q", c.argv, code, out, stderr)
		}
	}
}

// pipeWriter fails every write with err, as a closed pipe does.
type pipeWriter struct{ err error }

func (w pipeWriter) Write([]byte) (int, error) { return 0, w.err }

func TestClosedStdoutExits141(t *testing.T) {
	cases := []struct {
		name string
		err  error
		argv []string
		want int
	}{
		{"result", syscall.EPIPE, []string{"get", enPath, "--json"}, ExitPipe},
		{"version", syscall.EPIPE, []string{"--version"}, ExitPipe},
		{"wrapped", fmt.Errorf("write /dev/stdout: %w", syscall.EPIPE), []string{"get", enPath}, ExitPipe},
		{"other error", errors.New("disk full"), []string{"get", enPath, "--json"}, ExitFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var errb bytes.Buffer
			code := Run(context.Background(), c.argv, pipeWriter{c.err}, &errb, newEnv(t).deps())
			if code != c.want {
				t.Fatalf("exit %d, want %d; stderr %q", code, c.want, errb.String())
			}
			if strings.Contains(errb.String(), "done") {
				t.Fatalf("a done event after a failed write: %q", errb.String())
			}
		})
	}
}

func TestClosedStderrExits141(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{"find", "rotate"}, &out, pipeWriter{syscall.EPIPE}, newEnv(t).deps())
	if code != ExitPipe || out.Len() != 0 {
		t.Fatalf("exit %d stdout %q, want 141 and nothing written", code, out.String())
	}
}

func TestTTYProgressIsRedrawnInPlace(t *testing.T) {
	e := newEnv(t)
	e.tty = true
	code, _, stderr := e.run("index", "--lang", "de")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(stderr, "\r\x1b[Kfetched ") || !strings.HasSuffix(stderr, "\n") {
		t.Fatalf("stderr %q", stderr)
	}
	if n := strings.Count(stderr, "\n"); n != 1 {
		t.Fatalf("%d newlines in %q, want only the one that ends the progress line", n, stderr)
	}
}

// mcpRequests is a client's opening of a session and a few calls, as JSON Lines.
const mcpRequests = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get","arguments":{"page":"` + enPath + `"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"find","arguments":{"query":"rotate"}}}
`

// replies decodes stdout as JSON-RPC replies keyed by id, failing on any line that is not one.
func replies(t *testing.T, stdout string) map[float64]map[string]any {
	t.Helper()
	out := map[float64]map[string]any{}
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg["jsonrpc"] != "2.0" {
			t.Fatalf("stdout line %q is not a JSON-RPC message", line)
		}
		id, ok := msg["id"].(float64)
		if !ok {
			t.Fatalf("stdout line %q is not a reply", line)
		}
		out[id] = msg
	}
	return out
}

// `mcp` serves over Deps.Stdin and stdout through the same Deps.Open, writes nothing but the
// protocol to stdout and the Library's events to stderr as JSON Lines, and exits 0 at EOF.
func TestMCPServesStdinUntilEOF(t *testing.T) {
	e := newEnv(t)
	e.stdin = strings.NewReader(mcpRequests)
	code, out, stderr := e.run("mcp", "--cache", "/somewhere")
	if code != ExitOK {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if len(e.caches) != 1 || e.caches[0] != "/somewhere" {
		t.Fatalf("Open got caches %q, want the --cache value once", e.caches)
	}
	got := replies(t, out)
	if len(got) != 4 {
		t.Fatalf("%d replies, want 4:\n%s", len(got), out)
	}
	init, _ := got[1]["result"].(map[string]any)
	info, _ := init["serverInfo"].(map[string]any)
	if info["name"] != "staxdocs" || info["version"] != version.Version {
		t.Errorf("serverInfo %v", info)
	}
	list, _ := got[2]["result"].(map[string]any)
	tools, _ := list["tools"].([]any)
	if len(tools) != 3 {
		t.Errorf("tools/list %v, want three tools", list)
	}
	for _, id := range []float64{3, 4} {
		if r, _ := got[id]["result"].(map[string]any); r == nil || r["isError"] == true {
			t.Errorf("reply %v: %v", id, got[id])
		}
	}
	evs := events(t, stderr) // find on a cold cache: the partial-index event
	if len(evs) != 1 || evs[0]["type"] != "partial-index" {
		t.Errorf("stderr %q, want one partial-index event as JSON Lines", stderr)
	}
}

func TestMCPWithoutStdinExits2(t *testing.T) {
	e := newEnv(t)
	code, out, stderr := e.run("mcp")
	if code != ExitFail || out != "" || stderr != `{"type":"error","message":"mcp: no stdin"}`+"\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
	}
}

func TestMCPUsageErrorIsAPlainLine(t *testing.T) {
	code, out, stderr := newEnv(t).run("mcp", "--lang", "de")
	if code != ExitFail || out != "" || stderr != "error: usage: unrecognized arguments: --lang de\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
	}
}
