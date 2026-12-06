# Phase 0: scaffold

[Back to milestone 3](../m3-phasing.md)

**Goal.** An empty, wired module.

**Changes.** `git init`; `go.mod` requiring `go.ate.dev/substrate v1.0.1` and the charm v2 modules; `main.go` parsing `Flags`; `Makefile` (`build`, `test`, `lint`); `.golangci.yml`, with golangci-lint reinstalled under Go 1.27.

**Data structures.** `Flags{Kubeconfig, Context string; Refresh time.Duration; TokenFile, Endpoint string}`.

**Verification.** `make build lint test` passes. `./nori` with no `--context` exits non-zero with the error text.
