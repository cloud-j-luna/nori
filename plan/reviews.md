# Interrogation log

[Back to overview](overview.md)

## Milestone 1

Round 1 reviewers were Opus and Sonnet, each given the same prompt and rubric.

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Minted token expires after 1h with no refresh | both | Refreshing PerRPCCredentials; `Unauthenticated` is its own cause |
| Local checkout differs from the cluster's v1.0.1 | Sonnet | Pin published `go.ate.dev/substrate v1.0.1`, drop `replace`; unknown enums render raw |
| No RPC deadline; skip-while-in-flight can freeze the view | Opus | 5s deadline per fetch, timeout counts as failure |
| Capacity pain not visible; full worker shows Ok | both | Worker capacity rule and occupancy column; per-Key action errors |
| Worker UNAVAILABLE mapped to Failed | Opus | Now Progressing; DRAINING is Idle |
| UNSPECIFIED golden mode means enabled | both | ActorTemplate rules treat it as enabled |
| Health grid overlaps with no precedence | both | Ordered first-match rules per kind |
| Deletion not modelled outside Actor | Opus | Shared first rule on `delete_time` |
| Tag rule disagrees with the printer | Opus | Reuse the printer's COMPLETED-and-URI rule |
| Reimplementation is four internal packages, not one file | both | Listed, with provenance headers and what is dropped |
| Empty `--context` falls back to the ambient context | both | `--context` required |
| One state machine for two backends | both | Per-backend state, typed causes |
| No action seam; preconditions unspecified | both | `Action` on Kind; version and uid preconditions; ABORTED handling |
| Row `Obj` contradiction and frozen cells | both | Cells computed at render from typed `Obj` |
| Worker drill-down needs a join; N+1 risk | Opus | Join to cached Actor rows; occupancy from status |
| Fixtures from one capture miss states | both | Hand-written fixtures listed; env scrubbed |
| Scope change waits for next tick | Opus | Cancel and refetch at once |
| Test seam cannot reach the connection logic | Sonnet | Fault injection through the bufconn server |

### Noted

- Shared `ate-client` identity means actions are not attributed to the operator. This is upstream's default. The header now says so, and `--token-file` exists.
- Polling every list every 2s is a full scan at large scale. The MVP target has four actors; revisit with a real large cluster.
- Key ignoring UID. Handled by closing the describe view on UID change rather than changing identity.

### Dismissed

- Atespace "always Ok" being a useless constant. It now carries the deletion rule, and a uniform Health column is simpler than a special case.

## Milestone 2

Round 1 reviewers were Opus and Sonnet, each given the same prompt and rubric.
The two highest-impact claims were checked in the proto before acting: suspend and resume block (`ateapi.proto:2234`, `:2272`), and `EnvVar.value` is `debug_redact` (`:1691`).

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Suspend and resume block; no in-flight UI | Opus | Per-Key `InFlight` state, 2 min deadline, response applied to store, `resumed=false` note |
| Header misses template failures and failed actions | both | Attention summary over Failed and Warning rows in every kind |
| Cluster-wide CPU total hides fragmentation; "full" warning is noise | both | Largest free on one worker; full worker is Ok; resume modal predicts fit |
| Pulse vs per-view polling contradictions; describe goes cold | both | Poll every kind every tick; views filter client-side |
| Pulse staleness unspecified | Sonnet | Stale header segments dim and show age |
| Describe leaks `debug_redact` env values | Opus | Redacted before rendering |
| `S`/`R` collide with k9s sort keys | both | `ctrl+s` and `ctrl+r`; sort keys cut |
| Esc precedence and input capture undefined | both | Ordered Esc rules; inputs capture all keys |
| Drill filters are substring and have no home in the query | both | Structured Drill predicate separate from Scope and Text |
| `lipgloss` adaptive colors do not exist in v2 | both | `LightDark` with `RequestBackgroundColor`, verified in v2.1.1 |
| Selected row hides Health color; table component unspecified | Sonnet | `lipgloss/table` with `StyleFunc`, verified; STATE keeps color |
| Registry cannot express drill, nav, priority, joins | Sonnet | `Ctx`, `Drill`, `Nav`, `Column.Priority` added to milestone 1 |
| Default name sort hides crashed actors | Sonnet | Attention first, then name |
| Columns do not fit 80 cols; header collides earlier | Opus | Column priorities, middle truncation, collision-based collapse |
| Disabled keys vanish and give no feedback | Opus | Keys always shown; disabled press explains why |
| Status line clears on any key | Opus | Stays until replaced or 10s |
| Modal default focus and stale modal | Sonnet | Enter or `y` confirms; state rechecked at confirm |
| `d` vs Enter inconsistent | both | `d` describes everywhere; Enter drills or describes |
| Assignments view duplicates Actors-by-worker | Opus | Cut, along with `ListWorkerActorAssignments` |
| Spinner needs its own tick | both | Static glyph |
| Template ref is an `ObjectRef` | Opus | `atespace/name` when atespaces differ |

