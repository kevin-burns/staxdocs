package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/store"
	"github.com/kevin-burns/staxdocs/internal/testsite"
)

// fixtureFetcher serves testdata/site; it never touches the network.
type fixtureFetcher struct{}

func (fixtureFetcher) Get(_ context.Context, url string, _ *lookup.Validators) (lookup.Response, error) {
	body, err := testsite.Fetch(url)
	if errors.Is(err, fs.ErrNotExist) {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: "HTTP 404", Status: 404}
	}
	if err != nil {
		return lookup.Response{}, &lookup.FetchError{URL: url, Reason: err.Error()}
	}
	return lookup.Response{URL: url, Status: 200, Body: body}, nil
}

// fixtureCache fills dir with a complete index of both languages of testdata/site, made
// now: the binary then answers find from it without fetching (catalogue younger than a day,
// crawl complete).
func fixtureCache(t *testing.T, dir string) {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if _, err := lookup.New(st, fixtureFetcher{}, lookup.Options{}).BuildIndex(context.Background(), []string{"en", "de"}, 0); err != nil {
		t.Fatal(err)
	}
}

// build installs this module's binary into a temp dir and gives that dir. The command lines
// are constant: the temp dir reaches go through GOBIN, and the binary is run from it as
// ./staxdocs (run), so nothing variable is ever an argument of a subprocess.
func build(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go tool on PATH to build the binary with")
	}
	dir := t.TempDir()
	cmd := exec.Command("go", "install", ".")
	cmd.Env = append(os.Environ(), "GOBIN="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go install: %v\n%s", err, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "cache"), 0o750); err != nil {
		t.Fatal(err)
	}
	return dir
}

// run is `staxdocs mcp --cache cache` in dir, whose cache subdirectory is the cache. Any
// fetch would go to an unreachable proxy.
func run(ctx context.Context, dir string) *exec.Cmd {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, `.\staxdocs.exe`, "mcp", "--cache", "cache")
	} else {
		cmd = exec.CommandContext(ctx, "./staxdocs", "mcp", "--cache", "cache")
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "NO_PROXY=")
	return cmd
}

// The binary in MCP mode, driven over real pipes with handcrafted JSON-RPC: every reply on
// stdout, nothing else there, the events (none: the index is complete) on stderr, exit 0 at
// the end of stdin. Any fetch would go to an unreachable proxy and fail the find.
func TestMCPModeOverPipes(t *testing.T) {
	dir := build(t)
	fixtureCache(t, filepath.Join(dir, "cache"))
	requests := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"find","arguments":{"query":"rotate key","limit":1}}}
`
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := run(ctx, dir)
	cmd.Stdin = strings.NewReader(requests)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("staxdocs mcp: %v, stderr %s", err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr %q, want nothing", stderr.String())
	}
	replies := map[float64]map[string]any{}
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var msg map[string]any
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg["jsonrpc"] != "2.0" {
			t.Fatalf("stdout line %q is not a JSON-RPC message", sc.Text())
		}
		id, _ := msg["id"].(float64)
		replies[id] = msg
	}
	if len(replies) != 3 {
		t.Fatalf("replies %v, want ids 1, 2 and 3", replies)
	}
	info, _ := replies[1]["result"].(map[string]any)["serverInfo"].(map[string]any)
	if info["name"] != "staxdocs" {
		t.Errorf("serverInfo %v", info)
	}
	var names []string
	tools, _ := replies[2]["result"].(map[string]any)["tools"].([]any)
	for _, tool := range tools {
		name, _ := tool.(map[string]any)["name"].(string)
		names = append(names, name)
	}
	if strings.Join(names, ",") != "find,get,section" {
		t.Errorf("tools %v, want find, get, section", names)
	}
	res, _ := replies[3]["result"].(map[string]any)
	sc2, _ := res["structuredContent"].(map[string]any)
	index, _ := sc2["index"].(map[string]any)
	hits, _ := sc2["hits"].([]any)
	if res["isError"] == true || index["complete"] != true || len(hits) != 1 {
		t.Errorf("find result %v, want one hit from the complete index", res)
	}
}

// Ctrl-C ends a server whose stdin is still open with exit 0.
func TestMCPModeEndsOnInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGINT to send on Windows")
	}
	dir := build(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := run(ctx, dir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// One reply proves the server is up before the signal.
	if _, err := io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, `"id":1`) {
		t.Fatalf("ping reply %q, %v", line, err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("after SIGINT: %v, want exit 0; stderr %q", err, stderr.String())
	}
}
