# Demo recordings

There are two tapes. `demo.tape` shows the commands as a person uses them. `cite.tape` shows
find, read, cite: the way an agent uses staxdocs. Both use the same cache and binary.

`demo.tape` records `docs/img/demo.gif`. [VHS](https://github.com/charmbracelet/vhs) plays the tape in a headless terminal. The recording shows four commands: `find`, `get`, `section` and `find --json` piped to `jq`. It runs against a complete local cache. Its `section` command fetches that one page again unless the cache retrieved it today (UTC). The GIF is about 22 seconds long.

The GIF shows a short extract of STACKIT documentation as `staxdocs` prints it. The tool does not redistribute docs content. Treat the GIF as a screenshot of tool output. Do not add more extracts than the demo needs.

## What you need

- `vhs` on your PATH. VHS needs `ffmpeg` too. On macOS, `brew install vhs` installs vhs. The GIF in the repository comes from vhs 2.0.0.
- `jq` on your PATH. The last command in the tape uses it.
- A built `staxdocs` binary.
- A complete cache for English: the result of `staxdocs index`. The queries in the tape need pages from `/products/storage/object-storage/`.

## Re-record

1. Go to the repository root.
2. Build the binary into a new directory: `go build -o /tmp/staxdocs-demo/bin/staxdocs .`
3. Build a complete cache. Run `/tmp/staxdocs-demo/bin/staxdocs index --cache /tmp/staxdocs-demo/cache`. The crawl is resumable. Run the same command again if it stops.
4. Run `STAXDOCS_DEMO_BIN=/tmp/staxdocs-demo/bin STAXDOCS_DEMO_CACHE=/tmp/staxdocs-demo/cache vhs demo/demo.tape`.
5. Wait for the line `Creating docs/img/demo.gif...`.
6. Open `docs/img/demo.gif`. Check that each command and its output are readable.

The `Hide` and `Show` lines in the tape keep the two environment variables out of the recording. Do not remove them. The cache path must not appear in the GIF.

## Check the frames

1. Run `magick docs/img/demo.gif -coalesce /tmp/staxdocs-demo/frame_%03d.png`.
2. Open frame 100. It shows the `find` output.
3. Open frame 365. It shows the `section` output.
4. Open the last frame. It shows the `jq` output.

Without `-coalesce`, ImageMagick returns partial frames. Those frames look blank.

## Change the demo

- To change a query, edit the `Type` lines in `demo/demo.tape`. Run the new command in a normal terminal first. Keep the output short enough to read in one screen.
- The cache holds the docs as of its crawl date. The ranking scores in the GIF change when the docs change or when the ranking changes. Re-record the GIF after such a change.
- Keep the total length under 30 seconds. Change the `Sleep` lines to change the pause after each command.
- Run the tape without the `Hide` lines only if you need to debug it.

## The cite demo

`cite.tape` records `docs/img/cite.gif`, about 30 seconds. It finds the Block Storage section
from the README's worked example, reads it with `section --json`, prints the diagram URL from
its markdown, and prints a citation built with `jq` from the `section` result.

- The hidden block defines a shell function `staxdocs` that drops stderr, so the GIF shows
  stdout only. Without it, the JSON Lines events print between the commands.
- `section` fetches its page again unless the cache retrieved it today (UTC). So this tape
  makes one network request when the cache is older than today, and the `retrieved` date in
  the GIF is the recording date.
- Run it the same way as `demo.tape`: `STAXDOCS_DEMO_BIN=/tmp/staxdocs-demo/bin
  STAXDOCS_DEMO_CACHE=/tmp/staxdocs-demo/cache vhs demo/cite.tape`.
- Check the last frame: it shows the citation with both dates.
