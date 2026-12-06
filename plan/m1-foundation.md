# Milestone 1: domain model and data layer

[Back to overview](overview.md)

Status: revised after interrogation round 1. See [the review log](reviews.md#milestone-1).

## Goal

Fix the data shapes and the data flow before any screen exists.
Every later view is a registry entry: columns, health rules, a list function, and optional actions.

## Dependency pin

The module requires `go.ate.dev/substrate v1.0.1`, the published tag, with no `replace`.
That matches the images running on the kind cluster, so stubs and server agree on every field and enum.
Upgrading is a deliberate `go get` plus a diff of the copied files against the new tag.
An enum value outside the known set renders as its raw number (`STATE(9)`) with Health `Unknown`, so skew is visible instead of silent.

## Data sources

| Primitive | Backend | Read call | Listed |
|---|---|---|---|
| Atespace | ateapi | `ListAtespaces` | all |
| Actor | ateapi | `ListActors` | all |
| ActorTemplate | ateapi | `ListActorTemplates` | all |
| Tag | ateapi | `ListTags` | all |
| Worker | ateapi | `ListWorkers` | all |
| WorkerPool | Kubernetes | typed clientset, `ate.dev/v1` | all namespaces |

Every list runs unscoped; views narrow on the client ([milestone 2](m2-interaction.md#store-and-views)).
The Workers table shows occupancy from `status.allocated` and `status.capacity`.
The actors on a worker come from `Actor.status.worker_assignment.worker`, so `ListWorkerActorAssignments` is not used.

List calls page with `page_size` 1000 until `next_page_token` is empty.
Empty pages with a token continue.
Rows are deduped by Key, because pages are read at different moments.

## Connection

Two clients from one kubeconfig and context.
`--context` is required; an empty value is an error, never the kubeconfig's current context.

The ateapi dial is reimplemented from the v1.0.1 tag of `internal/ateclient/builder.go` and the internal packages it needs.

- `portforward`: a client-go port-forward to Service `ate-system/api:443`.
- `clustertrustbundle`: fetch the CA bundle, with the v1 then v1beta1 fallback kept.
- TLS is verified before any token is attached, preserving upstream's ordering. `--endpoint` skips only the port-forward, never the TLS check.
- `grpclb` round-robin config is kept for `--endpoint` against a headless service.
- `installdefaults` collapses to the two constants we need (`ate-system`, `api`). The `ATE_*` env overrides are dropped; the MVP targets default installs.

Copied files carry their Apache 2.0 header and a `// Copied from go.ate.dev/substrate@v1.0.1/<path>` line.

Token handling differs from upstream on purpose.
`kubectl ate` mints one 1h token per run.
A TUI stays open for hours, so `cluster` uses a refreshing `PerRPCCredentials` that re-mints at 80% of the TTL.
`--token-file` re-reads the file per RPC, like upstream.

Rejected alternatives:

- Shelling out to `kubectl ate -o json` each poll. A process and a JSON parse per refresh, and the types are lost.
- Moving `ateclient` to `pkg/` upstream. Blocks the MVP on a `ready-for-pr` issue and review.

## Connection state

Each backend has its own state, because they fail independently and use different identities.

`Connecting -> Live -> Degraded{cause, since} -> Live`

`cause` is a closed set.

- `Unreachable`: `Unavailable`, deadline exceeded, or a dead port-forward. Redial with backoff.
- `Unauthenticated`: re-mint the token once, then stay Degraded with the message.
- `Forbidden`: `PermissionDenied` or Kubernetes 403. No redial; show which call was denied.

The header shows, per backend: the context, the identity, and the state.
The ateapi identity reads `ate-client (shared SA)` unless `--token-file` is set, so the operator knows actions are not attributed to them.

## Freshness

- The store holds one entry per Kind. Every kind is polled on every tick. Default interval 2s, `--refresh` overrides.
- Every fetch has a deadline of 5s. A timeout is a failure, so a half-open tunnel moves the state to Degraded instead of hanging.
- At most one fetch is in flight per Kind. A tick during a fetch skips that Kind.
- A fetch returns `rowsLoaded{kind, gen, rows, err}`. A message whose `gen` is not the latest is dropped, which also covers an action response written to the store while a poll was in flight.
- A failed fetch keeps the last good rows and marks the entry stale with the cause and its age.

## Core types

The proto and CRD types are the domain model; the TUI does not hand-roll parallel structs.
On top of them:

- `Key`: `{Kind KindID, Scope string, Name string}`. `Scope` is the atespace, the Kubernetes namespace, or empty for global kinds. Selection follows the Key across refreshes.
- `Row`: `{Key, UID string, Obj any}`. Cells are computed at render time from `Obj` and the current time, so AGE columns stay live and sorting works on typed values. When a row's UID changes under the same Key, an open describe view closes.
- `Health`: closed enum `Ok | Progressing | Idle | Warning | Failed | Unknown`. Color and sort key off Health only.
- `Kind`: registry entry `{ID, Title, Aliases, Scope, Columns, Health, List, Drill, Nav, Actions}`.
  `Kind` is built with a generic constructor over the concrete type, so columns and rules are typed and the registry stores the erased form.
- `Ctx`: the render context passed to cells and health rules. It holds the current time, the store (for joins such as an actor's template limits), and the per-Key action state.
- `Column`: `{Title, Priority, Cell func(Ctx, T) string}`.
- `Drill`: the child view Enter opens, as `{Kind, predicate built from T}`, or none.
- `Nav`: extra jump keys, such as `w` to the actor's worker, each with an enabled check.
- `Action`: `{Key, Title, Enabled func(T) (bool, reason), Run func(ctx, Clients, T) (T, error)}`. `Run` returns the updated object from the response. Actions live with their kind, not in `ui`.

## Health rules

Each kind has an ordered rule list; the first match wins.
Every kind starts with the same rule: `metadata.delete_time` set means `Progressing`.

Actor:

1. CRASHED → Failed
2. last action for this Key failed (see Actions) → Warning
3. an action for this Key is in flight → Progressing
4. RESUMING, SUSPENDING, REVERTING, DELETING → Progressing
5. RUNNING → Ok
6. SUSPENDED → Idle

Worker:

1. UNAVAILABLE → Progressing (every worker starts here and returns here on restart)
2. DRAINING → Idle (pod terminating, final)
3. ACTIVE → Ok

A fully allocated worker is normal operation, so it stays Ok.
Capacity pressure shows as headroom in the header and the resume modal, and as the failed resume on the actor's row.

ActorTemplate (mode `UNSPECIFIED` or absent config means enabled, per the proto):

1. `golden_snapshot_status.error_message` set → Failed
2. golden disabled → Idle
3. golden tag set → Ok
4. otherwise → Progressing, with age shown so a wedged build is visible

Tag (same rule as the `kubectl ate` printer):

1. snapshot COMPLETED and URI set → Ok
2. otherwise → Progressing, labeled Pending

WorkerPool (`Resolved` is read from each `status.sandboxClasses[].conditions`):

1. any class with `Resolved` false → Failed
2. `readyReplicas < replicas` → Progressing
3. `replicas == 0` → Idle
4. otherwise → Ok

Atespace has only the shared deletion rule, then Ok.
Any unknown enum value → Unknown.

## Actions

Suspend and resume are the only mutations, and live on the Actor kind.

- Resume is enabled only in SUSPENDED; suspend only in RUNNING. Both mirror the server's preconditions.
- At v1.0.1 the suspend and resume requests carry no version or uid guard; those arrived after the tag. The action reads the actor with `GetActor` first and returns `ABORTED` itself when its uid or version differs from the row's. A change between that read and the request is not caught. The TUI shows "actor changed, refreshed" and refetches.
- Both RPCs block. Suspend uses the default durability mode, which returns once the snapshot is captured on the node. Resume returns once the actor runs. Each call has a 2 minute deadline, separate from the 5s fetch deadline.
- Per-Key action state is a closed sum: `None | InFlight{action} | Failed{action, err}`. Only one action per Key can be in flight.
- The response's `actor` is written to the store at once.
- `ResourceExhausted` and other failures become `Failed`, shown on the row and in the status line. The entry clears when the actor's state changes. This makes "no worker has room" visible, since the server records it nowhere.

## Packages

- `cluster` holds kubeconfig loading, the copied dial code, the token source, both clients, and the per-backend connection state.
- `kinds` holds the registry, one file per kind, with columns, health rules, list function, and actions. It is pure apart from the `List` and `Run` calls through `Clients`.
- `ui` holds the bubbletea models. It imports `kinds` and never touches gRPC or client-go.

## Test seam

- An in-process gRPC server over `bufconn` implements `ateapi.ControlServer` by embedding `UnimplementedControlServer`. The real client path, pagination, and preconditions are exercised.
- The same server injects faults: `Unauthenticated`, `PermissionDenied`, `Unavailable`, `ABORTED`, `ResourceExhausted`, and a hanging call. Each drives one connection-state or action test.
- The CRD side uses the generated fake clientset.
- A one-off capture from kind seeds the fixtures, with container env scrubbed. States the cluster does not show (CRASHED, DRAINING, template error, pending tag, multi-page results) are hand-written fixtures.
- Health rules are table tests: one row per rule per kind.
