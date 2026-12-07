#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Fails unless every commit in base..head carries a Signed-off-by trailer that
# matches its author, as the Developer Certificate of Origin requires. Merge
# commits and bot authors are exempt. See CONTRIBUTING.md.
set -euo pipefail

base=$1
head=$2

commits=$(git rev-list --no-merges "$base..$head")

status=0
for sha in $commits; do
	author=$(git log -1 --format='%an <%ae>' "$sha")
	if [[ $author == *"[bot] <"* ]]; then
		continue
	fi
	if ! git log -1 --format='%(trailers:key=Signed-off-by,valueonly)' "$sha" | grep -qxF "$author"; then
		echo "$(git log -1 --format='%h %s' "$sha"): no \"Signed-off-by: $author\"" >&2
		status=1
	fi
done

if [[ $status -ne 0 ]]; then
	echo "sign off each commit with git commit -s; see CONTRIBUTING.md" >&2
fi
exit "$status"
