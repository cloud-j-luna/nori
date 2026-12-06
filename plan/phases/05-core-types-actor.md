# Phase 5: core types and the Actor kind

[Back to milestone 3](../m3-phasing.md)

**Goal.** The registry shape, proven on the most important kind.

**Changes.** `kinds/kind.go` holds `Key`, `Row`, `Health`, `Column`, `Drill`, `Nav`, `Action`, `Ctx`, and the generic constructor. `Ctx` reads through a `Lookup` interface defined in `kinds`, which the store implements later, so `kinds` never imports `store`. `kinds/actor.go` holds the Actor columns, health rules, and list with paging and dedupe.

**Verification.**
- Actor health table test, one row per rule, plus an out-of-range enum.
- List against `fakeate` multi-page fixture with a duplicate across pages.
- `make test-kind` decodes the live actors into rows and asserts `atlas` is Ok and `luna` Idle.
