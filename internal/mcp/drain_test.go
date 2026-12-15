package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/store"
)

const opening = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`

// The end of stdin ends the session only once every call read before it has its reply:
// `printf '...' | staxdocs mcp` prints every reply.
func TestEOFAnswersEveryCallReadBeforeIt(t *testing.T) {
	f := newFixture(t)
	in := opening + `{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":"three","method":"tools/call","params":{"name":"find","arguments":{"query":"create a notebook","limit":3}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get","arguments":{"page":"/no/such/page/"}}}`
	var out bytes.Buffer
	if err := f.srv.Serve(context.Background(), f.lib, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil || m.Result == nil {
			t.Fatalf("stdout line %q is not a result", line)
		}
		ids[string(m.ID)] = true
	}
	for _, id := range []string{`1`, `2`, `"three"`, `4`} {
		if !ids[id] {
			t.Errorf("no reply to id %s in\n%s", id, out.String())
		}
	}
}

func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	select {
	case s := <-done:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("the reader held back EOF")
		return ""
	}
}

// A call the peer cancelled is never answered by the SDK, so it is not waited for; nor is
// anything once the session is over (stop). Lines pass through unchanged, long ones too.
func TestDrainReaderDoesNotWaitForCancelledCallsOrAfterStop(t *testing.T) {
	long := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"x":"` + strings.Repeat("a", classifyMax) + `"}}`
	// A long line whose tail, after the first classifyMax bytes, would read as a call by itself.
	head := `{"x":"`
	tricky := head + strings.Repeat("b", classifyMax-len(head)) + `{"jsonrpc":"2.0","id":10,"method":"tools/call"}`
	in := `{"jsonrpc":"2.0","id":5,"method":"tools/call"}
{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":5}}
{"jsonrpc":"2.0","id":null,"method":"x"}
[{"jsonrpc":"2.0","id":6,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":6}}]
` + long + "\n" + tricky + "\n" + `not json`
	p := newPending()
	if got := readAll(t, newDrainReader(strings.NewReader(in), p, make(chan struct{}), time.Minute, nil)); got != in {
		t.Fatalf("passed on %d bytes, want the %d read", len(got), len(in))
	}

	stop := make(chan struct{})
	p = newPending()
	r := newDrainReader(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call"}`+"\n"), p, stop, time.Minute, nil)
	held := make(chan struct{})
	go func() {
		_, _ = io.ReadAll(r)
		close(held)
	}()
	select {
	case <-held:
		t.Fatal("EOF passed on while call 7 had no reply")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := (drainWriter{io.Discard, p}).Write([]byte(`{"jsonrpc":"2.0","id":"7","result":{}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-held:
		t.Fatal(`a reply to id "7" answered call 7`)
	case <-time.After(50 * time.Millisecond):
	}
	close(stop)
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("EOF held back after stop")
	}
}

// The reply on stdout is what releases the EOF.
func TestDrainWriterReleasesTheCallItAnswers(t *testing.T) {
	p := newPending()
	r := newDrainReader(strings.NewReader(`{"jsonrpc":"2.0","id":8,"method":"tools/call"}`+"\n"), p, make(chan struct{}), time.Minute, nil)
	var out bytes.Buffer
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = (drainWriter{&out, p}).Write([]byte(`{"jsonrpc":"2.0","id":8,"result":{}}` + "\n"))
	}()
	readAll(t, r)
	if out.Len() == 0 {
		t.Fatal("EOF passed on before the reply was written")
	}
}

// A reply is already in memory, so it is read whatever its size: one over the cap, as a long
// section is (the result goes out twice, as text and as structured content), still releases
// its call. Without that, stdin's EOF would wait for it for ever.
func TestDrainWriterReleasesACallWhoseReplyIsOverTheCap(t *testing.T) {
	p := newPending()
	r := newDrainReader(strings.NewReader(`{"jsonrpc":"2.0","id":12,"method":"tools/call"}`+"\n"), p, make(chan struct{}), time.Minute, nil)
	reply := `{"jsonrpc":"2.0","id":12,"result":{"text":"` + strings.Repeat("a", classifyMax) + `"}}` + "\n"
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = (drainWriter{io.Discard, p}).Write([]byte(reply))
	}()
	readAll(t, r)
}

// The SDK echoes an id as it normalises it (jsonrpc2 MakeID): a number as an int64, a string
// decoded and encoded again. A reply must release the call whatever its spelling in the
// request; 7 and "7" stay two calls.
func TestIDsAreMatchedAsTheSDKEchoesThem(t *testing.T) {
	for _, tc := range []struct{ request, reply string }{
		{`1.0`, `1`},
		{`1e0`, `1`},
		{`100E-2`, `1`},
		{`"a\/b"`, `"a/b"`},
		{`"A"`, `"A"`},
		{`7`, `7`},
		{`"7"`, `"7"`},
	} {
		p := newPending()
		in := `{"jsonrpc":"2.0","id":` + tc.request + `,"method":"tools/call"}` + "\n"
		r := newDrainReader(strings.NewReader(in), p, make(chan struct{}), time.Minute, nil)
		go func() {
			time.Sleep(20 * time.Millisecond)
			_, _ = (drainWriter{io.Discard, p}).Write([]byte(`{"jsonrpc":"2.0","id":` + tc.reply + `,"result":{}}` + "\n"))
		}()
		readAll(t, r)
	}

	// A number and its string spelling are different ids.
	p := newPending()
	p.add(key(json.RawMessage(`7`)))
	if _, err := (drainWriter{io.Discard, p}).Write([]byte(`{"jsonrpc":"2.0","id":"7","result":{}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if len(p.ids) != 1 {
		t.Fatal(`a reply to id "7" released call 7`)
	}
	// And a cancellation names the call the way the call was written.
	d := newDrainReader(strings.NewReader(`{"jsonrpc":"2.0","id":1.0,"method":"tools/call"}`+"\n"+
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`+"\n"), newPending(), make(chan struct{}), time.Minute, nil)
	readAll(t, d)
}

// A reply that never comes does not hold the end of stdin for ever: after the grace the reader
// passes the EOF on and says how many calls it gave up on.
func TestDrainReaderGivesUpAfterTheGrace(t *testing.T) {
	p := newPending()
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call"}` + "\n" +
		`{"jsonrpc":"2.0","id":"two","method":"tools/call"}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"tools/call"}` + "\n"
	var dropped []int
	r := newDrainReader(strings.NewReader(in), p, make(chan struct{}), 100*time.Millisecond, func(n int) { dropped = append(dropped, n) })
	// One of the three is answered in time.
	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _ = (drainWriter{io.Discard, p}).Write([]byte(`{"jsonrpc":"2.0","id":3,"result":{}}` + "\n"))
	}()
	start := time.Now()
	if got := readAll(t, r); got != in {
		t.Fatalf("passed on %d bytes, want the %d read", len(got), len(in))
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Fatalf("EOF passed on after %v, before the grace", d)
	}
	if !slices.Equal(dropped, []int{2}) {
		t.Fatalf("gave up on %v, want [2]", dropped)
	}

	// Nothing pending at the EOF: no wait, nothing given up.
	dropped = nil
	r = newDrainReader(strings.NewReader(""), newPending(), make(chan struct{}), time.Hour, func(n int) { dropped = append(dropped, n) })
	readAll(t, r)
	if dropped != nil {
		t.Fatalf("gave up on %v with nothing pending", dropped)
	}
}

// blockedFetcher never answers: a fetch ends only when its context does.
type blockedFetcher struct{}

func (blockedFetcher) Get(ctx context.Context, url string, _ *lookup.Validators) (lookup.Response, error) {
	<-ctx.Done()
	return lookup.Response{}, &lookup.FetchError{URL: url, Reason: ctx.Err().Error()}
}

// A call that never finishes does not stop the server from ending at the EOF of stdin: after
// the grace it ends anyway, with an error event on stderr that names the replies dropped.
func TestServeEndsAfterTheGraceWhenACallNeverFinishes(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rec := &recorder{}
	srv := New(rec.emit)
	srv.grace = 200 * time.Millisecond
	lib := lookup.New(st, blockedFetcher{}, lookup.Options{Emit: srv.Emit})
	in := opening + `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get","arguments":{"page":"/products/demo/notes/"}}}`
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), lib, strings.NewReader(in), &out) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not end at the EOF of stdin")
	}
	var dropped []lookup.Event
	for _, ev := range rec.of("error") {
		if strings.Contains(ev.Message, "dropped") {
			dropped = append(dropped, ev)
		}
	}
	if len(dropped) != 1 || !strings.Contains(dropped[0].Message, "1") {
		t.Fatalf("error events %v, want one that names 1 reply dropped", rec.of("error"))
	}
	if !strings.Contains(out.String(), `"id":1`) {
		t.Fatalf("the reply to initialize is missing from\n%s", out.String())
	}
}

// Ids the SDK normalises still end the session at the EOF: the whole path, not only key.
func TestServeEndsWhenIDsAreSpelledOtherwiseThanTheSDKEchoesThem(t *testing.T) {
	f := newFixture(t)
	f.srv.grace = 5 * time.Second // a drain that misses an id would wait this long
	in := `{"jsonrpc":"2.0","id":1.0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":"a\/b","method":"tools/list"}
{"jsonrpc":"2.0","id":2e0,"method":"ping"}`
	var out bytes.Buffer
	start := time.Now()
	if err := f.srv.Serve(context.Background(), f.lib, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Serve took %v: the drain waited for a reply it could not recognise", d)
	}
	if n := len(strings.Split(strings.TrimSpace(out.String()), "\n")); n != 3 {
		t.Fatalf("%d replies, want 3:\n%s", n, out.String())
	}
	if evs := f.stderr.of("error"); len(evs) != 0 {
		t.Fatalf("error events %v", evs)
	}
}