### Noted

- Polling all six kinds every tick is wasteful at large scale. Fine on kind; revisit with `--refresh` or per-view subscriptions if a real cluster needs it.
- A worker stuck in UNAVAILABLE shows Progressing indefinitely. The server records no "since" time for the state; AGE is the only hint.
- bubbletea v2 key strings must match exactly (`ctrl+r`). Covered by using ctrl keys and verified in phase tests.

### Dismissed

- Cutting the Atespaces view. It is the scope picker, the equivalent of k9s `:ns`, and costs one list call.
- Cutting Tags. Tags are a core primitive and golden snapshots are a stated pain point.

## Milestone 3

Round 1 reviewers were Opus and Sonnet, each given the same prompt and rubric.
Opus confirmed the cluster facts read-only: both templates need 1000m and 2Gi, worker `x6cz7` is full with `atlas`, and `7kcvq` is empty.

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Fake server in a `_test.go` file cannot be shared | both | `internal/fakeate`, its own phase 1 |
| Phases 2 to 4 claimed parallel but depend on each other; `kinds` and `store` import cycle | both | Sequential to phase 10; `kinds.Lookup` interface implemented by the store |
| Fetch errors never reach connection state | Opus | `cluster.Observe` in phase 4, called by store and actions |
| Mutating cleanup can leave `mars` running or race a transition | both | Record start state, wait for stable, restore; preflight on baseline and free worker |
| Live `Resuming…` assertion races | both | Transitional rendering in teatest; live checks end states |
| Degraded check cannot kill an in-process listener | both | Harness-owned `kubectl port-forward` with `--endpoint` |
| Forbidden live check needs an unplanned cluster write | both | Covered by `fakeate` and fake clientset; no live mutation |
| Light theme cannot be produced in detached tmux | Sonnet | Goldens inject `BackgroundColorMsg`; live light check by eye |
| Soak proves nothing and costs an hour in e2e | both | `make soak`, 10 min TTL, asserts two mints and success after expiry |
| Redaction absence check is vacuous | both | `expect-absent` on the live `OPENCODE_SERVER_PASSWORD` value in a tall pane |
| Drill check passes on an empty worker | Opus | Select `x6cz7`, assert `atlas` present and `luna` absent |
| Throwaway view key in phase 6 | both | `:` prompt lands in phase 10, before the extra kinds |
| Phases over the size rule | both | Split from 11 phases to 21 |
| Items in milestones 1 and 2 that no phase built | both | Assigned: help, nav keys, scope, status line, states, MESSAGE, `↑`, stale dimming, disabled reasons, resize |
| Goldens drift on AGE and timers | both | Fixed clock in every golden |
| Stale-generation response must clear `InFlight` | Opus | Phase 7 test |
| Fake fidelity never checked before the UI | Sonnet | `test-kind` decodes live actors and workers in phases 5 and 6 |
| Context trusted by name; stale tmux sessions | Sonnet | Local-endpoint preflight; unique session with trap |
| Live fit check missing | both | Phase 17 opens the `luna` modal with `mars` running |

