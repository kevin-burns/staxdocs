# Records docs/img/demo.gif. Run from the repo root:
#   STAXDOCS_DEMO_CACHE=<complete cache> STAXDOCS_DEMO_BIN=<dir with staxdocs> vhs demo/demo.tape
# The hidden block points STAXDOCS_CACHE at a complete local index,
# so the recording uses no network. See demo/README.md.
Output docs/img/demo.gif

Set Shell "bash"
Set FontSize 15
Set Width 1400
Set Height 760
Set Padding 16
Set TypingSpeed 28ms
Set Theme "Dracula"

Hide
Type "export PS1='$ '" Enter
Type "export STAXDOCS_CACHE=$STAXDOCS_DEMO_CACHE" Enter
Type "export PATH=$STAXDOCS_DEMO_BIN:$PATH" Enter
Type "clear" Enter
Show

Type "staxdocs find --limit 1 suspend bucket versioning" Enter
Sleep 3s

Hide
Type "clear" Enter
Show
Type "staxdocs get /products/storage/object-storage/how-tos/manage-bucket-versioning/" Enter
Sleep 3s

Hide
Type "clear" Enter
Show
Type "staxdocs section /products/storage/object-storage/how-tos/manage-bucket-versioning/ suspend-versioning" Enter
Sleep 4s

Hide
Type "clear" Enter
Show
Type `staxdocs find --json --limit 3 suspend bucket versioning 2>/dev/null | jq -r '.hits[] | "\(.score)  \(.section)"'` Enter
Sleep 3s
