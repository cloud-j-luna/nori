#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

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
# throwaway is the actor this run created to delete, while it may exist.
throwaway=""
# pool_replicas is the scaled pool's replicas before the run, once scaled.
pool_replicas=""
pool_ns=""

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

kube() { kubectl --kubeconfig "$kubeconfig" --context "$context" "$@"; }

restore() {
	local status=$? name now verb
	cleanup
	if [[ -n $throwaway ]] && kate get actor "$throwaway" -a "$(throwaway_space)" -o json >/dev/null; then
		echo "e2e-mutating: deleting $throwaway, which the run created"
		kate delete actor "$throwaway" -a "$(throwaway_space)" >/dev/null || status=1
	fi
	if [[ -n $pool_replicas && $(kube -n "$pool_ns" get workerpool "$E2E_SCALE_POOL" -o jsonpath='{.spec.replicas}') != "$pool_replicas" ]]; then
		echo "e2e-mutating: scaling $pool_ns/$E2E_SCALE_POOL back to $pool_replicas"
		kube -n "$pool_ns" scale workerpool "$E2E_SCALE_POOL" --replicas "$pool_replicas" >/dev/null || status=1
	fi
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

throwaway_space() {
	kate get actor-template -A -o json | jq -r --arg t "$E2E_NO_ROOM_TEMPLATE" '.actorTemplates[] | select(.metadata.name == $t) | .metadata.atespace' | head -1
}

# delete_throwaway creates an actor of the no-room template, which starts
# suspended and takes no worker, deletes it in the TUI after typing its name,
# and checks that kubectl ate no longer finds it. It restarts the binary
# first, since an earlier step may have left it on a one hour refresh.
delete_throwaway() {
	local space name
	restart
	space=$(throwaway_space)
	[[ -n $space ]] || fail "no template $E2E_NO_ROOM_TEMPLATE"
	name=e2e-delete-$$
	throwaway=$name
	kate create actor "$name" -a "$space" --template "$E2E_NO_ROOM_TEMPLATE" -o json >/dev/null || fail "could not create $name"
	expect "│ $name " 30
	send /
	expect " /"
	send -l "$name"
	send Enter
	expect "Actors(all)[1/"
	expect "│ $name "
	send C-d
	expect "Delete actor $space/$name?"
	expect "type $name to delete it"
	send y
	expect "name: y"
	send C-u
	send -l "$name"
	expect "name: $name"
	expect-absent "type $name to delete it"
	save "delete-$name-modal"
	send Enter
	expect "deleted $space/$name" 150
	if kate get actor "$name" -a "$space" -o json >/dev/null; then
		fail "$name is still on the server after the delete"
	fi
	expect "Actors(all)[0/"
	throwaway=""
	save "deleted-$name"
	echo "e2e-mutating: deleted $name after typing its name, and kubectl ate no longer finds it"
	clear_filter
}

# pool_pods prints the names of the scaled pool's pods, newest last.
pool_pods() {
	local selector
	selector=$(kube -n "$pool_ns" get workerpool "$E2E_SCALE_POOL" -o jsonpath='{.status.selector}')
	kube -n "$pool_ns" get pods -l "$selector" --sort-by=.metadata.creationTimestamp -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}'
}

wait_pool() {
	local want=$1 deadline=$((SECONDS + 300))
	while ((SECONDS < deadline)); do
		[[ $(kube -n "$pool_ns" get workerpool "$E2E_SCALE_POOL" -o jsonpath='{.status.readyReplicas}') == "$want" &&
			$(pool_pods | grep -c .) == "$want" &&
			$(kate get workers -o json | jq --arg p "$E2E_SCALE_POOL" '[.workers[] | select(.workerPool == $p and .status.state == "WORKER_STATE_ACTIVE")] | length') == "$want" ]] && return 0
		sleep 2
	done
	fail "$pool_ns/$E2E_SCALE_POOL never settled at $want ready replicas and ACTIVE workers"
}

