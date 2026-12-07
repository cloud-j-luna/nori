#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Renders the Homebrew cask for a release to stdout from nori.rb.tmpl and the
# release archives in a directory. With the tap's current cask as a fourth
# argument, it refuses a version older than the one the tap already has.
set -euo pipefail

usage="usage: render-cask.sh tag version archive-dir [current-cask]"
tag=${1:?$usage}
version=${2:?$usage}
dir=${3:?$usage}
current=${4:-}

[[ $tag =~ ^v[0-9A-Za-z.-]+$ ]] || { echo "render-cask: bad tag $tag" >&2; exit 1; }
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || { echo "render-cask: bad version $version" >&2; exit 1; }

if [[ -n $current && -f $current ]]; then
	have=$(sed -n 's/^  version "\(.*\)"$/\1/p' "$current")
	if [[ -n $have && $(printf '%s\n%s\n' "$have" "$version" | sort -V | tail -n1) != "$version" ]]; then
		echo "render-cask: the tap has nori $have, newer than $version" >&2
		exit 1
	fi
fi

sha256() {
	if command -v sha256sum >/dev/null; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}

args=(-e "s/@TAG@/$tag/g" -e "s/@VERSION@/$version/g")
for target in darwin_arm64 darwin_amd64 linux_arm64 linux_amd64; do
	archive="$dir/nori_${version}_${target}.tar.gz"
	[[ -f $archive ]] || { echo "render-cask: missing $archive" >&2; exit 1; }
	upper=$(tr '[:lower:]' '[:upper:]' <<<"$target")
	args+=(-e "s/@SHA256_${upper}@/$(sha256 "$archive")/g")
done
sed "${args[@]}" "$(dirname "$0")/nori.rb.tmpl"
