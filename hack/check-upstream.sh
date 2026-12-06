#!/usr/bin/env bash
# Fails when a file under cluster/upstream drifts from the substrate tag it was
# copied from. Import paths and the provenance line are ignored, since those
# are the only edits a copy may carry.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

modcache="$(go env GOMODCACHE)"
upstream_mod="go.ate.dev/substrate"
local_mod="$(go list -m)"

normalize() {
	sed -E \
		-e '/^\/\/ Copied from go\.ate\.dev\/substrate@/d' \
		-e "s#\"${local_mod}/cluster/upstream/#\"${upstream_mod}/internal/#" \
		"$1"
}

status=0
found=0
while IFS= read -r -d '' copy; do
	found=1
	provenance="$(sed -nE 's#^// Copied from (go\.ate\.dev/substrate@[^/]+)/(.*)\.$#\1 \2#p' "$copy")"
	if [[ -z "$provenance" ]]; then
		echo "missing provenance line: $copy" >&2
		status=1
		continue
	fi
	read -r module path <<<"$provenance"
	if ! go mod download "$module" >/dev/null 2>&1; then
		echo "cannot download $module for $copy" >&2
		status=1
		continue
	fi
	source="$modcache/$module/$path"
	if [[ ! -f "$source" ]]; then
		echo "upstream file missing: $source (for $copy)" >&2
		status=1
		continue
	fi
	if ! diff -u --label "$module/$path" --label "$copy" <(normalize "$source") <(normalize "$copy"); then
		status=1
	fi
done < <(find cluster/upstream -name '*.go' -print0 | sort -z)

if [[ "$found" -eq 0 ]]; then
	echo "no files under cluster/upstream" >&2
	exit 1
fi
if [[ "$status" -ne 0 ]]; then
	echo "upstream drift detected" >&2
	exit 1
fi
echo "cluster/upstream matches upstream"
