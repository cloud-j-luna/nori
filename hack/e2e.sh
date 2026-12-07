#!/usr/bin/env bash
# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Drives the real binary in tmux against a local kind cluster and checks what
# an operator sees against kubectl ate. Read-only: it never changes the
# cluster, and the cluster is shared, so it asserts agreement rather than a
# fixed baseline.
set -euo pipefail

# shellcheck source=hack/e2e-lib.sh
source "$(dirname "$0")/e2e-lib.sh"
out=$artifacts/e2e

# expect-quiet is expect for a screen that may show a secret: on timeout it
# saves no capture.
expect-quiet() { poll "$@" || fail "timed out waiting for: $1"; }

# expect-secret-absent checks one settled capture, plain and with colors, for
# the value of the variable named $1, then saves that same capture as step $2.
# On failure it saves nothing and names no value. The value reaches grep
# through a pipe, never its arguments.
expect-secret-absent() {
	local plain colored f
	settle
	plain=$(capture)
	colored=$(t capture-pane -p -e -t e2e)
	if grep -qFf <(printf '%s\n' "${!1}") <<<"$plain"$'\n'"$colored"; then
		fail "the value of $1 is on screen"
	fi
	step=$((step + 1))
	f=$(printf '%s/%02d-%s' "$out" "$step" "$2")
	printf '%s\n' "$colored" >"$f.ansi"
	printf '%s\n' "$plain" >"$f.txt"
}

