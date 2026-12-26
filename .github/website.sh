#!/usr/bin/env bash
# The download page for one version: copies website/ to <out-dir>, puts the version in and adds the licence texts.
#   .github/website.sh <tag> <out-dir>      (<out-dir> as an absolute path; it must not be there yet)
# In the page's .html files {VERSION} stands for the tag (v2.1.0) and {NUMBER} for the version (2.1.0).
set -euo pipefail
stop() { echo "ERROR: $*" >&2; exit 1; }
[ $# = 2 ] || stop "usage: website.sh <tag> <out-dir>"
tag=$1 out=$2
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || stop "not a version: $tag"
[ ! -e "$out" ] || stop "$out is there already"
cd "$(dirname "$0")/.."
[ -f website/index.html ] || stop "website/index.html is missing"
cp -R website "$out"
cp server/web/licenses.txt "$out/licenses.txt"
find website -name '*.html' | while read -r page; do
	sed -e "s/{VERSION}/$tag/g" -e "s/{NUMBER}/${tag#v}/g" "$page" > "$out/${page#website/}"
done
grep -q "/releases/download/$tag/" "$out/index.html" || stop "the page does not link to the files of $tag"
echo "website for $tag in $out"
