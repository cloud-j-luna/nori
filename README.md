# nori

[![ci](https://github.com/cloud-j-luna/nori/actions/workflows/ci.yml/badge.svg)](https://github.com/cloud-j-luna/nori/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/cloud-j-luna/nori/badge)](https://scorecard.dev/viewer/?uri=github.com/cloud-j-luna/nori)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

A terminal UI for [Agent Substrate](https://github.com/agent-substrate/substrate).

![nori showing four actors, two running and two suspended, with both backends live](docs/images/nori.png)

`kubectl ate` answers one question at a time.
nori keeps the whole cluster on one screen and refreshes it every 2 seconds by default, so you can see which actors run, which are suspended, and which workers have room for more.

- Browse actors, workers, actor templates, tags, worker pools, and atespaces.
- Press `enter` to follow the links between them, such as from a worker to the actors on it.
- Press `d` to read any row as YAML.
- Press `l` to follow an actor's logs, across suspends and moves between workers.
- Suspend, resume, revert, or delete an actor, and scale a worker pool.
  Before a resume, a dialog checks that the actor fits on a worker.
- Keep working when the cluster has trouble.
  If a backend stops answering, the table keeps its last rows, marks them stale, and recovers on its own.

nori works with Substrate v1.0.1.

New to Substrate?
An *actor* is one agent instance, and it is the thing you suspend and resume.
A *worker* is a warm pod that runs several actors at once.
An *atespace* groups actors, templates, and tags.
It is Substrate's own namespace, separate from Kubernetes namespaces.
The [Substrate glossary](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/reference/glossary.md) defines the rest.

## Quick start

You need Go 1.27 or later and a kubeconfig context for a cluster that runs Substrate v1.0.1.

From a checkout, install the binary into `$GOBIN` and start it:

```sh
go install .
nori --context kind-kind
```

To build in place instead, run `make build`.

The Actors view opens first.
Some things to try:

- Press `/` and type part of a name to filter the rows.
- Type `:workers` and press `enter` to switch views.
  Then press `enter` on a worker to see its actors.
- Press `?` for every key the current view accepts.
- Press `q` to quit.

## Cluster permissions

Your Kubernetes identity needs permission to:

- list ClusterTrustBundles, to verify the TLS certificate of ateapi;
- create tokens for the `ate-system/ate-client` ServiceAccount, unless you pass `--token-file`;
- port-forward to the `ate-system/api` Service, unless you pass `--endpoint`;
- list WorkerPools in every namespace;
- get `pods/log` in the namespaces of your WorkerPools, for the logs view;
- patch WorkerPools, to scale them;
- list HorizontalPodAutoscalers in the namespaces of your WorkerPools, to scale them.

## Views

Type `:` and a view name to switch views.
`tab` completes the name.

| Command | View | `enter` on a row |
|---|---|---|
| `:actors`, `:ac` | Actors | describe |
| `:workers`, `:wk` | Workers | actors on this worker |
| `:templates`, `:tpl` | ActorTemplates | actors that use this template |
| `:tags` | Tags | describe |
| `:workerpools`, `:pools`, `:wp` | WorkerPools | workers in this pool |
| `:atespaces`, `:as` | Atespaces | actors in this atespace |

To look at one atespace, add its name to the command, as in `:actors opencode-agents`.
The scope applies to Actors, ActorTemplates, and Tags, and it stays when you switch views.
Workers, WorkerPools, and Atespaces always show everything.
Press `0` to see all atespaces again.

## Keys

These keys work in every view:

| Key | Action |
|---|---|
| `enter` | Drill into the selected row, or describe it |
| `d` | Describe the selected row as YAML |
| `/` | Filter rows by text in any column |
| `:` | Switch view |
| `?` | Show help for the current view |
| `esc` | Close the dialog or input, clear the filter, or go back |
| `q` | Quit, from the first view with no filter |
| `ctrl+c` | Quit from anywhere |
| `j`, `k`, arrows | Move |
| `ctrl+f`, `ctrl+b`, page keys | Page down and up |
| `g`, `G`, home, end | Go to the top and bottom |
| `h`, `l`, left, right | Scroll a describe view sideways |

Some views add their own keys:

| View | Key | Action |
|---|---|---|
| Actors | `ctrl+r` | Resume the selected actor |
| Actors | `ctrl+s` | Suspend the selected actor |
| Actors | `ctrl+v` | Revert the selected actor to its last uploaded snapshot |
| Actors | `ctrl+d` | Delete the selected actor |
| Actors | `l` | Follow the actor's logs |
| Actors | `w` | Go to the actor's worker |
| Workers | `p` | Go to the worker's pool |
| WorkerPools | `s` | Scale the selected pool |

## Suspend and resume

Select an actor and press `ctrl+r` to resume it or `ctrl+s` to suspend it.
A dialog names the actor and waits for you to confirm.

The resume dialog compares the CPU and memory of the actor's template with the largest free worker.
If the actor does not fit, the dialog says so before anything is sent.
Resumes you already sent count against the workers first, so the dialog stays right when you resume several actors in a row.

![The resume dialog for opencode-agents/atlas, showing that the template's 1000m and 2.0Gi fit on the largest free worker](docs/images/resume.png)

Press `enter` or `y` to confirm, or `esc` or `n` to cancel.

The footer lists only the actions the selected row allows.
`?` lists them all.

The server can take up to 2 minutes to finish.
Meanwhile the row shows `Resuming…` or `Suspending…`, and the rest of the UI stays usable.
If the call fails, for example because no worker has room, the error stays in the row's MESSAGE column until the actor changes.

## Revert

A crashed actor stays `Crashed` until you revert it.
Select it and press `ctrl+v` to return it to `Suspended` at its last uploaded snapshot, then resume it.
You can also revert a running actor, or a suspended one whose latest snapshot is still on a node.

The dialog names what the revert throws away and the snapshot the actor returns to.
It warns when work is lost, such as everything a running actor did since that snapshot, or a snapshot not uploaded yet.

## Delete

Select an actor and press `ctrl+d`.
The dialog names what goes with the actor, its snapshots and any sandbox it runs, and what stays, such as tags taken from it, which hold their own copies.
To confirm, type the actor's name and press `enter`.
If the actor changed since you saw it, ateapi refuses the delete and nori reports `actor changed, refreshed`.

## Scale a worker pool

Type `:wp`, select a pool, and press `s`.
Type the number of workers and press `enter`.
The dialog says how many workers the change adds or removes.

Scaling down needs care.
Kubernetes picks which worker pods to remove, usually the newest, with no regard for the actors on them.
Substrate does not suspend those actors.
Each gets 30 minutes to be suspended by whatever drives it, and an actor still running after that crashes and loses its work since its last snapshot.
So when any actor runs on the pool, the dialog warns before you confirm.
Suspend those actors first, or make sure the workers Kubernetes removes host none.
If one crashes, revert it with `ctrl+v`.

nori refuses to scale a pool that a HorizontalPodAutoscaler scales, since the autoscaler would undo the change.
Change the autoscaler's bounds instead.
When you may not list autoscalers, nori scales the pool anyway and says it could not check.

## Logs

Select an actor and press `l` to follow its logs.
nori reads them from the log of the worker pod the actor runs on, the same way `kubectl ate logs actor --follow` does.
Each line shows its time in UTC, its container, its level, its message, and its other fields.
Lifecycle events, such as `Actor restored`, show `lifecycle` in place of a container.

The view keeps following the actor:

- When the actor is suspended, the title says so, and new lines show once it runs again.
- When it resumes on another worker, the view reads that worker's log, and a marker line names the pod.
- When it is deleted, the view says so and stops.

A worker pod only keeps the logs of the actors it hosts now.
For the history of an actor across workers, send the worker logs to a log backend, as the [Substrate observability guide](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/guides/observability.md) describes.

| Key | Action |
|---|---|
| `f` | Pause, or follow the newest line again |
| `s` | Show all lines, only container output, or only lifecycle events |
| `c` | Show one container, or all of them |
| `w` | Wrap long lines, or scroll them with `h` and `l` |
| `g`, `G` | Go to the oldest line, or to the newest and follow |
| `esc` | Close the logs |

Scrolling up pauses the view.
The output of the sandbox runtime itself, the `_sandbox` container, shows only when you pick it with `c`.
The view keeps the last 10000 lines.

## Reading the header

The first line of the header shows the kubeconfig context, the state of each backend and who you act as, and a summary of what needs attention.
The second line shows the atespace scope, the refresh interval, actors and workers by state, and the largest free CPU and memory on any one active worker.

On a narrow terminal the header shrinks to one line, and the table hides its lowest priority columns first.
Below 20 columns, or when the table has no room for one row, the screen says the terminal is too small.

When a backend stops answering, its part of the header changes to `unreachable`.
The table keeps its last rows, and its title shows how old they are.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `--context` | none, required | The kubeconfig context to use. nori never falls back to the current context. |
| `--kubeconfig` | `$KUBECONFIG` or `~/.kube/config` | The kubeconfig file. |
| `--refresh` | `2s` | How often every view's data is listed. |
| `--token-file` | mint a token for `ate-system/ate-client` | A bearer token for ateapi, read again on every call. |
| `--endpoint` | port-forward to `ate-system/api:443` | Dial ateapi at this address instead. TLS is still verified against `api.ate-system.svc`. |

## Known limitations

### Actions run as a shared account by default

Without `--token-file`, nori mints tokens for the shared `ate-system/ate-client` ServiceAccount, the same way `kubectl ate` does.
The cluster then records every action as that account, not as you.
The header shows `as ate-client (shared SA)` as a reminder.
To act as yourself, pass `--token-file` with your own token.

### The server does not check versions on actor actions

In Substrate v1.0.1, a suspend, resume, or revert request carries only the actor's name.
The server cannot tell if you acted on an old view of the actor.
To cover most of that gap, nori reads the actor again just before it sends the request.
If the actor changed since the last refresh, nori sends nothing and reports `actor changed, refreshed`.
A change in the short time between that read and the request still gets through.

## Development

```sh
make test            # unit and rendering tests
go test -race ./...  # the same under the race detector
make lint            # golangci-lint and shellcheck
make test-kind       # tests against a live kind cluster
make soak            # token refresh over a 10 minute TTL
```

### End-to-end tests

The e2e scripts run the real binary in tmux and compare what it shows with `kubectl ate`.
They need `tmux`, `jq`, and `kubectl`.
On the first run they build `kubectl-ate` from the pinned Substrate module.
Both scripts refuse to run unless the context points at a local kind API server.
They use `~/.kube/config` and the `kind-kind` context.
Set `E2E_KUBECONFIG` and `E2E_CONTEXT` to use others.

`make e2e` changes nothing in the cluster.
It walks every view, the filter, help, the revert dialog, an actor's logs against `kubectl ate logs`, drills, describe redaction, the 80x24 and 60x20 layouts, and recovery from a lost port-forward.

`make e2e-mutating` suspends and resumes actors.
It tries to resume a suspended `opencode-agent` actor when no worker has room and checks the error from the server.
It also suspends and resumes `mars` once.
In between, once the suspend's snapshot has uploaded, it reverts `mars`, which loses nothing at that point.
That wait can take up to 7 minutes, the default upload delay plus a margin.
It then creates a throwaway `opencode-agent` actor and deletes it, and scales `opencode-workers` up by one worker and back down.
Before the scale down it checks that the newest worker, which Kubernetes removes first, hosts no actor.
When that suspend leaves room for exactly one `opencode-agent`, it resumes `mars` with a one hour refresh and checks that the resume dialog of another suspended `opencode-agent` then says it will not fit, and cancels it.
It records the state of each actor first.
On exit, even after a failure, it waits for each actor it touched to settle and restores it with `kubectl ate`, deletes the throwaway actor if it is still there, and scales the pool back.
It never touches `atlas`.

Both scripts save colored screen captures under `artifacts/`.

## Contributing

Contributions are welcome.
Read [CONTRIBUTING.md](CONTRIBUTING.md) before you open a pull request, and sign off every commit under the DCO.
The project follows the [Code of Conduct](CODE_OF_CONDUCT.md), and [GOVERNANCE.md](GOVERNANCE.md) explains how decisions are made.
Report security issues as [SECURITY.md](SECURITY.md) describes, never in a public issue.

## License

nori is licensed under the [Apache License 2.0](LICENSE).
