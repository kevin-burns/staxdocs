# staxdocs

![staxdocs: unofficial command-line and MCP search over the STACKIT product docs, in English and German](docs/img/social-preview.png)

staxdocs is an **unofficial** command-line tool that searches and reads the STACKIT product
documentation at [docs.stackit.cloud](https://docs.stackit.cloud), in English and German. The
author is not affiliated with STACKIT, and STACKIT does not endorse this tool.

It builds a local index of the docs on your machine and ranks sections for a query. It prints
a page's outline, or one section as markdown. Every command has a JSON form with a fixed shape,
so an AI agent can call it and parse the result without screen-scraping. The same lookups are
also a local MCP server over stdio: `staxdocs mcp` ([setup](#use-from-an-mcp-client)).

Status: no release yet. The first release is [VERSION], on [RELEASE DATE].

![staxdocs finding a section, printing a page outline, then one section](docs/img/demo.gif)

## Why it exists

Checked on 2026-12-15:

- docs.stackit.cloud has no `llms.txt`, no `llms-full.txt` and no docs MCP server.
- Context7 indexes STACKIT's CLI, Terraform provider and Go SDK from
  GitHub, but not the product docs.
- The community `stackit-mcp` servers drive the STACKIT API. They do not serve the docs.

So Context7 answers "how do I call X", and staxdocs answers "how does X work"
([comparison](#staxdocs-and-context7)).

## Install

These commands work after the first release.

With Homebrew, on macOS or Linux:

```
brew install kevin-burns/tap/staxdocs
```

With Go 1.27 or later, on any system:

```
go install github.com/kevin-burns/staxdocs@latest
```

On Windows, use `go install` or download the archive from the
[releases page](https://github.com/kevin-burns/staxdocs/releases).

Each release has builds for macOS, Linux and Windows, on amd64 and arm64. The binary is a
single static file, built with CGO off.

Check the install:

```
staxdocs --version
```

## Quick start

1. Build the local index for both languages:

   ```
   staxdocs index --all
   ```

   On 2026-12-15 this took 41 s with the default 4 workers. To stop it, press Ctrl-C. The next
   `index` run continues from where it stopped.

2. Find the sections that answer a question:

   ```
   $ staxdocs find --limit 1 suspend bucket versioning
   Manage bucket versioning in Object Storage — Suspend versioning
     https://docs.stackit.cloud/products/storage/object-storage/how-tos/manage-bucket-versioning/#suspend-versioning
     Once versioning has been enabled on a bucket, it cannot be disabled. It can only be suspended. Suspended versioning stops creating versions but keeps existing ones. **Tab: AWS CLI** ```bash aws --endpoint-url …
   ```

3. Show the outline of the page. The outline lists the sections, without their text:

   ```
   $ staxdocs get /products/storage/object-storage/how-tos/manage-bucket-versioning/
   Manage bucket versioning in Object Storage
   url: https://docs.stackit.cloud/products/storage/object-storage/how-tos/manage-bucket-versioning/
   retrieved: 2026-12-15
   last updated: 2026-08-25T14:31:50.000Z

   Manage bucket versioning in Object Storage  #_top
     Prerequisites  #prerequisites
     Enable versioning  #enable-versioning
     Get versioning status  #get-versioning-status
     Suspend versioning  #suspend-versioning
     List object versions  #list-object-versions
     Download a specific object version  #download-a-specific-object-version
     Delete a specific version  #delete-a-specific-version
     Delete all versions of an object  #delete-all-versions-of-an-object
   ```

4. Print one section and its subsections as markdown. Give the anchor or the heading text:

   ```
   $ staxdocs section /products/storage/object-storage/how-tos/manage-bucket-versioning/ suspend-versioning
   title: Manage bucket versioning in Object Storage
   url: https://docs.stackit.cloud/products/storage/object-storage/how-tos/manage-bucket-versioning/#suspend-versioning
   section: Suspend versioning
   retrieved: 2026-12-15
   ```

   The markdown of the section follows these lines. It is cut from this example.

5. To read the German docs, add `--lang de`:

   ```
   staxdocs get /products/storage/object-storage/how-tos/manage-bucket-versioning/ --lang de
   ```

The default language is English. A page argument can be a path or a full URL. A URL from a
`find` hit, `#anchor` included, is accepted as it is.

## Commands

| Command | What it prints |
|---|---|
| `staxdocs find <words...> [--lang en\|de] [--limit N]` | The best-matching sections across the docs, 5 by default |
| `staxdocs get <path\|url> [--lang en\|de]` | The page outline: title, dates and the section list, with no section text |
| `staxdocs section <path\|url> <anchor\|heading> [--lang en\|de]` | One section plus its subsections, as markdown |
| `staxdocs index [--lang en\|de] [--all] [--workers N]` | Builds or refreshes the local index. Without `--all` it covers the `--lang` language only. `--workers` accepts 1 to 8 (default 4) |
| `staxdocs mcp [--cache DIR]` | Serves `find`, `get` and `section` as the tools of an MCP server on stdio |

`find`, `get`, `section` and `index` also take `--json` and `--cache DIR`. `staxdocs --version`
prints the version. Put `--json` and the other command options after the command name.
`staxdocs --json find ...` is a usage error.

`staxdocs mcp [--cache DIR]` starts the MCP server. It takes no other option. It does not
accept `--json`. See [Use from an MCP client](#use-from-an-mcp-client).

## For agents: JSON output and exit codes

staxdocs never asks a question. stdout is the result, and stderr is status. Use it as follows:

1. Add `--json` to the command.
2. Read the result from stdout. stdout holds one JSON document.
3. Read the status from stderr. With `--json`, each line on stderr is one JSON event.
4. Read the exit code before you use the result.

The JSON shapes are stable. They are defined in
[`contract/staxdocs.schema.json`](contract/staxdocs.schema.json). This is the `find` result
for the query above, with `jq` keeping two fields of the first hit:

```
$ staxdocs find --json suspend bucket versioning 2>/dev/null | jq '{index, hit: .hits[0] | {url, score}}'
{
  "index": {
    "complete": true,
    "pages": 1033,
    "catalogue": 1033
  },
  "hit": {
    "url": "https://docs.stackit.cloud/products/storage/object-storage/how-tos/manage-bucket-versioning/#suspend-versioning",
    "score": 40.8824
  }
}
```

Scores depend on the crawl. Your numbers can differ from these.

The event types on stderr are `progress`, `retry`, `skipped`, `partial-index`, `error` and
`done`. A successful run ends with `{"type":"done"}`. Without `--json`, stderr shows one status
line.

| Exit code | Meaning | What to do |
|---|---|---|
| 0 | The command found a result. | Use stdout. |
| 1 | The command ran, but nothing matched. | Try other words. The docs can still cover the subject. |
| 2 | The command failed: a usage error, a network or HTTP error, or a page that is not in the sitemap or that `robots.txt` excludes. | Read the error on stderr. With `--json`, it is the `error` event. |
| 130 | The command was interrupted. | Run the command again. An `index` run continues from where it stopped. |
| 141 | stdout was closed early, for example by `head`. | No action is necessary. |

A miss looks like this:

```
$ staxdocs find zzqxvw
no match for 'zzqxvw' in 1033 indexed en pages
```

## Use from an MCP client

`staxdocs mcp` is a Model Context Protocol server. It works with any MCP client and with any
model that supports tool calling. It talks JSON-RPC on stdin and stdout. Your MCP client starts
it as a child process. You do not run it in a terminal yourself.

The server has three tools. Each tool does the same as the command with the same name:

| Tool | Arguments | Same as |
|---|---|---|
| `find` | `query` (required), `lang` (`en` or `de`, default `en`), `limit` (integer, 0 or more, default 5) | `staxdocs find` |
| `get` | `page` (path or URL, required), `lang` | `staxdocs get` |
| `section` | `page` and `section` (an `#anchor` or a heading), both required, `lang` | `staxdocs section` |

`index` is not a tool. It crawls the whole site, so you start it from a terminal. Build the
index first:

1. Install staxdocs. The binary must be on the `PATH` of your MCP client.
2. Run `staxdocs index --all`.
3. Add the server to your client. Use the entry below.
4. Restart the client if it does not load the new server by itself.
5. Ask the client a question about a STACKIT product. The client can then call the `find` tool.

Add this entry to the client's list of MCP servers. The name of the file is different in each
client. Read the documentation of your client to find it.

```json
{"mcpServers":{"staxdocs":{"command":"staxdocs","args":["mcp"]}}}
```

Some clients have a command for this. For example, Claude Code adds the server with this
command:

```
claude mcp add staxdocs -- staxdocs mcp
```

To use a cache directory other than the default, add `--cache` and the directory to `args`.

What the server does:

- A tool result carries the same JSON as `--json` prints, as structured content. The first text
  item of the result is that JSON, byte for byte.
- Every tool has the read-only annotation.
- A `find` with no match is a result with an empty `hits` list. It is not an error.
- A page that is not in the catalogue, an unknown section, or a fetch failure is a tool
  error. The session continues.
- If the index is partial, `find` fetches the best-matching pages on demand. It adds a
  second text item that says the index is partial. Ask the user to run `staxdocs index --all`.
- stdout carries the protocol and nothing else. Events go to stderr as JSON Lines. There is no
  `done` event.
- The server speaks MCP protocol versions 2024-11-05 to 2026-07-28. A client of 2026-07-28
  does not send `initialize`. It puts the protocol version and its capabilities in the `_meta`
  of each request. Both kinds of client get the same tools and results.
- The server runs one tool call at a time. It ends at the end of stdin or on Ctrl-C. At the
  end of stdin, it first sends the replies that it owes. It waits at most 10 seconds for them.

## How fetching works

staxdocs does not host anything and does not ship any docs content. Every user's staxdocs
crawls docs.stackit.cloud itself and keeps the pages in a local cache. The catalogue of pages comes from the
site's sitemap.

`index` fetches every page of the language you ask for. Run it again to refresh the cache.
A refresh sends conditional GETs, so a page that has not changed comes back as 304 and the
stored copy stays. An interrupted run is resumable.

You can use `find` before the index is complete. Then it ranks the sitemap URLs by the words
in their path. It fetches up to 5 of the best-matching pages on demand. It then searches
every page stored so far. It also tells you on stderr that the index is partial. `staxdocs
index` builds it in full.

Measured on the live site on 2026-12-15, English and German together:

- The sitemap lists 2,099 URLs.
- A full index fetched 2,070 pages in 41 s with 4 workers. 0 pages failed.
- 29 URLs were missing: German URLs in the sitemap that answer 403.
- 178 pages under `/de/` are English fallback content.

### Network manners

- Every request sends the User-Agent
  `staxdocs/<version> (+https://github.com/kevin-burns/staxdocs; unofficial)`.
- `index` sends at most 4 requests at a time by default. `--workers N` changes this.
- staxdocs honours the site's `robots.txt`. It does not fetch a page that `robots.txt` disallows.
- On a 429 or 5xx response, staxdocs waits and tries again, up to 3 attempts in total. It
  waits longer after each attempt and honours `Retry-After`.

## Where the cache lives

staxdocs uses the first of these that applies:

1. The directory in `--cache DIR`.
2. The directory in the `STAXDOCS_CACHE` environment variable.
3. On macOS, `~/Library/Caches/staxdocs`.
4. `$XDG_CACHE_HOME/staxdocs`, if `XDG_CACHE_HOME` is set.
5. `~/.cache/staxdocs`.

## Ranking and its limits

`find` scores each section with BM25 over the section text, plus the page title and the URL
path. English and German words get light suffix stemming, so "versioning" and "version" can
match.

The numbers below come from our own small eval set, [`eval/ranking.json`](eval/ranking.json).
It has 46 queries (35 English, 11 German) that the author wrote, each with the page that
answers it. The set is small, so treat the figures as a rough guide.

| Language | hit@1 | hit@3 | MRR |
|---|---|---|---|
| English | 0.91 | 0.94 | 0.92 |
| German | 0.64 | 0.73 | 0.73 |

German ranking is weaker, and that is a known limit. Compound words and vocabulary
are the cause. A query can use a different word or compound from the one in the docs, and
suffix stemming does not join them.

After the index is built, `find` took a median of 41 ms over the 46 queries.

[`python/`](python/) holds the reference implementation, which is to be retired. It and the
Go binary produced identical output for all 2,070 pages and all 46 eval queries. The rules
that both follow are in [`contract/README.md`](contract/README.md).

## staxdocs and Context7

| | Context7 | staxdocs |
|---|---|---|
| Covers | STACKIT's CLI, Terraform provider and Go SDK, from GitHub | The product docs at docs.stackit.cloud |
| Answers | "How do I call X?" | "How does X work?" |

Use both: Context7 for the call, staxdocs for the behaviour of the product behind it.
staxdocs builds its index on your machine, in English and German.

## Claude skill

[`skills/staxdocs/SKILL.md`](skills/staxdocs/SKILL.md) is a Claude skill that calls the
staxdocs command line. It is an alternative to the MCP server.
To install it for Claude Code:

1. Install staxdocs.
2. Copy the `skills/staxdocs` directory to `~/.claude/skills/staxdocs`.
3. Run `staxdocs index --all` once, so the first query does not wait for pages.

## Not in v1

- Search within one page.
- A diff between the live page and the stored copy.

## Contributing

Issues are welcome: a query that ranks the wrong page first, a page that renders badly, or a
platform where the binary does not run. For a ranking problem, include the query, `--lang`,
the page you expected, and the `find --json` output.

## Licence

MIT. See [LICENSE](LICENSE).
