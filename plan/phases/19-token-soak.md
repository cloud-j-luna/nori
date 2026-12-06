# Phase 19: token refresh soak

[Back to milestone 3](../m3-phasing.md)

**Goal.** Prove the token is re-minted and calls keep working after the first token expires.

**Changes.** A `//go:build kind` test only.

**Verification.** `make soak` builds `Clients` with a 10 minute TTL (the TokenRequest minimum), polls `ListActors` for 12 minutes, and asserts at least two mints and success after minute 10. Kept out of `make e2e`.
