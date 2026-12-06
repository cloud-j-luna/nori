# nori MVP plan

Status: the MVP (milestones 1 to 3) and the architecture work ([milestone 4](m4-architecture.md)) are implemented. Every milestone went through interrogation ([log](reviews.md)).
The project and binary are `nori`, renamed from `substrate-tui` on 2026-12-06.

## Context

Operating Substrate today means looping `kubectl ate get actors -A` and `kubectl ate get workers` in a `watch`.
The opencode-substrate notes list the pain this causes.
Capacity errors (`ResourceExhausted: no worker has room for the actor`) are invisible until a resume fails.
Golden snapshot failures only show up in logs or the template `ERROR` column.
Actor logs need `| jq -r .message`.
Wrong-kubeconfig mixups happen because the ambient context is `cosyn`, not `kind-kind`.

A k9s-style TUI shows the whole system live, on one screen, with drill-down.
The MVP makes the core primitives and their states visible and lets the operator suspend or resume an actor.

## Scope

In:

- Live tables for Atespaces, Actors, ActorTemplates, Tags, Workers, and WorkerPools.
- Drill-down from a Worker to its actor assignments, and from an Actor to its worker.
- A describe view (full YAML) for any row.
- Suspend and resume an actor, behind a confirm dialog.
- Explicit kubeconfig and context selection, shown in the header at all times.

Out, explicitly:

- Every other mutation (create, delete, revert, tag, drain, egress edits).
- Logs, exec, and proxy.
- ExternalVolumes, CsiDrivers, AccessPolicies, SandboxConfigs, CSIDriverConfigs.
- Context switching inside the running TUI.
- Upstreaming into `substrate/`.

## Constraints

- Lives at `substrate-playground/nori/` as its own Go module and git repo.
- Requires the published `go.ate.dev/substrate v1.0.1`, matching the cluster, with no `replace`.
  A probe confirmed it builds with bubbletea v2.2.0 (`charm.land/bubbletea/v2`), the ateapi stubs, and the CRD clientset.
- `internal/ateclient` and the internal packages it uses are not importable, so the dial logic is copied from the v1.0.1 tag (see milestone 1).
- ateapi has no Watch RPC. Freshness comes from polling.
- Primary target is the local kind cluster (`~/.kube/config`, context `kind-kind`), which runs Substrate v1.0.1 with real opencode actors.

## Milestones

1. [Foundation: domain model and data layer](m1-foundation.md)
2. [Interaction model: screens, navigation, keys, actions](m2-interaction.md)
3. [Phasing and verification](m3-phasing.md), with [testing](testing.md)
