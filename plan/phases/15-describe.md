# Phase 15: describe

[Back to milestone 3](../m3-phasing.md)

**Goal.** Live, scrollable, redacted YAML for any row.

**Changes.** `kinds/render.go` (protojson to YAML with `debug_redact` fields replaced; CRD without `managedFields`); `ui/describe.go` (viewport, scroll retention across refresh, close on UID change).

**Verification.**
- Unit: redaction on a template fixture; WorkerPool output has no `managedFields`.
- teatest: scroll position survives a refresh; UID change closes with a note.
- `make e2e`: describe template `opencode-server` in a tall pane, assert `[redacted]` is present and, with `expect-absent`, that the live `OPENCODE_SERVER_PASSWORD` value read through `kubectl ate` is not.
