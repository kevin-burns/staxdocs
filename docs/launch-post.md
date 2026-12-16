# staxdocs, an unofficial tool that lets an agent cite the STACKIT docs

Unofficial. I am not affiliated with STACKIT. Released 2026-12-16 as version 0.1.0.

I built staxdocs so that an AI agent and the person who works with it get the right information from the STACKIT product docs, and can check it. The agent finds the section that answers a question, reads that section, and cites it: the section URL with its `#anchor`, the date the page was last updated, and the date staxdocs retrieved it. The person opens the link, checks the answer against the page, and sees any diagram there.

staxdocs is a command-line tool and a local MCP server for docs.stackit.cloud, in English and German. It builds a local index of the docs on your machine. `find` ranks sections across all pages, `get` prints the outline of one page, and `section` prints one section as markdown. `find`, `get`, `section` and `index` can print JSON with a fixed shape, so an agent can read the result. `staxdocs mcp` serves `find`, `get` and `section` as tools on stdio. You can also use it yourself in a terminal. The licence is MIT. The code is at https://github.com/kevin-burns/staxdocs.

## Why it exists

On 2026-12-15 I checked what already covers these docs. docs.stackit.cloud has no `llms.txt` or `llms-full.txt`, and no docs MCP server. Context7 indexes STACKIT's CLI, Terraform provider and Go SDK from GitHub, but not the product docs. The community `stackit-mcp` servers drive the STACKIT API, not the docs.

So the product docs, which explain how a service works, had no tool of their own. An agent that answers from memory gives you nothing to check. Use Context7 for "how do I call X". Use staxdocs for "how does X work".

## Find, read, cite

A user asks an agent: "Does STACKIT Block Storage replicate my volumes between availability zones?"

1. The agent runs `staxdocs find --json block storage replication availability zones`. The best hit is the section "Block Storage Regions and AZs", with this URL: `https://docs.stackit.cloud/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regions-and-azs`.
2. The agent runs `staxdocs section --json <url> block-storage-regions-and-azs`. The result has the section text as markdown, `last_updated` `2026-03-19T10:04:16.000Z` and `retrieved` `2026-12-15`. The markdown ends with the page's diagram, as an image with its absolute URL.
3. The agent answers from that text and ends with a citation. This is an example of what an agent writes, not staxdocs output:

> It depends on the storage type. The single-AZ storage systems are not replicated between availability zones. The Metro systems each span different availability zones.
>
> Source: https://docs.stackit.cloud/products/storage/block-storage/basics/regions-and-availability-zones/#block-storage-regions-and-azs (page last updated 2026-03-19, retrieved 2026-12-15)

You open the link, read the section, and look at the diagram. staxdocs does not check what the agent writes. It gives the agent the exact text and its source, so that you can check it. The MCP server instructions and the Claude skill in the repo tell the agent to cite every fact that it takes from the docs. They also tell it to say when it found nothing, instead of guessing.

`section` and `get` fetch the page again unless the local copy is from today. If that fetch fails, the command fails and does not give an older copy.

## What it does

```
staxdocs index --all
staxdocs find object storage
staxdocs get /products/storage/object-storage/
staxdocs section /products/storage/object-storage/ <anchor>
```

- `find <words...> [--lang en|de] [--limit N]` ranks sections across the docs. The default language is `en`.
- `get <path|url> [--lang en|de]` prints the outline of a page: the section list, with no bodies.
- `section <path|url> <anchor|heading> [--lang en|de]` prints one section and its subsections as markdown, with the page's `last_updated` and the `retrieved` date. Images stay in the markdown with absolute URLs. On 2026-12-15, 387 of the 2,070 pages had at least one image.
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
- The MCP server has no `index` tool. You run `staxdocs index --all` yourself. Until then, `find` fetches the best-matching pages on demand and reports that the index is partial.
- A `find` with no match is not evidence that the docs say nothing.

## Where it's going

These are intentions, with no dates:

- `diff`: compare today's page with the stored copy, to show whether a cited section has changed.
- Search within one page.
- Better German ranking, in particular for compound words.

MCP over Streamable HTTP is not planned for now. staxdocs hosts nothing, and MCP over HTTP is for serving other people, while staxdocs does not redistribute the docs.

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
5. Cite the `url`, `last_updated` and `retrieved` of the section for each fact that you use.
6. If the exit code is 1, change the words. Run the query again.
7. If the exit code is 2, read the `error` event on stderr.

Add `--lang de` to a command to read the German docs.

## Use it from an MCP client

1. Run `staxdocs index --all` one time. `index` is not an MCP tool.
2. In Claude Code, run `claude mcp add staxdocs -- staxdocs mcp`.
3. For another client, add `{"mcpServers":{"staxdocs":{"command":"staxdocs","args":["mcp"]}}}` to the client's list of MCP servers.
4. Ask a question about a STACKIT product.

The server has three read-only tools: `find`, `get` and `section`. They do the same as the commands with the same names.

## Link

https://github.com/kevin-burns/staxdocs

---

## LinkedIn variant

I built staxdocs so that an AI agent and the person who works with it get the right information from the STACKIT product docs, and can check it. It is unofficial. I am not affiliated with STACKIT.

The agent finds the section that answers a question, reads it, and cites it: the URL with its #anchor, the date the page was last updated, and the date it was retrieved. You open the link, check the answer and see any diagram on the page.

staxdocs is a command-line tool and a local MCP server, in English and German. find ranks sections, get prints a page outline, section prints one section as markdown. Each has a JSON form.

Why: on 2026-12-15 I found no llms.txt and no docs MCP server on docs.stackit.cloud. Context7 covers STACKIT's CLI, Terraform provider and Go SDK, not the product docs.

Measured on 2026-12-15: a full index fetched 2,070 pages in 41 s. On my own 46-query eval set, English hit@1 is 0.91 and German is 0.64. The set is small.

Each user crawls the docs locally. Nothing is hosted. MIT. Version 0.1.0, 2026-12-16.

https://github.com/kevin-burns/staxdocs

#STACKIT #MCP #AIAgents
