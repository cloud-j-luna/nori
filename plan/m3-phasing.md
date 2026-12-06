# Milestone 3: phasing

[Back to overview](overview.md)

Status: revised after interrogation round 1. See [the review log](reviews.md#milestone-3).

## Order

Shared types and the data path land before any screen.
The first screen arrives at phase 8, against the real cluster, and every later phase is checked on the surface the operator uses.
Each phase ends in a green `make test lint`; from phase 8 on, also a green `make e2e` against `kind-kind`.

| Phase | Delivers | Check beyond unit tests |
|---|---|---|
| [0](phases/00-scaffold.md) | Module, flags, Makefile, lint | Missing `--context` errors |
| [1](phases/01-fakeate.md) | Importable fake ateapi server, fixtures | |
| [2](phases/02-copy-upstream.md) | Copied dial packages, drift check | `hack/check-upstream.sh` |
| [3](phases/03-dial.md) | Both clients, refreshing token | `test-kind` lists actors and pool |
| [4](phases/04-connection-state.md) | Connection state fed by every call | |
| [5](phases/05-core-types-actor.md) | Core types, Actor kind | `test-kind` decodes live actors |
| [6](phases/06-worker-kind.md) | Worker kind, headroom | `test-kind` largest free is 1000m |
| [7](phases/07-store.md) | Store, tick, deadlines | |
| [8](phases/08-first-screen.md) | Actors table, e2e harness | Four actors, `atlas` Running |
| [9](phases/09-chrome.md) | Header, footer, status line, states | Header shows context and headroom |
| [10](phases/10-prompt-views.md) | `:` prompt, view stack | `:workers` |
| [11](phases/11-ateapi-kinds.md) | Templates, Tags, Atespaces | Templates `Ready`, "all healthy" |
| [12](phases/12-workerpool-kind.md) | WorkerPools | `opencode-workers 2/2` |
| [13](phases/13-drills-scope.md) | Drills, scope, `w` and `p` | Worker `x6cz7` drills to `atlas` only |
| [14](phases/14-filter-help.md) | `/` filter, Esc order, `?` | `/mar` |
| [15](phases/15-describe.md) | Describe with redaction | Live password value absent |
| [16](phases/16-action-plumbing.md) | Suspend and resume in the data layer | |
| [17](phases/17-action-ui.md) | Confirm modal, fit line | `e2e-mutating` on `mars`, fit check on `luna` |
| [18](phases/18-degraded-live.md) | Lost-tunnel recovery | Kill and restore a harness-owned port-forward |
| [19](phases/19-token-soak.md) | Token refresh proof | `make soak`, 12 minutes |
| [20](phases/20-readme.md) | README, narrow widths | 80x24 and 60x20 |

Phases 0 through 10 are sequential.
After phase 10, phases 11, 12, and 15 are independent of each other.
Phase 16 needs only phase 7.

## Verification

See [testing](testing.md) for the layers and the harness.

- `make test` runs unit and teatest golden tests with a fixed clock, `-count=3 -shuffle=on`, no fixed sleeps.
- `make test-kind` runs the `kind` build tag tests against `kind-kind`.
- `make e2e` drives the real binary in tmux, read-only.
- `make e2e-mutating` runs the action scenarios, with preflight and restore.
- `make soak` runs the token refresh test.

## Implementation guidance

Apply these poteto-mode practices per phase:

- The `how` skill before touching an unfamiliar part of `go.ate.dev/substrate`.
- The architect pattern before phases 5, 7, and 10, which set the shapes later phases build on.
- The `interrogate` skill on the diffs of phases 3, 4, 7, 14, and 16: the dial, the state machine, the store's concurrency, the input and Esc rules, and the only mutations.
- The no-comments pass and deslop over each diff before commit.
- The `unslop` skill over the README.