### Noted

- Twenty-one phases is more than the eight to ten the playbook prefers. The size rule wins; several phases are a single file.

## Milestone 1 code

Reviewers were Opus and Sonnet on `git diff 14eebe2..` over `cluster/`, `store/`, `kinds/kind.go`, and `main.go`.

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Recovery `reset()` stops whichever tunnel is current, including a fresh one | both | Monitor redial deleted; the dialer rebuilds on a refused dial or a tunnel whose connections never receive a byte, guarded by tunnel generation |
| One 5s fetch deadline tears down the transport under 2 minute actions | Opus | Same change; keepalive (10s, 5s, no pings without streams) detects half-open transports |
| Per-kind outcomes wipe one shared backend state | Opus | State tracked per source, backend state is the worst; `Degraded` names the source |
| client-go logs to stderr over the TUI | Opus | klog and runtime error handlers discarded once in `Dial`; a kind test captures fd 2 |
| Any local dial error rebuilds the tunnel | both | Rebuild only on `ECONNREFUSED` |
| Dial after Close can start a tunnel | Sonnet | `closed` flag |
| Canceled mint maps to Unavailable | Opus | Maps to `Canceled`, ignored by the Monitor |
| Token lifetime trusts skewed clocks | both | `min(ttl, exp-issued)` with a one minute floor |
| `Put` mutates slices callers hold | Opus | Copy on write |
| Recovery ran inline in the UI loop | lead | Recovery runs in a goroutine |
| Free CPU and memory taken from different workers | lead | `LargestFree` reports one worker; `Fits` added |

Found while verifying: ateapi answers keepalive pings without active streams with `GOAWAY too_many_pings`, so `PermitWithoutStream` is off.

### Noted

- A rotated cluster trust bundle shows as Unreachable until restart. Acceptable for the MVP.
- `reminted` stays latched until every source is Live; a second rejection waits for the scheduled refresh.
- The live test now checks invariants, because the shared kind cluster changes under it.

### Dismissed

- Nil guards for unknown kinds in the store. Kinds are registered at construction; an unknown kind is a programming error and should panic.

## Final review

Reviewers were Opus and Sonnet on the whole tree after milestone 3.
Every defect fix landed with a test that failed before it, apart from the evaluation order fix, which no test can pin with the current compiler.

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Heights below about 6 make the body height negative and `make` panics | both | Body height clamps at zero and a "terminal too small" line replaces the screen below 20 columns or one table row; a sweep of 1..80 by 1..10 over table, help, describe, and modal checks no panic and no overflow |
| Modal hidden behind a screen state still takes keys | both | The modal closes with a note when its row leaves the view or a screen state replaces the table, and draws over any body otherwise |
| Confirm acts on the latest row, not the one the operator saw | Sonnet | The modal pins the row; a changed uid closes it with "actor changed, refreshed" and sends nothing; the action runs with the pinned uid and version |
| Resume fit asserted from Workers that never loaded or are stale | Opus | `Lookup.Fresh`; the fit reads "worker capacity unknown" and never "will not fit" then |
| e2e could save the secret in a timeout capture and passed it in grep argv | both | Non-saving waits while describe is on screen; the absence check runs on one settled capture before it is saved; the value reaches grep through a pipe |
| Init mutates the store outside Update | Opus | Init returns a tick message |
| `return m, tea.Batch(cmd, m.sync())` relies on unspecified evaluation order | Sonnet | `sync` runs before the return |
| Goldens wait for "atlas" but render all six kinds | Sonnet | A wrapper model signals once every kind's first fetch returned; 69 failures in 2000 runs before, none in 6000 after |
| Bracketed paste is dropped by the inputs | Sonnet | `tea.PasteMsg` appends to the open input as one line |
| An action response without an actor writes an empty row | reviewers | Treated as an error at the action boundary |
| WorkerPool describe may lack apiVersion and kind | reviewers | The renderer sets them from the scheme when empty; the live cluster already sent them, since JSON list items carry them |
| The fake resumes onto any ACTIVE worker, full or not | reviewers | `ResourceExhausted` with "no worker has room for the actor"; the UI test now takes the real no-room path |
| Dead and duplicated code | both | Deleted `Health.Attention`, the ui kind lookup and aliases that repeat the ID, write-only timestamps, the unknown-kind guard, the title loops; one worker capacity helper over rows, one `Key.String`, one `kinds.CPU`; header counts by state with actions in flight apart; header measured once per Update and View; navs take no Ctx; describe renders only on a new version or theme; internal identifiers unexported |

