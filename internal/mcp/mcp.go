// Package mcp is MCP mode (contract §4.4): find, get and section as tools of a Model Context
// Protocol server over stdio. Like internal/cli it is an adapter over *lookup.Library and
// decides nothing the Library decides; internal/lookup does not know it exists.
//
// stdout carries the protocol and nothing else. The Library's events (partial-index, error,
// retry) go to the next Emit, which the CLI points at stderr as JSON Lines (§5).
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/version"
)

// Server is one MCP session's worth of state. Tool calls run one at a time: that is what
// lets each call see exactly the partial-index notices its own Find raised, and it keeps an
// agent that calls find in parallel from multiplying the on-demand fetches of §7.3.
type Server struct {
	next  lookup.Emit
	turn  chan struct{} // a token: held by the tool call in progress
	grace time.Duration // the longest the end of stdin waits for the replies still owed

	mu    sync.Mutex
	notes []string // partial-index notices raised by the call in progress
}

// New is a Server whose events, after it has looked at them, go on to next (nil: dropped).
// Pass its Emit to the Library that Serve will serve.
func New(next lookup.Emit) *Server {
	if next == nil {
		next = func(lookup.Event) {}
	}
	return &Server{next: next, turn: make(chan struct{}, 1), grace: drainGrace}
}

// Emit receives the Library's events. Safe for concurrent use.
func (s *Server) Emit(ev lookup.Event) {
	if ev.Type == "partial-index" {
		s.mu.Lock()
		s.notes = append(s.notes, notice(ev))
		s.mu.Unlock()
	}
	s.next(ev)
}

// notice is the text an agent sees for a partial-index event. The index is the user's to
// start: it is a crawl of the whole site, so the agent asks first.
func notice(ev lookup.Event) string {
	return fmt.Sprintf("note: %s. A complete index needs `%s --all`, run in a terminal: "+
		"it crawls docs.stackit.cloud, so ask the user first.", ev.Message, ev.Hint)
}

// Serve answers MCP requests read from in with replies written to out until in ends or ctx
// is cancelled; both are a clean end (nil). At the end of in, every call read before it is
// answered first, for at most drainGrace; the calls then still unanswered are dropped, with an
// error event naming how many (drain.go). If in is an io.Closer, the end closes it; out stays
// open.
func (s *Server) Serve(ctx context.Context, lib *lookup.Library, in io.Reader, out io.Writer) error {
	srv, err := s.server(lib)
	if err != nil {
		return err
	}
	stop := make(chan struct{})
	defer close(stop)
	p := newPending()
	dropped := func(n int) {
		s.next(lookup.Event{Type: "error", Message: fmt.Sprintf(
			"stdin ended and the calls still running did not finish within %s: %d pending replies dropped", s.grace, n)})
	}
	err = srv.Run(ctx, &sdk.IOTransport{Reader: newDrainReader(in, p, stop, s.grace, dropped), Writer: drainWriter{out, p}})
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return nil
	}
	return err
}

const instructions = "Unofficial lookup over the STACKIT documentation (docs.stackit.cloud), " +
	"in English (lang \"en\") and German (\"de\"). Not affiliated with or endorsed by STACKIT. " +
	"Use find to rank sections, then get for a page's outline or section for one section's " +
	"markdown. Cite every fact that you take from the docs. Give the section url with its " +
	"#anchor, and last_updated and retrieved from the section result. Give the URL of each " +
	"image or diagram that you use: images are in the markdown as absolute URLs. If find has " +
	"no hits after you rephrase, say that you found nothing. Do not guess. " +
	"When find reports index.complete false, results may miss pages: a complete " +
	"index needs `staxdocs index --all`, run by the user in a terminal (it crawls the whole " +
	"site), so ask the user before suggesting it."

