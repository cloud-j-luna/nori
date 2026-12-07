#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Applies the repository's rulesets: main requires ci-ok from GitHub Actions,
# release tags can be neither moved nor deleted, only admins create them,
# actions must be pinned to full commit SHAs, and private vulnerability
# reporting is on. GitHub allows rulesets on a private repository only on a
# paid plan, so on the free plan run this once the repository is public.
# Re-running replaces rulesets with the same name.
# See docs/releasing.md.
set -euo pipefail

repo=${1:-cloud-j-luna/nori}

# ci-ok counts only when GitHub Actions reports it, not another app or a
# commit status anyone with write access can post.
github_actions_app_id=15368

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
      "required_status_checks": [{"context": "ci-ok", "integration_id": '"$github_actions_app_id"'}]}}
  ]}'

apply protect-release-tags '{
  "name": "protect-release-tags", "target": "tag", "enforcement": "active",
  "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
  "rules": [{"type": "deletion"}, {"type": "update"}, {"type": "non_fast_forward"}]}'

# Only repository admins may create a release tag. The bypass sits on its own
# ruleset, since a bypass applies to every rule in a ruleset and admins must
# not move or delete a published tag either. 5 is the built-in admin role.
apply restrict-release-tag-creation '{
  "name": "restrict-release-tag-creation", "target": "tag", "enforcement": "active",
  "bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}],
  "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
  "rules": [{"type": "creation"}]}'

gh api -X PUT "repos/$repo/actions/permissions" -F enabled=true -f allowed_actions=all -F sha_pinning_required=true >/dev/null
echo "actions on $repo must be pinned to full commit SHAs"

gh api -X PUT "repos/$repo/private-vulnerability-reporting" >/dev/null
echo "private vulnerability reporting enabled on $repo"