Found while verifying: help listed `enter` and `ctrl+c` under Movement, because it grouped bindings by footer visibility; it now groups by a movement flag.

### Noted

- `TemplateKind`, `TagKind`, and `AtespaceKind` stay exported although only `kinds` uses them, so the six definitions read alike; the other three are used by store tests.
- The fake does not account allocation on resume or release it on suspend, so two resumes can both fit where the server would refuse the second.

### Dismissed

None.

## Milestone 4 plan

Reviewers were Opus and Sonnet on the first draft of [milestone 4](m4-architecture.md).

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| Typed joins through `Def` values create a Go initialization cycle | both, reproduced | Join through `Ref[T]` handles declared in a leaf file; registry checks ref types |
| Drill and nav targets exist only inside per-object functions | both | Static `DrillSpec` and `Nav.Target` fields; only label and match stay functions |
| No static global keymap to check collisions against | both | One global key table read by `bindings()` and `ui.New`, which returns an error |
| Required-function list incomplete; registry sees only the erased interface | both | Full list; `Kind` becomes a struct so validation sees the declarations |
| Per-action conflict wrapping is a convention to remember | both | `cluster.Translate` applied once in `RunAction` by declared backend |
| Two different `ErrChanged` meanings | both | Store's becomes `ErrReplaced` |
| Phase 4 tests change; "untouched" was false | Sonnet | Listed as intended test edits |
| Phase 1 validated pieces from later phases | both | Reordered: struct, then declarations, then registry |
| Grep test is weak; `Row.Obj` exported | both | `Row.obj` unexported; describe goes through `Kind.Describe` |
| Indexed entries do not serve extensibility; wrong bottleneck | both | Cut from this milestone |
| `Segment`, `PreviewLine`, and `Blocked` undefined | both | Defined; `Warn` keeps today's confirm-anyway behavior; tones keep lipgloss out of `kinds` |
| Fat interface: each capability costs three edits | Sonnet | `Kind` is a struct; one field and one `Erase` line |
| Header hardcodes both backends | Sonnet | Iterates `cluster.Backends()` |
| Layer diagram put adapters below `kinds` | Sonnet | Diagram corrected; per-kind backend calls stay in kind files |

### Noted

- `Lookup.Rows` on an unregistered kind still panics. Refs are registry-checked, so a valid registry cannot reach it.

## Milestone 4 implementation

Phases 1 to 6 landed as one commit each, after a commit that lets read-only e2e pass when no actor runs.
Every golden stayed byte for byte, and every rejection test was checked to fail with its rule disabled.

### Deviations from the plan