largest_free() {
	kate get workers -o json | jq -r '
		def n: (. // "0") | tonumber;
		[.workers[] | select(.status.state == "WORKER_STATE_ACTIVE")
			| {cpu: ([(.status.capacity.cpuMillicores | n) - (.status.allocated.cpuMillicores | n), 0] | max),
			   mem: ([(.status.capacity.memoryBytes | n) - (.status.allocated.memoryBytes | n), 0] | max)}]
		| (max_by([.cpu, .mem]) // {cpu: 0, mem: 0}) | "\(.cpu) \(.mem)"' |
		awk '{
			if ($2 >= 1073741824) m = sprintf("%.1fGi", $2 / 1073741824)
			else m = sprintf("%dMi", int($2 / 1048576))
			printf "largest free %dm %s\n", $1, m
		}'
}

expect-largest-free() {
	local deadline=$((SECONDS + 30)) want
	while ((SECONDS < deadline)); do
		want=$(largest_free)
		if capture | grep -qF -- "$want"; then
			echo "e2e: $want"
			return 0
		fi
		sleep 0.5
	done
	save largest-free
	fail "header never showed: $want"
}

# drill-worker drills into a worker that hosts an actor and checks the actors
# shown against kubectl ate. When no actor runs, it drills into the first
# worker and checks the empty state instead.
drill-worker() {
	local pods=$1 json pod name other index count i
	json=$(actors_json)
	pod=$(jq -r '[.actors[] | .status.workerAssignment.workerPod // "" | sub("^.*/"; "") | select(. != "")] | sort | .[0] // ""' <<<"$json")
	[[ -n $pod ]] || pod=$(LC_ALL=C sort <<<"$pods" | head -1)
	count=$(jq --arg p "$pod" '[.actors[] | select((.status.workerAssignment.workerPod // "" | sub("^.*/"; "")) == $p)] | length' <<<"$json")
	name=$(jq -r --arg p "$pod" '[.actors[] | select((.status.workerAssignment.workerPod // "" | sub("^.*/"; "")) == $p)]
		| sort_by(.metadata.name) | .[0].metadata.name // ""' <<<"$json")
	other=$(jq -r --arg p "$pod" '[.actors[] | select((.status.workerAssignment.workerPod // "" | sub("^.*/"; "")) != $p)]
		| sort_by(.metadata.name) | .[0].metadata.name // ""' <<<"$json")
	index=$(LC_ALL=C sort <<<"$pods" | grep -nx -- "$pod" | cut -d: -f1)
	for ((i = 1; i < index; i++)); do
		send j
	done
	send Enter
	expect "Actors(all)[$count/"
	expect "worker $pod"
	expect "workers › actors"
	if [[ -n $name ]]; then
		expect "│ $name "
		[[ -z $other ]] || expect-absent "│ $other "
		expect-absent "WORKER"
		echo "e2e: drill $pod shows $name, hides ${other:-no other actor} and the WORKER column"
	else
		skip "drill into a worker that hosts an actor: no actor has a worker"
		expect "No actors"
		echo "e2e: drill $pod shows no actors, as kubectl ate reports none on it"
	fi
	save drill-worker
	send Escape
	expect "Workers[$(wc -l <<<"$pods" | tr -d ' ')]"
}

# revert-dialog opens the revert dialog of a running actor, checks the
# snapshot it names against kubectl ate, and cancels it. Nothing is sent.
revert-dialog() {
	local total=$1 json name space version gen
	json=$(actors_json)
	name=$(jq -r '[.actors[] | select(.status.state == "ACTOR_STATE_RUNNING")] | sort_by(.metadata.name) | .[0].metadata.name // ""' <<<"$json")
	if [[ -z $name ]]; then
		skip "revert dialog: no actor is Running"
		return
	fi
	space=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .metadata.atespace' <<<"$json")
	version=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .metadata.version' <<<"$json")
	gen=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n)
		| [.status.snapshots[]? | select(.durableSnapshot.state == "SNAPSHOT_STORAGE_STATE_COMPLETED") | .generation] | max // ""' <<<"$json")
	send /
	expect " /"
	send -l "$name"
	send Enter
	expect "Actors(all)[1/$total] /$name"
	send C-v
	expect "Revert actor $space/$name?"
	expect "discards    the running sandbox on "
	if [[ -n $gen ]]; then
		expect "returns to  snapshot $gen, "
		expect "✗ Work since snapshot $gen is lost"
	else
		expect "returns to  no uploaded snapshot"
	fi
	save revert-dialog
	send n
	expect-absent "Revert actor"
	[[ $(actors_json | jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .metadata.version') == "$version" ]] ||
		fail "$name changed after a cancelled revert"
	echo "e2e: the revert dialog of $name returns it to snapshot ${gen:-none}, and cancel sent nothing"
	send Escape
	expect "Actors(all)[$total]"
}

# actor-logs opens the logs view of a running actor, pauses it with wrapping
# off, and checks its last line against kubectl ate logs: the same time and
# message, or the start of the message where the screen cuts it.
actor-logs() {
	local total=$1 json name space ns pod last want
	json=$(actors_json)
	name=$(jq -r '[.actors[] | select(.status.state == "ACTOR_STATE_RUNNING")] | sort_by(.metadata.name) | .[0].metadata.name // ""' <<<"$json")
	if [[ -z $name ]]; then
		skip "actor logs: no actor is Running"
		return
	fi
	space=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .metadata.atespace' <<<"$json")
	ns=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .status.workerAssignment.workerNamespace' <<<"$json")
	pod=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .status.workerAssignment.workerPod | sub("^.*/"; "")' <<<"$json")
	send /
	expect " /"
	send -l "$name"
	send Enter
	expect "Actors(all)[1/$total] /$name"
	send l
	expect "Logs actor $space/$name on $pod"
	expect "actors › logs"
	local deadline=$((SECONDS + 30))
	until capture | grep -qE '^│ [0-9]{2}:[0-9]{2}:[0-9]{2} '; do
		((SECONDS < deadline)) || {
			save logs-empty
			fail "the logs of $name showed no line in 30s"
		}
		sleep 0.2
	done
	send w
	expect "w wrap"
	send g
	expect "│ ── running on pod $ns/$pod ──"
	expect "f follow"
	save actor-logs-top
	send G
	expect "f pause"
	send f
	expect "f follow"
	settle
	save actor-logs
	# The last line on screen, as time and the text after the container
	# column, with the box edge and padding removed.
	last=$(capture | grep -E '^│ [0-9]{2}:[0-9]{2}:[0-9]{2} ' | tail -1 |
		sed -E 's/^│ ([0-9:]{8}) [^ ]+ +(.*)│$/\1 \2/; s/ +$//')
	want=$(kate logs actor "$name" -a "$space" |
		jq -r '[(.time // "")[11:19], ((.level // empty) | ascii_upcase), (.message // .msg // empty)] | join(" ")')
	awk -v p="$last" 'index($0, p) == 1 { found = 1 } END { exit !found }' <<<"$want" ||
		fail "the last line of the logs of $name, \"$last\", is not a line kubectl ate logs prints"
	echo "e2e: the logs of $name match kubectl ate logs: $last"
	send Escape
	expect "Actors(all)[1/$total] /$name"
	send Escape
	expect "Actors(all)[$total]"
}

# describe-template opens the secret template's YAML in a tall pane and checks
# that env values are redacted against the live value kubectl ate reads.
describe-template() {
	local json space password
	json=$(kate get actor-template -A -o json | jq -c --arg t "$E2E_SECRET_TEMPLATE" '.actorTemplates[]
		| select(.metadata.name == $t)') || fail "kubectl ate could not list actor templates"
	space=$(jq -r '.metadata.atespace' <<<"$json")
	password=$(jq -r --arg e "$E2E_SECRET_ENV" '.containers[].env[]? | select(.name == $e) | .value' <<<"$json")
	[[ -n $password ]] || fail "could not read $E2E_SECRET_ENV from $E2E_SECRET_TEMPLATE"
	t resize-window -t e2e -x 120 -y 80
	send :
	send -l tpl
	send Enter
	expect "ActorTemplates(all)["
	send /
	send -l "$E2E_SECRET_TEMPLATE"
	send Enter
	expect "ActorTemplates(all)[1/"
	send d
	expect-quiet "Describe template $space/$E2E_SECRET_TEMPLATE"
	expect-quiet "name: $E2E_SECRET_ENV"
	expect-quiet "value: '[redacted]'"
	expect-secret-absent password describe-template
	echo "e2e: describe $E2E_SECRET_TEMPLATE redacts $E2E_SECRET_ENV"
	send Escape
	expect-quiet "esc clear filter"
	send Escape
	expect "q quit"
	send :
	send -l ac
	send Enter
	t resize-window -t e2e -x 120 -y 40
}

# narrow resizes to 80x24 and then 60x20 and checks that the header drops to
# one line and low priority columns hide. Which columns hide depends on
# whether some actor has a worker pod, the widest cell, so the expectation
# follows what kubectl ate reports.
narrow() {
	local total=$1 json name pod
	json=$(actors_json)
	name=$(jq -r --arg u "$E2E_UNTOUCHABLE" '[.actors[] | select((.status.workerAssignment.workerPod // "") != "")]
		| sort_by(.metadata.name != $u, .metadata.name) | .[0].metadata.name // ""' <<<"$json")
	t resize-window -t e2e -x 80 -y 24
	expect "Actors(all)[$total]"
	expect-actor "${name:-$E2E_UNTOUCHABLE}"
	expect "kube ● live pq  all atespaces"
	expect-absent "refresh 2s"
	if [[ -n $name ]]; then
		expect-absent "ATESPACE"
		expect-absent "SNAPSHOT"
		echo "e2e: 80x24 keeps one header line with the scope and hides ATESPACE and SNAPSHOT"
	else
		skip "hide columns for a worker pod at 80x24 and truncate it at 60x20: no actor has a worker pod"
		expect "ATESPACE"
		expect "SNAPSHOT"
		echo "e2e: 80x24 keeps one header line with the scope and every column, as no actor has a worker pod"
	fi
	save actors-80x24

	t resize-window -t e2e -x 60 -y 20
	expect "Actors(all)[$total]"
	if [[ -n $name ]]; then
		pod=$(jq -r --arg n "$name" '.actors[] | select(.metadata.name == $n) | .status.workerAssignment.workerPod | sub("^.*/"; "")' <<<"$json")
		expect "WORKER"
		expect "${pod: -9} │"
		capture | grep -F "│ $name " | grep -qF "…" || fail "the $name pod is not truncated at 60x20"
		expect-absent "ATESPACE"
		echo "e2e: 60x20 truncates the worker pod of $name to its suffix and hides ATESPACE"
	else
		expect-absent "WORKER"
		expect-absent "SNAPSHOT"
		echo "e2e: 60x20 hides WORKER and SNAPSHOT, as no actor has a worker pod"
	fi
	expect-absent "as ate-client"
	expect-absent "refresh 2s"
	save actors-60x20
	t resize-window -t e2e -x 120 -y 40
}

forward_pid=
forward_port=

# forward starts kubectl port-forward to ateapi on port, or on a free port
# when port is empty, and sets forward_port once it listens.
forward() {
	local log=$out/port-forward.log
	kubectl --kubeconfig "$kubeconfig" --context "$context" -n ate-system \
		port-forward --address 127.0.0.1 svc/api "${1-}:443" >"$log" 2>&1 &
	forward_pid=$!
	local deadline=$((SECONDS + 20))
	while ((SECONDS < deadline)); do
		forward_port=$(sed -nE 's/^Forwarding from 127\.0\.0\.1:([0-9]+) .*/\1/p' "$log" | head -1)
		[[ -n $forward_port ]] && return 0
		kill -0 "$forward_pid" 2>/dev/null || fail "port-forward exited: $(cat "$log")"
		sleep 0.1
	done
	fail "port-forward never listened"
}

stop_forward() {
	[[ -n $forward_pid ]] || return 0
	kill "$forward_pid" 2>/dev/null || true
	wait "$forward_pid" 2>/dev/null || true
	forward_pid=
}

# degraded runs the TUI against a port-forward this script owns, kills the
# forward, and checks that ateapi shows unreachable and the table stale, then
# live again once the forward is back on the same port.
degraded() {
	forward
	local port=$forward_port
	start 120 40 --endpoint "127.0.0.1:$port"
	expect "ateapi ● live pq as ate-client (shared SA)"
	expect-actor "$E2E_UNTOUCHABLE"
	save endpoint-live

	stop_forward
	expect "ateapi ● unreachable" 30
	expect "Actors(all)[$(actors_json | jq '.actors | length')] stale " 30
	echo "e2e: ateapi unreachable and the table stale after the forward died"
	save endpoint-unreachable

	forward "$port"
	expect "ateapi ● live" 90
	expect-absent "stale"
	expect-actor "$E2E_UNTOUCHABLE"
	echo "e2e: ateapi live again on 127.0.0.1:$port"
	save endpoint-recovered
	send q
	expect-exit
}

main() {
	mkdir -p "$out"
	rm -f "$out"/*
	build
	preflight
	trap 'stop_forward; cleanup' EXIT

	start 120 40
	local total
	total=$(actors_json | jq '.actors | length')
	expect "Actors(all)[$total]"
	for a in "${e2e_actors[@]}"; do
		expect-actor "$a"
	done
	expect " $context "
	expect "ateapi ● live pq as ate-client (shared SA)"
	expect "kube ● live pq as $context"
	echo "e2e: both backends negotiated a post-quantum key exchange"
	expect-largest-free
	expect " actors "
	expect "q quit"
	save actors-120x40

	send j
	settle
	save actors-selected

	send /
	expect " /"
	send -l "$E2E_FILTER"
	expect "Actors(all)[1/$total] /$E2E_FILTER"
	expect "│ $E2E_FILTER_MATCH "
	for a in "${e2e_actors[@]}"; do
		[[ $a == "$E2E_FILTER_MATCH" ]] || expect-absent "│ $a "
	done
	save filter-typing
	send Enter
	expect "esc clear filter"
	save filter-applied
	send Escape
	expect "Actors(all)[$total]"
	expect "q quit"

	send '?'
	expect "Movement"
	expect "ctrl+v         revert"
	expect "esc close"
	save help
	send Escape
	expect "Actors(all)[$total]"

	revert-dialog "$total"
	actor-logs "$total"

	local pods workers
	pods=$(kate get workers -o json | jq -r '.workers[].workerPod | sub("^.*/"; "")')
	workers=$(wc -l <<<"$pods" | tr -d ' ')
	send :
	expect " :"
	send -l workers
	expect " :workers"
	save prompt
	send Enter
	expect "Workers[$workers]"
	while read -r pod; do
		expect "$pod"
	done <<<"$pods"
	expect " workers "
	save workers

	drill-worker "$pods"

	send : q
	expect " :q"
	send Escape
	expect-absent " :q"
	send Escape
	settle
	expect "Workers[$workers]"
	send :
	send -l ac
	send Enter
	expect "Actors(all)[$total]"
	send :
	send -l nope
	send Enter
	expect '✗ no view named "nope"'
	save unknown-view

	describe-template

	narrow "$total"

	send q
	expect-exit
	cleanup

	degraded
	echo "e2e: PASS (captures in ${out#"$root"/})"
}

main "$@"
