# staxdocs contract v1

This file is the single owner of every rule that the Python reference implementation and the
Go CLI must both follow. Neither implementation's code is the authority: when they disagree
with this file, the code is wrong. When this file is wrong, change it first, then the
goldens in `testdata/golden/`, then both implementations.

`staxdocs.schema.json` (JSON Schema 2020-12) is the machine-readable form of the JSON shapes
below. Golden files in `testdata/golden/` are the byte-exact form.

Everything here was written against the markup measured on 2026-12-15: Starlight v0.42.11 on
Astro v7.4.14, as served at docs.stackit.cloud. Fixtures in `testdata/site/` are hand-written
in that shape with invented content. Fetched STACKIT pages are never committed.

## 1. Catalogue (sitemap → pages)

1. Start at `https://docs.stackit.cloud/sitemap-index.xml`. Read every `<sitemap><loc>` and
   then every `<url><loc>` in those sitemaps. Order is the order of appearance.
2. **Locale** comes from the path: a path starting `/de/` (or equal to `/de/`) is `de`;
   everything else is `en`. The two locales mirror each other: the `de` path of an `en` page
   is `/de` + its path.
3. **robots.txt** is honoured with RFC 9309 prefix matching for `User-agent: *`. `Disallow:
   /platform/cost-and-billing/labels` therefore also excludes
   `/platform/cost-and-billing/labels-overview/`. A disallowed URL is never fetched and does
   not appear in the catalogue.