| Deviation | Phase | Why |
|---|---|---|
| `refs.go`, `RowsOf`, and an exported `Def.Row` landed with phase 1 | 1 | Once `Row.obj` was unexported, store tests needed a typed way to read and build rows |
| The one type assertion is `object[T]`, used by `Erase`, `RowsOf`, and `DrillTo` | 2 | A drill's match reads the target row, so one helper keeps a single assertion site |
| `Nav.Go` returns the scope and name; `Erase` fills the kind from `Target` | 2 | The static target and the jump cannot disagree |
| `Def.Joins` declares the kinds a definition reads through `RowsOf`; drill targets join on their own | 3 | The registry can only check refs it can see |
| At most one health column, not exactly one per kind with state | 3 | Atespaces has no state column, and no field declares state |
| Exactly one name column and unique column IDs are also rejected | 3 | The UI sorts and titles by the name column, and a drill hides a column by ID |
| The descending priority test is gone; the registry checks unique priorities | 3 | The plan moved the column rules into the registry, and nothing depends on the order |
| Store tests use a registry of Actors with its nav and joins cleared | 3 | A registry rejects dangling references, and those tests count one fetch per tick |
| Failures without a domain sentinel are checked by their plain message, not `errors.Is` | 4 | `ResourceExhausted` and `DeadlineExceeded` map to no domain error; the translated error keeps no gRPC status to match |
| depguard keeps gRPC and `apierrors` out of non-test `store/` and `ui/`, and `charm.land` out of `kinds/` | 4, 6 | `go list -deps` lists gRPC for any importer of `kinds`, so the boundary is held by direct imports in lint |
| Verdicts are `VerdictUnknown`, `VerdictProceed`, and `VerdictWarn` | 5 | `Unknown` already names a Health |
| `TestResumeFit` became `TestResumePreview`, case for case | 5 | `Fit` is gone |
| `Summary` takes `[]T`, not `[]Row` | 6 | A summary cannot refer to its own `Def`, which would be an initialization cycle, so `Erase` converts the rows |
| A labeled segment starts a group and an unlabeled one continues it after a space | 6 | It renders the header bytes the goldens hold |
| The header still collapses to one line when the second does not fit, instead of dropping segments | 6 | Dropping segments would change the 80x24 goldens |
| `Backend.String` replaces the header's name map; `Kind.State` is gone; `cpu` and `memory` are unexported | 6 | Each became unused or used only inside its package |

### Found while verifying

- Read-only e2e needed a Running `atlas`, and it picked the worker row with BSD `seq 2 1`, which counts down. The drill now picks a worker with an actor, or checks the empty state on the first worker; the 80x24 and 60x20 checks follow whether any actor has a worker pod.
- `make e2e-mutating` with every actor Suspended takes the round trip on `mars`, resume then suspend, and ends with the states it began with.

## Milestone 4 code review

Reviewers were Opus and Sonnet on the milestone 4 code, adversarially, against the plan's promise that every structural mistake in a kind fails when the registry is built.
Each fix landed as its own commit, green on `go test -race ./...` and `make lint`, and every new rejection test was checked to fail with its fix disabled.

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| A hand-built `Kind` with nil closures reaches `NewRegistry`; an empty registry and an empty `Title` or `Singular` pass | reviewers | `NewRegistry` takes `Definition`, which only `Def` implements, and `erase` is unexported, so a `Kind` exists only inside a registry; no kinds, an empty `Title`, and an empty `Singular` are rejected |
| A literal `DrillSpec` skips the drill checks, and the target is kept in three places | reviewers | `DrillSpec` fields are unexported; one `drillTarget` holds the ref, so the registry also checks the drill target's element type; `drillDecl` is gone |
| Each `Key` func sets `Key.Kind` by hand and can disagree with the `Def` | reviewers | `Def.Row` sets it from `ID`; no `Key` func names a kind |
| `Backend`'s zero value is `ATEAPI`, so an unset backend passes | reviewers | `Backend` starts at one and the registry rejects any value outside `Backends()`; the Monitor keys its state by backend |
| `ScopeDrill` to an unscoped kind is accepted | reviewers | Rejected |
| `Def.Joins` is hand-kept, so a `RowsOf` missing from it goes unchecked | reviewers | Every ref is declared once in `refs.go` through `declare`, and `NewRegistry` checks each resolves to a registered kind of the same element type; `Joins`, `AnyRef`, and the drill auto-join are deleted; `Store.Entry` panics naming an unregistered kind instead of dereferencing nil |
| The empty response guard covers only actors | reviewers | `runAction` rejects a zero object for every kind as "`<backend>` answered without the `<singular>`"; `errNoActor` is deleted |
| Nil `Lookup` guards remain, and an empty preview row panics | reviewers | `Lookup` is required; kinds tests use a stub; an empty preview row renders as a blank line |
| Listings show raw gRPC text while actions show the plain message | reviewers | `Kind.List` translates by backend; `backendError` unwraps, so `Classify`, `errors.Is` with `context.DeadlineExceeded`, and gRPC status detection read the cause; `TestClassify` and `TestMonitorSequences` run every case translated as well |
| The header collapses to one line instead of the plan's drop-from-the-end | reviewers | Summary groups, a labeled segment and the unlabeled ones after it, drop from the end in registry order before the header collapses |
| `Tone` carries a health offset production never uses; tableKeys has a `{navs: true}` sentinel; `Model.tableKey` shadows the `tableKey` type | reviewers | `Tone` is text or muted; action and nav bindings are entries of `tableKeys`, so it states the footer order alone; the method is `runTableKey` |
| Nothing proves drill, nav, and scope drill need no ui edit for a new kind | reviewers | `TestAKindsOwnDrillsAndNav` runs all three through a seventh fixture kind |

