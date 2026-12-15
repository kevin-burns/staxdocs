package cli

// The help texts are argparse's output for python/staxdocs/cli.py at 80 columns, the width
// argparse uses when stdout is not a terminal. Keep them in step with that file. The one
// exception is the mcp command, which is Go only (contract §4.4): helpTop lists it and
// helpMCP is written in the same format, as argparse would print it.

const (
	helpTop = `usage: staxdocs [-h] [--version] {find,get,section,index,mcp} ...

Unofficial lookup over the STACKIT documentation (docs.stackit.cloud). Not
affiliated with or endorsed by STACKIT.

positional arguments:
  {find,get,section,index,mcp}
    find                rank sections across the docs
    get                 a page's outline
    section             one section with its subsections
    index               build or refresh the local index
    mcp                 serve find, get and section to an MCP client over stdio

options:
  -h, --help            show this help message and exit
  --version             show program's version number and exit
`
	helpFind = `usage: staxdocs find [-h] [--json] [--lang {en,de}] [--cache CACHE]
                     [--limit LIMIT]
                     words [words ...]

positional arguments:
  words

options:
  -h, --help      show this help message and exit
  --json          JSON on stdout, JSON Lines events on stderr
  --lang {en,de}
  --cache CACHE   cache directory (default: platform cache dir)
  --limit LIMIT
`
	helpGet = `usage: staxdocs get [-h] [--json] [--lang {en,de}] [--cache CACHE] page

positional arguments:
  page            URL or path, e.g. /products/storage/object-storage/

options:
  -h, --help      show this help message and exit
  --json          JSON on stdout, JSON Lines events on stderr
  --lang {en,de}
  --cache CACHE   cache directory (default: platform cache dir)
`
	helpSection = `usage: staxdocs section [-h] [--json] [--lang {en,de}] [--cache CACHE]
                        page section

positional arguments:
  page
  section         #anchor or heading text

options:
  -h, --help      show this help message and exit
  --json          JSON on stdout, JSON Lines events on stderr
  --lang {en,de}
  --cache CACHE   cache directory (default: platform cache dir)
`
	helpIndex = `usage: staxdocs index [-h] [--json] [--lang {en,de}] [--cache CACHE] [--all]
                      [--workers WORKERS]

options:
  -h, --help         show this help message and exit
  --json             JSON on stdout, JSON Lines events on stderr
  --lang {en,de}
  --cache CACHE      cache directory (default: platform cache dir)
  --all              both languages (default: --lang only)
  --workers WORKERS
`
	helpMCP = `usage: staxdocs mcp [-h] [--cache CACHE]

Serve find, get and section as the tools of a Model Context Protocol server:
JSON-RPC on stdin and stdout, JSON Lines events on stderr. Ends at the end of
stdin or on Ctrl-C. index is not a tool: run staxdocs index --all yourself for
a complete index.

options:
  -h, --help     show this help message and exit
  --cache CACHE  cache directory (default: platform cache dir)
`
)
