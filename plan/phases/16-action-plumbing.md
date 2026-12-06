# Phase 16: action plumbing

[Back to milestone 3](../m3-phasing.md)

**Goal.** Suspend and resume as tested data-layer operations, before any UI.

**Changes.** `kinds/actor_actions.go` (two `Action`s with version and uid preconditions, response write-back); `store/actions.go` (per-Key `ActionState`, 2 minute deadline).

**Data structures.** `ActionState` is `None | InFlight{action, since} | Failed{action, err, at}`.

**Verification.** `fakeate` tests: ABORTED, ResourceExhausted kept as Failed until state changes, `resumed=false`, a hanging call hitting the deadline with a fake clock, and a second action while in flight rejected.
