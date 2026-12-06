# Phase 11: Templates, Tags, Atespaces

[Back to milestone 3](../m3-phasing.md)

**Goal.** The remaining ateapi kinds.

**Changes.** `kinds/template.go`, `kinds/tag.go`, `kinds/atespace.go` (ACTORS counts through `Lookup`).

**Verification.** One health table test per kind using the hand-written fixtures. `make e2e`: `:tpl` shows both templates `Ready`; the header attention summary reads "all healthy".
