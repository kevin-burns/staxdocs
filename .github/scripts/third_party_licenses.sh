#!/bin/sh
# Write THIRD_PARTY_LICENSES: the module path, version and licence text of every module,
# other than this one, that is linked into the staxdocs binary. The Apache-2.0 and BSD
# licences of those modules ask a binary distribution to carry their notices; the release
# archives carry this file (see .goreleaser.yaml).
#
# Run from the repository root:  sh .github/scripts/third_party_licenses.sh [output-file]
# The modules are those of the three target systems of the release, as CGO_ENABLED=0 builds
# them, because the set differs a little between systems. A module without a licence file is
# an error: somebody has to read its terms before a release ships it.
set -eu

out=${1:-THIRD_PARTY_LICENSES}
list=$(mktemp)
tmp=$(mktemp)
trap 'rm -f "$list" "$tmp"' EXIT HUP INT TERM

for goos in linux darwin windows; do
	CGO_ENABLED=0 GOOS=$goos go list -deps \
		-f '{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{.Dir}}{{end}}{{end}}' .
done | sort -u >"$list"

if [ ! -s "$list" ]; then
	echo "third_party_licenses.sh: go list found no module; run it from the repository root" >&2
	exit 1
fi

tab=$(printf '\t')
{
	echo "Third-party software linked into staxdocs"
	echo
	echo "staxdocs itself is under the licence in LICENSE. The modules below are linked into"
	echo "the binary, each under the licence text that follows its name."
	while IFS=$tab read -r path version dir; do
		found=0
		for file in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
			[ -f "$file" ] || continue
			found=1
			echo
			echo "================================================================================"
			echo "$path $version ($(basename "$file"))"
			echo "================================================================================"
			echo
			cat "$file"
		done
		if [ "$found" -eq 0 ]; then
			echo "third_party_licenses.sh: no licence file in $path $version ($dir)" >&2
			exit 1
		fi
	done <"$list"
} >"$tmp"

cp "$tmp" "$out"
