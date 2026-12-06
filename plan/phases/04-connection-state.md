# Phase 4: connection state

[Back to milestone 3](../m3-phasing.md)

**Goal.** Per-backend `Connecting | Live | Degraded{cause, since}`, fed by every call's outcome.

**Changes.** `cluster/state.go` holds the state, `classify(error) Cause`, and `Observe(backend, err)`, which every fetch and action reports to. `Observe` drives redial on `Unreachable` and one re-mint on `Unauthenticated`.

**Verification.** Tests against `fakeate` faults: Unavailable to Degraded and back to Live after redial; Unauthenticated recovers after re-mint; PermissionDenied stays Forbidden without redial; a Kubernetes 403 from the fake clientset maps to Forbidden.
