# Phase 14: text filter, Esc order, and help

[Back to milestone 3](../m3-phasing.md)

**Goal.** `/` filtering, the full Esc precedence, and `?`.

**Changes.** `/` input in `ui/prompt.go`; `ui/help.go` built from the same bindings as the footer.

**Verification.** teatest key script walks every Esc rule in order and types `ctrl+r` into the filter without effect. `make e2e`: `/mar` leaves only `mars`.
