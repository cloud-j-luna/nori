# Phase 8: first screen and the e2e harness

[Back to milestone 3](../m3-phasing.md)

**Goal.** The first runnable TUI: the Actors table against kind, and the harness that drives it.

**Changes.** `ui/app.go` (root model, tick, resize, background color request with dark fallback, `ctrl+c`); `ui/table.go` (`lipgloss/table`, Health-colored STATE, attention-then-name sort, column priority, middle truncation, cursor and scroll, conditional MESSAGE column, `↑` marker); `hack/e2e.sh` per [testing](../testing.md).

**Verification.**
- teatest goldens at 120x40 and 80x24, dark and light (light sent as a `BackgroundColorMsg`), fixed clock.
- `make e2e`: preflight passes, the table lists four actors with `atlas` Running.
