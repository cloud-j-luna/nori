#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Succeeds only when the latest ci-ok check on a commit was reported by GitHub
# Actions from a successful push run of .github/workflows/ci.yml on main in
# this repository. A check named ci-ok from any other workflow, event, branch,
# or fork does not count.
set -euo pipefail

repo=${1:?usage: require-ci-ok.sh owner/repo sha}
sha=${2:?usage: require-ci-ok.sh owner/repo sha}
github_actions_app_id=15368

suites=$(gh api "repos/$repo/commits/$sha/check-runs?check_name=ci-ok&app_id=$github_actions_app_id" |
	jq -r --argjson app "$github_actions_app_id" \
		'.check_runs[] | select(.app.id == $app and .conclusion == "success") | .check_suite.id')

for suite in $suites; do
	run=$(gh api "repos/$repo/actions/runs?check_suite_id=$suite" |
		jq -r --arg repo "$repo" --arg sha "$sha" '.workflow_runs[] | select(
			.path == ".github/workflows/ci.yml" and .event == "push" and .head_branch == "main" and
			.conclusion == "success" and .head_sha == $sha and
			.repository.full_name == $repo and .head_repository.full_name == $repo) | .html_url')
	if [[ -n $run ]]; then
		echo "ci-ok on $sha comes from $run"
		exit 0
	fi
done
echo "::error::no successful ci-ok from a push run of .github/workflows/ci.yml on main for $sha" >&2
exit 1
