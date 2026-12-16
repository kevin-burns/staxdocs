# Records docs/img/cite.gif: find, read, cite, the way an agent uses staxdocs. From the repo root:
#   STAXDOCS_DEMO_CACHE=<complete cache> STAXDOCS_DEMO_BIN=<dir with staxdocs> vhs demo/cite.tape
# The hidden block points STAXDOCS_CACHE at the cache and drops the JSON Lines events that
# staxdocs writes on stderr, so the GIF shows stdout only. `section` fetches its page again
# unless the cache retrieved it today (UTC). See demo/README.md.
Output docs/img/cite.gif

Set Shell "bash"
Set FontSize 14
Set Width 1400
Set Height 500
Set Padding 16
Set TypingSpeed 28ms
Set Theme "Dracula"

Hide
Type "export PS1='$ '" Enter
Type "export STAXDOCS_CACHE=$STAXDOCS_DEMO_CACHE" Enter
Type "export PATH=$STAXDOCS_DEMO_BIN:$PATH" Enter
Type `staxdocs() { command staxdocs "$@" 2>/dev/null; }` Enter
Type `cd "$(mktemp -d)"` Enter
Type "clear" Enter
Show

Type "# 1. Find the section that answers: does Block Storage replicate between AZs?" Enter
Type "staxdocs find --json --limit 1 block storage replication availability zones | tee hit.json | jq '.hits[0] | {url, section}'" Enter
Sleep 3s

Type "# 2. Read that section. It carries the page date and the retrieval date." Enter
Type `U=$(jq -r '.hits[0].url' hit.json); staxdocs section --json "$U" "${U#*#}" | tee sec.json | jq '{last_updated, retrieved}'` Enter
Sleep 3s
Type "jq -r .markdown sec.json | grep -o 'https://[^)]*webp'   # the diagram on the page" Enter
Sleep 2s

Type "# 3. Cite it, so a person can check the answer." Enter
Type `jq -r '"Source: \(.url)\n(page last updated \(.last_updated[:10]), retrieved \(.retrieved))"' sec.json` Enter
Sleep 5s