Goldens changed: the five `TestEveryView` views other than actors, at 140x24, gained the second header line with the actors summary and lost one blank table row; the forbidden and first-load-failed `TestScreenStates` show the plain message instead of `rpc error: code = ... desc = ...`.

### Noted

- A registry must hold every kind a declared ref names, so store tests now use the built-in registry and run only the Actors fetch, leaving the others in flight.
- A `Kind` read from a registry is a copy whose exported slices the caller could still change; nothing does, and the registry has checked its own.
- `make e2e-mutating` was not run; the action path change is a zero-object check covered by `TestActionResponseWithoutActor` and `TestRunActionRejectsAResponseWithoutItsObject`.

### Dismissed

- Per-kind fakeate handlers and fixtures. Each kind needs a fake answer and test data; that cost is inherent to testing against a fake backend.
- `TestDefaultRegistry` listing the kinds. It guards display order, which the startup view and the header's summary order follow.

## Milestone 5 plan

Reviewers were Opus and Sonnet on the first draft of [milestone 5](m5-release.md).

### Act on (applied)

| Finding | Raised by | Change |
|---|---|---|
| A `needs:`-only `ci-ok` is skipped on failure and counts as passing | Opus | Gate runs on `!cancelled()` and checks every result |
| Snapshot build still signs and needs syft | Opus | `--skip=sign`, syft installed; signing replaced by attestations anyway |
| Attestation needs `attestations: write` and runs after publish | both | Draft, attest, publish, then tap; permissions listed |
| `workflow_dispatch` re-run signs with a branch identity and rebuilds different bytes | both | Removed; re-run failed jobs instead; versions never reused |
| Tags must be immutable because the Go proxy caches them | Opus | Ruleset blocks deletion and updates; guard checks the commit is on main and green |
| No phase creates the repository or branch protection | both | Phase 4, outward-facing |
| Release binaries and govulncheck on Go 1.27.0 | Sonnet | `toolchain go1.27.4` |
| Pinned tool versions rot outside Dependabot's reach | Sonnet | Tools as `go.mod` tool directives |
| rc casks would reach the tap | both | Cask pushed only for final releases |
| Release credentials reachable from any branch; PAT expires | both | `release` environment limited to `v*` tags; deploy key |
| cosign and provenance are two signatures over the same bytes | both | Provenance attestation only |
| Cross-build job duplicates the snapshot build | both | Dropped |
| e2e harness hardcodes far more than names; skips pass silently | Opus | Variables file, fixture reproducing every invariant, strict mode; guards kept |
| Installing Substrate from published images needs explicit flags | both | Image repo and tag flags, gVisor only, version from `go.mod`, spike first |
| e2e path filter misses dependency bumps | Opus | Filter includes `go.mod`, `go.sum`, `main.go`, `internal/` |
| CI and `make test` disagree on `-race` and count | both | CI calls make targets; `make test` gains `-race` |
| Soak-tagged tests never compiled in CI | Opus | `go vet -tags 'kind soak'` |
| Goldens can be corrupted by line-ending settings | Sonnet | `.gitattributes` |
| ldflags plus build info is two paths for one value | Opus | Build info only |
| `v0.1.0` notes would cover only changes since rc.1 | Opus | Previous tag ignores prereleases |
| Scheduled govulncheck goes quiet after 60 idle days | both | Push-to-main trigger added |