4. A catalogue entry is `{"url", "path", "lang"}`. `path` is the URL path, always with a
   leading and trailing `/`, **as written in the sitemap**: percent-encoding is kept, never
   decoded or re-encoded (`/schl%C3%BCssel-rotieren/` stays so; a raw `ü` stays `ü`). The
   fixture sitemap has such an entry. `get` and `section` match the path they are given
   against these paths as written (a URL's path likewise), so
   `/schl%C3%BCssel-rotieren/` finds it and `/schlüssel-rotieren/` does not. The cache file
   name uses the same raw path: `%2E%2E` is an ordinary directory name there, not `..`.
5. The catalogue also lists the `excluded` paths (robots.txt), in sitemap order, so a missing
   page can be explained and `index` can report `skipped`.

## 2. Extraction (HTML page → Page)

Input: the page HTML and its URL. Output: a **Page**.

The HTML is parsed as a browser would (WHATWG HTML5 tree construction). Where markup is
malformed, e.g. a `<p>` inside a `<p>`, the HTML5 tree is the truth: the outer paragraph is
closed. The Python reference builds a simpler tree and may differ there; the Go CLI is the
conforming implementation, and the two are compared over a full live crawl.

### 2.1 Page fields

| Field | Source |
|---|---|
| `url` | the page URL as fetched, after redirects |
| `lang` | `lang` attribute of `<main>`: the **content** language. A `/de/` page with `lang` `en` is an untranslated fallback (178 of 1,037 `/de/` pages on 2026-12-15). Commands select pages by URL locale (§1), never by this field |
| `title` | text of `h1#_top` |
| `last_updated` | `datetime` attribute of the `<time>` in `p.last-updated`, verbatim; `null` if absent |
| `alternates` | `{lang: url}` from `<link rel="alternate" hreflang=...>` in `<head>`, `x-default` dropped, keys sorted |
| `sections` | see 2.2 |

### 2.2 Sections

- Only the descendants of the `div.sl-markdown-content` **inside `<main>`** are content. Real
  pages carry two more of them in feedback modals outside `<main>` (measured 2026-12-15); the
  EN fixture has such a decoy. The sidebar, the table of
  contents ("On this page"), the feedback widget and the previous/next links are outside it
  and are ignored without special-casing.
- Every `h2`–`h6` **with an `id`** inside the content starts a new section, **at any depth**,
  except inside a callout (`aside.astro-aside`). Its `anchor` is the `id`, verbatim (it may
  contain non-ASCII letters, e.g. `schlüssel-rotieren`); its `heading` is the heading's text;
  its `level` is the digit. Measured 2026-12-15: 534 of 2,099 pages nest section headings in
  release-note articles, tab panels, FAQ groups and steps.
- **Splitting containers.** A section heading nested in containers splits each of them at the
  heading: the part before stays in the previous section, the part after opens the new one,
  and both fragments keep the container's tag and attributes. So the rest of a split tab
  panel repeats its `**Tab: <label>**` line, and the rest of a split `<ol>` continues its
  numbering: the item the heading sat in keeps its number.
- **Tabs holding sections.** In a `starlight-tabs` that contains section headings, every tab
  panel after the first also starts a section: `anchor` = the panel's `id`, `heading` = the
  tab label, `level` = the shallowest section level inside those tabs. Without it, a later
  tab's content would be filed under the previous tab's last heading.
- A heading **without** an `id` (link cards, landing-page grids, FAQ questions in `<summary>`),
  or inside a callout, is not a section: it renders in place as `**text**`.
- Content before the first heading is the **intro section**: `anchor` `_top`, `heading` the
  page title, `level` 1. It is always present, even when its markdown is empty.
- A section's `markdown` holds **its own content only**: from its heading to the next heading
  of any level. The `section` command (4.3) assembles a section with its subsections; the
  Page stores them flat.
- A section's `links` are the absolute URLs of every `<a href>` that is **rendered** in its
  own content (so not the tab buttons, not the dropped anchor links), after resolution (2.4),
  in order of first appearance, without duplicates. Fragment-only links to the same page are
  included in resolved form.
- **Release notes.** In an `article.release-note`, the badge texts (`.release-note__badges`)
  and the date part of `time.release-note__date[datetime]` become the first block of the
  note's section: `*feature · 2026-11-20*` (joined with ` · `).

### 2.3 Dropped before rendering

`script`, `style`, `svg`, `link`, `template`, `button`, `a.sl-anchor-link`, any element with class
`sr-only`, any element with attribute `data-pagefind-ignore`, and inside an expressive-code
block the `figcaption` and the `div.copy` (its `data-code` joins lines with U+007F and is not
used).

### 2.4 Markdown rendering

Blocks are joined with one blank line (`\n\n`). The markdown has no leading or trailing
whitespace and no trailing newline.

| HTML | Markdown |
|---|---|
| `p` | inline content; runs of ASCII whitespace (space, `\t`, `\n`, `\r`, `\f`) collapsed to one space; trimmed. U+00A0 (from `&nbsp;`) is NOT whitespace and is kept: Python's `\s` matches it, Go's RE2 `\s` does not, so neither implementation may use `\s` here |
| `strong`, `b` | `**text**` |
| `em`, `i` | `*text*` |
| `code` (not in `pre`) | `` `text` `` |
| `a[href]` | `[text](absolute-url)`, text collapsed and trimmed. Relative hrefs resolve against the page URL by RFC 3986 §5.2 (dot segments removed); `#frag` becomes page URL + `#frag`. No percent-encoding is added or removed: `#schlüssel-rotieren` stays as written (Go's `url.URL.String()` would encode it, so Go resolves by hand). Block elements inside a link (Starlight link cards) are joined with spaces |
| `ul > li` | `- ` + item. Layout lists `ul.release-note-list`, `ul.release-note-group-list`, `ul.faq-group-list` render their items' blocks with no marker |
| `ol > li` | `1. `, `2. `, … numbered from the `start` attribute, default 1 |
| list item with several blocks | first block after the marker; later blocks indented by the marker width (2 for `- `, 3 for `1. `) |
| list spacing | items joined with `\n` when every item is a single block (tight), otherwise `\n\n` (loose) |
| `div.expressive-code` | fenced block: `` ```lang `` from `pre[data-language]` (no lang if absent or `plaintext`), then one line per `div.ec-line` (text of its `div.code`, entities decoded, a final `\n` removed), then `` ``` ``. Indentation comes as `span.indent` text and is kept; a blank line is a `div.code` holding only `\n`. Inside a list item the fence and its lines are indented like any later block |
| `aside.astro-aside` | GitHub alert: `> [!NOTE]`, then each line of the rendered content prefixed `> `; an empty line becomes `>` (no trailing space). Variant from class `astro-aside--warning` → `WARNING`, `--danger` → `CAUTION`, `--success` → `TIP`, no variant class → `NOTE` |
| `starlight-tabs` | for each `[role=tabpanel]` in order: a block `**Tab: <label>**` (label = text of the `[role=tab]` whose `id` equals the panel's `aria-labelledby`), then the panel's blocks |
| other elements | their children are rendered in place |

HTML entities are decoded; typographic characters (’ “ ”) are kept as they are.

`details` and `summary` render their children in place (FAQ answers follow their question).

**Tables** (on 23 of 100 sampled EN pages; 365 tables in the 534-page set, all with a
`<thead>`, none with `colspan`/`rowspan`, measured 2026-12-15) render as GFM:

- header row = the `<thead>` row (the first `<tr>` if there is none); then a separator row
  from each header cell's `style` `text-align`: `left` → `:---`, `center` → `:---:`,
  `right` → `---:`, none → `---`; then one row per body `<tr>`.
- a row is `| ` + cells joined with ` | ` + ` |`; a short row is padded with empty cells to
  the header's width.
- a cell is its blocks joined with `<br>`, any newline inside a block also becomes `<br>`,
  and every `|` is escaped as `\|`, inside code spans too (GFM requires it).
- the table's expand button (`table-expand-btn` holding a `button`) is dropped with the
  button rule.

**Images** (18 of 100 pages): `img` is inline, `![alt](absolute-src)` with `alt` collapsed and
`src` resolved like a link. The `starlight-image-zoom-zoomable` wrapper is inline; its zoom
`button` is dropped. Image URLs are not added to `links`, which list the section's hyperlinks.

**`<br>`** renders as the literal `<br>` (GFM inline HTML), in cells and paragraphs alike.

**Nested lists** need no rule of their own: the inner list is one more block in the item,
indented by the marker width like any later block (fixture: `en-limits.json`).

Not yet specified: `blockquote` (2 of 100 pages), `hr` (1 of 100). They render their
children in place until a rule says otherwise. A first real crawl will show which of them occur; each gets a rule here and a
fixture before code handles it.

## 3. JSON serialisation (byte-exact)

- UTF-8, non-ASCII written as-is (Python `ensure_ascii=False`).
- `<`, `>`, `&` are NOT escaped (Go: `json.Encoder.SetEscapeHTML(false)`).
- U+2028 and U+2029 ARE escaped, as `\u2028` and `\u2029`: Go's encoder always does, and
  a raw one breaks JavaScript consumers of the output.
- Two-space indent, `": "` after keys, keys in the order the schema lists them.
- An empty list is `[]`, never `null` (Go: initialise slices).
- Golden files end with one `\n`.
- `--json` command output on stdout is one JSON document followed by `\n`; it uses the same
  rules. Progress on stderr is JSON Lines: compact, one event per line.

## 4. Commands and output

stdout is the payload, stderr is status. No command prompts. `--json` gives the documented
shape; without it the same fields are printed as text.

### 4.1 Exit codes

Same convention as docs-lookup:

| Code | Meaning |
|---|---|
| 0 | success, with a result. For `index`: every page fetched, unchanged or missing |
| 1 | ran correctly, nothing matched. stdout carries what *was* searched (a no-hit is not evidence the docs say nothing) |
| 2 | failure: usage error, network error, HTTP error, page not in the catalogue, extraction found no `sl-markdown-content` |
| 130 | interrupted (SIGINT or SIGTERM). stderr gets one `error` event with the message `interrupted`; stdout stays empty. An `index` crawl is left unfinished and resumable (§4.3) |
| 141 | stdout closed early (SIGPIPE), e.g. piped to `head` |

### 4.2 Shapes

Defined in `staxdocs.schema.json` under `$defs`: `page`, `section`, `hit`, `find_result`,
`outline_result`, `section_result`, `index_result`, `event`.

The key order of every CLI JSON result, and of the MCP text content, is the schema's
`properties` order (MCP `structuredContent` keys are alphabetical). `hit` deliberately has no
`last_updated` (§4.3).

### 4.3 Commands (v1)

| Command | Result | Notes |
|---|---|---|
| `find <words...> [--lang en\|de] [--limit N]` | `find_result` | BM25 over indexed sections. If the index is partial, ranks catalogue slugs, fetches the top N pages, and reports `index.complete: false` plus a `partial-index` event naming `staxdocs index` |
| `get <path\|url> [--lang]` | `outline_result` | the page's section list; no bodies |
| `section <path\|url> <anchor\|heading>` | `section_result` | the section plus its subsections (up to the next heading of the same or higher level). Each subsection is introduced by a markdown heading, `#` repeated `level` times, a space and the heading text; `links` merge in order without duplicates. `last_updated` (after `retrieved`) is the page's `last_updated` (§2.1), the same value `get` returns, or `null` if the page has none: a citation can state both when the page was updated and when it was retrieved. `section_result` carries it because it is the unit an agent quotes; `find` hits do not (they stay small: call `get` or `section` on the hit for the date) |
| `index [--lang en\|de] [--all]` | `index_result` | builds or refreshes the local index with conditional GETs; resumable. A sitemap URL answering 403, 404 or 410 is `missing`, not `failed`: the live sitemap lists DE pages that exist only in EN (29 on 2026-12-15), and a browser User-Agent gets the same 403. A sitemap path the cache refuses (a `.` or `..` segment, a backslash, no leading `/`) is `failed` with the error `unsafe page path`, is never fetched, and does not stop the run: sitemap input is untrusted, and one bad entry must not keep the crawl from finishing |

`search` (BM25 within one page) and `diff` (today vs the stored copy) are not in v1; see the
README's "Where it's going".

### 4.4 MCP mode (Go only)

`staxdocs mcp [--cache DIR]` is a Model Context Protocol server over stdio: newline-delimited
JSON-RPC 2.0 on stdin and stdout. It takes no other flag. The Python reference has no MCP
mode; this section binds the Go binary only. Server name `staxdocs`, version the binary's.

| Tool | Arguments | Result | Same as |
|---|---|---|---|
| `find` | `query` (string, required), `lang` (`en`\|`de`, default `en`), `limit` (integer ≥ 0, default 5) | `find_result` | `find <query> --lang --limit` |
| `get` | `page` (path or URL, required), `lang` | `outline_result` | `get <page> --lang` |
| `section` | `page`, `section` (`#anchor` or heading, both required), `lang` | `section_result` | `section <page> <section> --lang` |

- The tools are the commands of §4.3 with the same semantics, the on-demand fetch of a
  partial index (§7.3) included. They are annotated read-only. Arguments outside the input
  schema (an unknown key, another `lang`, a negative `limit`) are a tool error before the
  lookup runs, with no `error` event on stderr.
- `index` is **not** a tool: it is a crawl of the whole site, which the user starts from a
  terminal. The `find` description and the server instructions tell the agent that a
  complete index needs `staxdocs index --all` and to ask the user first.
- A result has the shape's JSON as structured content, and as its first text item the same
  JSON byte for byte as `--json` writes it on stdout (§3). Each tool's output schema is its
  `$defs` entry of `staxdocs.schema.json`.
- A `find` that matches nothing is a result with `hits: []`, not an error (exit 1 of §4.1).
- A failure that is exit 2 in the CLI (page not in the catalogue, unknown section, fetch or
  extraction failure, a store error) is a tool error (`isError: true`) whose text is the
  message the CLI's `error` event carries. The session goes on.
- stdout carries the protocol and nothing else. Events (§5) go to stderr as the JSON Lines
  of `--json`: `partial-index`, `error`, `retry`, plus one `error` event per lookup that
  failed (not for a call that was cancelled or an argument that failed validation); there is
  no `done` event. A `partial-index` notice is also a second text item of
  the `find` result, so that the agent sees it.
- Protocol versions: 2024-11-05 to 2026-07-28 (the SDK's list). A client of an earlier version
  starts with `initialize`. A client of 2026-07-28 sends no `initialize`: each request
  carries `io.modelcontextprotocol/protocolVersion` and
  `io.modelcontextprotocol/clientCapabilities` (and optionally
  `io.modelcontextprotocol/clientInfo`) in `params._meta`. It may probe with `server/discover`.
  A request that names a version the server does not serve gets the error -32022 with the
  versions the server does serve. Both kinds of client get the same tools and results.
- Tool calls run one at a time.
- The end of stdin ends the server once every call read before it has its reply, but waits
  at most 10 seconds: calls still unanswered then are dropped, with one `error` event that
  gives how many. A call the client cancelled is not waited for; on protocol 2026-07-28 or
  later it gets no reply. SIGINT or SIGTERM ends it at once. Both exit 0. A failure of
  the transport is exit 2 with an `error` event, or 141 if stdout was closed.

## 5. Progress and events (stderr)

Human mode prints one status line at a time. `--json` mode prints JSON Lines on stderr, each
an `event` with a `type`: `progress`, `retry`, `skipped`, `partial-index`, `error`, `done`.
`progress` carries `lang`, `done`, `total`, `failed`, `eta_seconds`. A `done` event is always
the last line of a successful run.

## 6. Network manners

- User-Agent: `staxdocs/<version> (+https://github.com/kevin-burns/staxdocs; unofficial)`.
- At most 4 concurrent requests by default; `--workers` accepts 1 to 8 and anything else is a
  usage error (exit 2). Retries with exponential backoff on 429, 5xx and
  connection errors, honouring `Retry-After`; 3 attempts.
- Refresh sends `If-None-Match` / `If-Modified-Since`; a 304 keeps the stored page.
- Redirects stay on the same hostname (port ignored). A `Location` resolves like a link
  (§2.4: RFC 3986, no percent-encoding added or removed), so `page.url` keeps a redirect
  target as the server wrote it.
- A wait for a retry gives way to an interrupt (§4.1): a run does not sleep through a
  `Retry-After` after Ctrl-C.

## 7. Ranking (`find`)

Measured with `python/eval_ranking.py` over `eval/ranking.json` (35 EN, 11 DE agent-style
queries with the page that answers each) on the 2026-12-15 crawl. Scored at page level:

| Variant | EN hit@1 | EN hit@3 | EN MRR@5 | DE hit@1 | DE hit@3 | DE MRR@5 |
|---|---|---|---|---|---|---|
| no path field, no German stem | 0.80 | 0.91 | 0.85 | 0.55 | 0.73 | 0.66 |
| + German stem | 0.80 | 0.91 | 0.85 | 0.64 | 0.73 | 0.73 |
| **+ EN path field, weight 1.0 (v1)** | **0.91** | **0.94** | **0.92** | **0.64** | **0.73** | **0.73** |

Measured and rejected: prefix matching of query terms (EN hit@1 0.57), prefix matching only
for terms found nowhere (no change), dropping link targets from the text (EN hit@1 0.74),
heading counted once (0.71), title weight 1.0 (no change), path field for DE (DE hit@1
0.45: slugs are English under `/de/` too). One EN query is 0.03, one DE query 0.09: the set
is small and was written by the author, so treat a one-query difference as noise.

### 7.1 Tokens

- Lowercase, then take every maximal run of `[0-9a-zà-öø-ÿſß]` (an explicit class: `\w`
  differs between Python and Go and matches `_`).
- Drop the language's stopwords (`contract/stopwords.json`).
- Stem by stripping the first matching suffix, keeping a stem of at least 3 (EN) or 4 (DE)
  characters. EN: `ations ation ings ing als al ed es s e`. DE: `ungen ung en er es e n s`.
- The query is tokenised the same way, in the language of `--lang`.

### 7.2 Fields and score

For the pages of the requested URL locale (§1), every section with non-empty markdown is a
document. Its score is

    BM25(section) + 0.5 x BM25(page title) + w_path x BM25(URL path)

- section document = heading tokens twice, then markdown tokens (link targets included).
- title document = the page title's tokens; path document = the tokens of the URL path with
  `-`, `/`, `_` read as spaces (and `/de` removed). Both are scored over the set of pages,
  then added to each section of the page.
- `w_path` is 1.0 for `en` and 0 for `de`.
- BM25 with k1 = 1.5, b = 0.75, `idf = ln(1 + (N - df + 0.5) / (df + 0.5))`; each query term
  counts once however often it occurs in the query; terms are summed in sorted order.
- Hits are sections with a score > 0, ordered by score descending, then page URL, then
  anchor, ascending. `score` in the output is rounded to 4 decimal places.
- `snippet`: the section's markdown with ASCII whitespace runs collapsed and ASCII whitespace
  trimmed (U+00A0 stays); if longer than 240 characters (code points, not bytes), cut at the
  last space within the first 240 and followed by ` …`.
- **Float parity.** Lengths (stem rule, snippet) count code points. Each product and sum is
  rounded on its own (Go: explicit `float64()` conversions, or arm64 fuses multiply-adds).
  `score` is rounded to 4 places by correct decimal rounding of the binary value (Python
  `round`, Go `strconv.FormatFloat(x, 'f', 4, 64)`), and written as the shortest repr with
  at least one decimal digit (`3.0`, not `3`).

### 7.3 Partial index and crawl state

While the index is partial (§4.3), the pages to fetch on demand are the catalogue entries
not yet stored, ranked by how many query tokens their path tokens (§7.2) contain, then by
fewer path tokens, then by path. The top 5 with at least one match are fetched.

The index of a language is **complete** (`index.complete: true`, no `partial-index` event,
nothing fetched on demand) only when the **latest `index` run that covered that language
ran to the end**. The cache records this in `crawl.json` as `{"started", "complete",
"langs"}`:

- `langs` is the sorted, duplicate-free list of the languages whose latest crawl ran to the
  end. These are the complete languages, and the only thing `find` reads.
- `complete` says whether the latest run ran to the end. It decides only whether the next
  run resumes an interrupted crawl (the same `started`, no page fetched twice).
- When a run for languages L starts, it removes L from `langs` and keeps the others. The
  languages of L are being rebuilt, so an interrupted run leaves them partial. When the run
  ends, it adds L to `langs`.
- A run never changes the completeness of a language it did not cover. After `index --lang
  en` then `index --lang de`, both are complete. After `index --all` then an interrupted
  `index --lang en`, `de` is still complete and `en` is partial.
- A `crawl.json` without `langs` (a cache written before they were recorded) has no
  complete language. After `index --lang en`, `find --lang de` is partial, and says so.

`find` ranks the pages as stored when it runs. An implementation may keep a prebuilt index
as an optimisation, but it must give the same result: pages are keyed by `page.url` (two
catalogue paths that redirect to one URL are one page, first position, last value), and a
page written outside `index` (by `get`, `section` or an on-demand fetch of `find`) makes it
stale, so it is dropped and rebuilt from the stored pages.

### 7.4 Goldens

`testdata/golden/cli/find-*.json` pin §7 byte for byte, the Go port included. Unlike the
extraction goldens, their scores were produced by the Python reference, not by hand; their
ordering, fields and snippets were checked by hand against these rules.
