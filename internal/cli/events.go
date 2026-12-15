package cli

import (
	"fmt"
	"io"
	"math"
	"sync"

	"github.com/kevin-burns/staxdocs/internal/lookup"
)

// emitter writes events to stderr (contract §5): JSON Lines with --json, otherwise one human
// status line at a time, redrawn in place on a terminal. Safe for concurrent use: the fetcher
// emits retries from the worker goroutines of `index`.
type emitter struct {
	mu     sync.Mutex
	w      io.Writer
	json   bool
	tty    bool
	inline bool  // a progress line is on screen without its newline
	err    error // the first write error; a broken stderr pipe ends the run with 141
}

func newEmitter(w io.Writer, asJSON, tty bool) *emitter {
	return &emitter{w: w, json: asJSON, tty: tty && !asJSON}
}

func (e *emitter) emit(ev lookup.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.json {
		e.write(jsonLine(ev))
		return
	}
	if ev.Type == "progress" {
		line := fmt.Sprintf("fetched %d/%d %s, %d failed", count(ev.Done), count(ev.Total), ev.Lang, count(ev.Failed))
		if ev.ETASeconds != nil && *ev.ETASeconds != 0 {
			line += ", ~" + duration(*ev.ETASeconds) + " left"
		}
		if e.tty {
			e.write("\r\x1b[K" + line)
			e.inline = true
			return
		}
		e.write(line + "\n")
		return
	}
	if e.inline {
		e.write("\n")
		e.inline = false
	}
	switch ev.Type {
	case "done":
	case "partial-index":
		e.write("note: " + ev.Message + ". Build the full index with: " + ev.Hint + "\n")
	case "retry":
		e.write(fmt.Sprintf("retry %d: %s: %s\n", ev.Attempt, ev.URL, ev.Message))
	default:
		e.write(ev.Type + ": " + ev.Message + "\n")
	}
}

func (e *emitter) write(s string) {
	if _, err := io.WriteString(e.w, s); err != nil && e.err == nil {
		e.err = err
	}
}

func (e *emitter) failed() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.err
}

// writeStatus is one event outside a run (a usage error), before an emitter exists.
func writeStatus(w io.Writer, asJSON bool, ev lookup.Event) {
	newEmitter(w, asJSON, false).emit(ev)
}

// jsonLine is one JSON Lines record. An event that cannot be encoded (a NaN eta) becomes an
// error event saying so, rather than a silently missing line.
func jsonLine(ev lookup.Event) string {
	b, err := lookup.EncodeEvent(ev)
	if err != nil {
		b, err = lookup.EncodeEvent(lookup.Event{Type: "error", Message: "cannot encode " + ev.Type + " event: " + err.Error()})
		if err != nil { // unreachable: an error event has no float
			return `{"type":"error"}` + "\n"
		}
	}
	return string(b) + "\n"
}

func count(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// duration is the reference's _duration: whole seconds, "1m05s" from a minute up.
func duration(seconds float64) string {
	total := int64(math.Trunc(seconds))
	if m, s := total/60, total%60; m != 0 {
		return fmt.Sprintf("%dm%02ds", m, s)
	}
	return fmt.Sprintf("%ds", total)
}
