package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
	"time"
)

// The SDK ends a session the moment its reader sees the end of stdin, dropping every call
// still in flight, the reply to initialize included: `printf '...' | staxdocs mcp` would
// print nothing. drain makes the end of stdin a clean end instead: the reader holds back the
// EOF until every call it has passed on has its reply on stdout, or the peer cancelled it
// (notifications/cancelled, whose call the SDK never answers), or the session is over, or
// the grace is up: the wait is bounded, so a call that never finishes cannot hold the
// process.

// drainGrace is the longest the end of stdin waits for the replies still owed.
const drainGrace = 10 * time.Second

// classifyMax is the longest line the reader looks at (it is the size of its buffer). A longer
// one is passed on as it is, and a call in it is not waited for; no request of these tools
// comes near it. The writer has no such cap: a reply is in memory already, and it is far
// longer than its request (a section goes out twice, as text and as structured content), so
// a cap there would leave the call unanswered for ever.
const classifyMax = 1 << 20

// pending is the set of calls read from stdin and not yet answered, by JSON id.
type pending struct {
	mu      sync.Mutex
	ids     map[string]bool
	changed chan struct{} // a token: the set shrank
}

func newPending() *pending {
	return &pending{ids: map[string]bool{}, changed: make(chan struct{}, 1)}
}

func (p *pending) add(id string) {
	p.mu.Lock()
	p.ids[id] = true
	p.mu.Unlock()
}

func (p *pending) done(id string) {
	p.mu.Lock()
	delete(p.ids, id)
	p.mu.Unlock()
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// wait returns when no call is pending, stop is closed or the grace is up. It gives the
// number of calls it gave up on: 0 unless the grace ran out.
func (p *pending) wait(stop <-chan struct{}, grace time.Duration) int {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	for {
		p.mu.Lock()
		n := len(p.ids)
		p.mu.Unlock()
		if n == 0 {
			return 0
		}
		select {
		case <-p.changed:
		case <-stop:
			return 0
		case <-timer.C:
			p.mu.Lock()
			defer p.mu.Unlock()
			return len(p.ids)
		}
	}
}

// message is the part of a JSON-RPC message that drain looks at.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// messages are the JSON-RPC messages of one line: one object, or the elements of a batch.
// Anything else is none. The length of the line is not limited here.
func messages(line []byte) []message {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	var raws []json.RawMessage
	if line[0] == '[' {
		if json.Unmarshal(line, &raws) != nil {
			return nil
		}
	} else {
		raws = []json.RawMessage{line}
	}
	var out []message
	for _, r := range raws {
		var m message
		if json.Unmarshal(r, &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// key is an id as the SDK echoes it in a reply (jsonrpc2 MakeID): a number as a decimal
// int64, so 1, 1.0 and 1e0 are one id; a string decoded and encoded again, so "a\/b" and
// "a/b" are one. 7 and "7" stay apart. "" for an absent, null or other id.
func key(id json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(id))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return ""
	}
	switch v := v.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return strconv.FormatInt(i, 10)
		}
		f, err := v.Float64()
		if err != nil {
			return ""
		}
		return strconv.FormatInt(int64(f), 10)
	case string:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
	return ""
}

// drainReader is stdin as the SDK reads it.
type drainReader struct {
	r      *bufio.Reader
	c      io.Closer // nil: stdin cannot be closed
	p      *pending
	stop   <-chan struct{}
	grace  time.Duration // the longest the EOF is held back
	onDrop func(n int)   // told when the grace ran out with n calls unanswered; may be nil
	rest   []byte        // the part of the current line not yet returned
	long   bool          // inside a line longer than the buffer: passed on unread
}

func newDrainReader(in io.Reader, p *pending, stop <-chan struct{}, grace time.Duration, onDrop func(n int)) *drainReader {
	d := &drainReader{r: bufio.NewReaderSize(in, classifyMax), p: p, stop: stop, grace: grace, onDrop: onDrop}
	if c, ok := in.(io.Closer); ok {
		d.c = c
	}
	return d
}

func (d *drainReader) Read(b []byte) (int, error) {
	if len(d.rest) == 0 {
		chunk, err := d.r.ReadSlice('\n')
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			d.long = true
		case !d.long:
			d.note(chunk)
		default:
			d.long = false // the end of a long line
		}
		if len(chunk) == 0 {
			if errors.Is(err, io.EOF) {
				if n := d.p.wait(d.stop, d.grace); n > 0 && d.onDrop != nil {
					d.onDrop(n)
				}
			}
			return 0, err
		}
		d.rest = append([]byte(nil), chunk...) // ReadSlice's bytes are only valid until the next read
	}
	n := copy(b, d.rest)
	d.rest = d.rest[n:]
	return n, nil
}

// note records the calls of one line, and the calls its cancellations give up on.
func (d *drainReader) note(line []byte) {
	for _, m := range messages(line) {
		switch {
		case m.Method == "notifications/cancelled":
			var params struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(m.Params, &params) == nil {
				if k := key(params.RequestID); k != "" {
					d.p.done(k)
				}
			}
		case m.Method != "":
			if k := key(m.ID); k != "" {
				d.p.add(k)
			}
		}
	}
}

func (d *drainReader) Close() error {
	if d.c == nil {
		return nil
	}
	return d.c.Close()
}

// drainWriter is stdout as the SDK writes it: one message, or one batch, per Write.
type drainWriter struct {
	w io.Writer
	p *pending
}

func (d drainWriter) Write(b []byte) (int, error) {
	n, err := d.w.Write(b)
	for _, m := range messages(b) {
		if m.Method == "" { // a reply
			if k := key(m.ID); k != "" {
				d.p.done(k)
			}
		}
	}
	return n, err
}

func (drainWriter) Close() error { return nil } // stdout stays open for the process
