# Phase 7: store and tick

[Back to milestone 3](../m3-phasing.md)

**Goal.** Every kind refreshes each tick into one store that implements `kinds.Lookup` and reports to `cluster.Observe`.

**Changes.** `store/store.go` (entries, pure update, `Lookup`); `store/fetch.go` (one `tea.Cmd` per Kind with a 5s deadline).

**Data structures.** `Entry{Rows; Gen; FetchedAt; Err; InFlight}`.

**Verification.** Tests with a fixed clock:
- An out-of-order response is dropped and still clears `InFlight`.
- A tick during a fetch skips that Kind.
- A hanging fetch times out, keeps its rows, is marked stale, and reports `Unreachable`.
- An action write racing a poll keeps the newer generation.
