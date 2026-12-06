# Phase 6: the Worker kind

[Back to milestone 3](../m3-phasing.md)

**Goal.** The second pulse kind and the headroom calculation.

**Changes.** `kinds/worker.go` holds columns, health rules, and `LargestFree(workers)` over ACTIVE workers.

**Verification.** Health table test with UNAVAILABLE, DRAINING, and ACTIVE fixtures; `LargestFree` with one full and one empty worker. `make test-kind` asserts largest free is 1000m and 2496Mi on the live cluster.
