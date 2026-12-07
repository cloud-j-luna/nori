# Architecture

nori reads one Substrate cluster through two backends.
The ateapi `Control` gRPC service serves Actors, Workers, ActorTemplates, Tags, and Atespaces.
The Kubernetes API serves WorkerPools, the one `ate.dev/v1` custom resource nori shows, and the worker pod logs the logs view reads.
Both come from one kubeconfig context, which `--context` names explicitly.

nori pins `go.ate.dev/substrate v1.0.1`, the version the target cluster runs, so the generated stubs and the server agree on every field and enum.
Dependabot ignores that module, and an upgrade is a manual `go get` followed by `make check-upstream` (see [development](development.md#copied-upstream-code)).

## Packages and dependency direction

| Package | Owns |
|---|---|
| `main` (repository root) | Flags, the dial, the stderr redirect, and running the bubbletea program |
| `internal/cluster` | Kubeconfig loading, the ateapi dial, bearer tokens, the connection monitor, key exchange measurement, and backend error translation |
| `internal/cluster/upstream/...` | Files copied unchanged from `go.ate.dev/substrate@v1.0.1/internal`, which other modules cannot import |
| `internal/kinds` | Kind definitions, the registry, typed refs, list paging, and the describe renderer |
| `internal/store` | The latest rows of every kind, fetches, generations, and per-row action state |
| `internal/logs` | Following one actor's log lines through the logs of the worker pod that hosts it |
| `internal/ui` | The bubbletea model, the keymap, and all rendering |
| `internal/termtext` | The sanitizer for server-supplied text |
| `internal/fakeate` | An in-process ateapi server for tests |

Imports point one way:

```
ui -> store -> kinds -> logs -> cluster -> internal/termtext
```

`ui` also imports `kinds`, `logs`, and `cluster` directly, and `store` imports `cluster`.
`kinds` imports `logs` only for `logs.Target`, which an actor row names for the logs view.
No package imports one to its left.

Two boundaries are enforced by depguard in `.golangci.yml`.
Non-test files in `store` and `ui` cannot import gRPC or `k8s.io/apimachinery/pkg/api/errors`, because backend errors reach them only through `cluster.Translate`.
`kinds` cannot import `charm.land`, because kinds declare tones and previews as data and `ui` decides how they look.

Backend calls live in each kind's file, next to the definition that needs them.

## The kind registry

Each kind is a `kinds.Def[T]` value, where `T` is the object type, such as `*ateapi.Actor` or `*atev1.WorkerPool`.
A `Def` declares everything about the kind as data:

- `ID`, `Singular`, `Title`, `Aliases`, `Scoped`, and `Backend` name the kind and the backend it comes from;
- `Key`, `UID`, `Version`, and `List` read its objects;
- `Columns`, `Health`, and an optional `Summary` for the header decide how it renders, and each column has an `ID`, a `Priority`, an optional `Role`, and a `Cell` function;
- an optional `Drill` and a list of `Nav` jumps link it to other kinds;
- a list of `Action`s declares its mutations.

`kinds.NewRegistry` erases each `Def` into a `Kind` struct and checks the whole set at once.
`kinds.Default` builds the registry of the six built-in kinds and panics if it is invalid, and `TestDefaultRegistry` proves it is not.
The registry order is the display order, and its first kind is the startup view.

`Row` keeps its object in an unexported field.
Code outside `kinds` cannot cast a row's object, and inside `kinds` the generic `object[T]` is the only type assertion.
Kinds that read other kinds do so through `RowsOf(lookup, ref)`, where a `Ref[T]` is a kind ID tagged with its element type.
Every ref is declared in `internal/kinds/refs.go`, which refers to no `Def`, so no `Def` initializer depends on another.

`NewRegistry` rejects:

- a registry with no kinds;
- a duplicate ID or alias;
- a `Def` that leaves a required function nil: `Key`, `UID`, `Version`, `List`, `Health`, any column's `Cell`, any action's `Enabled` or `Run`, or any nav's `Go`;
- an empty `Title` or `Singular`, or a `Backend` outside `cluster.Backends()`;
- a drill or nav target that is not registered, a drill target whose element type differs, a scope drill to an unscoped kind, or a hidden drill column the target lacks;
- a declared ref whose kind is missing or holds another element type;
- a key bound twice within one kind's actions and navs;
- duplicate column IDs or priorities, a kind without exactly one `RoleName` column, or a kind with more than one `RoleHealth` column.

`TestNewRegistryRejects` holds one case per rule.

`ui.New` adds one more check.
It fails when a kind binds a key that the table screen already binds, using the static `tableKeys` list in `internal/ui/keys.go`, which also drives dispatch, the footer, and help.
`main` reports the error and exits.

### Add a kind

1. In `internal/kinds/refs.go`, add a `KindID` constant and declare its ref with `declare[T]`.
2. Add `internal/kinds/<kind>.go` with a `func <Name>Kind() Def[T]` that returns a definition setting every required field.
3. Add the definition to `Builtins()` in `internal/kinds/registry.go`, in the position it should take in the header and the view order.
4. Add `internal/kinds/<kind>_test.go` with a table test of the health rules, one row per rule.
5. For an ateapi kind, implement its list method in `internal/fakeate/server.go` and add a field to `fakeate.Fixtures`.
   For a Kubernetes kind, tests use the generated fake clientset.
6. Update `TestDefaultRegistry` and regenerate the goldens the new kind changes (see [development](development.md#regenerate-goldens)).

No `ui` or `store` edit is needed.
`TestAKindsOwnDrillsAndNav`, `TestModalRendersAKindsOwnPreview`, and `TestHeaderShowsAKindsOwnSummary` in `internal/ui/fixture_test.go` prove that with a seventh kind defined only in the test.

### Add an action

1. Append an `Action[T]` to the kind's `Actions` in its own file.
   Set `Key`, `Title`, `Doing` (the health cell while it runs, such as `Resuming…`), `Done` (the status line verb), `Enabled`, and `Run`.
2. Pick a key that no other entry in `tableKeys` and none of the kind's other actions or navs use.
3. If the confirm dialog should show something before the call, set `Preview`.
   A `VerdictWarn` preview still lets the operator confirm.
   If the operator must type something first, such as a name or a number, set `Input`; `Preview` and `Run` then receive the text.
4. Make `Run` return the object from the response.
   `Kind.RunAction` translates the error for the kind's backend and treats a response without the object as a failure.
5. Test `Run` against `internal/fakeate`, adding the RPC there if it is new.

A backend conflict (gRPC `Aborted`, Kubernetes 409) becomes `cluster.ErrConflict`, and the store refetches the kind instead of marking the row failed.
A success refetches every kind, since an action can change objects of other kinds.
Any other error keeps the row failed until the object changes.

## Data flow

The UI sends a tick every `--refresh` interval, 2 seconds by default.
On each tick, `store.Tick` starts one list fetch for every kind that has none in flight.
Every kind is polled on every tick, whatever view is open.
ateapi has no watch RPC, so polling is the only way to stay fresh, and polling everything means the header, joins, and describe view are never older than the table.
On the default six kinds that is six list calls per tick.

Each fetch:

- runs with a 5 second deadline (`fetchTimeout` in `internal/store/fetch.go`), so a half-open tunnel shows as a failure rather than a fetch that never returns;
- pages through ateapi lists 1000 items at a time until the next page token is empty, continuing past an empty page that carries a token;
- fails on a repeated page token, after 1000 pages, or past 100000 objects (`internal/kinds/list.go`);
- dedupes rows by `Key`, keeping the last occurrence, since pages are read at different moments.

Every fetch carries a generation.
`Store.Apply` reports every result to the connection monitor, but only a result whose generation is the entry's latest replaces its rows.
An action response written with `put` bumps the generation, so a poll that started before the action cannot overwrite the newer object.
A failed fetch keeps the last good rows and records the error, and the table title and the header segment show `stale` with the age of those rows.

Views do not fetch, except the logs view, which [Logs](#logs) describes.
The atespace scope, the drill, and the `/` text filter are client-side filters over the store entry.
The scope lives on the model and persists across views.
A drill is an exact predicate on a field, never a substring, and each drill is a view on the stack that `esc` pops.
The text filter matches any cell, including cells of columns hidden by width.
Rows sort Failed first, then Warning, then by the name column, so healthy rows keep their place while actors change state.

## Connection state and recovery

`cluster.Monitor` keeps a state per backend: `Connecting`, `Live`, or `Degraded{Cause, Source, Err, Since}`.
Every fetch and action reports its outcome with `Observe`, keyed by a source such as the kind ID.
Each source keeps its own latest outcome, so one kind succeeding cannot hide another kind being denied.
The backend shows its worst source, ranked `Forbidden` over `Unauthenticated` over `Unreachable`, and the longest failing on a tie.
A canceled call says nothing about the backend and is ignored.

`cluster.Classify` maps errors to causes:

| Cause | gRPC | Kubernetes and network |
|---|---|---|
| `Unreachable` | `Unavailable`, `DeadlineExceeded` | 503, timeouts, `context.DeadlineExceeded`, any `net.Error` |
| `Unauthenticated` | `Unauthenticated` | 401 |
| `Forbidden` | `PermissionDenied` | 403 |

Anything else, such as `NotFound`, proves the backend answered and counts as live.

Recovery depends on the cause:

- `Unreachable` has no explicit redial.
  gRPC reconnects through the port-forward's context dialer, which rebuilds the tunnel when a local dial is refused (client-go closes the listener when the tunnel dies) or when a connection through the current tunnel closed without receiving a byte (a half-open tunnel).
  Keepalive pings every 10 seconds with a 5 second timeout detect a half-open transport.
  Pings are not sent without active streams, because ateapi answers those with `GOAWAY too_many_pings`.
- `Unauthenticated` from ateapi, under the shared ServiceAccount, drops the cached token once, so the next call mints a new one.
  It does not drop the token again until every source of that backend has been live.
  A token file is read again on every call, so it needs no extra step.
- `Forbidden` needs the operator, and the table area names the denied call and the identity.

The ateapi TLS configuration is built once at dial time, so a rotated cluster trust bundle shows as `Unreachable` until nori restarts.

### Dial

`cluster.Dial` runs once, before the first screen, within 30 seconds.

1. It loads the kubeconfig with the named context and never falls back to the current context.
   Exec credential plugins get no stdin, because the TUI owns it.
2. It lists ClusterTrustBundles labeled `podcert.ate.dev/canarying=live` for the signer `servicedns.podcert.ate.dev/identity`, trying `v1` and then `v1beta1`, and builds a TLS 1.3 configuration that trusts only those CAs, with server name `api.ate-system.svc`.
3. It mints the first token, so a missing ServiceAccount or RBAC grant fails at startup rather than on the first poll.
4. Without `--endpoint`, it port-forwards to Service `ate-system/api:443`.
   With `--endpoint`, it dials that address with a round-robin service config, so a headless Service spreads calls over every replica.
   Either way the TLS check against the trust bundle still applies.

The token travels as gRPC per-RPC credentials that require transport security, so it is never sent before the server's certificate verifies.

### Key exchange

Every completed ateapi handshake and every Kubernetes API response records the negotiated TLS key exchange.
The header shows `pq` next to a live backend whose key exchange is post-quantum, and `classical kx` in the warning color otherwise.
A classical result sticks until restart, so one downgraded replica or proxy stays visible.
nori keeps Go's TLS defaults, which negotiate `X25519MLKEM768`, and a unit test fails if the TLS config sets `CurvePreferences` or a GODEBUG setting turns ML-KEM off.
[SECURITY.md](../SECURITY.md#cryptography-inventory) lists every algorithm nori depends on.

## Health

Every kind maps its object to one `Health`: `OK`, `Idle`, `Progressing`, `Warning`, `Failed`, or `Unknown`.
Color and sorting read only the health.
The state text is always written out, so nothing depends on color alone.
An enum value outside the pinned stubs renders as its raw number, such as `STATE(9)`, with health `Unknown`.

For every kind, an object with a deletion time is `Progressing`.
After that, each kind's rules apply in order, and the first match wins.

| Kind | Rules |
|---|---|
| Actor | `CRASHED` is Failed. A failed last action on the row is Warning. An action in flight is Progressing. `RESUMING`, `SUSPENDING`, `REVERTING`, or `DELETING` is Progressing. `RUNNING` is Ok. `SUSPENDED` is Idle. |
| Worker | `UNAVAILABLE` is Progressing (every worker starts there and returns there on restart). `DRAINING` is Idle. `ACTIVE` is Ok, even when full. |
| ActorTemplate | A golden snapshot `error_message` is Failed. Golden mode `DISABLED` is Idle. Mode `ENABLED` or unset with a golden tag is Ok (`Ready`), and without one is Progressing (`Building`). |
| Tag | A durable snapshot in `COMPLETED` with a snapshot URI is Ok, as in the `kubectl ate` printer. Anything else is Progressing (`Pending`). |
| WorkerPool | Any sandbox class whose `Resolved` condition is false is Failed. Fewer ready replicas than desired is Progressing. Zero replicas is Idle. Otherwise Ok. |
| Atespace | Ok. |

A full worker is normal operation.
Capacity pressure shows instead as `largest free` in the header, the free CPU and memory of the single ACTIVE worker with the most room, and as the fit line in the resume dialog.
A cluster-wide total would hide fragmentation, and one worker's headroom is what decides whether a resume fits.

## Actions

Resume (`ctrl+r`), suspend (`ctrl+s`), revert (`ctrl+v`), and delete (`ctrl+d`) on Actors, and scale (`s`) on WorkerPools, are the only mutations.
Each is enabled under the server's own precondition:

- Resume needs `SUSPENDED`.
- Suspend needs `RUNNING`.
- Revert needs `RUNNING` or `CRASHED`, or `SUSPENDED` while the snapshot of the actor's last assigned generation still has a `locality`, as ateapi's `isRevertable` decides.
- Delete takes any actor, since ateapi resumes a delete that stopped partway.
- Scale takes any pool not being deleted.

Pressing an action's key on an actor in another state writes the reason to the status line.
The footer lists only the actions the selected row allows, and help lists every action of the kind.
When the footer is too narrow for every key, the lowest ranked keys hide first, as low priority columns do in the table: `esc` and `q` stay longest, then `?`, then actions, then `/` and `:`.

The confirm dialog pins the row the operator saw.
On confirm, the store checks the latest row again.
If the actor was replaced by one with another UID, the dialog closes with `actor changed, refreshed` and nothing is sent.
Otherwise the action runs with the pinned UID and version.

The resume dialog shows the template's CPU and memory limits next to the largest free worker and says whether the actor fits.
When the Workers list has not loaded or its last fetch failed, or the template is not listed or sets no limits, the dialog says the fit is unknown rather than guessing.

Before it judges the fit, the dialog books every other resume that the worker rows do not show yet, so confirming several resumes in a row judges each against what the earlier ones take:

- A resume that answered, while Workers was last fetched before the answer, is booked on the worker it landed on.
- A resume still in flight is booked, largest first, on the worker with the most free CPU that holds it, since ateapi's scheduler prefers the less loaded of the workers it samples.
  One that fits nowhere is left out, because ateapi will refuse it.
- A template with unknown limits makes the fit unknown.

The dialog then lists those resumes and the largest free worker after them.
The placement of a resume in flight is an estimate, and ateapi has the final say.

An action can take a line of text before it runs, through `Action.Input`: a label, the text the field starts with, and a check.
The dialog then takes typed and pasted text, without control characters, instead of `y` and `n`, and `enter` does nothing until the check passes.
The preview gets the text typed so far, and an empty preview shows nothing.
`Store.StartAction` checks the text again against the latest row before the action runs.

Delete asks for the actor's name.
Its dialog names what goes, the actor, its snapshots, and its sandbox when it runs, and the tags taken from the actor, which keep their own copies.
It sends the row's UID and version as `DeleteOptions`, ateapi's own preconditions, so a changed or recreated actor answers `Aborted` and nori refetches.

Scale asks for the replicas, starting at the current count, and accepts a whole number from 0 other than the current count.
Its dialog says how many workers the change adds or removes.
Kubernetes picks the pods a scale down removes and Substrate does not suspend their actors, which crash after 30 minutes unless something suspends them.
So the dialog of a scale down warns whenever an actor that is not `SUSPENDED` is assigned to a worker of the pool, and says the count is unknown while Workers or Actors are stale.
Before the patch, scale lists the HorizontalPodAutoscalers of the pool's namespace and refuses when one targets the pool, since the autoscaler would undo the change.
When that list is forbidden, it scales anyway and says so in its note.
The patch is a JSON merge patch that sets `spec.replicas` and carries the row's `resourceVersion`, so a pool changed since the row was read answers 409.

The revert dialog names what the revert discards: the running or crashed sandbox, or the node-local snapshot.
It also names the snapshot the actor returns to, the highest generation whose upload completed, since ateapi keeps only that one.
The verdict warns when work is lost: everything a running actor did since that snapshot, or a node-local snapshot not uploaded yet.

### No server-side version guard

In Substrate v1.0.1, `SuspendActorRequest`, `ResumeActorRequest`, and `RevertActorRequest` carry only the actor's name.
Delete is the exception, with its own preconditions.
The server has no UID or version precondition, so a stale client could act on a recreated actor of the same name.
nori closes most of that gap on the client.
Each action first calls `GetActor` and answers `Aborted` itself when the UID or version differs from the pinned row.
A change between that read and the request is still not caught.

### While an action runs

Resume, suspend, revert, and delete block on the server.
Suspend sends no options, so the server uses its default durability and returns once the snapshot is captured on the node.
Resume returns once the actor runs.
Revert returns once the sandbox is gone and the actor is `SUSPENDED`.
Each action has a 2 minute deadline (`actionTimeout` in `internal/store/actions.go`), separate from the 5 second fetch deadline.

Only one action per row can be in flight.
The row shows `Resuming…`, `Suspending…`, `Reverting…`, `Deleting…`, or `Scaling…` as Progressing, and the rest of the UI stays usable.

The result is handled by kind:

- On success, the response's object replaces the row at once, and `resumed=false` writes `already running` to the status line.
  Every kind is refetched at once, since an action changes objects of other kinds, such as the worker a resume books.
  Until each kind applies a fetch started after the answer, `Lookup.Settling` reports the action for that kind, which is how the resume dialog knows the worker rows are behind.
- On a conflict, the action state clears and the kind is refetched.
- A note, such as scale's unchecked autoscalers, goes to the status line in place of the past tense.
- Any other failure, such as `ResourceExhausted` (`no worker has room for the actor`), marks the row Warning and puts the message in the MESSAGE column.
  The server records that failure nowhere else.
  The mark clears once a fetch started after the failure sees the object change again, since a failed call can still mutate the object before it answers.

## Logs

Substrate v1.0.1 has no logs RPC.
Every container of every actor on a worker writes to that worker pod's log, through ateworker, which wraps each line in an envelope:

```json
{"time":"…","message":"hello","labels":{"ate.atespace":"opencode-agents","ate.actor.name":"luna","ate.actor.uid":"…","ate.actor.container.name":"opencode"}}
```

A lifecycle event, such as `Actor restored`, carries the same labels without a container name.
On GKE the labels sit under `logging.googleapis.com/labels` instead.
ateworker's own records carry flat `ate.*` keys and no envelope, and are not the actor's lines.

`l` on an actor opens the logs view, and `logs.Follow` starts a goroutine that does what `kubectl ate logs actor --follow` does:

1. It reads the actor with `GetActor`.
   When the actor is gone, or its UID differs from the row's, it ends.
   When the actor is not `RUNNING` on a worker pod, it reports `Waiting` and reads the actor again every 2 seconds.
2. It streams the worker pod's log with `Follow` and `Timestamps` set.
   On the first stream from a pod it reads the whole log the kubelet keeps.
   When it reconnects to the same pod, it sets `SinceTime` to the kubelet timestamp of the last line it read, and drops the lines up to that timestamp, since `SinceTime` has second precision.
3. It keeps a line when its labels name the actor's atespace and name, and, when the line has a UID label, the actor's UID, so the lines of an earlier actor of the same name stay out.
4. While it streams, it reads the actor every 2 seconds, and ends the stream when the actor leaves the pod.
   A stream that ends on its own is opened again after 1 second.

It sends lines in batches of at most 256, at least every 50 milliseconds, and cuts a line at 1 MiB.
A failed call is reported as `Retrying`, translated like any backend error, and tried again.
Logs report to no connection monitor source, so a missing `pods/log` grant shows in the logs view and does not mark the Kubernetes backend forbidden.

The view, not the store, holds the lines: the last 10000 lines and markers.
Each event comes back to the update loop as a message tagged with the view's sequence number, and the view asks for the next one, so an event of a view already closed is dropped.
Closing the view stops its follower without waiting for it.

The source and container filters apply to the lines held, so changing them needs no new stream.
Like `kubectl ate logs`, the view leaves out the sandbox runtime's own output, the `_sandbox` container, unless that container is selected.
Times show in UTC.
Every string of a line is sanitized, since an actor writes whatever it likes.

The label keys and `_sandbox` come from Substrate packages other modules cannot import.
`internal/logs/upstream.go` repeats them, each with the upstream name in a trailing comment, and `make check-upstream` fails when one no longer matches.

## Identity

Without `--token-file`, nori mints tokens for the shared `ate-system/ate-client` ServiceAccount through TokenRequest, as `kubectl ate` does.
The token's audience is `api.ate-system.svc`, its requested lifetime is 1 hour, and nori re-mints it after 80% of its lifetime, so a session open for hours never sends an expired token.
The lifetime is the shorter of the requested TTL and the token's own expiry, with a floor of 1 minute so a skewed local clock cannot force a mint on every call.
Every action is then attributed to that shared account, not to the operator, and the header says `as ate-client (shared SA)`.

With `--token-file`, nori reads the file again on every call and acts as whoever the token names.
The file must be a regular file after resolving symlinks, at most 64 KiB, and not `-`.
nori warns at startup when the file is readable or writable by group or others.

The Kubernetes backend acts as the kubeconfig user of the context, which the header shows.

## Terminal text

Every string a server supplies is sanitized before it reaches the terminal.
`termtext.Sanitize` replaces C0 and C1 controls, DEL, invalid UTF-8, bidi controls, and invisible characters with visible escapes such as `\x1b`, `\u202e`, and `\xff`.
Nothing is deleted, and since every escape is printable ASCII, sanitizing twice changes nothing.

Sanitizing happens at a few boundaries:

- the erased `Kind` sanitizes every display string it returns: cells, drill labels, reasons, previews, summaries, and notes;
- `cluster.Translate` sanitizes backend error messages;
- the describe renderer sanitizes every string before YAML encoding and keeps line breaks;
- the header sanitizes the context, the kubeconfig user, and the token path;
- the logs view sanitizes every part of every line, and the follower's messages;
- `main` sanitizes the error it prints on exit.

Identity stays raw.
`Key.Scope`, `Key.Name`, UIDs, drill scopes, nav targets, and action targets use the server's exact strings, so two names that display alike, such as `luna` and `luna` followed by U+200E, stay two rows and an action reaches the selected one.
`Key.String` sanitizes only for display.
`Sanitize` is not injective, because a literal backslash passes through.
Describe map keys use `SanitizeKey`, which also escapes the backslash, so two keys that sanitize alike cannot merge.

The describe view renders protobuf fields marked `debug_redact`, such as `EnvVar.value`, as `[redacted]`, and drops `managedFields` from WorkerPools.

On Unix, nori points file descriptor 2 at a log file under the user cache directory (`nori/stderr-*.log`) while the TUI runs, so an exec credential plugin or a library cannot write over the screen.
On exit it names the log if anything was written, and removes it otherwise.
client-go and gRPC logging is discarded in `Dial`.
