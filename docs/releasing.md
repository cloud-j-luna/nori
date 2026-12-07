# Releasing

This page covers how nori is versioned, what must pass before a release, what the release workflow publishes, how users verify it, and the repository settings the workflows depend on.

## Versions and tags

Releases are SemVer tags on `main`, `vX.Y.Z` for a final release and `vX.Y.Z-rc.N` for a release candidate.
nori stays below 1.0 while its keys and layout may still change.

A tag that contains `-` is a prerelease.
GoReleaser marks it as one (`prerelease: auto`), so it never becomes the latest release, and the Homebrew tap is not updated for it.

Never reuse a version.
proxy.golang.org caches a tag's content permanently, so a moved or recreated tag breaks `go install` for everyone who fetched the first one.
If a pushed tag is wrong, cut the next version.

Release notes are GitHub's generated notes, grouped by the pull request labels in `.github/release.yml`: `breaking`, `feature` or `enhancement`, `bug` or `fix`, and `dependencies`.
A pull request labeled `skip-changelog` is left out.
`.goreleaser.yaml` ignores tags that contain `-` when it looks for the previous tag, so the notes of a final release, and of each of its release candidates, cover everything since the last final release.

`nori --version` reads the Go build info.
A build from a clean tagged checkout, and `go install github.com/cloud-j-luna/nori@<tag>`, both stamp the tag as the version, so one code path serves release archives and `go install`.
The line also shows the VCS revision and time, and `dirty` for a build from a modified tree.

## What gates a release

`.github/workflows/ci.yml` runs on every pull request and every push to `main`:

| Job | Runs |
|---|---|
| `tidy` | `go mod tidy -diff` in the root and every tool module, since a stale `go.sum` breaks `go install` |
| `test` | `make test` |
| `lint` | `make lint` |
| `vuln` | `make vuln` |
| `upstream` | `make check-upstream` |
| `release-dry` | `goreleaser release --snapshot --clean --skip=sign`, then `hack/homebrew/test-render-cask.sh dist` |
| `dco` | On pull requests only, `hack/check-dco.sh` fails any commit without a `Signed-off-by` matching its author |
| `ci-ok` | Fails unless every job above reports `success`, except that `dco` may report `skipped` outside a pull request |

`ci-ok` is the one required check.
`.github/workflows/codeql.yml` and `.github/workflows/scorecard.yml` run CodeQL and OpenSSF Scorecard alongside it, and report to the repository's code scanning alerts rather than gating a merge.
It runs with `if: ${{ !cancelled() }}` and inspects every result, because a gate that only lists the jobs in `needs:` is skipped when one of them fails, and GitHub counts a skipped required check as passing.

The release workflow then accepts a tag only if both of these hold:

- the tagged commit is an ancestor of `origin/main`;
- `hack/require-ci-ok.sh` finds a successful `ci-ok` check run on that exact commit, reported by the GitHub Actions app, from a push run of `.github/workflows/ci.yml` on `main` in this repository.

A check named `ci-ok` from any other workflow, event, branch, fork, or app does not count.

## Cut a release

1. Merge the release commit to `main` and wait for `ci-ok` on its push run.
2. Tag that commit and push the tag:

   ```sh
   git tag v0.1.0 <sha>
   git push origin v0.1.0
   ```

3. Watch the `release` workflow run for the tag.
4. For a final release, check that the `tap` job pushed `Casks/nori.rb` to `cloud-j-luna/homebrew-tap`.

If a job fails, use **Re-run failed jobs** on the same run.
A re-run keeps the tag's identity, and GoReleaser replaces its own failed draft (`replace_existing_draft: true`).
The workflow has no manual trigger, because a run started from a branch would sign with the branch's identity and rebuild different bytes than the tag's run.

## The release workflow

`.github/workflows/release.yml` runs on a pushed `v*` tag.
Its `release` job runs in the `release` environment on `ubuntu-24.04`, with harden-runner in audit mode.
It holds `contents: write`, `checks: read`, `actions: read`, `id-token: write`, `attestations: write`, and `artifact-metadata: write`, and the workflow's default is `contents: read`.

The steps run in this order, so nothing is public before its provenance exists:

1. **Guard.** Require the tag to be on `main` with `ci-ok` green, as described above.
2. **Set up Go without a cache.** The release job restores no cache another workflow could have written.
3. **Build a draft.** GoReleaser, pinned to the version in the workflow, uploads to a draft release:
   - binaries for linux, darwin, and windows on amd64 and arm64, built with `CGO_ENABLED=0`, `-trimpath`, and the commit time as the file time;
   - a tar.gz archive per target, zip on windows, each holding the binary, `LICENSE`, and `README.md`, with fixed owners, modes, and times so a rebuild produces the same bytes;
   - `checksums.txt` with SHA-512 sums;
   - one syft SBOM per archive, as `<archive>.sbom.json`.
4. **Attest provenance.** `actions/attest` signs a build provenance attestation for every file listed in `checksums.txt`.
5. **Attest each SBOM.** One `actions/attest` step per archive attests its SBOM against the archive's SHA-512 digest.
   The steps pass per-archive checksum files instead of paths, because `subject-path` always hashes with SHA-256, and one digest algorithm keeps verification to one command.
