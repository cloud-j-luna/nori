# Phase 13: drills, scope, and nav keys

[Back to milestone 3](../m3-phasing.md)

**Goal.** Structured narrowing.

**Changes.** `Drill` and `Nav` entries in each kind file; scope handling in `ui/nav.go` (`:actors <atespace>`, Enter on an Atespace, `0`, ignored by Workers and WorkerPools).

**Verification.**
- teatest: the template drill does not match `opencode-agent-v2`; `w` is disabled on a suspended actor.
- `make e2e`: from `:workers`, select the `x6cz7` pod and press Enter; assert `atlas` present and `luna` absent, and breadcrumb `workers > actors`.
