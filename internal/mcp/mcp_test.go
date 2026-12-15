package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/store"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

const enPath = "/products/demo/notes/how-tos/rotate-notes-keys/"

// siteFetcher serves testdata/site as internal/cli's tests do: ETag = first 16 hex digits of
// the body's sha256, a matching If-None-Match gets 304, a missing fixture is a 404. It never
// touches the network.
type siteFetcher struct{}

func (siteFetcher) Get(ctx context.Context, url string, v *lookup.Validators) (lookup.Response, error) {
	if err := ctx.Err(); err != nil {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: err.Error()}
	}
	body, err := testsite.Fetch(url)
	if errors.Is(err, fs.ErrNotExist) {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: "HTTP 404", Status: 404}
	}
	if err != nil {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: err.Error()}
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:])[:16] + `"`
	if v != nil && v.ETag == etag {
		return lookup.Response{URL: url, Status: 304, Validators: *v}, nil
	}
	return lookup.Response{URL: url, Status: 200, Body: body, Validators: lookup.Validators{ETag: etag}}, nil
}

// recorder is the stderr side: the events the Server passes on.
type recorder struct {
	mu  sync.Mutex
	evs []lookup.Event
}

func (r *recorder) emit(ev lookup.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evs = append(r.evs, ev)
}

func (r *recorder) of(kind string) []lookup.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []lookup.Event
	for _, ev := range r.evs {
		if ev.Type == kind {
			out = append(out, ev)
		}
	}
	return out
}

// fixture is the library state of internal/cli's golden tests: an on-disk store in a temp
// dir, the fixture site, the clock fixed at 2026-12-15T09:00:00Z.
type fixture struct {
	srv    *Server
	lib    *lookup.Library
	stderr *recorder
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{stderr: &recorder{}}
	f.srv = New(f.stderr.emit)
	f.lib = lookup.New(st, siteFetcher{}, lookup.Options{Emit: f.srv.Emit,
		Now:       func() time.Time { return time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC) },
		Monotonic: func() time.Duration { return 0 }})
	return f
}

// client connects an SDK client to the fixture's server over the in-memory transport. The
// SDK client asks for its newest protocol version, 2026-07-28; clientAt asks for another.
func (f *fixture) client(t *testing.T) *sdk.ClientSession { return f.clientAt(t, "") }

// clientAt is client at protocol version v ("": the SDK's newest). It fails the test if the
// session ends up at another version: a client that asks for 2025-06-18 must have done the
// initialize handshake, and one that asks for 2026-07-28 must not have.
func (f *fixture) clientAt(t *testing.T, v string) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv, err := f.srv.server(f.lib)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil).
		Connect(ctx, ct, &sdk.ClientSessionOptions{ProtocolVersion: v})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	if got := cs.InitializeResult().ProtocolVersion; v != "" && got != v {
		t.Fatalf("session at protocol version %s, want %s", got, v)
	}
	return cs
}

// versions are the protocol versions the tool tests run at: the last one with the
// initialize handshake that staxdocs was first tested with, and the stateless one of the
// 2026-07-28 revision, where every request carries its version and capabilities in _meta.
var versions = []string{"2025-06-18", "2026-07-28"}

func call(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error %v", name, err)
	}
	return res
}

func texts(t *testing.T, res *sdk.CallToolResult) []string {
	t.Helper()
	var out []string
	for _, c := range res.Content {
		tc, ok := c.(*sdk.TextContent)
		if !ok {
			t.Fatalf("content %T, want text only", c)
		}
		out = append(out, tc.Text)
	}
	return out
}

func golden(t *testing.T, rel string) string {
	t.Helper()
	raw, err := testsite.Golden(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v in %s", err, s)
	}
	return v
}

