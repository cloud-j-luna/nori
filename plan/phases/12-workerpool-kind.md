# Phase 12: the WorkerPool kind

[Back to milestone 3](../m3-phasing.md)

**Goal.** The one CRD kind.

**Changes.** `kinds/workerpool.go` reads `Resolved` per sandbox class through the typed clientset.

**Verification.** Health table test with the fake clientset, including `Resolved` false and zero replicas. `make e2e`: `:pools` shows `opencode-workers` `2/2`.
