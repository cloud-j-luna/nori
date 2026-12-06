#!/usr/bin/env bash
# Drives suspend and resume through the TUI against the shared kind cluster.
# Its only writes are a resume of a suspended actor while no worker has room
# for it, and a suspend and resume round trip on one actor, both named in
# e2e-env.sh. On any exit, every actor it touched is driven back to its
# starting state.
set -euo pipefail

# shellcheck source=hack/e2e-lib.sh
source "$(dirname "$0")/e2e-lib.sh"
out=$artifacts/e2e-mutating

declare -A started=()

actor() { actors_json | jq -c --arg n "$1" '.actors[] | select(.metadata.name == $n)'; }
state_of() { actor "$1" | jq -r '.status.state'; }
space_of() { actor "$1" | jq -r '.metadata.atespace'; }

# cluster_states is the part of the cluster this script may change. Versions
# and snapshots are left out, since a suspend always writes a new snapshot.
cluster_states() {
	actors_json | jq -r '.actors[] | "\(.metadata.atespace)/\(.metadata.name) \(.status.state)"' | LC_ALL=C sort
}

touch_actor() {
	[[ $1 != "$E2E_UNTOUCHABLE" ]] || fail "refusing to touch $E2E_UNTOUCHABLE"
	[[ -v started[$1] ]] || started[$1]=$(state_of "$1")
}

stable() { [[ $1 == ACTOR_STATE_RUNNING || $1 == ACTOR_STATE_SUSPENDED || $1 == ACTOR_STATE_CRASHED ]]; }

wait_stable() {
	local deadline=$((SECONDS + 120)) state
	while ((SECONDS < deadline)); do
		state=$(state_of "$1")
		stable "$state" && break
		sleep 2
	done
	echo "$state"
}

restore() {
	local status=$? name now verb
	cleanup
	for name in "${!started[@]}"; do
		now=$(wait_stable "$name")
		[[ $now == "${started[$name]}" ]] && continue
		case ${started[$name]} in
		ACTOR_STATE_RUNNING) verb=resume ;;
		ACTOR_STATE_SUSPENDED) verb=suspend ;;
		*)
			echo "e2e-mutating: cannot restore $name to ${started[$name]}" >&2
			status=1
			continue
			;;
		esac
		echo "e2e-mutating: restoring $name: $verb from $now"
		"$ate" --kubeconfig "$kubeconfig" --context "$context" "$verb" actor "$name" -a "$(space_of "$name")" -o json >/dev/null || true
		now=$(state_of "$name")
		if [[ $now != "${started[$name]}" ]]; then
			echo "e2e-mutating: $name is $now, started ${started[$name]}" >&2
			status=1
		fi
	done
	if [[ -s $out/cluster-before.txt ]]; then
		cluster_states >"$out/cluster-after.txt"
		echo "e2e-mutating: cluster before and after:"
		paste -d'|' "$out/cluster-before.txt" "$out/cluster-after.txt" | sed 's/|/  ->  /; s/^/  /'
		if ! cmp -s "$out/cluster-before.txt" "$out/cluster-after.txt"; then
			echo "e2e-mutating: FAIL: the cluster did not end as it began" >&2
			status=1
		fi
	fi
	exit "$status"
}

# select_only filters the table down to one actor, so the cursor is on it.
select_only() {
	send /
	expect " /"
	send -l "$1"
	send Enter
	expect "Actors(all)[1/"
	expect "│ $1 "
}

clear_filter() {
	send Escape
	expect "q quit"
}

# no_room_candidate prints the first suspended actor of the no-room template
# when no ACTIVE worker has room for that template's limits, or nothing.
no_room_candidate() {
	local need
	need=$(kate get actor-template -A -o json | jq -c --arg t "$E2E_NO_ROOM_TEMPLATE" '.actorTemplates[]
		| select(.metadata.name == $t) | .resources.limits
		| {cpu: (.cpuMillicores // "0" | tonumber), mem: (.memoryBytes // "0" | tonumber)}')
	[[ -n $need ]] || return 0
	if kate get workers -o json | jq -e --argjson need "$need" '
		def n: (. // "0") | tonumber;
		any(.workers[] | select(.status.state == "WORKER_STATE_ACTIVE");
			(.status.capacity.cpuMillicores | n) - (.status.allocated.cpuMillicores | n) >= $need.cpu
			and (.status.capacity.memoryBytes | n) - (.status.allocated.memoryBytes | n) >= $need.mem)' >/dev/null; then
		return 0
	fi
	actors_json | jq -r --arg t "$E2E_NO_ROOM_TEMPLATE" --arg u "$E2E_UNTOUCHABLE" '[.actors[] | select(.actorTemplate.name == $t
		and .status.state == "ACTOR_STATE_SUSPENDED" and .metadata.name != $u) | .metadata.name] | sort | .[0] // ""'
}

resume_without_room() {
	local name=$1 space
	space=$(space_of "$name")
	touch_actor "$name"
	select_only "$name"
	send C-r
	expect "Resume actor $space/$name?"
	expect "✗ Will not fit: no worker has"
	save resume-will-not-fit
	send Enter
	expect "resume $space/$name failed: no worker has room" 150
	local line
	line=$(capture | grep -F "│ $name " || true)
	[[ $line == *"no worker has room"* ]] || fail "MESSAGE for $name lacks the server's error: $line"
	save resume-no-room
	[[ $(state_of "$name") == ACTOR_STATE_SUSPENDED ]] || fail "$name is $(state_of "$name") after a resume with no room"
	echo "e2e-mutating: resume of $name with no room failed and left it Suspended"
	clear_filter
}

# act confirms one action on name in the TUI, waits for its result, and checks
# the end state against kubectl ate.
act() {
	local name=$1 key=$2 title=$3 done=$4 want=$5 space
	space=$(space_of "$name")
	select_only "$name"
	send "$key"
	expect "$title actor $space/$name?"
	save "$done-$name-modal"
	send y
	expect "$done $space/$name" 150
	expect-actor "$name"
	[[ $(state_of "$name") == "$want" ]] || fail "$name is $(state_of "$name") after $done, want $want"
	save "$done-$name"
	clear_filter
}

round_trip() {
	local name=$E2E_ROUND_TRIP_ACTOR
	touch_actor "$name"
	case ${started[$name]} in
	ACTOR_STATE_RUNNING)
		act "$name" C-s Suspend suspended ACTOR_STATE_SUSPENDED
		act "$name" C-r Resume resumed ACTOR_STATE_RUNNING
		;;
	ACTOR_STATE_SUSPENDED)
		if [[ -n $(no_room_candidate) ]]; then
			skip "round trip: $name is Suspended and no worker has room"
			return
		fi
		act "$name" C-r Resume resumed ACTOR_STATE_RUNNING
		act "$name" C-s Suspend suspended ACTOR_STATE_SUSPENDED
		;;
	*) skip "round trip: $name is ${started[$name]}" ;;
	esac
}

main() {
	mkdir -p "$out"
	rm -f "$out"/*
	build
	preflight
	cluster_states >"$out/cluster-before.txt"
	trap restore EXIT

	start 120 40
	local total candidate
	total=$(actors_json | jq '.actors | length')
	expect "Actors(all)[$total]"
	expect "largest free"

	candidate=$(no_room_candidate)
	if [[ -n $candidate ]]; then
		resume_without_room "$candidate"
	else
		skip "no-room resume: a worker has room or no $E2E_NO_ROOM_TEMPLATE actor is Suspended"
	fi
	round_trip

	send q
	expect-exit
	echo "e2e-mutating: PASS (captures in ${out#"$root"/})"
}

main "$@"
