# Security

staxdocs is an unofficial tool. The author is not affiliated with STACKIT.

## Report a vulnerability

Use GitHub private vulnerability reporting. Do not open a public issue.

1. Open the [staxdocs repository](https://github.com/kevin-burns/staxdocs).
2. Select **Security**.
3. Select **Report a vulnerability**.
4. Describe the problem. Include the staxdocs version (`staxdocs --version`), your operating
   system and the command that causes it.
5. Add steps that reproduce the problem. Add a sample sitemap or page if the problem needs one.
6. Submit the report.

One person reads the reports, on a best-effort basis. [RESPONSE TIME: the author sets
this before launch.]

## What staxdocs does

These statements come from the Go code in this repository.

- **Network.** The only network code is in `internal/fetch`. It sends GET requests only. It sends
  these headers: User-Agent, Accept, Accept-Encoding and, for a refresh, If-None-Match and
  If-Modified-Since. It starts at `https://docs.stackit.cloud` and fetches `robots.txt`, the
  sitemap index, the sitemaps and the page URLs that the sitemaps list. The HTTP client uses
  the proxy settings of the environment (Go `ProxyFromEnvironment`).
- **Redirects.** `internal/fetch` follows at most 5 redirects, by hand. A redirect to a
  different host name is an error. The port is ignored in this check.
- **Credentials.** staxdocs sends no `Authorization` header and no cookies. It reads no
  credentials and no tokens. The code of staxdocs reads only `STAXDOCS_CACHE` and
  `XDG_CACHE_HOME`. The Go standard library also reads `HOME` and the proxy variables
  (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`).
- **Telemetry.** staxdocs has no telemetry, no analytics and no update check. The code makes
  no network request other than the GET requests above.
- **Files.** `internal/store` writes only inside the cache directory. After it creates the cache directory, all file access goes
  through Go's `os.Root`, which refuses any path that leaves that directory. The store checks a page path
  from the sitemap first. The store rejects a path with a `.` or `..` segment, a
  backslash or no leading `/`. It creates directories with mode 0750 and files with mode
  0600. A write goes to a temporary file first and is then renamed.
- **Processes.** staxdocs starts no other process.

## In scope

A hostile or broken server, sitemap, page or cache file that makes staxdocs do any of these:

- block or loop without end
- use a large amount of memory
- write a file outside the cache directory
- read a file outside the cache directory
- run a command

A bug in the redirect rule, the robots.txt rule or the cache path check is also in scope.

## Out of scope

- The content of docs.stackit.cloud. staxdocs shows the docs as published. It does not check
  that the docs are correct.
- A fault in the STACKIT website or its servers. Report it to STACKIT.
- An attacker who can already write to the cache directory or run commands as the same user.
- Weak ranking, especially for German. This is a known limit, not a vulnerability. Open a
  normal issue.

## Supported versions

The author fixes security problems in the latest release, [VERSION]. The author does not
support older versions.