# scale_round_trip scales the pool up by one in the TUI and back down. A
# scale down lets Kubernetes pick the pod, newest first, so before it the
# script checks that the newest pod hosts no actor. The dialog of the scale
# down must warn whenever an actor runs on the pool.
scale_round_trip() {
	local before up running newest worker
	pool_ns=$(kube get workerpools -A -o json | jq -r --arg p "$E2E_SCALE_POOL" '.items[] | select(.metadata.name == $p) | .metadata.namespace' | head -1)
	[[ -n $pool_ns ]] || fail "no WorkerPool $E2E_SCALE_POOL"
	before=$(kube -n "$pool_ns" get workerpool "$E2E_SCALE_POOL" -o jsonpath='{.spec.replicas}')
	pool_replicas=$before
	up=$((before + 1))
	send :
	send -l wp
	send Enter
	expect "WorkerPools["
	send /
	expect " /"
	send -l "$E2E_SCALE_POOL"
	send Enter
	expect "│ $E2E_SCALE_POOL "
	send s
	expect "Scale workerpool $pool_ns/$E2E_SCALE_POOL?"
	expect "the pool already has $before replicas"
	send C-u
	send -l "$up"
	expect "replicas  $before → $up"
	expect "✓ Adds 1 worker"
	save scale-up-modal
	send Enter
	expect "scaled $pool_ns/$E2E_SCALE_POOL" 60
	wait_pool "$up"
	expect "│ $E2E_SCALE_POOL  $up/$up " 30
	save scaled-up
	echo "e2e-mutating: scaled $pool_ns/$E2E_SCALE_POOL to $up, and it has $up ready workers"

	newest=$(pool_pods | tail -1)
	worker=$(kate get workers -o json | jq -c --arg pod "$newest" '.workers[] | select((.workerPod | sub("^.*/"; "")) == $pod)')
	[[ $(jq -r '.status.allocated.actors // 0' <<<"$worker") == 0 ]] ||
		fail "the newest worker $newest hosts an actor, so a scale down could crash it; scale $pool_ns/$E2E_SCALE_POOL back to $before by hand"
	running=$(jq -n --argjson w "$(kate get workers -o json)" --argjson a "$(actors_json)" --arg p "$E2E_SCALE_POOL" '
		[$w.workers[] | select(.workerPool == $p) | .metadata.name] as $names
		| [$a.actors[] | select(.status.state == "ACTOR_STATE_RUNNING" and ((.status.workerAssignment.worker.name // "") as $n | $names | index($n)))] | length')
	send s
	expect "the pool already has $up replicas"
	send C-u
	send -l "$before"
	expect "replicas  $up → $before"
	if ((running > 0)); then
		expect "removed   1 worker, picked by Kubernetes"
		expect "✗ Actors on a removed worker crash unless suspended within 30 minutes"
	else
		expect "✓ Removes 1 worker; no actor runs on the pool"
	fi
	save scale-down-modal
	send Enter
	expect "scaled $pool_ns/$E2E_SCALE_POOL" 60
	wait_pool "$before"
	pool_pods | grep -qx -- "$newest" && fail "the scale down removed another pod than the empty $newest"
	pool_replicas=""
	expect "│ $E2E_SCALE_POOL  $before/$before " 30
	save scaled-down
	echo "e2e-mutating: scaled $pool_ns/$E2E_SCALE_POOL back to $before; Kubernetes removed the empty $newest"
	clear_filter
	send :
	send -l ac
	send Enter
	expect "Actors(all)["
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

# slots prints how many more actors of the no-room template fit on the ACTIVE
# workers, or nothing when the template sets no limits.
slots() {
	local need
	need=$(kate get actor-template -A -o json | jq -c --arg t "$E2E_NO_ROOM_TEMPLATE" '.actorTemplates[]
		| select(.metadata.name == $t) | .resources.limits
		| {cpu: (.cpuMillicores // "0" | tonumber), mem: (.memoryBytes // "0" | tonumber)}
		| select(.cpu > 0 and .mem > 0)')
	[[ -n $need ]] || return 0
	kate get workers -o json | jq --argjson need "$need" '
		def n: (. // "0") | tonumber;
		[.workers[] | select(.status.state == "WORKER_STATE_ACTIVE")
			| [((.status.capacity.cpuMillicores | n) - (.status.allocated.cpuMillicores | n)) / $need.cpu,
			   ((.status.capacity.memoryBytes | n) - (.status.allocated.memoryBytes | n)) / $need.mem]
			| min | floor | if . < 0 then 0 else . end] | add // 0'
}

# next_candidate prints a suspended actor of the no-room template other than
# $1, or nothing.
next_candidate() {
	actors_json | jq -r --arg t "$E2E_NO_ROOM_TEMPLATE" --arg u "$E2E_UNTOUCHABLE" --arg n "$1" '[.actors[]
		| select(.actorTemplate.name == $t and .status.state == "ACTOR_STATE_SUSPENDED"
			and .metadata.name != $u and .metadata.name != $n) | .metadata.name] | sort | .[0] // ""'
}

# restart quits the binary and starts it again with extra arguments.
restart() {
	send q
	expect-exit
	cleanup
	start 120 40 "$@"
	expect "largest free"
}

# resume_takes_last_room resumes name while one slot is left, then opens the
# resume dialog of another actor of the same template, and cancels it. The
# binary refreshes once an hour here, so only the refetch that follows the
# first resume can tell the dialog that the room is gone.
resume_takes_last_room() {
	local name=$1 next=$2 space
	restart --refresh 1h
	act "$name" C-r Resume resumed ACTOR_STATE_RUNNING
	space=$(space_of "$next")
	select_only "$next"
	send C-r
	expect "Resume actor $space/$next?"
	expect "✗ Will not fit: no worker has"
	save resume-after-last-room
	send n
	expect-absent "Resume actor $space/$next?"
	[[ $(state_of "$next") == ACTOR_STATE_SUSPENDED ]] || fail "$next is $(state_of "$next") after a cancelled resume"
	echo "e2e-mutating: after $name took the last room, the dialog for $next said it will not fit"
	clear_filter
}

# latest_snapshot prints the snapshot of name's last assigned generation.
latest_snapshot() {
	actor "$1" | jq -c '.status as $s | .status.snapshots[]? | select(.generation == $s.lastAssignedGeneration)'
}

# revert_uploaded reverts a suspended actor whose latest snapshot is on its
# node and already uploaded, which loses nothing: the actor stays suspended at
# that snapshot, and only the node-local copy goes.
revert_uploaded() {
	local name=$1 deadline=$((SECONDS + E2E_UPLOAD_WAIT)) snap space gen
	echo "e2e-mutating: waiting up to ${E2E_UPLOAD_WAIT}s for the snapshot of $name to upload"
	while ((SECONDS < deadline)); do
		snap=$(latest_snapshot "$name")
		[[ $(jq -r '.durableSnapshot.state' <<<"$snap") == SNAPSHOT_STORAGE_STATE_COMPLETED ]] && break
		sleep 5
	done
	if [[ $(jq -r '.durableSnapshot.state' <<<"$snap") != SNAPSHOT_STORAGE_STATE_COMPLETED || $(jq -r '.locality // ""' <<<"$snap") == "" ]]; then
		skip "revert: the latest snapshot of $name is not both uploaded and on its node"
		return
	fi
	gen=$(jq -r '.generation' <<<"$snap")
	space=$(space_of "$name")
	select_only "$name"
	send C-v
	expect "Revert actor $space/$name?"
	expect "discards    the node copy of snapshot $gen on node "
	expect "returns to  snapshot $gen, "
	expect "✓ Snapshot $gen is uploaded, so no work is lost"
	save "revert-$name-modal"
	send y
	expect "reverted $space/$name" 150
	expect-actor "$name"
	snap=$(latest_snapshot "$name")
	[[ $(state_of "$name") == ACTOR_STATE_SUSPENDED ]] || fail "$name is $(state_of "$name") after a revert"
	[[ $(jq -r '.generation' <<<"$snap") == "$gen" && $(jq -r '.locality // ""' <<<"$snap") == "" ]] ||
		fail "after the revert, the latest snapshot of $name is $snap, want generation $gen with no locality"
	save "reverted-$name"
	echo "e2e-mutating: reverted $name to its uploaded snapshot $gen and dropped the node-local copy"
	clear_filter
}

round_trip() {
	local name=$E2E_ROUND_TRIP_ACTOR next
	touch_actor "$name"
	case ${started[$name]} in
	ACTOR_STATE_RUNNING)
		act "$name" C-s Suspend suspended ACTOR_STATE_SUSPENDED
		revert_uploaded "$name"
		next=$(next_candidate "$name")
		if [[ -n $next && $(slots) == 1 && $(actor "$name" | jq -r '.actorTemplate.name') == "$E2E_NO_ROOM_TEMPLATE" ]]; then
			resume_takes_last_room "$name" "$next"
		else
			skip "last-room resume: needs exactly one slot for $E2E_NO_ROOM_TEMPLATE and another of its actors Suspended"
			act "$name" C-r Resume resumed ACTOR_STATE_RUNNING
		fi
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
	delete_throwaway
	scale_round_trip

	send q
	expect-exit
	echo "e2e-mutating: PASS (captures in ${out#"$root"/})"
}

main "$@"
