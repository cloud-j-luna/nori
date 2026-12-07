# Development

This page covers building and testing nori, the end-to-end harness, and the lint and vulnerability checks.
[Architecture](architecture.md) explains how the code fits together.

## Prerequisites

- Go 1.27 or later.
  `go.mod` sets `go 1.27.0` as the minimum and `toolchain go1.27.4`, and the go command downloads that toolchain when yours is older.
- `shellcheck`, for `make lint`.
- For the live tests and the end-to-end scripts, a local kind cluster running Substrate v1.0.1, reachable as context `kind-kind` in `~/.kube/config`, plus `tmux`, `jq`, and `kubectl`.

golangci-lint, govulncheck, and actionlint need no install.
They run through `go tool` at the versions the repository pins (see [the tool modules](#the-tool-modules)).

## Make targets

| Target | Runs |
|---|---|
| `make build` | Builds `./nori` |
| `make test` | Unit and golden tests with the race detector, three shuffled runs (`-race -count=3 -shuffle=on`) |
| `make lint` | golangci-lint without and with the `kind` tag, `go vet -tags 'kind soak'`, shellcheck, and actionlint |
| `make vuln` | govulncheck for linux, darwin, and windows, without and with the `kind,soak` tags, and on the actionlint module |
| `make check-upstream` | Diffs `internal/cluster/upstream` against the Substrate version it was copied from |
| `make test-kind` | Tests with the `kind` build tag against the live `kind-kind` cluster |
| `make soak` | The token refresh soak test, about 12 minutes |
| `make e2e` | The read-only end-to-end script in tmux |
| `make e2e-mutating` | The end-to-end script that suspends and resumes actors |

CI runs `make test`, `make lint`, `make vuln`, and `make check-upstream`, so a green local run means a green CI run for those jobs.
The live targets (`test-kind`, `soak`, `e2e`, and `e2e-mutating`) run only on a developer machine.

`make test` runs every test three times in shuffled order under the race detector, so a flaky test tends to fail locally before it reaches CI.

## Test layers

| Layer | Where | What it proves |
|---|---|---|
| Unit tests | `*_test.go` in every package | Health rules (one table row per rule), columns, describe redaction, error classification, connection state, token refresh on a fake clock, the port-forward dialer, store generations and action state, the sanitizer |
| Fake ateapi | `internal/fakeate` | The real gRPC client path, pagination, and faults, without a cluster |
| Goldens | `internal/ui/*_test.go`, `internal/ui/testdata/` | Rendered screens at fixed sizes and themes, driven by key scripts |
| Live tests | `//go:build kind` in `internal/cluster/kind_test.go` and `internal/store/kind_test.go` | The dial, the post-quantum key exchange, recovery from a dead port-forward, and every kind decoding from a real v1.0.1 cluster |
| Soak | `//go:build kind && soak` in `internal/cluster/soak_test.go` | The token is re-minted and calls keep working after the first token expires |
| End to end | `hack/e2e.sh`, `hack/e2e-mutating.sh` | The binary works the way an operator uses it |

### Fake ateapi

`internal/fakeate` serves `ateapi.ControlServer` in process over bufconn, embedding `UnimplementedControlServer`.
Tests reach it through the generated client, so pagination and error codes take the real path.
Options shape the answers:

- `WithPageSize`, `WithEmptyPage`, `WithLoopingPages`, and `WithEndlessPages` exercise paging, including an empty page that carries a token and a server that never stops handing out tokens;
- `WithFault` and `SetFault` make one method fail with a code and message, hang until the request context ends, or answer an empty response;
- `ResumeActor` answers `ResourceExhausted` with `no worker has room for the actor` when no ACTIVE worker has room.

The fake does not account allocation on resume or release it on suspend, so two resumes can both fit where the real server would refuse the second.
WorkerPools come from the generated fake clientset instead.

### Fixtures

`testdata/kind/` holds one object of each kind captured from a kind cluster, with container env values scrubbed.
`testdata/states/` holds hand-written objects for states a healthy cluster rarely shows: crashed and deleting actors, draining and unavailable workers, a template with a golden snapshot error, golden mode disabled, tags without a snapshot, an unresolved or scaled-down pool, enum values from a future version, and a template named `opencode-agent-v2` that an exact drill must not match.
`.gitattributes` marks `testdata/` and `internal/ui/testdata/` as `-text`, so line-ending settings cannot change them.

### Goldens

The `ui` tests run the model in a real Bubble Tea program, with the small harness in `internal/ui/harness_test.go`, and compare the final screen with a golden file under `internal/ui/testdata/`.
They use a fixed clock (`testNow` in `internal/ui/app_test.go`), so AGE columns and timers do not drift.
The light theme is tested by sending a `tea.BackgroundColorMsg`, since no real terminal answers the background query in a test.
Each test waits until every kind's first fetch has returned before it compares, so a slow fetch under `-race` cannot leave a kind half loaded.

### Regenerate goldens

Run the affected tests with the harness's `-update` flag:

```sh
go test ./internal/ui/ -run 'TestEveryView|TestScreenStates' -update
git diff --stat internal/ui/testdata
```

Golden files hold the raw ANSI output.
View one with `cat` in a terminal, or `less -R`.
Review every changed golden before committing, since `-update` accepts whatever the code renders.

### Live tests and soak

`make test-kind` dials `kind-kind` from `~/.kube/config` and checks invariants rather than a fixed baseline, because the cluster's actors change state between runs.
It asserts that both connections negotiate a post-quantum key exchange on that cluster.

`make soak` dials with a 10 minute token TTL, the shortest TokenRequest accepts, and calls `ListActors` for 12 minutes.
It passes when nori minted at least two tokens and a call succeeded after the first token expired.

## End-to-end harness

`hack/e2e.sh` and `hack/e2e-mutating.sh` build nori into `artifacts/nori`, run it in tmux, and check each screen against `kubectl ate`, an independent client reading the same cluster at the same moment.
They build `artifacts/kubectl-ate` from the pinned Substrate module on first run.
`hack/e2e-lib.sh` holds the shared steps and `hack/e2e-env.sh` the variables.

Both scripts refuse to start unless the context's API server is `127.0.0.1` or `localhost`, and unless every actor they name exists.

### Variables

The defaults name objects in the maintainers' own kind cluster, so they will not exist in yours.
Set each variable in the environment to an object in your cluster that fits its meaning below.

| Variable | Default | Meaning |
|---|---|---|
| `E2E_KUBECONFIG` | `~/.kube/config` | The kubeconfig file |
| `E2E_CONTEXT` | `kind-kind` | The context, which must serve a local API endpoint |
| `E2E_ACTORS` | `luna mars orion atlas` | Actors that must exist, each checked row by row |
| `E2E_UNTOUCHABLE` | `atlas` | An actor that is never suspended or resumed, used as the stable anchor |
| `E2E_FILTER`, `E2E_FILTER_MATCH` | `mar`, `mars` | A `/` filter that matches exactly one actor, and that actor |
| `E2E_SECRET_TEMPLATE`, `E2E_SECRET_ENV` | `opencode-server`, `OPENCODE_SERVER_PASSWORD` | A template with a secret env value that describe must redact |
| `E2E_ROUND_TRIP_ACTOR` | `mars` | The actor `e2e-mutating` suspends and resumes |
| `E2E_NO_ROOM_TEMPLATE` | `opencode-agent` | The template whose suspended actor `e2e-mutating` resumes when no worker has room |
| `E2E_UPLOAD_WAIT` | `420` | Seconds `e2e-mutating` waits for a suspend's snapshot to upload before it reverts the actor |
| `E2E_SCALE_POOL` | `opencode-workers` | The WorkerPool `e2e-mutating` scales up by one worker and back down |
| `E2E_STRICT` | `0` | `1` fails any scenario that would otherwise skip |

### Strict mode

Some scenarios need a cluster state the fixture may not have, such as an actor hosted on a worker for the drill and narrow-width checks, or a full worker for the no-room resume.
By default the scripts report those as `skip` and take a reduced path.
With `E2E_STRICT=1`, a skip fails the run, so a fixture that drifts cannot pass by skipping.
On a cluster where every actor is suspended and a worker has room, strict mode fails by design.

### How the scripts drive tmux

Each run starts a private tmux server on a unique socket with no user config, at a fixed size, declared as a truecolor terminal.
A trap kills it on any exit.

The steps are small shell functions:

- `send` types keys into the pane;
- `expect` polls `tmux capture-pane` until the text appears, 20 seconds by default, and saves a capture on timeout;
- `expect-absent` waits for the screen to stop changing, then checks one capture;
- `expect-actor` compares an actor's row with the state and worker pod `kubectl ate` reports, retrying while either side is mid-transition.

Waits poll the screen instead of sleeping for a fixed time.

The read-only script checks every actor row, the header with both backends live and post-quantum, `largest free` against the workers' capacity, the `/` filter, help, the `:` prompt, a drill from a worker to its actors, an unknown view name, describe redaction, the 80x24 and 60x20 layouts, and recovery from a lost connection.
For the last check it starts its own `kubectl port-forward`, runs nori with `--endpoint` at it, kills the forward, waits for `unreachable` and `stale`, restarts the forward on the same port, and waits for `live`.

Detached tmux does not answer the terminal background query, so the light theme is covered by goldens and checked by eye in a real light terminal.

### Captures

Each step saves the screen as `NN-<step>.txt` and, with colors, `NN-<step>.ansi`, under `artifacts/e2e/` or `artifacts/e2e-mutating/`.
Each run clears its directory first.
`artifacts/` is ignored by git.

### Secret handling

The describe check reads the live secret value through `kubectl ate` into a shell variable, so it can prove the value is absent from the screen.
The value reaches `grep` through a pipe, never its arguments, so it does not appear in the process list.
While the secret could be on screen, waits use `expect-quiet`, which saves no capture on timeout.
The absence check runs on one settled capture, plain and with colors, and only that checked capture is saved.
On failure the message names the variable, never the value.

### What e2e-mutating changes

`make e2e-mutating` makes five kinds of write, and nothing else:

- when no ACTIVE worker has room for `E2E_NO_ROOM_TEMPLATE`, it resumes one of that template's suspended actors, checks that the server's no-room error reaches the row's MESSAGE, and checks that the actor stays suspended;
- it suspends and resumes `E2E_ROUND_TRIP_ACTOR`, in whichever order returns it to its starting state;
- it reverts `E2E_ROUND_TRIP_ACTOR` while it is suspended at an uploaded snapshot, which loses nothing;
- it creates an actor of `E2E_NO_ROOM_TEMPLATE` named `e2e-delete-<pid>`, which starts suspended and takes no worker, and deletes it in the TUI;
- it scales `E2E_SCALE_POOL` up by one worker in the TUI, waits for the new worker to be ready and ACTIVE, and scales it back down.

Between the suspend and the resume, it waits up to `E2E_UPLOAD_WAIT` seconds for the suspend's snapshot to upload, then reverts the actor.
While that snapshot is both uploaded and on the node, a revert loses nothing: the actor stays suspended at the same snapshot, and only the node-local copy goes.
The script checks exactly that against `kubectl ate`, and skips the revert when the upload does not finish in time.

When `E2E_ROUND_TRIP_ACTOR` uses `E2E_NO_ROOM_TEMPLATE` and its suspend leaves room for exactly one more of that template's actors, the resume runs in a session with `--refresh 1h`.
The script then opens the resume dialog of another suspended actor of the template, checks that it says the actor will not fit, and cancels it.
Only the refetch that follows the first resume can tell that dialog the room is gone, so the check fails if that refetch or the booking of landed resumes breaks.

Kubernetes removes the newest pod first on a scale down, so before it the script checks that the newest worker hosts no actor, and stops with a failure if one does.
It then checks that the pod removed was that newest one.

It refuses to touch `E2E_UNTOUCHABLE`.
Before it touches an actor, it records that actor's state.
On any exit, a trap waits up to 2 minutes for each touched actor to reach a stable state, then drives it back to its starting state with `kubectl ate`.
It also deletes the throwaway actor if it is still there, and scales the pool back to its starting replicas.
It also compares every actor's state before and after the run and fails if they differ.
A suspend writes a new snapshot, so the cluster ends equivalent to how it started, not identical, and the comparison leaves versions and snapshots out.

Transitional text such as `Resuming…` is covered by goldens with a hanging fake, so the live script checks only end states.

## Lint and vulnerability checks

`.golangci.yml` enables the standard linters plus depguard, errorlint, exhaustive, gocritic, misspell, unconvert, and unparam, and the gofmt and goimports formatters.
The depguard rules hold the package boundaries described in [architecture](architecture.md#packages-and-dependency-direction).
`make lint` also runs `go vet -tags 'kind soak'`, which is the only check that compiles the soak test.

`make vuln` runs govulncheck once per release OS, because a vulnerable package can sit behind a build constraint.
CI runs it on every push and pull request, and `.github/workflows/govulncheck.yml` runs it weekly to catch advisories published while the code is unchanged.

zizmor is not part of `make lint`.
`.github/zizmor.yml` configures it for a manual `zizmor .github` run when workflows change.
It disables the `self-repository` rule, because actionlint rejects the `$/` syntax that rule asks for.

## The tool modules

golangci-lint, govulncheck, and actionlint each have their own module under `tools/`, with a `tool` directive and nothing else.
Keeping them out of nori's `go.mod` keeps their few hundred modules out of nori's build list, so they cannot move the versions nori builds with, and keeps the tools' dependencies from conflicting with each other.
Run one with `go tool -modfile=tools/<name>/go.mod <name>`, as the Makefile does.

Each tool module sets the same `go` line as nori, so the go command builds the tools with a toolchain at least as new as the one nori requires, and a golangci-lint built with an older Go cannot refuse the module.
Dependabot watches every tool module, so the tools stay current.

GoReleaser is not a tool directive.
As one it pulled hundreds of modules into nori's build list and moved nori's own dependencies.
The workflows pin it instead, and Dependabot does not see that pin, so bump the `version:` in `.github/workflows/ci.yml` and `.github/workflows/release.yml` together by hand.

## Copied upstream code

The ateapi dial needs `internal/portforward` and `internal/clustertrustbundle` from Substrate, which other modules cannot import.
`internal/cluster/upstream/` holds copies of them.
Each file keeps its Apache 2.0 header and a `// Copied from go.ate.dev/substrate@v1.0.1/<path>.` line, and the only edits a copy may carry are import paths.
`make check-upstream` downloads the version named in each provenance line and fails on any other difference.

The logs view needs a few constants from Substrate packages too small to copy whole, such as the log label keys.
`internal/logs/upstream.go` repeats them under a `// Mirrored from go.ate.dev/substrate@v1.0.1/<path>.` line, each with its upstream name in a trailing comment.
`make check-upstream` also fails when one of them no longer has the value its upstream name has in that file.

To move to a new Substrate version:

1. Run `go get go.ate.dev/substrate@<version>` and `go mod tidy`.
2. Update the version in each provenance line under `internal/cluster/upstream/`, and in each `Mirrored from` line.
3. Run `make check-upstream` and copy over every file it reports as drifted.
4. Run `make test`, `make test-kind`, and `make e2e` against a cluster on the new version.
