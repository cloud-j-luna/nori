# Milestone 2: interaction model

[Back to overview](overview.md)

Status: revised after interrogation round 1. See [the review log](reviews.md#milestone-2).

## Goal

Define what the operator sees and presses.
k9s is the precedent, so its conventions win unless Substrate's domain gives a reason to differ.
The core loop is: open the TUI, see at a glance whether anything is wrong, drill into it, and resume or suspend an actor.

## Layout

```
 kind-kind  ateapi ● live as ate-client (shared SA)  kube ● live as kind-kind       ⚠ 1 template failed
 all atespaces  refresh 2s     actors 1 running 3 suspended   workers 2 active   largest free 1000m 2.4Gi
┌─ Actors(all)[4] ────────────────────────────────────────────────────────────────────────────────────┐
│ ATESPACE         NAME    STATE       TEMPLATE         WORKER                              SNAPSHOT  AGE │
│ opencode-agents  atlas   Running     opencode-server  opencode-workers-86d57d44bf-x6cz7   memory    22h │
│ opencode-agents  luna    Suspended   opencode-agent                                       memory ↑  23h │
│ opencode-agents  mars    Suspended   opencode-agent                                       memory    23h │
│ opencode-agents  orion   Suspended   opencode-agent                                       memory    23h │
└─────────────────────────────────────────────────────────────────────────────────────────────────────┘
 actors                         ctrl+r resume  ctrl+s suspend  d describe  w worker  / filter  ? help
 ✓ resumed opencode-agents/luna
```

- **Header, line 1.** The context, then each backend's state and identity. On the right is the attention summary: counts of Failed and Warning rows per kind, or "all healthy".
- **Header, line 2.** The scope and refresh interval, actor counts by state with actions in flight counted apart, worker counts by state, and the largest free CPU and memory on any single ACTIVE worker. A cluster-wide total would hide fragmentation; one worker's headroom is what decides whether a resume fits.
- **Stale header.** When a store entry behind the header is stale, that segment dims and shows its age.
- **Body.** One table titled `Kind(scope)[shown/total]`, followed by the drill filter and the text filter when set.
- **Footer.** Breadcrumbs on the left, the current view's keys on the right.
- **Status line.** The last action result or note. It stays until replaced or for 10s, and keypresses do not clear it.

## Store and views

Milestone 1's freshness model is replaced by one rule: every kind is polled on every tick.
That is six list calls per tick, and the kind cluster answers each in about 40ms.

- The store holds one entry per Kind: rows, generation, fetch time, last error. Each kind has at most one fetch in flight.
- A view is `{Kind, Drill, Text}`. The atespace scope lives on the Model, so it persists across views.
- All three narrowings are client-side filters over the store entry.
- The header, the attention summary, joins, and describe all read the same store, so none of them can be colder than the table.
- No view change cancels or triggers a fetch, apart from the refetch after an action.

Polling everything costs more at large scale.
That cost is accepted for the MVP and noted in the review log.

## Views

| View | Command | Enter | Other keys |
|---|---|---|---|
| Actors | `:actors`, `:ac` | describe | `ctrl+r` resume, `ctrl+s` suspend, `w` go to its worker |
| Workers | `:workers`, `:wk` | Actors on this worker | `p` go to its pool |
| ActorTemplates | `:templates`, `:tpl` | Actors using this template | |
| Tags | `:tags` | describe | |
| WorkerPools | `:pools`, `:wp` | Workers in this pool | |
| Atespaces | `:atespaces`, `:as` | Actors in this atespace | |

- `d` describes the selected row in every view.
- Enter drills to a child view where one exists, and describes otherwise.
- The startup view is Actors across all atespaces.
- The planned Assignments view is cut. Actors filtered by `worker_assignment.worker` shows the same set with state, and needs no extra RPC.
- `w` is disabled for actors with no worker assignment.

## Narrowing

There are three independent narrowings, each shown in the title.

- **Scope** is the atespace. `:actors <atespace>` or Enter on an Atespace sets it, and `0` clears it. It applies to atespaced kinds and is ignored by Workers and WorkerPools. It persists across view switches.
- **Drill** is a structured predicate set by Enter: template ref, pool name, or worker name. It matches the exact field, never a substring. Each drill is a view on the stack, so Esc removes it.
- **Text** is the `/` filter, a case-insensitive substring over every column's cell, including columns hidden by width.

## Input modes and Esc

While the `:` prompt or the `/` input is open, every key goes to that input. That includes `q`, `d`, and the action keys.

Esc takes the first that applies:

1. Close the modal.
2. Close the open prompt or filter input.
3. Clear the applied text filter.
4. Pop the view stack.

`q` quits only from the root view with no filter set. `ctrl+c` quits from anywhere.

## Columns

Each column has a priority.
When the row does not fit, the lowest priority columns hide first; text cells truncate from the middle, keeping the end, so pod suffixes stay visible.
The header collapses to one line when its two sides would collide, not at a fixed width.
State text drops the enum prefix.

- **Actors.** NAME, STATE, MESSAGE, TEMPLATE, WORKER (pod), ATESPACE (hidden when scoped), SNAPSHOT (latest fidelity; `↑` while its upload is pending), AGE. TEMPLATE shows the name, or `atespace/name` when it differs from the actor's atespace. MESSAGE is the crash message or the last action error; the column shows only when some row has one, and ranks just below STATE.
- **Workers.** POD, STATE, ACTORS (`1/1000`), CPU (`1000/1000m`), MEMORY (`2.0/2.4Gi`), POOL, AGE.
- **ActorTemplates.** NAME, GOLDEN (`Ready`, `Building`, `Failed`, `Disabled`), ERROR, CPU, MEMORY, ATESPACE, AGE.
- **Tags.** NAME, STATE, SCOPE, FIDELITY, SOURCE ACTOR, ATESPACE, AGE.
- **WorkerPools.** NAME, READY (`2/2`), RESOLVED, CLASSES, NAMESPACE, AGE.
- **Atespaces.** NAME, ACTORS (`1 running / 4`), AGE.

Columns are listed in priority order.

## Sort and health rendering

- Rows sort by attention first, then by name. Failed and Warning rows float to the top; every other row keeps its name order, so rows do not move while actors change between healthy states.
- There are no sort keys in the MVP.
- The STATE cell is colored by Health and keeps that color on the selected row.
- Colors come from `lipgloss.LightDark`. The background is requested at startup with `tea.RequestBackgroundColor` and the answer arrives as `tea.BackgroundColorMsg`.
- Failed is red, Warning is yellow, Progressing is cyan with a static `◐`, Ok is green, Idle is a muted gray that stays readable on light themes, Unknown is magenta.
- State is always written out, so nothing relies on color alone.
- The table renders through `lipgloss/table`, whose `StyleFunc(row, col)` colors single cells. The `bubbles/table` styles every cell the same way. Cursor and scroll offset are ours.

## Describe

- A full-screen, scrollable YAML view of the object, with keys highlighted.
- Proto objects go through `protojson`, then YAML. Fields marked `debug_redact` (for example `EnvVar.value`) render as `[redacted]`. WorkerPools render without `managedFields`.
- It re-renders when the row's version or the theme changes, and keeps the scroll position. If the row disappears or its UID changes, it closes and notes why in the status line.

## Actions

`SuspendActor` and `ResumeActor` block.
Suspend returns once the snapshot is captured on the node; resume returns once the actor is RUNNING.
The UI is built around that.

- The keys are `ctrl+r` and `ctrl+s`. k9s uses shifted letters for sorting and ctrl for destructive actions, so this matches its muscle memory. k9s binds `ctrl+r` to manual refresh, which this TUI does not need.
- The keys always show in the Actors footer. Pressing one on an actor where it is not allowed writes the reason to the status line ("resume needs Suspended").
- The modal reads `Resume actor opencode-agents/luna?` and shows the template's CPU and memory next to the largest free worker. If it will not fit, the modal says so before the request goes out.
  When the Workers list has not loaded or its last fetch failed, the modal says worker capacity is unknown instead of predicting.
  Enter or `y` confirms, Esc or `n` cancels.
- The modal keeps the row as it was when it opened. On confirm, the state is checked again against the store.
  If the actor was replaced by one with another uid, the modal closes with "actor changed, refreshed" and nothing is sent.
  Otherwise the action runs against the uid and version the operator saw, so any other change answers `ABORTED`.
- The modal closes with a note when its row leaves the view or the table gives way to a screen state such as Forbidden.
- While the request runs, the row shows `Resuming…` or `Suspending…` as Progressing, its actions are disabled, and the rest of the UI stays usable. Each action has a 2 minute deadline.
- The response's `actor` is written to the store at once. `resumed=false` writes "already running" to the status line.
- `ABORTED` writes "actor changed, refreshed" and refetches. Any other failure, such as `ResourceExhausted`, goes to the row's MESSAGE until the actor's state changes (milestone 1).

## States

- **First load.** A centered "loading from kind-kind" line.
- **Empty.** "No actors in opencode-agents" or "No actors", never a blank table.
- **Degraded.** The table keeps the last good rows, the title shows `stale 14s`, and the header shows the backend's cause.
- **Forbidden.** The table area says which call was denied and under which identity.
- **Too small.** Below 20 columns, or with no room for one table row, a single "terminal too small" line replaces the screen.

## Out of scope

Mouse support, sort keys, themes and skins, user config files, custom aliases, plugins, wide mode, and saving view state between runs.
