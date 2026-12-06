#!/usr/bin/env bash
# Applies the branch and tag rulesets milestone 5 requires. GitHub only
# allows rulesets on a private repository with a paid plan, so run this when
# the repository goes public. Re-running replaces rulesets with the same name.
set -euo pipefail

repo=${1:-cloud-j-luna/nori}

apply() {
	local name=$1 body=$2 id
	id=$(gh api "repos/$repo/rulesets" --jq ".[] | select(.name == \"$name\") | .id")
	if [[ -n $id ]]; then
		gh api -X PUT "repos/$repo/rulesets/$id" --input - <<<"$body" >/dev/null
	else
		gh api -X POST "repos/$repo/rulesets" --input - <<<"$body" >/dev/null
	fi
	echo "ruleset $name applied to $repo"
}

apply protect-main '{
  "name": "protect-main", "target": "branch", "enforcement": "active",
  "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
  "rules": [
    {"type": "deletion"},
    {"type": "non_fast_forward"},
    {"type": "required_status_checks", "parameters": {
      "strict_required_status_checks_policy": false,
      "required_status_checks": [{"context": "ci-ok"}]}}
  ]}'

apply protect-release-tags '{
  "name": "protect-release-tags", "target": "tag", "enforcement": "active",
  "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
  "rules": [{"type": "deletion"}, {"type": "update"}, {"type": "non_fast_forward"}]}'
