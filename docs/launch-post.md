# staxdocs, an unofficial command-line search for the STACKIT docs

Unofficial. I am not affiliated with STACKIT. Released [RELEASE DATE] as version [VERSION].

staxdocs is a command-line tool for the STACKIT product documentation at docs.stackit.cloud, in English and German. It builds a local index of the docs on your machine. `find` ranks sections across all pages, `get` prints the outline of one page, and `section` prints one section as markdown. Every command can print JSON, so a script or a coding agent can read the result. `staxdocs mcp` serves `find`, `get` and `section` as tools of a local MCP server on stdio. The licence is MIT. The code is at [LINK].

## Why it exists

On 2026-12-15 I checked what already covers these docs. docs.stackit.cloud has no `llms.txt` or `llms-full.txt`, and no docs MCP server. Context7 indexes STACKIT's CLI, Terraform provider and Go SDK from GitHub, but not the product docs. The community `stackit-mcp` servers drive the STACKIT API, not the docs.

So the product docs, which explain how a service works, had no tool of their own. Use Context7 for "how do I call X". Use staxdocs for "how does X work".

## What it does

```
staxdocs index --all
staxdocs find object storage
staxdocs get /products/storage/object-storage/
staxdocs section /products/storage/object-storage/ <anchor>
```

- `find <words...> [--lang en|de] [--limit N]` ranks sections across the docs. The default language is `en`.
- `get <path|url> [--lang en|de]` prints the outline of a page: the section list, with no bodies.
- `section <path|url> <anchor|heading> [--lang en|de]` prints one section and its subsections as markdown.
- `index [--lang en|de] [--all] [--workers N]` builds or refreshes the local index. It is resumable and uses conditional GETs.
- `--json` switches stdout to JSON. The shapes are stable and described in `contract/staxdocs.schema.json`. `--cache DIR` sets the cache directory. `--version` prints the version. Put `--json`, `--lang` and `--cache` after the subcommand.

stdout carries the payload and stderr carries status. Without `--json`, stderr gets one status line. With `--json`, stderr gets JSON Lines events: `progress`, `retry`, `skipped`, `partial-index`, `error` and `done`. staxdocs never prompts.

Before you build a full index, `find` still works. It ranks the sitemap URLs by their slugs and fetches the top 5 pages on demand. It says on stderr that the index is partial and how to build it (`staxdocs index`).

## How it treats the docs site

Each user crawls the docs on their own machine. staxdocs redistributes no docs content and hosts nothing.

- The User-Agent is `staxdocs/<version> (+https://github.com/kevin-burns/staxdocs; unofficial)`.
- It makes at most 4 concurrent requests by default and honours `robots.txt`.
- It retries on 429 and 5xx, honours `Retry-After`, and gives up after 3 attempts.
- It sends conditional GETs. On a 304 it keeps the stored page.

The cache lives in `STAXDOCS_CACHE` if that is set. Otherwise it is `~/Library/Caches/staxdocs` on macOS, `$XDG_CACHE_HOME/staxdocs`, or `~/.cache/staxdocs`.

## Measured numbers

All of these were measured on 2026-12-15 against the live site.

- The sitemap lists 2,099 URLs.
- A full English and German index fetched 2,070 pages. 29 were missing and 0 failed. It took 41 s with 4 workers.
- The 29 missing pages are German URLs in the sitemap that answer 403.
- 178 of the `/de/` pages are English fallback content.
- After the index is built, `find` has a median of 41 ms over 46 queries.

Ranking is BM25 over page sections, plus the page title and URL path, with light suffix stemming for English and German. I checked it against my own small eval set of 46 queries (35 English, 11 German), in `eval/ranking.json`:

| Language | hit@1 | hit@3 | MRR |
|---|---|---|---|
| English (35 queries) | 0.91 | 0.94 | 0.92 |
| German (11 queries) | 0.64 | 0.73 | 0.73 |

The set is small and I wrote it, so read these numbers as results on my own questions, not as a general benchmark. A Python reference implementation and the Go port produced identical output for all 2,070 pages and all 46 queries.

## Limits

- German ranking is weaker than English. German compound words and different vocabulary hurt it. This is a known limit.
- The 29 missing German pages are not in the index.
- The eval set has 46 queries. It is not a measure of how it does on yours.
- Not in v1: search within a page and diff.
- The MCP server has no `index` tool. You run `staxdocs index --all` yourself. Until then, `find` fetches the best-matching pages on demand and reports that the index is partial.

## Install

Install staxdocs after the first release. Follow these steps.

1. On macOS or Linux, run `brew install kevin-burns/tap/staxdocs`. On Windows, use `go install` or an archive from the release (see below).
2. Run `staxdocs --version`.
3. Run `staxdocs index --all`. The command fetches English and German.
4. Run `staxdocs find object storage`.

The release has builds for macOS, Linux and Windows, on amd64 and arm64. Each build is one static binary. With Go 1.27 or later, run `go install github.com/kevin-burns/staxdocs@latest`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | The command returned a result. |
| 1 | The command ran. Nothing matched. |
| 2 | The command failed. |
| 130 | The user interrupted the command. |
| 141 | The reader closed stdout early. |

## Use it from an agent

1. Ask the user. Then run `staxdocs index --all` one time.
2. Run `staxdocs find --json <words>`. Read the JSON on stdout.
3. Run `staxdocs get <path> --json` to see the outline of a page.
4. Run `staxdocs section <path> <anchor> --json` to read one section.
5. If the exit code is 1, change the words. Run the query again.
6. If the exit code is 2, read the `error` event on stderr.

Add `--lang de` to a command to read the German docs.

## Use it from an MCP client

1. Run `staxdocs index --all` one time. `index` is not an MCP tool.
2. In Claude Code, run `claude mcp add staxdocs -- staxdocs mcp`.
3. For another client, add `{"mcpServers":{"staxdocs":{"command":"staxdocs","args":["mcp"]}}}` to the client's list of MCP servers.
4. Ask a question about a STACKIT product.

The server has three read-only tools: `find`, `get` and `section`. They do the same as the commands with the same names.

## Link

[LINK]

---

## LinkedIn variant

staxdocs is an unofficial command-line tool for the STACKIT product docs, in English and German. I am not affiliated with STACKIT.

It builds a local index on your machine. `staxdocs find` ranks sections, `staxdocs get` prints a page outline, and `staxdocs section` prints one section as markdown. Add `--json` and a script or coding agent can read the result. `staxdocs mcp` serves the same lookups to an MCP client over stdio.

Why: on 2026-12-15 I checked and found no `llms.txt` and no docs MCP server on docs.stackit.cloud. Context7 covers STACKIT's CLI, Terraform provider and Go SDK, not the product docs.

Measured on 2026-12-15: a full English and German index took 41 s and fetched 2,070 pages. 29 German URLs answer 403 and are missing. After indexing, `find` has a median of 41 ms.

On my own 46-query eval set, English hit@1 is 0.91 and German is 0.64. German ranking is weaker. The set is small.

Each user crawls the docs themselves. Nothing is hosted and no docs content is redistributed. It is MIT-licensed. Version [VERSION], [RELEASE DATE].

[LINK]

#STACKIT #CLI #MCP