6. **Publish.** `gh release edit --draft=false`.

The `tap` job runs after it, for final releases only.
It holds `contents: read` and `attestations: read`, runs in the `release` environment, and runs harden-runner in block mode with an egress allowlist.
[SECURITY.md](../SECURITY.md#release-egress-allowlist) lists the allowed hosts and their limits.

1. **Download and verify.** It downloads the published darwin and linux archives and runs `gh attestation verify` on each, pinned to the release workflow, the tag's ref, and GitHub-hosted runners.
2. **Fetch the template.** It reads `hack/homebrew/nori.rb.tmpl` and `hack/homebrew/render-cask.sh` at the tagged commit through the contents API, which avoids a checkout and keeps `github.com:443` off the allowlist.
3. **Render and push.** `render-cask.sh` writes the SHA-256 of each verified archive into the cask and refuses a version older than the tap already has.
   The job pushes `Casks/nori.rb` to `cloud-j-luna/homebrew-tap` over SSH with the `TAP_DEPLOY_KEY` secret and a pinned host key.
   When the tap already has the same cask, the push is skipped.

The cask template matches GoReleaser's cask output line for line below its header, so GoReleaser itself builds no cask and no build output crosses from one job to the other.
The binary is not signed or notarized for macOS, so the cask carries the `xattr` step that removes the quarantine attribute after install.
`test-render-cask.sh` checks the template on every CI run: each `sha256` matches its archive, no placeholder is left, Homebrew loads the cask when `brew` is installed, an older version is refused, and a tag that would break out of the Ruby string is rejected.

## What users install

| Channel | Command |
|---|---|
| GitHub Releases | Download the archive for the platform from the release page |
| Go | `go install github.com/cloud-j-luna/nori@latest` |
| Homebrew | `brew install cloud-j-luna/tap/nori` |

## Verify a release

Download `checksums.txt` and the archive from the release, then run:

```sh
sha512sum --check --ignore-missing checksums.txt
gh attestation verify nori_<version>_<os>_<arch>.tar.gz --repo cloud-j-luna/nori --digest-alg sha512 \
	--signer-workflow cloud-j-luna/nori/.github/workflows/release.yml --source-ref refs/tags/<tag>
```

The first command proves the archive matches the published sums.
The second proves the release workflow built that archive from that tag.

Homebrew refuses an archive whose SHA-256 differs from the cask's, and the tap job writes those values only after the attestation check passes.
`go install` is covered by the Go checksum database.

## Dependabot

`.github/dependabot.yml` updates Go modules weekly in `/` and in each tool module under `/tools`, with a 7 day cooldown, grouping Kubernetes modules apart from everything else.
It updates GitHub Actions monthly in `/` and `/.github/actions/*`, with the same cooldown, in one group.

Dependabot ignores `go.ate.dev/substrate`.
That pin must match the Substrate version the target cluster runs, and the copied files in `internal/cluster/upstream/` must match it too, so it moves only through the upgrade steps in [development](development.md#copied-upstream-code).

Dependabot does not see the GoReleaser version pinned in `ci.yml` and `release.yml`, so bump both by hand.

## Repository settings

The workflows depend on these settings.

- A `release` environment that only `v*` tags may deploy to, holding the `TAP_DEPLOY_KEY` secret.
- A deploy key with write access on `cloud-j-luna/homebrew-tap`, whose private half is `TAP_DEPLOY_KEY`.
- Read-only default permissions for workflow tokens.
- Dependabot alerts and security updates.
- The release note labels listed under [versions and tags](#versions-and-tags).

On the free plan, GitHub offers rulesets, environment reviewers, and private vulnerability reporting only on public repositories, and verifies attestations on private repositories only with Enterprise.
Once `cloud-j-luna/nori` and `cloud-j-luna/homebrew-tap` are public, complete these steps:

1. Run `hack/github-rulesets.sh` as a repository admin.
   It applies three rulesets and two repository settings:
   - `protect-main` blocks deletion and force pushes on the default branch and requires `ci-ok` from the GitHub Actions app;
   - `protect-release-tags` blocks deletion, updates, and force pushes of `v*` tags;
   - `restrict-release-tag-creation` blocks creating `v*` tags for everyone but repository admins;
   - Actions must be pinned to full commit SHAs;
   - private vulnerability reporting is on, which [SECURITY.md](../SECURITY.md#reporting-a-vulnerability) points reporters at.
2. Confirm the admin bypass.
   The script grants the bypass to `RepositoryRole` actor ID `5`, which it takes to be the built-in admin role.
   Check that the bypass list of `restrict-release-tag-creation` reads **Repository admin** under **Settings**, **Rules**, **Rulesets**.
   If it names another role, correct `actor_id` in the script and run it again.
3. Add the maintainer as a required reviewer on the `release` environment, so every tag waits for approval before the release job runs.
4. Turn on secret scanning with push protection.
5. Open a pull request with one deliberately broken golden, and confirm that `test` and `ci-ok` fail and the merge is blocked.
6. After the first public release, verify one archive with the commands in [verify a release](#verify-a-release), and install with `brew install cloud-j-luna/tap/nori` on a Mac.
