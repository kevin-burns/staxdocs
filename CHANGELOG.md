# Changelog

All notable changes to staxdocs are in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

staxdocs is an unofficial tool. The author is not affiliated with STACKIT.

## [Unreleased]

Nothing is released yet. The entries below list what the first release contains.

### Added

- `staxdocs find <words...>` ranks sections of the STACKIT docs. It accepts `--lang en|de`
  and `--limit N`.
- `staxdocs get <path|url>` prints the outline of one page: the section list, without bodies.
- `staxdocs section <path|url> <anchor|heading>` prints one section and its subsections as
  markdown.
- `staxdocs index` builds or refreshes the local index. It accepts `--lang en|de`, `--all` and
  `--workers N`. It resumes after an interruption and uses conditional GETs, so a 304 keeps
  the stored page.
- English and German. The default language is `en`.
- `--json` on every command. The shapes are stable and are in
  `contract/staxdocs.schema.json`.
- `--cache DIR` and `STAXDOCS_CACHE` select the cache directory. Without them, the cache is
  in `~/Library/Caches/staxdocs` on macOS, else `$XDG_CACHE_HOME/staxdocs`, else
  `~/.cache/staxdocs`.
- Output for agents: stdout holds the payload and stderr holds status. With `--json`, stderr
  carries JSON Lines events: `progress`, `retry`, `skipped`, `partial-index`, `error` and
  `done`. No command prompts.
- Exit codes: 0 result, 1 ran but nothing matched, 2 failure, 130 interrupted, 141 stdout
  closed early.
- Before a full index exists, `find` still works. It ranks the sitemap URLs by slug and fetches
  the top 5 pages on demand. It then says on stderr that the index is partial and how to build
  it (`staxdocs index`).
- Ranking: BM25 over page sections, plus the page title and URL path, with light suffix
  stemming for English and German. On the author's own set of 46 queries (35 EN, 11 DE,
  `eval/ranking.json`), EN hit@1 is 0.91 and DE hit@1 is 0.64. German ranking is weaker
  because of compound words and vocabulary. This is a known limit.
- Network manners: an honest User-Agent that says "unofficial", at most 4 concurrent requests
  by default, robots.txt honoured, up to 3 attempts with backoff on 429 and 5xx that honour
  Retry-After, and redirects only to the same host name.
- The contract (`contract/README.md`) owns the rules. Golden files in `testdata/golden/` check
  the catalogue, the page extraction and the output of `find`, `get` and `section`.
- Builds for macOS, Linux and Windows on amd64 and arm64. Each build is a single static binary
  (CGO off).
- A Python reference implementation in `python/` that shares the golden files with the Go
  binary. [REMOVE THIS LINE IF `python/` IS RETIRED BEFORE THE RELEASE]

### Measured

Measured on 2026-12-15 on the live site:

- The sitemap lists 2,099 URLs. A full EN+DE index fetched 2,070 pages. 29 were missing
  (German URLs in the sitemap that answer 403). 0 failed. It took 41 s with 4 workers.
- 178 `/de/` pages are English fallback content.
- `find` has a median of 41 ms over 46 queries after the index is built.
- The Go binary and the Python reference gave identical output for all 2,070 pages and all 46
  eval queries.

### Not in this release

- Search within a page.
- Diff.
- MCP mode. A local stdio MCP server over the same index is planned.
