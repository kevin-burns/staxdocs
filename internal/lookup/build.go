package lookup

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/catalogue"
)

type job struct {
	entry contract.CatalogueEntry
	cur   *Stored // the stored copy by the current extractor, for a conditional GET
}

type outcomeKind int

const (
	fetched outcomeKind = iota
	unchanged
	missing
	failed
	fatal // a store failure or cancellation: the run stops, the crawl stays resumable
)

type outcome struct {
	i      int
	kind   outcomeKind
	reason string
	err    error
}

// BuildIndex is `index`: fetch or revalidate every catalogue page of langs, at most workers
// at a time (Options.Workers when workers <= 0), then store one prebuilt index per lang.
// A crawl interrupted before the end resumes without re-fetching what it already did.
func (l *Library) BuildIndex(ctx context.Context, langs []string, workers int) (contract.IndexResult, error) {
	if workers <= 0 {
		workers = l.workers
	}
	start := l.monotonic()
	crawl, err := l.store.Crawl()
	if err != nil {
		return contract.IndexResult{}, err
	}
	resuming := crawl != nil && !crawl.Complete
	started := l.stamp()
	var kept []string // the languages whose latest crawl completed, minus those rebuilt now
	if crawl != nil {
		kept = slices.DeleteFunc(slices.Clone(crawl.Langs), func(lang string) bool { return slices.Contains(langs, lang) })
	}
	if resuming {
		started = crawl.Started
	}
	// The languages of this run are being rebuilt: partial until it ends (contract §7.3).
	if err := l.store.PutCrawl(Crawl{Started: started, Langs: sortedLangs(kept)}); err != nil {
		return contract.IndexResult{}, err
	}
	cat, err := l.Catalogue(ctx, !resuming)
	if err != nil {
		return contract.IndexResult{}, err
	}
	wanted := map[string]bool{}
	for _, lang := range langs {
		wanted[lang] = true
	}
	var entries []contract.CatalogueEntry
	for _, e := range cat.Entries {
		if wanted[e.Lang] {
			entries = append(entries, e)
		}
	}
	result := contract.IndexResult{Langs: append([]string{}, langs...), Catalogue: len(entries),
		Missing: []string{}, Failed: []contract.Failure{}}
	var todo []job
	for _, e := range entries {
		s, err := l.store.Get(e.Path)
		if errors.Is(err, ErrUnsafePath) { // sitemap input we cannot store: this page fails, the run goes on
			result.Failed = append(result.Failed, contract.Failure{URL: e.URL, Error: ErrUnsafePath.Error()})
			continue
		}
		if err != nil {
			return contract.IndexResult{}, err
		}
		if resuming && s != nil && s.Extractor == ExtractorVersion && s.Retrieved >= started {
			continue // done earlier in this same crawl
		}
		todo = append(todo, job{entry: e, cur: current(s)})
	}

	var stop error
	done, total, last := 0, len(todo), time.Duration(0)
	for o := range l.crawl(ctx, todo, workers) {
		done++
		switch o.kind {
		case fetched:
			result.Fetched++
		case unchanged:
			result.Unchanged++
		case missing:
			result.Missing = append(result.Missing, todo[o.i].entry.URL)
		case failed:
			result.Failed = append(result.Failed, contract.Failure{URL: todo[o.i].entry.URL, Error: o.reason})
		case fatal:
			if stop == nil {
				stop = o.err
			}
			continue
		}
		elapsed := l.monotonic() - start
		if elapsed-last >= progressEvery || done == total {
			last = elapsed
			left, d, n := elapsed.Seconds(), float64(done), float64(total-done)
			eta := round1(float64(float64(left/d) * n))
			ok, all, bad := done, total, len(result.Failed)
			l.emit(Event{Type: "progress", Lang: todo[o.i].entry.Lang, Done: &ok, Total: &all, Failed: &bad,
				ETASeconds: &eta})
		}
	}
	if stop == nil {
		stop = ctx.Err()
	}
	if stop != nil {
		return contract.IndexResult{}, stop // the crawl stays incomplete: the next run resumes
	}
	for _, lang := range langs {
		if err := l.putIndex(lang); err != nil {
			return contract.IndexResult{}, err
		}
	}
	// Ran to the end; failures are in the result. Marked after the indexes are stored, so a
	// complete crawl always has them.
	if err := l.store.PutCrawl(Crawl{Started: started, Complete: true, Langs: sortedLangs(append(kept, langs...))}); err != nil {
		return contract.IndexResult{}, err
	}
	for _, path := range cat.Excluded {
		if wanted[catalogue.LangOf(path)] {
			result.Skipped++
		}
	}
	sort.Strings(result.Missing)
	result.Seconds = contract.Float(round1((l.monotonic() - start).Seconds()))
	return result, nil
}

// crawl fetches todo with workers goroutines and yields one outcome per job, in completion
// order. On the first fatal outcome it cancels the rest; the channel closes when all stop.
func (l *Library) crawl(ctx context.Context, todo []job, workers int) <-chan outcome {
	ctx, cancel := context.WithCancel(ctx)
	jobs := make(chan int)
	out := make(chan outcome)
	go func() {
		defer close(jobs)
		for i := range todo {
			select {
			case jobs <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range min(workers, max(len(todo), 1)) {
		wg.Go(func() {
			for i := range jobs {
				o := l.crawlOne(ctx, todo[i])
				o.i = i
				if o.kind == fatal {
					cancel()
				}
				out <- o
			}
		})
	}
	go func() {
		wg.Wait()
		cancel()
		close(out)
	}()
	return out
}

func (l *Library) crawlOne(ctx context.Context, j job) outcome {
	resp, err := l.fetcher.Get(ctx, j.entry.URL, validatorsOf(j.cur))
	if err != nil {
		if ctx.Err() != nil {
			return outcome{kind: fatal, err: ctx.Err()}
		}
		var fe *FetchError
		switch {
		case errors.As(err, &fe) && fe.Missing():
			return outcome{kind: missing}
		case errors.As(err, &fe):
			return outcome{kind: failed, reason: fe.Reason}
		default:
			return outcome{kind: failed, reason: err.Error()}
		}
	}
	if _, err := l.absorb(j.entry, j.cur, resp); err != nil {
		var le *Error
		switch {
		case errors.Is(err, ErrUnsafePath):
			return outcome{kind: failed, reason: ErrUnsafePath.Error()}
		case errors.As(err, &le):
			return outcome{kind: failed, reason: le.Error()}
		}
		return outcome{kind: fatal, err: err}
	}
	if resp.Status == 304 {
		return outcome{kind: unchanged}
	}
	return outcome{kind: fetched}
}

// putIndex stores the prebuilt index of every stored page of lang, for `find`.
func (l *Library) putIndex(lang string) error {
	all, err := l.store.All(lang)
	if err != nil {
		return err
	}
	return l.store.PutIndex(buildIndex(lang, newPageSet(all)))
}

// sortedLangs is langs without duplicates, in order: what crawl.json records.
func sortedLangs(langs []string) []string {
	out := slices.Clone(langs)
	slices.Sort(out)
	return slices.Compact(out)
}
