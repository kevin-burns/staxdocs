// Command staxdocs is an unofficial lookup over the STACKIT documentation (docs.stackit.cloud).
// Not affiliated with or endorsed by STACKIT. The behaviour lives in internal/cli,
// internal/mcp and internal/lookup; this file only wires the real store, fetcher, stdio
// and signals to them.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/kevin-burns/staxdocs/internal/cli"
	"github.com/kevin-burns/staxdocs/internal/fetch"
	"github.com/kevin-burns/staxdocs/internal/lookup"
	"github.com/kevin-burns/staxdocs/internal/store"
	"github.com/kevin-burns/staxdocs/internal/version"
)

func main() {
	// A write to a closed stdout then returns EPIPE, which Run turns into exit 141 (contract
	// §4.1), instead of the runtime killing the process with the signal.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop() // a second Ctrl-C kills at once
	}()
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, cli.Deps{Open: open, StderrTTY: isTerminal(os.Stderr), Stdin: os.Stdin})
	stop()
	os.Exit(code)
}

// open is the real Library: the on-disk store and the polite HTTP fetcher, whose idle
// connection pool is sized to the --workers value (0: the default).
func open(cache string, workers int, emit lookup.Emit) (*lookup.Library, func() error, error) {
	if cache == "" {
		root, err := store.DefaultRoot()
		if err != nil {
			return nil, nil, err
		}
		cache = root
	}
	st, err := store.Open(cache)
	if err != nil {
		return nil, nil, err
	}
	f := fetch.New(fetch.Options{UserAgent: fetch.UserAgent(version.Version), Workers: workers, Emit: emit})
	return lookup.New(st, f, lookup.Options{Workers: workers, Emit: emit}), st.Close, nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
