# Copyright The nori Authors
# SPDX-License-Identifier: Apache-2.0

# Shared by the e2e scripts: the binary under test driven in a private tmux
# server, and kubectl ate as the independent client to check it against.
# shellcheck shell=bash

root=$(cd "$(dirname "$0")/.." && pwd)
# shellcheck source=hack/e2e-env.sh
source "$root/hack/e2e-env.sh"
kubeconfig=$E2E_KUBECONFIG
context=$E2E_CONTEXT
read -ra e2e_actors <<<"$E2E_ACTORS"
artifacts=$root/artifacts
bin=$artifacts/nori
ate=$artifacts/kubectl-ate
socket=nori-e2e-$$-$RANDOM
step=0

fail() {
	echo "e2e: FAIL: $*" >&2
	exit 1
}

# skip reports a scenario this cluster cannot exercise. Strict mode fails it,
# so a fixture that drifts cannot pass by skipping.
skip() {
	[[ $E2E_STRICT != 1 ]] || fail "strict mode: would skip: $*"
	echo "e2e: skip: $*"
}

kate() { "$ate" --kubeconfig "$kubeconfig" --context "$context" "$@" 2>/dev/null; }

build() {
	(cd "$root" && go build -o "$bin" .)
	if [[ ! -x $ate ]]; then
		local src
		src=$(cd "$root" && go list -m -f '{{.Dir}}' go.ate.dev/substrate)
		(cd "$src" && go build -o "$ate" ./cmd/kubectl-ate)
	fi
}

preflight() {
	local server host
	server=$(kubectl --kubeconfig "$kubeconfig" --context "$context" config view --minify -o jsonpath='{.clusters[0].cluster.server}')
	host=${server#*://}
	host=${host%%:*}
	[[ $host == 127.0.0.1 || $host == localhost ]] || fail "context $context serves $server, not a local kind endpoint"
	local names
	names=$(kate get actors -A -o json | jq -r '.actors[].metadata.name')
	for a in "${e2e_actors[@]}" "$E2E_UNTOUCHABLE" "$E2E_FILTER_MATCH" "$E2E_ROUND_TRIP_ACTOR"; do
		grep -qx -- "$a" <<<"$names" || fail "actor $a is missing from $context"
	done
}

# A private tmux server keeps the user's sessions and config out of the run.
t() { tmux -L "$socket" "$@"; }

cleanup() { t kill-server 2>/dev/null || true; }

# start runs the binary in a fresh pane of the given size. Extra arguments are
# passed to the binary after the kubeconfig and context.
start() {
	local width=$1 height=$2
	shift 2
	t -f /dev/null new-session -d -s e2e -x "$width" -y "$height"
	t set-option -g remain-on-exit on
	# Detached tmux has no client to report RGB, so declare a truecolor
	# terminal the way a modern emulator would.
	t set-option -g default-terminal xterm-256color
	# tab3 stops the renderer moving the cursor with hard tabs, which tmux
	# keeps in captures and which would misalign the saved text.
	t respawn-pane -k -t e2e -e COLORTERM=truecolor \
		"stty tab3 && exec $(printf '%q ' "$bin" --kubeconfig "$kubeconfig" --context "$context" "$@")"
}

capture() { t capture-pane -p -t e2e; }

save() {
	step=$((step + 1))
	local f
	f=$(printf '%s/%02d-%s' "${out:?}" "$step" "$1")
	t capture-pane -p -e -t e2e >"$f.ansi"
	capture >"$f.txt"
}

send() { t send-keys -t e2e "$@"; }

# poll waits until text is on screen, and saves no capture.
poll() {
	local text=$1 deadline=$((SECONDS + ${2:-20}))
	while ((SECONDS < deadline)); do
		capture | grep -qF -- "$text" && return 0
		sleep 0.1
	done
	return 1
}

expect() {
	poll "$@" && return 0
	save timeout
	fail "timed out waiting for: $1"
}

settle() {
	local prev cur
	prev=$(capture)
	for _ in $(seq 50); do
		sleep 0.2
		cur=$(capture)
		[[ $cur == "$prev" ]] && return 0
		prev=$cur
	done
	fail "screen never settled"
}

expect-absent() {
	settle
	if capture | grep -qF -- "$1"; then
		save unexpected
		fail "unexpectedly on screen: $1"
	fi
}

expect-exit() {
	local deadline=$((SECONDS + 10))
	while ((SECONDS < deadline)); do
		if [[ $(t display-message -p -t e2e '#{pane_dead}') == 1 ]]; then
			local status
			status=$(t display-message -p -t e2e '#{pane_dead_status}')
			[[ $status == 0 ]] || fail "exited with status $status"
			return 0
		fi
		sleep 0.1
	done
	fail "still running after quit"
}

actors_json() { kate get actors -A -o json; }

title_state() {
	sed -E 's/^[A-Z]+_STATE_//' | tr '[:upper:]' '[:lower:]' |
		awk -F_ '{ for (i = 1; i <= NF; i++) $i = toupper(substr($i, 1, 1)) substr($i, 2) } 1' OFS=' '
}

# expect-actor polls until the actor's row shows the state and worker pod
# kubectl ate reports at the same moment, so a transition mid-check retries.
expect-actor() {
	local name=$1 deadline=$((SECONDS + 30)) json state pod line
	while ((SECONDS < deadline)); do
		json=$(actors_json | jq -c --arg n "$name" '.actors[] | select(.metadata.name == $n)')
		state=$(jq -r '.status.state' <<<"$json" | title_state)
		pod=$(jq -r '.status.workerAssignment.workerPod // ""' <<<"$json")
		pod=${pod#*/}
		line=$(capture | grep -F "│ $name " || true)
		if [[ $line == *" $state "* && $line == *"$pod"* ]]; then
			echo "e2e: $name $state ${pod:-(no worker)}"
			return 0
		fi
		sleep 0.5
	done
	save "actor-$name"
	fail "row for $name never showed state ${state:-?} and pod ${pod:-none}: $line"
}

