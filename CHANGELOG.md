# Changelog

All notable changes to staxdocs are in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

staxdocs is an unofficial tool. The author is not affiliated with STACKIT.

## [Unreleased]

No change to the commands or their output.

### Changed

- Updated the indirect Go dependencies, among them `golang.org/x/oauth2` 0.38.0 and
  `golang.org/x/sync` 0.25.0.
- The release job pins GoReleaser to v2.20.7. The cask it writes is the same as with v2.20.6.
- CI uses golangci-lint-action v10, setup-uv v10 and gosec v2.31.0. The ruff pre-commit
  hook is v0.17.8.

### Added

- `.github/dependabot.yml`: a weekly check of the Go modules, GitHub Actions, the Python
  reference and the pre-commit hooks.

### Removed

- The Homebrew cask no longer clears the quarantine flag. The macOS binaries are signed and
  notarised from 0.1.1, so macOS runs them with the flag set.

## [0.1.1] - 2026-12-16

No change to the commands or their output.

### Changed

- The macOS binaries are signed with a Developer ID Application certificate and notarised by
  Apple. The release job does this on Linux with GoReleaser's `notarize.macos`.
  `packaging/macos-signing.md` gives the setup.
- The Homebrew cask clears the quarantine flag with `postflight_steps`, which Homebrew 7
  expects, and its description is under 80 characters.
- The release job pins GoReleaser to v2.20.6.

### Added

- `README.de.md`, a short German summary with a German example.
- A GIF of find, read, cite in the README.
- The README says which commands use the network, and that nothing runs in the background.
- MCP setup examples for Claude Desktop, Cursor and VS Code.

## [0.1.0] - 2026-12-16

The first release.

### Added

- `staxdocs find <words...>` ranks sections of the STACKIT docs. It accepts `--lang en|de`
  and `--limit N`.
- `staxdocs get <path|url>` prints the outline of one page: the section list, without bodies.
- `staxdocs section <path|url> <anchor|heading>` prints one section and its subsections as
  markdown.
- `section` results carry `last_updated`, the page's date or `null`, after `retrieved`. It is
  the same value that `get` returns. A citation of a section can then give both the date the
  page was updated and the date staxdocs retrieved it. The plain-text output prints it as a
  `last updated:` line, and leaves the line out when the page has no date.
- `staxdocs index` builds or refreshes the local index. It accepts `--lang en|de`, `--all` and
  `--workers N`. It resumes after an interruption and uses conditional GETs, so a 304 keeps
  the stored page.
- English and German. The default language is `en`.
- `--json` on `find`, `get`, `section` and `index`. The shapes are stable and are in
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
- `staxdocs mcp [--cache DIR]` is a local MCP server on stdio (newline-delimited JSON-RPC). It
  has three read-only tools: `find`, `get` and `section`. Each does the same as the command
  with the same name. A result carries the JSON shape as structured content, and the same JSON
  as `--json` prints as its first text item. A `find` with no match is a result with no hits.
  A failure is a tool error, and the session continues. stdout carries the protocol only.
  stderr carries JSON Lines events, with no `done` event. `index` is not a tool: run
  `staxdocs index --all` yourself for a complete index. If the index is partial, `find` fetches
  the best-matching pages on demand and adds a notice as a second text item. The Python
  reference has no MCP mode.
- Builds for macOS, Linux and Windows on amd64 and arm64. Each build is a single static binary
  (CGO off).
- A Python reference implementation in `python/` that shares the golden files with the Go
  binary.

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

[Unreleased]: https://github.com/kevin-burns/staxdocs/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/kevin-burns/staxdocs/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/kevin-burns/staxdocs/releases/tag/v0.1.0
