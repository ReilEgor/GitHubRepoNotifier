#!/bin/sh
# Builds load/data/repos.txt: the real public repositories scenario L3 subscribes to (docs/spec/performance.md, "Дані").
# Run once and commit the result, so every load run uses the same repositories:
#
#   sh load/data/fetch-repos.sh
#
# It takes the most starred public repositories from the GitHub search and keeps those whose latest release exists,
# which is what tracking checks before it accepts a repository. The token comes from load/.env and is passed to curl
# on stdin, never on the command line. It costs about one GitHub request per candidate of the 5000 an hour.

set -eu

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

WANT=${WANT:-300}
OUT=load/data/repos.txt
API=https://api.github.com

token=$(sed -n 's/^GITHUB_TOKEN=//p' load/.env 2>/dev/null | tail -n 1 | tr -d '\r"')
[ -n "$token" ] || {
	echo "error: GITHUB_TOKEN is empty; set it in load/.env (see load/.env.example)" >&2
	exit 1
}

# gh PATH: prints the body of an authenticated GET and the status code on the last line.
gh() {
	printf 'Authorization: Bearer %s\n' "$token" |
		curl -sS --max-time 20 -H @- -H 'Accept: application/vnd.github+json' -w '\n%{http_code}' "$API$1"
}

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

found=0
page=1
while [ "$found" -lt "$WANT" ] && [ "$page" -le 10 ]; do
	echo "search page $page" >&2
	result=$(gh "/search/repositories?q=stars:%3E5000+archived:false+is:public&sort=stars&order=desc&per_page=100&page=$page")
	[ "$(printf '%s\n' "$result" | tail -n 1)" = 200 ] || {
		echo "error: the search failed: $(printf '%s\n' "$result" | head -c 300)" >&2
		exit 1
	}
	for repo in $(printf '%s\n' "$result" | grep -o '"full_name": *"[^"]*"' | sed 's/.*"\([^"]*\)"$/\1/'); do
		[ "$found" -lt "$WANT" ] || break
		code=$(gh "/repos/$repo/releases/latest" | tail -n 1)
		if [ "$code" = 200 ]; then
			echo "$repo" >>"$tmp"
			found=$((found + 1))
		fi
	done
	page=$((page + 1))
done

[ "$found" -ge "$WANT" ] || echo "warning: only $found repositories with a release found" >&2
{
	echo "# Real public repositories with a release, for scenario L3 (docs/spec/performance.md)."
	echo "# Built by load/data/fetch-repos.sh on $(date -u +%Y-%m-%d); one owner/name per line."
	cat "$tmp"
} >"$OUT"
echo "$found repositories written to $OUT"
