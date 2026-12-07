#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Renders the cask from a GoReleaser snapshot's archives and checks it: every
# sha256 matches the archive its url names, no placeholder is left, Homebrew
# loads it when brew is installed, and an older version than the tap's is
# refused.
set -euo pipefail

dir=${1:-dist}
here=$(dirname "$0")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
	echo "test-render-cask: FAIL: $*" >&2
	exit 1
}

archive=$(find "$dir" -maxdepth 1 -name 'nori_*_linux_amd64.tar.gz' | head -n1)
[[ -n $archive ]] || fail "no snapshot archives in $dir"
version=$(basename "$archive")
version=${version#nori_}
version=${version%_linux_amd64.tar.gz}
cask=$work/nori.rb
"$here/render-cask.sh" "v$version" "$version" "$dir" >"$cask"

! grep -q @ "$cask" || fail "a placeholder is left: $(grep @ "$cask")"
grep -q "^  version \"$version\"$" "$cask" || fail "version $version is missing"

checked=0
while read -r sum; read -r url; do
	sum=${sum#sha256 \"}
	sum=${sum%\"}
	url=${url#url \"}
	url=${url%\"}
	[[ $url == "https://github.com/cloud-j-luna/nori/releases/download/v$version/nori_#{version}_"* ]] || fail "unexpected url $url"
	file=$dir/${url##*/}
	file=${file//\#\{version\}/$version}
	if command -v sha256sum >/dev/null; then
		want=$(sha256sum "$file" | cut -d' ' -f1)
	else
		want=$(shasum -a 256 "$file" | cut -d' ' -f1)
	fi
	[[ $sum == "$want" ]] || fail "$file: cask has $sum, archive is $want"
	checked=$((checked + 1))
done < <(grep -E '^ +(sha256|url) ' "$cask" | sed 's/^ *//')
((checked == 4)) || fail "checked $checked archives, want 4"

if command -v brew >/dev/null; then
	HOMEBREW_NO_AUTO_UPDATE=1 brew ruby -e '
		c = Cask::CaskLoader::FromPathLoader.new(Pathname(ARGV[0])).load(config: nil)
		abort "token #{c.token}" unless c.token == "nori"
		abort "no xattr hook" unless c.artifacts.any? { |a| a.class.name.end_with?("PostflightSteps") }
		puts "brew loads nori #{c.version} from #{c.url}"' "$cask"
fi

printf '  version "999.0.0"\n' >"$work/newer.rb"
if "$here/render-cask.sh" "v$version" "$version" "$dir" "$work/newer.rb" >/dev/null 2>&1; then
	fail "rendered $version over the tap's 999.0.0"
fi
cp "$cask" "$work/same.rb"
"$here/render-cask.sh" "v$version" "$version" "$dir" "$work/same.rb" >/dev/null || fail "refused the version the tap already has"
if "$here/render-cask.sh" 'v1"; system "x' "$version" "$dir" >/dev/null 2>&1; then
	fail "accepted a tag that breaks out of the Ruby string"
fi

echo "test-render-cask: ok, nori $version"