// reencode is structured content decoded into the contract type and written as
// contract.Encode writes it: equal to a golden when the structured content has the
// golden's fields and values.
func reencode[T any](t *testing.T, structured any) string {
	t.Helper()
	raw, err := json.Marshal(structured)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v T
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("structured content %s: %v", raw, err)
	}
	var buf bytes.Buffer
	if err := contract.Encode(&buf, v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

const (
	langWant = `{"type": "string", "enum": ["en", "de"], "default": "en",
		"description": "documentation language: en (English) or de (German)"}`
	pageWant = `{"type": "string", "minLength": 1,
		"description": "a docs.stackit.cloud page URL or path, e.g. /products/storage/object-storage/"}`
)

// tools/list is exactly find, get and section (index is not a tool), read-only, with these
// input schemas and the contract's result shapes as output schemas.
func TestToolsListIsFindGetSectionWithTheirSchemas(t *testing.T) {
	for _, v := range versions {
		t.Run(v, func(t *testing.T) { toolsList(t, v) })
	}
}

func toolsList(t *testing.T, v string) {
	t.Helper()
	res, err := newFixture(t).clientAt(t, v).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		input  string
		output string // the $defs entry of contract/staxdocs.schema.json
	}{
		"find": {`{"type": "object", "additionalProperties": false, "required": ["query"],
			"properties": {"query": {"type": "string", "minLength": 1, "description": "search words"},
				"lang": ` + langWant + `,
				"limit": {"type": "integer", "minimum": 0, "default": 5, "description": "most hits to return"}}}`,
			"find_result"},
		"get": {`{"type": "object", "additionalProperties": false, "required": ["page"],
			"properties": {"page": ` + pageWant + `, "lang": ` + langWant + `}}`, "outline_result"},
		"section": {`{"type": "object", "additionalProperties": false, "required": ["page", "section"],
			"properties": {"page": ` + pageWant + `,
				"section": {"type": "string", "minLength": 1, "description": "#anchor (as get lists them) or heading text"},
				"lang": ` + langWant + `}}`, "section_result"},
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		w, ok := want[tool.Name]
		if !ok {
			continue
		}
		if got := decode(t, mustJSON(t, tool.InputSchema)); !reflect.DeepEqual(got, decode(t, w.input)) {
			t.Errorf("%s input schema\n%s\nwant\n%s", tool.Name, mustJSON(t, tool.InputSchema), w.input)
		}
		out, ok := tool.OutputSchema.(map[string]any)
		if !ok || out["type"] != "object" {
			t.Errorf("%s output schema %v, want an object schema", tool.Name, tool.OutputSchema)
		}
		def := contractDef(t, w.output)
		for _, k := range []string{"required", "properties", "additionalProperties"} {
			if !reflect.DeepEqual(out[k], def[k]) {
				t.Errorf("%s output schema %s = %v, want contract $defs/%s's %v", tool.Name, k, out[k], w.output, def[k])
			}
		}
		if a := tool.Annotations; a == nil || !a.ReadOnlyHint {
			t.Errorf("%s annotations %+v, want read-only", tool.Name, a)
		}
		if tool.Name == "find" && !strings.Contains(tool.Description, "staxdocs index --all") {
			t.Errorf("find description does not tell the agent about `staxdocs index --all`: %s", tool.Description)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"find", "get", "section"}) {
		t.Fatalf("tools %v, want exactly find, get, section", names)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func contractDef(t *testing.T, name string) map[string]any {
	t.Helper()
	var doc struct {
		Defs map[string]map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(contract.SchemaJSON, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Defs[name]
}

// Each tool gives the CLI's --json stdout byte for byte as its first text item, and the same
// result as structured content, for the library state of internal/cli's golden tests.
func TestToolsMatchCLIGoldens(t *testing.T) {
	for _, v := range versions {
		for _, c := range goldenCases {
			t.Run(v+"/"+c.golden, func(t *testing.T) { c.check(t, v) })
		}
	}
}

// goldenCase is one tool call and the CLI golden its result must equal.
type goldenCase struct {
	golden  string
	index   bool // `index --all` first
	tool    string
	args    map[string]any
	partial bool
	encode  func(*testing.T, any) string
}

var goldenCases = []goldenCase{
	// lang left out: the input schema's default "en" applies.
	{"cli/get-en-rotate-notes-keys.json", false, "get", map[string]any{"page": enPath}, false,
		reencode[contract.OutlineResult]},
	{"cli/section-en-rotate-the-key.json", false, "section",
		map[string]any{"page": enPath, "section": "#rotate-the-key", "lang": "en"}, false,
		reencode[contract.SectionResult]},
	{"cli/find-en-create-a-notebook.json", false, "find",
		map[string]any{"query": "create a notebook", "limit": 3}, true, reencode[contract.FindResult]},
	{"cli/find-de-schluessel-rotieren.json", true, "find",
		map[string]any{"query": "Sicherung Schlüssel rotieren", "lang": "de", "limit": 2}, false,
		reencode[contract.FindResult]},
}

// check runs the call over an SDK client at protocol version v on a fresh fixture.
func (c goldenCase) check(t *testing.T, v string) {
	t.Helper()
	f := newFixture(t)
	if c.index {
		if _, err := f.lib.BuildIndex(context.Background(), []string{"en", "de"}, 0); err != nil {
			t.Fatal(err)
		}
	}
	res := call(t, f.clientAt(t, v), c.tool, c.args)
	got := texts(t, res)
	if res.IsError || len(got) == 0 {
		t.Fatalf("isError %v, content %q", res.IsError, got)
	}
	want := golden(t, c.golden)
	if got[0] != want {
		t.Errorf("text\n%s\nwant\n%s", got[0], want)
	}
	if s := c.encode(t, res.StructuredContent); s != want {
		t.Errorf("structured content\n%s\nwant\n%s", s, want)
	}
	if c.partial {
		if len(got) != 2 || !strings.Contains(got[1], "index is partial") ||
			!strings.Contains(got[1], "staxdocs index --all") || !strings.Contains(got[1], "ask the user") {
			t.Errorf("content %q, want the JSON and then the partial-index notice", got)
		}
		if evs := f.stderr.of("partial-index"); len(evs) != 1 {
			t.Errorf("stderr partial-index events %v, want one", evs)
		}
	} else if len(got) != 1 {
		t.Errorf("content %q, want the JSON only", got)
	}
}

// A page that is not in the catalogue is a tool error with the Library's message, and an
// error event on stderr; the session goes on.
func TestUnknownPageIsAToolError(t *testing.T) {
	f := newFixture(t)
	cs := f.client(t)
	for tool, args := range map[string]map[string]any{
		"get":     {"page": "/no/such/page/"},
		"section": {"page": "/no/such/page/", "section": "x"},
	} {
		res := call(t, cs, tool, args)
		got := texts(t, res)
		if !res.IsError || len(got) != 1 || !strings.Contains(got[0], "/no/such/page/ is not in the catalogue") {
			t.Errorf("%s: isError %v, content %q, want a tool error naming the page", tool, res.IsError, got)
		}
	}
	if evs := f.stderr.of("error"); len(evs) != 2 || !strings.Contains(evs[0].Message, "not in the catalogue") {
		t.Errorf("stderr error events %v, want one per failed call", evs)
	}
	if res := call(t, cs, "get", map[string]any{"page": enPath}); res.IsError {
		t.Errorf("get after a tool error: %q", texts(t, res))
	}
}

// No match is a find_result with no hits, not an error: the CLI's exit 1, which still prints
// what was searched.
func TestFindWithoutMatchIsAResultWithNoHits(t *testing.T) {
	res := call(t, newFixture(t).client(t), "find", map[string]any{"query": "kubernetes"})
	got := texts(t, res)
	if res.IsError || len(got) == 0 {
		t.Fatalf("isError %v, content %q, want a result", res.IsError, got)
	}
	var r struct {
		Query string `json:"query"`
		Lang  string `json:"lang"`
		Hits  []any  `json:"hits"`
	}
	if err := json.Unmarshal([]byte(got[0]), &r); err != nil {
		t.Fatal(err)
	}
	if r.Query != "kubernetes" || r.Lang != "en" || r.Hits == nil || len(r.Hits) != 0 {
		t.Fatalf("result %+v, want query kubernetes, lang en and hits []", r)
	}
}

// Arguments outside the input schema never reach the Library.
func TestInvalidArgumentsAreToolErrors(t *testing.T) {
	cs := newFixture(t).client(t)
	for _, args := range []map[string]any{
		{"query": "key", "lang": "fr"},
		{"query": "key", "limit": -1},
		{"lang": "en"},
		{"query": "key", "workers": 8},
	} {
		if res := call(t, cs, "find", args); !res.IsError {
			t.Errorf("find %v: %q, want a tool error", args, texts(t, res))
		}
	}
}

// serve runs Serve over pipes, as main does over stdin and stdout, and connects an SDK
// client to the other ends. wire is every byte Serve wrote to its stdout.
type served struct {
	cs   *sdk.ClientSession
	wire *bytes.Buffer
	inW  *io.PipeWriter
	done chan error
	f    *fixture
}

type teeWriter struct {
	mu  sync.Mutex
	w   io.Writer
	buf *bytes.Buffer
}

func (t *teeWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf.Write(p)
	t.mu.Unlock()
	return t.w.Write(p)
}

func serve(t *testing.T, ctx context.Context) *served {
	t.Helper()
	f := newFixture(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &served{wire: &bytes.Buffer{}, inW: inW, done: make(chan error, 1), f: f}
	go func() {
		s.done <- f.srv.Serve(ctx, f.lib, inR, &teeWriter{w: outW, buf: s.wire})
		_ = outW.Close()
	}()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil).
		Connect(ctx, &sdk.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.cs = cs
	return s
}

func (s *served) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
		return nil
	}
}

// stdout is the protocol channel: every line Serve writes is a JSON-RPC 2.0 message, even
// for a call whose Library raises events; the events reach stderr instead. The end of stdin
// ends Serve with nil.
func TestServeWritesOnlyProtocolToStdoutAndEndsAtEOF(t *testing.T) {
	s := serve(t, context.Background())
	res := call(t, s.cs, "find", map[string]any{"query": "create a notebook", "limit": 3}) // partial: events
	if res.IsError {
		t.Fatalf("find: %q", texts(t, res))
	}
	_ = call(t, s.cs, "get", map[string]any{"page": "/no/such/page/"}) // an error event
	if len(s.f.stderr.of("partial-index")) != 1 || len(s.f.stderr.of("error")) != 1 {
		t.Fatalf("stderr events %v, want one partial-index and one error", s.f.stderr.evs)
	}
	_ = s.inW.Close() // EOF on stdin
	if err := s.wait(t); err != nil {
		t.Fatalf("Serve after EOF: %v, want nil", err)
	}
	_ = s.cs.Close()
	lines := 0
	sc := bufio.NewScanner(bytes.NewReader(s.wire.Bytes()))
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Errorf("stdout line is not a JSON-RPC message: %q", sc.Text())
		}
		lines++
	}
	if lines < 3 { // initialize, find and get replies at least
		t.Errorf("stdout had %d lines:\n%s", lines, s.wire)
	}
	if strings.Contains(s.wire.String(), `"type":"partial-index"`) {
		t.Error("an event reached stdout")
	}
}

// Ctrl-C (a cancelled context) ends Serve with nil, with stdin still open.
func TestServeEndsCleanlyWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := serve(t, ctx)
	if _, err := s.cs.ListTools(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := s.wait(t); err != nil {
		t.Fatalf("Serve after cancel: %v, want nil", err)
	}
	_ = s.cs.Close()
}

// The output schema of each tool accepts its golden: the structured content validates.
// (TestToolsMatchCLIGoldens goes through the SDK, which validates output; this pins that
// outputSchema keeps the $defs its $refs need, which the SDK would reject at AddTool.)
func TestOutputSchemaCarriesTheDefsItReferences(t *testing.T) {
	raw, err := outputSchema("find_result")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range s.Defs {
		got = append(got, k)
	}
	slices.Sort(got)
	if want := []string{"hit", "index_state", "lang"}; !slices.Equal(got, want) {
		t.Fatalf("$defs %v, want %v", got, want)
	}
	if _, err := outputSchema("no_such_def"); err == nil {
		t.Fatal("outputSchema of an unknown def: no error")
	}
}

// A call that ends because its context ended (the client cancelled it, or the process is
// being interrupted) is not a failure of the lookup: no error event on stderr. A real failure
// still has one.
func TestCancelledCallRaisesNoErrorEvent(t *testing.T) {
	f := newFixture(t)
	run := func(ctx context.Context, _ struct{}) (struct{}, error) { return struct{}{}, ctx.Err() }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := handler(f.srv, run)(ctx, nil, struct{}{}); err == nil {
		t.Fatal("a cancelled call returned no error")
	}
	if evs := f.stderr.of("error"); len(evs) != 0 {
		t.Fatalf("a cancelled call raised %v", evs)
	}

	fail := func(context.Context, struct{}) (struct{}, error) { return struct{}{}, errors.New("boom") }
	if _, _, err := handler(f.srv, fail)(context.Background(), nil, struct{}{}); err == nil {
		t.Fatal("a failed call returned no error")
	}
	if evs := f.stderr.of("error"); len(evs) != 1 || evs[0].Message != "boom" {
		t.Fatalf("a failed call raised %v, want one error event %q", evs, "boom")
	}
}

// The citation rule is the point of the tool for agents (README "find, read, cite"): every
// agent session reads it from the server instructions and the section tool description.
func TestAgentTextCarriesTheCitationRule(t *testing.T) {
	for _, want := range []string{"Cite every fact", "#anchor", "last_updated", "retrieved"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("server instructions lack %q", want)
		}
	}
}
