# Phase 3: dial both backends

[Back to milestone 3](../m3-phasing.md)

**Goal.** Typed clients for ateapi and Kubernetes from one explicit context, reaching kind.

**Changes.** `cluster/dial.go` (kubeconfig with required context, port-forward or `--endpoint`, TLS verified before the token, round-robin for `--endpoint`); `cluster/token.go` (refreshing `PerRPCCredentials`, TTL and clock injected through the constructor; `--token-file` re-read per RPC).

**Data structures.** `Clients{Control; Ate; Identity}`; `Identity` is `SharedServiceAccount{name} | TokenFile{path}`.

**Verification.**
- Unit: token re-mints at 80% of TTL with a fake clock.
- `make test-kind` (`//go:build kind`): dial `kind-kind`, assert the four actors and pool `opencode-workers` list.
