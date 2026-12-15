// Package cli is the command-line adapter of contract §4–5: arguments in, Library calls,
// output out. It decides nothing that internal/lookup decides. stdout is the payload, stderr
// is status; --json makes stdout one JSON document and stderr JSON Lines events.
package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/mcp"
	"github.com/kevin-burns/staxdocs/internal/version"
)

// Exit codes (contract §4.1).
const (
	ExitOK          = 0
	ExitNoMatch     = 1
	ExitFail        = 2
	ExitInterrupted = 130
	ExitPipe        = 141
)

const (
	defaultWorkers = lookup.DefaultWorkers
	maxWorkers     = lookup.MaxWorkers
)

// Deps is the outside world of a run, so that tests can build the Library on fakes.
type Deps struct {
	// Open builds the Library for one run over the cache directory cache ("" means the
	// platform default), sending its events, and its fetcher's, to emit. workers is how
	// many requests the command makes at once (the --workers value; 0 when the command
	// takes none), so the fetcher can size its connection pool to match. release, if not
	// nil, is called once the command has run, before its output is written.
	Open func(cache string, workers int, emit lookup.Emit) (lib *lookup.Library, release func() error, err error)
	// StderrTTY: stderr is a terminal, so progress redraws one line in place.
	StderrTTY bool
	// Stdin is what `mcp` reads its client's requests from. No other command reads stdin.
	Stdin io.Reader
}

func versionString() string { return version.Version }

// Run is one invocation: argv without the program name. It returns the exit code.
func Run(ctx context.Context, argv []string, stdout, stderr io.Writer, deps Deps) int {
	a, out, err := parse(argv)
	if err != nil {
		// As the reference: the usage error's shape follows a literal --json anywhere in argv.
		writeStatus(stderr, slices.Contains(argv, "--json"), lookup.Event{Type: "error", Message: "usage: " + err.Error()})
		return ExitFail
	}
	if out != "" { // --help or --version
		return written(stdout, out, nil)
	}
	if a.command == "mcp" {
		return serveMCP(ctx, a, stdout, stderr, deps)
	}
	em := newEmitter(stderr, a.json, deps.StderrTTY)
	lib, release, err := deps.Open(a.cache, a.workers, em.emit)
	if err != nil {
		em.emit(lookup.Event{Type: "error", Message: err.Error()})
		return ExitFail
	}
	result, code, err := dispatch(ctx, lib, a)
	if release != nil { // before any output, so that `done` stays the last event
		if rerr := release(); rerr != nil && err == nil {
			err = rerr
		}
	}
	if err != nil {
		var le *lookup.Error
		switch {
		case errors.As(err, &le):
			em.emit(lookup.Event{Type: "error", Message: le.Error()})
		case ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)):
			em.emit(lookup.Event{Type: "error", Message: "interrupted"})
			return ExitInterrupted
		default: // a store failure: the reference would die with a traceback
			em.emit(lookup.Event{Type: "error", Message: err.Error()})
		}
		return pipeOr(em, ExitFail)
	}
	if brokenPipe(em.failed()) { // the reference stops at the first write to a closed stderr
		return ExitPipe
	}
	var buf bytes.Buffer
	if a.json {
		err = contract.Encode(&buf, result)
	} else {
		var s string
		s, err = text(result)
		buf.WriteString(s)
	}
	if err != nil {
		em.emit(lookup.Event{Type: "error", Message: err.Error()})
		return ExitFail
	}
	if code := written(stdout, buf.String(), em); code != ExitOK {
		return code
	}
	em.emit(lookup.Event{Type: "done"})
	return pipeOr(em, code)
}

// dispatch runs the command and gives its result and exit code.
func dispatch(ctx context.Context, lib *lookup.Library, a args) (any, int, error) {
	switch a.command {
	case "find":
		r, err := lib.Find(ctx, strings.Join(a.words, " "), a.lang, a.limit)
		if err != nil || len(r.Hits) > 0 {
			return r, ExitOK, err
		}
		return r, ExitNoMatch, nil
	case "get":
		r, err := lib.Outline(ctx, a.page, a.lang)
		return r, ExitOK, err
	case "section":
		r, err := lib.Section(ctx, a.page, a.section, a.lang)
		return r, ExitOK, err
	}
	langs := []string{a.lang}
	if a.all {
		langs = []string{"en", "de"}
	}
	r, err := lib.BuildIndex(ctx, langs, a.workers)
	if err != nil || len(r.Failed) > 0 {
		return r, ExitFail, err
	}
	return r, ExitOK, nil
}

// serveMCP is `mcp` (contract §4.4): an MCP server on stdin and stdout until stdin ends or
// ctx is cancelled, both exit 0. stdout carries the protocol only; events go to stderr as
// JSON Lines, as with --json.
func serveMCP(ctx context.Context, a args, stdout, stderr io.Writer, deps Deps) int {
	em := newEmitter(stderr, true, false)
	if deps.Stdin == nil {
		em.emit(lookup.Event{Type: "error", Message: "mcp: no stdin"})
		return ExitFail
	}
	srv := mcp.New(em.emit)
	lib, release, err := deps.Open(a.cache, 0, srv.Emit)
	if err != nil {
		em.emit(lookup.Event{Type: "error", Message: err.Error()})
		return ExitFail
	}
	err = srv.Serve(ctx, lib, deps.Stdin, stdout)
	if release != nil {
		if rerr := release(); rerr != nil && err == nil {
			err = rerr
		}
	}
	if err != nil {
		if brokenPipe(err) {
			return ExitPipe
		}
		em.emit(lookup.Event{Type: "error", Message: "mcp: " + err.Error()})
		return pipeOr(em, ExitFail)
	}
	return pipeOr(em, ExitOK)
}

// written writes s to stdout: ExitOK, ExitPipe when the reader has gone (contract §4.1), or
// ExitFail with an error event for any other write failure.
func written(stdout io.Writer, s string, em *emitter) int {
	_, err := io.WriteString(stdout, s)
	switch {
	case err == nil:
		return ExitOK
	case brokenPipe(err):
		return ExitPipe
	}
	if em != nil {
		em.emit(lookup.Event{Type: "error", Message: "stdout: " + err.Error()})
	}
	return ExitFail
}

// pipeOr is ExitPipe when stderr's reader has gone, otherwise code.
func pipeOr(em *emitter, code int) int {
	if brokenPipe(em.failed()) {
		return ExitPipe
	}
	return code
}