// server is the SDK server with the three tools over lib.
func (s *Server) server(lib *lookup.Library) (*sdk.Server, error) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "staxdocs", Version: version.Version},
		&sdk.ServerOptions{
			Instructions: instructions,
			// No logging capability: events go to stderr, not over the protocol.
			Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
		})
	tools, err := toolDefs()
	if err != nil {
		return nil, err
	}
	sdk.AddTool(srv, tools["find"], handler(s, func(ctx context.Context, in findArgs) (contract.FindResult, error) {
		return lib.Find(ctx, in.Query, in.Lang, in.Limit)
	}))
	sdk.AddTool(srv, tools["get"], handler(s, func(ctx context.Context, in getArgs) (contract.OutlineResult, error) {
		return lib.Outline(ctx, in.Page, in.Lang)
	}))
	sdk.AddTool(srv, tools["section"], handler(s, func(ctx context.Context, in sectionArgs) (contract.SectionResult, error) {
		return lib.Section(ctx, in.Page, in.Section, in.Lang)
	}))
	return srv, nil
}

// The tool arguments. The SDK fills the defaults of the input schema before decoding.
type findArgs struct {
	Query string `json:"query"`
	Lang  string `json:"lang"`
	Limit int    `json:"limit"`
}

type getArgs struct {
	Page string `json:"page"`
	Lang string `json:"lang"`
}

type sectionArgs struct {
	Page    string `json:"page"`
	Section string `json:"section"`
	Lang    string `json:"lang"`
}

// handler runs one use case as a tool call: structured content is the contract result, the
// first text item is the same result as contract.Encode writes it (byte for byte the CLI's
// --json stdout), and each partial-index notice of the call follows as one more text item.
// Any error, a *lookup.Error or a store failure, is a tool error carrying its message, and
// an error event on stderr as the CLI writes one. No hits is a result, not an error. A call
// that ends because its context ended (the client cancelled it, or the process is being
// interrupted) raises no event: it is not a failure of the lookup, and the client is told
// by the cancellation it sent or by the process ending.
func handler[In, Out any](s *Server, run func(context.Context, In) (Out, error)) sdk.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		var zero Out
		out, notes, err := exclusive(ctx, s, func() (Out, error) { return run(ctx, in) })
		var buf bytes.Buffer
		if err == nil {
			err = contract.Encode(&buf, out)
		}
		if err != nil {
			if ctx.Err() == nil {
				s.next(lookup.Event{Type: "error", Message: err.Error()})
			}
			return nil, zero, err
		}
		content := []sdk.Content{&sdk.TextContent{Text: buf.String()}}
		for _, n := range notes {
			content = append(content, &sdk.TextContent{Text: n})
		}
		return &sdk.CallToolResult{Content: content}, out, nil
	}
}

// exclusive runs f once no other tool call is running, and gives the partial-index notices
// emitted while it ran.
func exclusive[Out any](ctx context.Context, s *Server, f func() (Out, error)) (Out, []string, error) {
	var zero Out
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return zero, nil, ctx.Err()
	}
	defer func() { <-s.turn }()
	s.mu.Lock()
	s.notes = nil
	s.mu.Unlock()
	out, err := f()
	s.mu.Lock()
	notes := s.notes
	s.notes = nil
	s.mu.Unlock()
	return out, notes, err
}

// -- tool definitions --------------------------------------------------------------------------

const (
	langSchema = `{"type": "string", "enum": ["en", "de"], "default": "en",
		"description": "documentation language: en (English) or de (German)"}`
	pageSchema = `{"type": "string", "minLength": 1,
		"description": "a docs.stackit.cloud page URL or path, e.g. /products/storage/object-storage/"}`
	indexAdvice = " If the result says index.complete false, the index is partial and results may " +
		"miss pages: a complete index needs `staxdocs index --all`, which crawls docs.stackit.cloud " +
		"and is run by the user in a terminal, not by this server. Ask the user before suggesting it."
)

var readOnly = &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}

func ptr[T any](v T) *T { return &v }

