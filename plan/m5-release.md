# Milestone 5: CI/CD and distribution

[Back to overview](overview.md)

Status: revised after one round of interrogation ([log](reviews.md#milestone-5-plan)). Phases 1, 2, 3, and 5 done locally ([deviations](reviews.md#milestone-5-implementation)); phases 4, 6, and 7 wait.

## Context

nori builds and tests locally, but nothing runs on push, nothing produces a release, and nobody outside this machine can install it.
This plan settles how nori is checked on every change, how a release is cut, and where users get it.

It is grounded in the actual workflow and release files of nine Go CLIs in the CNCF orbit, read on 2026-12-06: k9s, Helm, Flux, Argo CD, kind, stern, kubectx, krew, and upstream Agent Substrate.

## What comparable projects do

| Practice | Who does it | Adopt? |
|---|---|---|
| GoReleaser v2 on tag push | Flux, Argo CD, stern, kubectx, k9s | Yes |
| Hand-rolled release scripts | Helm, kind, krew, Substrate | No; GoReleaser covers more for one maintainer |
| Actions pinned to commit SHAs, per-job permissions | Substrate, Helm, Flux, Argo CD, kind, krew | Yes |
| One aggregated required check that fails when any job fails | Substrate (`e2e-test`) | Yes |
| govulncheck on a schedule and on dependency changes | Helm, Substrate, krew | Yes |
| e2e on kind in GitHub Actions, gVisor lane | Substrate, Flux, Helm, Argo CD | Yes, after a spike (phase 6) |
| Snapshot release build in PR CI | kubectx | Yes |
| Build provenance attestation | Flux, Argo CD | Yes, as the single signature |
| cosign signature on checksums | Flux | No; it repeats the attestation's signature over the same bytes |
| Personal Homebrew tap | k9s, Flux | Yes, at launch |
| homebrew-core formula | k9s, Helm, kind, stern, kubectx, krew, Argo CD | Later; requires notability |
| krew plugin | stern, kubectx | No, unless nori ships as `kubectl nori` |
| release-please or a hand-kept CHANGELOG | none of the nine | No |

## Decisions

### Go and tool versions

- `go.mod` keeps `go 1.27.0` as the minimum for `go install` users and adds `toolchain go1.27.4`, so CI and release binaries build with the latest patch and govulncheck does not flag stale standard library code.
- Developer tools are `tool` directives in `go.mod` (golangci-lint, govulncheck, actionlint, goreleaser), so Dependabot's Go updates keep them current and `go tool <name>` runs the same version everywhere. A golangci-lint built with an older Go refuses a `go 1.27` module; building it from the module avoids that.
- CI calls the Makefile targets, so local runs and CI cannot drift. `make test` gains `-race`.

### CI on every pull request and push to main

One workflow, `ci.yml`.

| Job | Runs | Why |
|---|---|---|
| `tidy` | `go mod tidy -diff` | A stale `go.sum` breaks `go install` for users |
| `test` | `make test` | Unit and golden suite with the race detector, three shuffled runs |
| `lint` | `make lint`, plus `go vet -tags 'kind soak' ./...` | Lint covers the `kind` tag; vet also compiles the soak test |
| `upstream` | `make check-upstream` | The copied dial code must keep matching v1.0.1; works with a cold module cache |
| `release-dry` | `goreleaser release --snapshot --clean --skip=sign`, with syft installed | Compiles every release target and catches config breakage before a tag; replaces a separate cross-build job |
| `ci-ok` | runs `if: ${{ !cancelled() }}` and fails unless every job above reports `success` | A plain `needs:` gate is skipped when a job fails, and GitHub counts a skipped required check as passing |

Every job sets `timeout-minutes`, and caches are saved only from `main`.
The workflow's top-level permissions are `contents: read`.
`.gitattributes` marks goldens `-text`, so a contributor's line-ending settings cannot corrupt them.

### Security

- `govulncheck.yml` runs weekly, on push to `main`, and on pull requests that change `go.mod` or `go.sum`. GitHub disables scheduled workflows after 60 days without repository activity; the push trigger keeps checking while the project is active.
- Dependabot updates Go modules weekly with a cooldown, grouped, and GitHub Actions monthly, grouped.
  It ignores `go.ate.dev/substrate`, because that pin must match the cluster version and moves only with a deliberate `check-upstream` run.
- CodeQL and the OpenSSF Scorecard come later, once the repository is public and has traffic.

### Release

A pushed tag `vX.Y.Z` (or `vX.Y.Z-rc.N`) runs `release.yml` in the GitHub environment `release`, which only `v*` tags may use.
The steps run in this order, so nothing is public before its provenance exists:

1. **Guard.** Fail unless the tagged commit is an ancestor of `main` and `ci-ok` passed on it.
2. **Build as a draft.** GoReleaser at the pinned version builds and uploads to a draft release:
   - linux, darwin, and windows on amd64 and arm64, with `CGO_ENABLED=0` and `-trimpath`;
   - tar.gz archives, zip on windows, each with LICENSE and README, and one `checksums.txt`;
   - one syft SBOM per archive;
   - notes from `changelog.use: github-native` with categories in `.github/release.yml`. The previous tag ignores prereleases, so `v0.1.0`'s notes cover everything since the last final release, not since its rc;
   - `prerelease: auto`, so an rc never becomes "latest";
   - the Homebrew cask written to `dist/` but not uploaded.
3. **Attest.** `actions/attest-build-provenance` with `subject-checksums: dist/checksums.txt`, and `actions/attest-sbom` for the SBOMs. One verification story: `gh attestation verify <archive> --repo cloud-j-luna/nori`.
4. **Publish.** `gh release edit --draft=false`.
5. **Tap.** For final releases only, push the generated cask to `cloud-j-luna/homebrew-tap` with a deploy key held in the `release` environment. A deploy key is scoped to one repository and does not expire, unlike a fine-grained token.

Permissions: `contents: write`, `id-token: write`, `attestations: write`, and `artifact-metadata: write`, on the release job only.
The release job restores no cache another workflow could have written.

There is no manual re-run of the release with a different trigger.
A dispatch from a branch would sign with the branch's identity, rebuild different bytes, and collide with uploaded assets.
GitHub's "re-run failed jobs" keeps the tag's identity; a failed draft is deleted and the run re-run.
A version whose tag was pushed is never reused: proxy.golang.org caches a tag's content permanently, so retagging breaks `go install` for everyone.

### Versioning

- SemVer tags, starting at `v0.1.0-rc.1`. nori stays below 1.0 while its keys and layout may still change.
- Releases come from `main`.
- A tag ruleset on `v*` limits creation to the maintainer and blocks deletion and updates.
- Branch protection on `main` requires `ci-ok`.

### Version reporting

`nori --version` reads `debug.ReadBuildInfo`.
Since Go 1.24 a build from a clean tagged checkout stamps that tag as the main module's version, and `go install ...@v0.1.0` stamps it too, so one code path serves release archives and `go install` alike.
The VCS revision and time come from the same build info.

### Distribution channels

| Channel | When | How users install |
|---|---|---|
| GitHub Releases | Launch | Download the archive for their platform |
| `go install` | Launch | `go install github.com/cloud-j-luna/nori@latest`. An older Go switches toolchains automatically. |
| Homebrew tap, macOS | Launch | `brew install cloud-j-luna/tap/nori` |
| Homebrew on Linux | If asked | A source-built formula in the same tap (`depends_on "go" => :build`) |
| homebrew-core | Once eligible | `brew install nori`, as a formula built from source. Requires 75 stars, 30 forks, or 30 watchers; if the author submits it, 225 stars, 90 forks, or 90 watchers; and a repository older than 30 days. |
| krew | Only if nori also ships as `kubectl-nori` | `kubectl krew install nori` |
| deb, rpm, AUR, Nix, winget | On demand | GoReleaser `nfpms` covers deb and rpm |
| Container image | No | A TUI gains nothing from one |

The cask installs an unsigned binary, so it carries GoReleaser's documented xattr post-install hook unless the maintainer adds Apple notarization.

### CI e2e on kind

Upstream Substrate runs its gVisor e2e lane on kind inside GitHub Actions, so the platform works.
Making nori's harness run there takes more than renaming variables.

- **Install.** Create the kind cluster with Substrate's `hack/create-kind-cluster.sh` from the module-cache copy of the version in `go.mod`, then run that tree's `ate-setup` with `--image-repo ghcr.io/agent-substrate/substrate --image-tag <go.mod version>` and `--sandbox-classes=gvisor`, so nothing builds from source. The version comes from `go.mod`, never repeated in the workflow.
- **Fixture.** `hack/ci-fixture/` holds an atespace, a template with a dummy secret env value, and four actors on a small public image that runs under gVisor, chosen and proven in the spike. It reproduces every invariant the harness checks: an actor that is running, actors that are suspended, a name that `/mar`-style filtering matches uniquely, an untouchable actor, and a template whose secret must be redacted.
- **Harness.** Every hardcoded name in `hack/e2e.sh`, `hack/e2e-lib.sh`, and `hack/e2e-mutating.sh` moves to one file of variables that defaults to the developer's opencode cluster. A strict mode, on in CI, fails any scenario that would otherwise skip. The restore guards stay; CI runs the same path as a developer.
- **Triggers.** Nightly, and on pull requests that touch `ui/`, `kinds/`, `cluster/`, `store/`, `internal/`, `hack/`, `main.go`, `go.mod`, or `go.sum`. A green e2e on the release commit is a precondition for the `v0.1.0` tag.
- **Runner setup.** `tmux` is installed explicitly.

## Phases

Each phase ends in a check that runs on the real artifact.
Phases 4 and 7 are outward-facing and wait for the maintainer's go-ahead.

| Phase | Delivers | Proof |
|---|---|---|
| 1 | LICENSE, `--version` from build info, `toolchain` line, tool directives, `make test -race`, `.gitattributes`, `dist/` ignored, README install section | `./nori --version` from a tagged local build prints the tag; `go tool golangci-lint` runs the pinned version |
| 2 | `ci.yml` with the `ci-ok` gate, `govulncheck.yml`, Dependabot, `.github/release.yml` | actionlint and zizmor pass; every job's command passes locally; the gate logic is exercised by a local `act` run or by inspection of the `needs` results |
| 3 | `.goreleaser.yaml` and `release.yml` | `goreleaser check`; a local snapshot produces every archive, checksums, SBOMs, and the cask file; the darwin arm64 binary prints its version |
| 4 | Outward: create `cloud-j-luna/nori` and `cloud-j-luna/homebrew-tap`, push, branch protection, tag ruleset, `release` environment, tap deploy key | A pull request shows `ci-ok` green; a deliberately broken golden turns it red and blocks merge |
| 5 | Parameterized e2e harness with strict mode | `make e2e` and `make e2e-mutating` still pass against the developer cluster with default variables |
| 6 | Spike, then `e2e.yml` and `hack/ci-fixture/` | The fixture installs and runs on kind locally with published images; the workflow is green on a pull request, and a deliberately broken drill turns it red |
| 7 | Outward: tag `v0.1.0-rc.1`, then `v0.1.0` | rc.1 is a prerelease with attestations and no tap update; `gh attestation verify` passes; `go install ...@v0.1.0-rc.1` works from a clean module cache. `v0.1.0` becomes "latest", the tap points at it, `brew install cloud-j-luna/tap/nori` works on this Mac, and the README commands work as written |

## Open decisions

1. **License.** Apache-2.0, matching Substrate, Kubernetes, and every project surveyed. Phase 1 assumes it.
2. **Repositories.** `github.com/cloud-j-luna/nori`, public, plus `cloud-j-luna/homebrew-tap`. Creating them is phase 4.
3. **macOS signing.** Unsigned with the xattr hook at launch, or an Apple Developer ID with GoReleaser notarization, which needs a paid developer account.
4. **Windows.** Release archives include it; nobody tests the TUI there yet.
5. **CI e2e cost.** A kind cluster with Substrate takes several minutes per run; nightly plus path-filtered pull requests is the proposed balance.
