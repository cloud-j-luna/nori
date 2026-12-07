# Contributing to nori

Thanks for helping improve nori.
This page covers how to propose a change and what a pull request needs to merge.
[docs/development.md](docs/development.md) covers building, testing, and the tooling in depth, and [docs/architecture.md](docs/architecture.md) explains how the code fits together.

By taking part you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
Report security issues privately as [SECURITY.md](SECURITY.md) describes, never in a public issue.

## Before you start

Open an issue first for a new feature, a change to existing behavior, or anything larger than a small fix.
Agreeing on the approach before the code saves you a rewrite.
A typo, a broken link, or a clear bug with an obvious fix can go straight to a pull request.

## Set up

You need Go 1.27 or later and `shellcheck`.
golangci-lint, govulncheck, and actionlint need no install, since `make` runs them through `go tool`.

```sh
make build   # builds ./nori
make test    # unit and golden tests with the race detector
make lint    # golangci-lint, go vet, shellcheck, actionlint, license headers
make vuln    # govulncheck
```

A green `make test`, `make lint`, and `make vuln` locally means a green CI run for those jobs.
The live tests and the end-to-end scripts need a local kind cluster running Substrate, as [docs/development.md](docs/development.md) describes.
CI does not run them, so say in the pull request whether you ran them.

## Making a change

- Keep each pull request to one logical change.
- Add or update tests with the change.
  A fix starts with a test that fails without it.
- A change to what nori renders updates the goldens under `internal/ui/testdata/`.
  Regenerate them with `go test ./internal/ui/ -update` and review every changed golden before you commit, since `-update` accepts whatever the code renders.
- Update the README or `docs/` when the change affects users or contributors.
  In Markdown, put each sentence on its own line.
- Every new Go and shell file starts with the license header, which `make lint` checks:

  ```go
  // Copyright The nori Authors
  // SPDX-License-Identifier: Apache-2.0
  ```

- Do not edit files under `internal/cluster/upstream/`.
  They are copies of Substrate code that `make check-upstream` keeps identical to the pinned version.

## Commits and the DCO

Write commit subjects in the imperative mood, such as "Fix the filter on an empty table", and explain the why in the body.

Every commit must be signed off under the [Developer Certificate of Origin](https://developercertificate.org).
Signing off certifies that you wrote the change or otherwise have the right to submit it under the project's license.
Add the sign-off with `git commit -s`, which appends a line with the name and email of the commit's author:

```
Signed-off-by: Your Name <you@example.com>
```

The `dco` CI job fails a pull request with any commit missing a sign-off that matches its author.
To sign off commits you already made, run `git rebase --signoff main` and force-push the branch.

## Review

A maintainer reviews each pull request.
It merges once the `ci-ok` check passes and the review comments are resolved.
The maintainers listed in [MAINTAINERS.md](MAINTAINERS.md) follow the process in [GOVERNANCE.md](GOVERNANCE.md).

## License

nori is licensed under the [Apache License 2.0](LICENSE).
Contributions are accepted under the same license.