### Noted

- Homebrew casks are macOS-only in practice; Linux brew users get a source formula on request.
- The 5 second teatest waits may need headroom under `-race` on 2 vCPU runners; watch the first CI runs.

## Milestone 5 implementation

Phases 1, 2, 3, and 5 of [milestone 5](m5-release.md) landed locally.
Nothing was pushed.

### Deviations

| Plan said | Did | Why |
|---|---|---|
| goreleaser as a `go.mod` tool | Pinned at v2.20.5 in `ci.yml` and `release.yml` through goreleaser-action | As a tool it added about 600 modules, raised the `go` line to 1.27.4, and upgraded nori's own dependencies (oauth2, pflag, yaml, go-openapi, x/time) |
| actionlint as a `go.mod` tool | Its own module in `tools/actionlint`, run with `go tool -modfile=tools/actionlint/go.mod actionlint` | actionlint v1.7.12 does not compile against the `go.yaml.in/yaml/v4` rc.6 that gosec inside golangci-lint requires; Dependabot watches the directory |
| `actions/attest-build-provenance` and `actions/attest-sbom` | `actions/attest` v4.2.2 for both | attest-sbom is deprecated and warns; both are thin wrappers over `actions/attest`. `sbom-path` takes one file, so each of the six archives gets its own SBOM attestation step |
| Four release job permissions | Adds `checks: read` | The guard reads the `ci-ok` check run of the tagged commit |
| A failed draft is deleted by hand | `replace_existing_draft: true` | A re-run replaces its own failed draft |
| Previous tag ignores prereleases | `git.ignore_tags: ["*-*"]` and `GORELEASER_CURRENT_TAG` from the pushed tag | An rc's notes also span since the last final release. Promoting an rc's commit picks the final tag, not the rc tag on the same commit |
| CI runs `make lint` plus `go vet` | `make lint` runs `go vet -tags 'kind soak'` and actionlint; `make vuln` runs govulncheck | Every CI job is one make target |
| `release-dry` in the phase 2 commit | Landed with `.goreleaser.yaml` in phase 3 | It needs the config to mean anything |
| Cask carries a license | Dropped | GoReleaser casks do not render it |
| Strict mode fails skips | Also fails the reduced e2e branches (a drill with no hosted actor, narrow with no worker pod) | They skip the row hiding and truncation checks the CI fixture must exercise |

### Noted

- The tool directives move `google.golang.org/genproto/googleapis/rpc` in nori's build list from the 2026-08-17 to the 2026-08-19 pseudo-version; the suites pass.
- zizmor's `self-repository` rule is off because actionlint rejects the `$/` syntax it asks for. zizmor 1.33.1 is otherwise clean online and offline.
- The local composite action `.github/actions/go` owns the Go setup, cache key, and cache paths; each job saves the cache only on `main`.
- For `v0.1.0` with only rc tags before it, the previous tag is empty, so GitHub picks the start of the notes. Check the notes in phase 7.
- Dependabot does not see the goreleaser pin in the workflows; bump it by hand.
- On the developer cluster every actor is Suspended and a worker has room, so the no-room resume and both reduced e2e branches skip; strict mode fails there by design.
