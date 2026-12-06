# Phase 17: action UI

[Back to milestone 3](../m3-phasing.md)

**Goal.** The operator can resume and suspend safely.

**Changes.** `ui/modal.go` (confirm, fit line, recheck at confirm); action keys and disabled reasons in the footer.

**Verification.**
- teatest with a hanging fake: the row shows `Resuming…` and the rest of the UI stays usable.
- `make e2e-mutating`: resume `mars` and wait for Running; cross-check with `kubectl ate get actor mars`; with `mars` running, open the resume modal on `luna` and assert it says it will not fit, then Esc; suspend `mars` and wait for Suspended.