// toolDefs are find, get and section with their input schemas and, from the contract's
// schema, their output schemas. index is deliberately not a tool (§4.4).
func toolDefs() (map[string]*sdk.Tool, error) {
	find, err := outputSchema("find_result")
	if err != nil {
		return nil, err
	}
	outline, err := outputSchema("outline_result")
	if err != nil {
		return nil, err
	}
	section, err := outputSchema("section_result")
	if err != nil {
		return nil, err
	}
	return map[string]*sdk.Tool{
		"find": {
			Name:  "find",
			Title: "Find in the STACKIT docs",
			Description: "Rank sections of the STACKIT documentation (docs.stackit.cloud) for a query " +
				"(BM25). Returns hits with page title, section URL, score and snippet. No hits is not " +
				"evidence the docs say nothing: rephrase, or try the other language. A hit has no " +
				"last_updated: read it with section before you cite it." +
				" While the local index is partial, the best-matching unindexed pages are fetched " +
				"from docs.stackit.cloud first." + indexAdvice,
			InputSchema: json.RawMessage(`{"type": "object", "additionalProperties": false,
				"required": ["query"],
				"properties": {
					"query": {"type": "string", "minLength": 1, "description": "search words"},
					"lang": ` + langSchema + `,
					"limit": {"type": "integer", "minimum": 0, "default": 5,
						"description": "most hits to return"}}}`),
			OutputSchema: find,
			Annotations:  readOnly,
		},
		"get": {
			Name:  "get",
			Title: "Outline of a STACKIT docs page",
			Description: "A page's outline: title, URL, last update, language alternates and its " +
				"sections (anchor, heading, level), without bodies. The page is fetched from " +
				"docs.stackit.cloud unless the local copy is from today.",
			InputSchema: json.RawMessage(`{"type": "object", "additionalProperties": false,
				"required": ["page"],
				"properties": {"page": ` + pageSchema + `, "lang": ` + langSchema + `}}`),
			OutputSchema: outline,
			Annotations:  readOnly,
		},
		"section": {
			Name:  "section",
			Title: "One section of a STACKIT docs page",
			Description: "One section of a page as markdown, with its subsections and links. The " +
				"page is fetched from docs.stackit.cloud unless the local copy is from today. An " +
				"unknown section is an error that lists the page's anchors. Cite url, last_updated " +
				"and retrieved for each fact you use. Images stay in the markdown as absolute URLs, " +
				"not in links.",
			InputSchema: json.RawMessage(`{"type": "object", "additionalProperties": false,
				"required": ["page", "section"],
				"properties": {"page": ` + pageSchema + `,
					"section": {"type": "string", "minLength": 1,
						"description": "#anchor (as get lists them) or heading text"},
					"lang": ` + langSchema + `}}`),
			OutputSchema: section,
			Annotations:  readOnly,
		},
	}, nil
}

// outputSchema is $defs/<def> of contract/staxdocs.schema.json as a standalone schema: the
// definition itself (an object schema, as MCP requires of an output schema) carrying the
// $defs it reaches through $ref.
func outputSchema(def string) (json.RawMessage, error) {
	var doc struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(contract.SchemaJSON, &doc); err != nil {
		return nil, fmt.Errorf("contract schema: %w", err)
	}
	root, ok := doc.Defs[def].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("contract schema: no object $defs/%s", def)
	}
	reached := map[string]any{}
	queue := refs(root)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, done := reached[name]; done {
			continue
		}
		d, ok := doc.Defs[name]
		if !ok {
			return nil, fmt.Errorf("contract schema: $defs/%s is referenced but not defined", name)
		}
		reached[name] = d
		queue = append(queue, refs(d)...)
	}
	out := make(map[string]any, len(root)+1)
	for k, v := range root {
		out[k] = v
	}
	if len(reached) > 0 {
		out["$defs"] = reached
	}
	return json.Marshal(out)
}

// refs are the $defs names that v refers to, sorted.
func refs(v any) []string {
	var names []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "$ref" {
					if name, ok := strings.CutPrefix(s, "#/$defs/"); ok {
						names = append(names, name)
					}
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	sort.Strings(names)
	return names
}
