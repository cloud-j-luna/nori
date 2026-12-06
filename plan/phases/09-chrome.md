# Phase 9: header, footer, status line, and screen states

[Back to milestone 3](../m3-phasing.md)

**Goal.** Everything around the table.

**Changes.** `ui/header.go` (context, per-backend state and identity, attention summary, counts, largest free, stale dimming, collision-based collapse); `ui/chrome.go` (footer keys and breadcrumbs, status line with 10s expiry, loading, empty, stale title, and Forbidden states).

**Verification.**
- teatest goldens for each screen state, using `fakeate` faults for stale and Forbidden.
- `make e2e`: the header shows `kind-kind`, `live`, `shared SA`, and largest free `1000m`.
