# Phase 18: degraded path, live

[Back to milestone 3](../m3-phasing.md)

**Goal.** Prove recovery from a lost tunnel on the real surface.

**Changes.** An e2e scenario only, plus any fixes it finds.

**Verification.** `make e2e` starts its own `kubectl port-forward` to `svc/api`, runs the TUI with `--endpoint` at it (TLS still verified), kills the port-forward, asserts `stale` and `Unreachable`, restarts it, and asserts `live` again.
