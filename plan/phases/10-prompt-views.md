# Phase 10: command prompt and view stack

[Back to milestone 3](../m3-phasing.md)

**Goal.** `:` switches views; Enter and Esc push and pop.

**Changes.** `ui/nav.go` (`View{Kind, Scope, Drill, Text}`, stack, breadcrumbs); `ui/prompt.go` (`:` input with completion, capturing all keys while open; `q` only at root).

**Verification.** teatest: `:wk` switches to Workers; `q` typed in the prompt does not quit; Esc closes the prompt before popping. `make e2e`: `:workers` shows both worker pods.
