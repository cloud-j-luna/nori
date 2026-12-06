# substrate-tui

A k9s-style terminal UI for Substrate.
It shows actors, workers, templates, tags, worker pools, and atespaces live on one screen, lets you drill from one to another, and suspends or resumes an actor behind a confirm dialog.

It targets Substrate v1.0.1.
It lists every kind from the cluster on each refresh and marks whatever it could not refresh as stale.

## Install

substrate-tui needs Go 1.27 or later.
From a checkout, install it into `$GOBIN`:

```sh
go install .
substrate-tui --context kind-kind
```

Or build it in place with `make build`.

## Requirements on the cluster

The kubeconfig context must reach a cluster running Substrate v1.0.1.
Your Kubernetes identity needs to:

- list ClusterTrustBundles, to verify ateapi's serving certificate;
- create tokens for the `ate-system/ate-client` ServiceAccount, unless you pass `--token-file`;
- port-forward to the `ate-system/api` Service, unless you pass `--endpoint`;
- list WorkerPools in every namespace.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `--context` | none, required | The kubeconfig context to use. substrate-tui never falls back to the current context. |
| `--kubeconfig` | `$KUBECONFIG` or `~/.kube/config` | The kubeconfig file. |
| `--refresh` | `2s` | How often every kind is listed. |
| `--token-file` | mint a token for `ate-system/ate-client` | A bearer token for ateapi, read again on every call. |
| `--endpoint` | port-forward to `ate-system/api:443` | Dial ateapi at this address instead. TLS is still verified against `api.ate-system.svc`. |

## Screen

The header shows the context, each backend's state and identity, and a summary of what needs attention.
Its second line shows the atespace scope, the refresh interval, actors and workers by state, and the largest free CPU and memory on any one active worker.
On a narrow terminal the header collapses to one line, and the lowest priority columns hide first.
Below 20 columns, or when the table has no room for one row, the screen says the terminal is too small.

When a backend stops answering, its header segment turns to `unreachable`, the table keeps its last rows, and the title shows how stale they are.
The view recovers on its own once the backend answers again.

## Keys

### Views

| Command | View | Enter |
|---|---|---|
| `:actors`, `:ac` | Actors | describe |
| `:workers`, `:wk` | Workers | actors on this worker |
| `:templates`, `:tpl` | ActorTemplates | actors using this template |
| `:tags` | Tags | describe |
| `:workerpools`, `:pools`, `:wp` | WorkerPools | workers in this pool |
| `:atespaces`, `:as` | Atespaces | actors in this atespace |

`:actors <atespace>` narrows Actors, ActorTemplates, and Tags to one atespace, and `0` clears it.
The scope persists across views; Workers, WorkerPools, and Atespaces ignore it.
`tab` completes a view name in the `:` prompt.

### Everywhere

| Key | Action |
|---|---|
| `enter` | Drill into the selected row, or describe it |
| `d` | Describe the selected row as YAML |
| `/` | Filter rows by text in any column |
| `:` | Switch view |
| `?` | Help for the current view |
| `esc` | Close the dialog or input, clear the filter, or go back |
| `q` | Quit, from the first view with no filter |
| `ctrl+c` | Quit from anywhere |
| `j`, `k`, arrows | Move |
| `ctrl+f`, `ctrl+b`, page keys | Page down and up |
| `g`, `G`, home, end | Top and bottom |
| `h`, `l`, left, right | Scroll a describe view sideways |

### Actors

| Key | Action |
|---|---|
| `ctrl+r` | Resume the selected actor |
| `ctrl+s` | Suspend the selected actor |
| `w` | Go to the actor's worker |

### Workers

| Key | Action |
|---|---|
| `p` | Go to the worker's pool |

## Suspend and resume

`ctrl+r` and `ctrl+s` open a dialog that names the actor.
The resume dialog shows the template's CPU and memory next to the largest free worker, and says so when the actor will not fit, before anything is sent.
Press `enter` or `y` to confirm, and `esc` or `n` to cancel.

Both calls block until the server finishes, for up to 2 minutes.
While one runs, the row shows `Resuming…` or `Suspending…` and the rest of the UI stays usable.
A failure, such as no worker having room, stays in the row's MESSAGE column until the actor changes.

## Caveats

### Shared identity

Without `--token-file`, substrate-tui mints tokens for the shared `ate-system/ate-client` ServiceAccount, as `kubectl ate` does.
Every action is then attributed to that account, not to you.
The header says `as ate-client (shared SA)` so this stays visible.
Pass `--token-file` with your own token to act as yourself.

### No server-side guard on actions

In Substrate v1.0.1, the suspend and resume requests carry only the actor's name, with no version or uid precondition.
substrate-tui reads the actor first and refuses to send the request when it changed since the last refresh, reporting `actor changed, refreshed`.
A change in the moment between that read and the request is not caught.

## Development

```sh
make test            # unit and rendering tests
go test -race ./...  # the same under the race detector
make lint            # golangci-lint and shellcheck
make test-kind       # tests against a live kind cluster
make soak            # token refresh over a 10 minute TTL
```

### End to end

The e2e scripts drive the real binary in tmux and check what it shows against `kubectl ate`.
They need `tmux`, `jq`, and `kubectl`, and build `kubectl-ate` from the pinned Substrate module on first run.
Both refuse to run unless the context points at a local kind API server.
They read `~/.kube/config` and the `kind-kind` context, which `E2E_KUBECONFIG` and `E2E_CONTEXT` override.

`make e2e` is read-only.
It walks every view, the filter, help, drills, describe redaction, the 80x24 and 60x20 layouts, and recovery from a lost port-forward.

`make e2e-mutating` suspends and resumes actors.
It resumes a suspended `opencode-agent` actor when no worker has room and checks the server's error, and it runs a suspend and resume round trip on `mars`.
It records each actor's state first, and on any exit waits for each touched actor to settle and drives it back with `kubectl ate`.
It never touches `atlas`.

Captures with colors land under `artifacts/`.
