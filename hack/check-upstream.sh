#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Fails when a file under internal/cluster/upstream drifts from the substrate tag it was
# copied from, or a mirrored constant no longer has its upstream value. Import
# paths and the provenance line are ignored, since those are the only edits a
# copy may carry.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

modcache="$(go env GOMODCACHE)"
upstream_mod="go.ate.dev/substrate"
local_mod="$(go list -m)"

normalize() {
	sed -E \
		-e '/^\/\/ Copied from go\.ate\.dev\/substrate@/d' \
		-e "s#\"${local_mod}/internal/cluster/upstream/#\"${upstream_mod}/internal/#" \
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
done < <(find internal/cluster/upstream -name '*.go' -print0 | sort -z)

if [[ "$found" -eq 0 ]]; then
	echo "no files under internal/cluster/upstream" >&2
	exit 1
fi

# Constants mirrored from upstream packages. Under a "// Mirrored from
# go.ate.dev/substrate@<version>/<path>." comment, each constant whose line
# ends in "// <Name>" must have the value that <Name> has in <path>.
mirrored=0
while IFS= read -r -d '' file; do
	module="" path=""
	while IFS= read -r line; do
		if [[ $line =~ ^//\ Mirrored\ from\ (go\.ate\.dev/substrate@[^/]+)/(.*)\.$ ]]; then
			module=${BASH_REMATCH[1]} path=${BASH_REMATCH[2]}
			if ! go mod download "$module" >/dev/null 2>&1; then
				echo "cannot download $module for $file" >&2
				status=1
				module=""
			fi
			continue
		fi
		[[ -n $module ]] || continue
		if [[ $line == ")" ]]; then
			module=""
			continue
		fi
		[[ $line =~ =\ +(\"[^\"]*\")\ +//\ ([A-Za-z_][A-Za-z0-9_]*)$ ]] || continue
		value=${BASH_REMATCH[1]} name=${BASH_REMATCH[2]}
		mirrored=$((mirrored + 1))
		source="$modcache/$module/$path"
		upstream=$(sed -nE "s/^[[:space:]]*(const[[:space:]]+)?${name}[[:space:]]+=[^\"]*(\"[^\"]*\").*/\2/p" "$source" | head -1)
		if [[ $upstream != "$value" ]]; then
			echo "$file: $name is $value, but $module/$path has ${upstream:-no such constant}" >&2
			status=1
		fi
	done <"$file"
done < <(grep -rl --null '^// Mirrored from go\.ate\.dev/substrate@' internal --include='*.go' | sort -z)

if [[ "$mirrored" -eq 0 ]]; then
	echo "no mirrored constants found" >&2
	exit 1
fi
if [[ "$status" -ne 0 ]]; then
	echo "upstream drift detected" >&2
	exit 1
fi
echo "internal/cluster/upstream and $mirrored mirrored constants match upstream"
