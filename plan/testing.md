# Testing

[Back to milestone 3](m3-phasing.md)

## Layers

| Layer | Tool | Proves |
|---|---|---|
| Health rules, columns, redaction | Go table tests | Pure mapping from objects to rows |
| Client path, pagination, faults | `internal/fakeate`, a bufconn `ControlServer` | Real gRPC client behavior without a cluster |
| CRD reads | generated fake clientset | WorkerPool mapping |
| Rendering and keys | `teatest/v2` goldens with a fixed clock | Layout at fixed sizes and themes, key scripts |
| Dial, auth, live decoding | `//go:build kind` tests | The copied dial and our types against v1.0.1 |
| The product | `hack/e2e.sh` in tmux | The binary works as an operator uses it |

No control skill exists here for driving TUIs, so `hack/e2e.sh` is that lever.

## The tmux harness

`hack/e2e.sh` is a standalone script, linted with shellcheck.

Preflight, before any step:

- The context's API server must be a local kind endpoint (`127.0.0.1` or `localhost`). Anything else aborts.
- Actors `luna`, `mars`, `orion`, and `atlas` must exist.
- The kind cluster is shared and its actors change state, so read-only steps assert no fixed baseline. They compare each actor's state and worker in the TUI with `kubectl ate` read at the same moment, and retry while either side is mid-transition.

Steps:

- A tmux session with a unique name and a fixed size, killed by a trap on any exit.
- `send <keys>`, `expect <text> [timeout]`, and `expect-absent <text>`. `expect` polls `tmux capture-pane -p` until the text appears or times out. `expect-absent` checks one full capture after the screen settles. There are no fixed sleeps.
- Each step saves its capture with colors under `artifacts/e2e/`.
- Cross-checks use `kubectl ate` against the same context, so the TUI is compared with an independent client.
- Secret values read for absence checks are held in shell variables and reach `grep` through a pipe, never its arguments.
- While a secret could be on screen, waits save no capture on timeout. The absence check runs on one settled capture, and only that checked capture is saved.

Mutating scenarios (`make e2e-mutating`):

- They record each touched actor's starting state.
- The restore trap waits up to 2 minutes for a non-transitional state, then drives the actor back to its starting state through `kubectl ate`. Suspend writes a new snapshot, so the restored cluster is equivalent, not identical.
- Live assertions check end states only. Transitional rendering such as `Resuming…` is covered in teatest with a hanging fake.

## Fixtures

- A one-off capture from kind with `kubectl ate get ... -o json`, env values scrubbed, under `testdata/`.
- Hand-written fixtures for states the cluster does not show: a CRASHED actor, DRAINING and UNAVAILABLE workers, a template with `error_message`, golden disabled, a tag without a snapshot, a pool with `Resolved` false, a template named `opencode-agent-v2` for exact-match drills, and a multi-page list with an empty page and a duplicate.
