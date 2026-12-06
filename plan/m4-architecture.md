# Milestone 4: architecture for extension

[Back to overview](overview.md)

Status: implemented, revised after one round of interrogation ([log](reviews.md#milestone-4-plan)). Deviations are logged under [Milestone 4 implementation](reviews.md#milestone-4-implementation).

## Problem

The MVP works, but extending it means editing core packages, and several mistakes only show up at runtime.

- The kind registry lives in four places: `kinds.All()`, `kinds.ByName`, `store.byID`, and `ui.kindByID`. They can disagree, and `ui.kindByID` indexes `[-1]` when they do.
- A kind's action key silently shadows a global key such as `d` or `/`, because `bindings()` lists kind keys first.
- Drill targets, drill columns, and nav targets exist only inside per-object functions, so nothing can check them before an operator presses Enter.
- Joins across kinds cast `r.Obj.(*ateapi.Actor)` by hand at seven sites, and `Row.Obj` is exported, so any package can add another.
- The header hardcodes Actors, Workers, and both backends; the confirm modal hardcodes resume's fit check; the store imports gRPC to detect a conflict.
- Every new kind capability costs a `Def` field, a `Kind` interface method, and an `erased` wrapper.
- Conventions such as "column 0 is the name", "drop the trailing s", and "hide the column titled WORKER" exist by habit.

## Target

Adding a kind is one file in `kinds/` plus one line in the registry.
Adding an action, with or without a pre-check, touches only its kind's file.
Every structural mistake in a kind definition fails when the registry is built: at startup and in one test.

## Pattern

The organizing pattern is a **validated declarative registry**.
Each kind declares everything about itself as data, and one constructor checks the whole set once.
It is the k9s idea of resources as descriptors, enforced by a constructor instead of by convention.

Four supporting choices make it work in Go.

- **Typed handles for joins.** `Ref[T]` is a kind's ID tagged with its element type, declared in one leaf file that references no definitions. Kinds join through refs, never through each other's `Def`, so there is no initialization cycle. The registry checks that every declared ref resolves to a kind with the matching type, so a mismatch fails at startup.
- **Static declarations for relationships.** Drill and nav targets, the hidden drill column, and column roles are fields, not results of calling a function on a live object. Only the per-object parts (the label, the match) stay functions.
- **One erased struct, not an interface.** `Def[T].Erase()` returns a concrete `Kind` struct with exported metadata and unexported closures. A new capability is one `Def` field and one line in `Erase`.
- **Translation at the boundary.** Backend errors become domain errors in one place, keyed by the kind's declared backend, so `store/` and `ui/` never import gRPC or client-go.

### Layers after the change

```
cluster   connections, connection state, backend error translation
   ^
kinds     kind definitions: columns, health, list and action calls, refs, previews, summaries, registry
   ^
store     entries, fetches, action state
   ^
ui        renders what the registry and store hold; owns the keymap
```

Backend calls stay in each kind's file, next to the definition that needs them; that is the right place for a per-kind adapter.
What changes is that domain rules stop leaking into `ui/` and backend error types stop leaking into `store/` and `ui/`.

## Changes

### 1. Kind becomes a struct, and Row hides its object

- `Kind` is a struct built by `Erase()`: `ID`, `Title`, `Singular`, `Aliases`, `Scoped`, `Backend`, `Columns`, plus unexported closures behind methods (`Cells`, `Health`, `List`, `Describe`, `RunAction`, ...). The `erased[T]` wrapper and the `Kind` interface go.
- `Row.Obj` becomes unexported. Outside `kinds`, the only reader today is describe, which calls `Kind.Describe(Row)` instead. The compiler then forbids casts outside `kinds`.

### 2. Refs, static drills and navs, column roles

- `kinds/refs.go` declares one `Ref[T]` per kind (`ActorsRef`, `WorkersRef`, ...). It references nothing else.
- `RowsOf[U](l Lookup, r Ref[U]) iter.Seq[U]` replaces hand casts in cells, health, and previews. The single type assertion lives inside it.
- `DrillTo[T, U](target Ref[U], hide ColumnID, label func(T) string, match func(T, U) bool) DrillSpec[T]` and `ScopeDrill[T](target Ref[U])` declare drills. `DrillSpec` carries `Target` and `Hide` as plain fields.
- `Nav[T]` gains a static `Target KindID`.
- Columns get `ID ColumnID` and one `Role` field (`RoleName`, `RoleHealth`, `RoleAtespace`, or none), replacing the separate `Health` and `Atespace` flags and the "column 0 is the name" assumption.
- `Def.Singular` replaces trimming `s` off the ID.

### 3. One validated Registry and a static keymap

`kinds.NewRegistry(kinds ...Kind) (*Registry, error)` holds the ordered kinds with maps by ID and alias, and rejects:

- duplicate IDs or aliases;
- a missing required function: Key, UID, Version, List, Health, every column's Cell, every action's Enabled and Run, every nav's Go;
- a drill or nav target that is not registered, or a hidden drill column that the target lacks;
- a declared ref whose kind is missing or whose element type differs;
- duplicate keys within one kind's actions and navs;
- the column rules now living in tests: exactly one health column per kind that has state, unique priorities.

`kinds.Default()` returns the six built-in kinds and panics if they are invalid; one test proves it never does.
`store.New` and `ui.New` take the `*Registry`.
`kinds.All`, `kinds.ByName`, `store.byID`, and `ui.kindByID` are deleted.

`ui/keys.go` gets one static table of global keys, read by both `bindings()` and `ui.New`.
`ui.New` returns `(Model, error)` and rejects any kind key that collides with a global key; `main.go` reports it and exits.

### 4. Backend error translation at one boundary

- `cluster.Translate(backend, err) error` maps a backend's conflict (gRPC `Aborted`, Kubernetes 409) to `cluster.ErrConflict` and every other failure to an error whose text is the backend's plain message.
- `Kind.RunAction` applies it once, using the kind's declared `Backend`. Individual actions do nothing extra.
- The store checks `errors.Is(err, cluster.ErrConflict)` and stores `err.Error()`. `actorMessage` reads the same plain text. `store/` and `ui/` stop importing gRPC.
- The existing `store.ErrChanged` (UID replaced while the modal was open) is renamed `store.ErrReplaced`, so each name means one thing.
- Tests that assert raw gRPC codes (`store/actions_test.go` lines 169, 243, 306; `kinds/actor_actions_test.go` lines 61 to 70) move to `errors.Is` checks. This phase lists them as intended test changes.

### 5. Generic action preview

`Action.Preview func(Ctx, T) Preview` replaces the resume-shaped `Fit`.

- `Preview{Rows [][]string; Verdict Verdict; Reason string}`. Rows are tabular cells, so the modal keeps today's column alignment.
- `Verdict` is `Unknown`, `Proceed`, or `Warn`. `Warn` keeps today's behavior: the modal shows the reason and still lets the operator confirm.
- Resume builds its template and largest-free rows in `kinds/actor_actions.go`; the modal renders any preview the same way.

### 6. Per-kind header summary, iterated backends

- `Def.Summary func(Ctx, []Row) []Segment`, with `Segment{Label, Value string; Tone Tone}` and `Tone` one of `Muted`, `Text`, or a Health. `kinds` stays free of lipgloss; the header maps tones to theme colors.
- The header walks the registry in order, calls each kind's summary, wraps it with that kind's staleness, and drops segments from the end when the line does not fit.
- The header's connection segment iterates `cluster.Backends()` instead of naming both backends.

## Not in this milestone

- **Indexed store entries.** Both reviewers found the dominant per-render cost is computing cells and health over every row, not row lookup. Revisit with a profile from a large cluster, as the scale note in the review log already says.
- **Plugin loading or dynamic registration.** Kinds are compiled in; the registry makes adding one cheap without a loader or a stability promise.
- **Interfaces between layers, an event bus, a table framework.** Each would add indirection without removing a branch.

## How the system gets better

| Concern | Today | After |
|---|---|---|
| Add a kind | Edit kind.go, registry.go, a test, maybe header or modal | One file plus one registry line |
| Add a kind capability | `Def` field, interface method, wrapper | `Def` field and one line in `Erase` |
| Add an action with a pre-check | New `Fit` fields and modal branches | One `Preview` function in the kind's file |
| Add a Kubernetes action | Conflict undetected; row sticks as failed | Translated once; store unchanged |
| Key collision, bad drill or nav target, wrong join type | Silent override or runtime panic | Startup error and a failing registry test |
| Casting objects outside `kinds` | Possible anywhere | Compiler error: `Row.obj` is unexported |
| Reading the UI | Domain rules in header and modal | UI renders declarations |

## Phases

Subtraction first: phase 1 deletes the interface and the exported object before anything new depends on them.
Each phase is one commit or a short stack, green on `make test lint test-kind e2e` before the next.

| Phase | Delivers | Proof |
|---|---|---|
| 1 | `Kind` struct, unexported `Row.obj`, `Kind.Describe` | All goldens and e2e unchanged; `go vet` finds no `Obj` use outside `kinds` because it no longer compiles |
| 2 | Refs, `RowsOf`, static drills and navs, column `ID` and `Role`, `Singular` | Goldens unchanged; no type assertion on row objects outside `RowsOf` and `Erase` |
| 3 | `Registry` with validation, deleted lookups, static keymap, `ui.New` error | One table test with a bad fixture per rejection rule; a registry missing a nav's target fails construction; a kind binding `d` fails `ui.New` |
| 4 | `cluster.Translate`, `ErrConflict`, `ErrReplaced` | `store/` and `ui/` import no gRPC package; a fake Kubernetes action returning 409 refetches like ABORTED; the listed test edits only |
| 5 | `Preview` | Modal goldens unchanged for resume; a fixture action renders its own rows with no modal change |
| 6 | `Summary`, iterated backends | Header goldens unchanged; a fixture kind contributes a segment with no header change |

## Verification

Behavior does not change.
Every golden, unit test, and e2e assertion passes untouched through all phases, except the error assertions phase 4 names.
`make e2e-mutating` runs once at the end, because phases 4 and 5 touch the action path.
