# Security

## Supported versions

nori is before 1.0.
Only the latest release gets security fixes.
Upgrade to it before reporting an issue against an older one.

## Reporting a vulnerability

Do not open a public issue with vulnerability details.

Report through GitHub private vulnerability reporting: the **Report a vulnerability** button under the repository's **Security** tab.
Include the nori version, the Substrate version, and the steps to reproduce.

## Code owners

The repository has no CODEOWNERS file.
With a single maintainer, enforced code-owner review cannot be satisfied, since GitHub does not let an author approve their own pull request, so the file would only suggest a review that never happens.
Add `.github/CODEOWNERS` back, with the protect-main ruleset requiring code-owner review, once a second maintainer can review.

## Cryptography inventory

Every algorithm nori depends on, whether it resists a quantum adversary, and what it waits on.
Key exchange is the near-term risk, because traffic recorded today can be decrypted later.
Signatures cannot be forged retroactively, so they follow NIST IR 8547, which deprecates quantum-vulnerable public-key algorithms after 2030 and disallows them after 2035.

| Surface | Algorithm today | Post-quantum status | Waits on | Revisit |
|---|---|---|---|---|
| ateapi gRPC key exchange | TLS 1.3 with Go's defaults; negotiates `X25519MLKEM768` | Hybrid post-quantum, shown as `pq` in the header | The ateapi server preferring ML-KEM-1024 for CNSA 2.0 | 2027-06 |
| Kubernetes API key exchange | TLS 1.2 or later with Go's defaults; negotiates `X25519MLKEM768` | Hybrid post-quantum, shown as `pq` in the header | The cluster operator (`--tls-curve-preferences`, Kubernetes 1.36 and later) | 2027-06 |
| ateapi serving certificate | Measured on kind: ECDSA P-256 leaf signed by an Ed25519 CA from the servicedns ClusterTrustBundle | Classical | ML-DSA certificates from the cluster's pod certificate signer; Go supports ML-DSA in TLS | 2027-12 |
| Kubernetes API server certificate | Measured on kind: RSA 2048 leaf signed with SHA-256 by the RSA cluster CA; other clusters vary | Classical | ML-DSA certificates from the cluster PKI | 2027-12 |
| ServiceAccount tokens | Signed by the API server; measured on kind: RS256 (the JWKS at `/openid/v1/jwks`); nori only carries them | Classical | Kubernetes | 2027-12 |
| Release checksums | SHA-512 in `checksums.txt` | Meets CNSA 2.0 | Nothing | 2028-06 |
| Release attestations | Sigstore, ECDSA P-256, over SHA-512 subjects | Classical signature | ML-DSA in cosign v4 and GitHub attestations | 2027-06 |
| Homebrew tap push | SSH from the `ubuntu-24.04` runner with an ed25519 deploy key; key exchange `sntrup761x25519-sha512@openssh.com` | Key exchange hybrid post-quantum (Streamlined NTRU Prime, not a NIST algorithm), signature classical | OpenSSH 9.9 or later on the runner for `mlkem768x25519-sha256`, which github.com already offers; post-quantum SSH signatures | 2027-06 |
| Homebrew cask | `sha256` of each archive in the cask, which Homebrew checks before installing | Classical-strength hash, adequate against preimage attacks | Homebrew | 2028-06 |
| Go module integrity | `go.sum` SHA-256, checksum database signed with Ed25519 | Classical signature | The Go project | 2028-06 |

A unit test fails if nori ever sets `CurvePreferences` or a GODEBUG setting turns ML-KEM off.
`make test-kind` asserts that both connections negotiate a post-quantum group against the developer's local kind cluster; it runs by hand, not in CI, and says nothing about any other cluster.
The header marks a backend `classical kx` in the warning color when its connection falls back to a classical key exchange.

What the header measures:

- For ateapi, every gRPC handshake that completed, passed certificate verification, and negotiated HTTP/2 records its key exchange; a failed handshake records nothing.
- For the Kubernetes API, every response records the key exchange of the connection it arrived on.
- A classical result sticks until nori restarts, so one downgraded replica or proxy stays visible.
- The port-forward's own websocket TLS connection to the API server is not measured. It goes to the same server as the Kubernetes API connection, with the same client TLS settings.
- A kubeconfig whose server is an `http://` URL has no TLS, so the Kubernetes backend shows no marker at all.

Verify a release archive against the checksums and its attestation:

```sh
sha512sum --check --ignore-missing checksums.txt
gh attestation verify nori_<version>_<os>_<arch>.tar.gz --repo cloud-j-luna/nori --digest-alg sha512
```

How the measurements above were taken, on 2026-12-07:

- The ateapi certificate came from nori's own gRPC connection through the port-forward, and its CA from the live servicedns ClusterTrustBundle.
- The Kubernetes API certificate came from `openssl s_client` against the kind API server.
- The SSH key exchange came from `ssh -vv git@github.com` with OpenSSH 9.6p1 (`1:9.6p1-3ubuntu13.20`) in an `ubuntu:24.04` container, the Ubuntu package the runner image ships. github.com offered `mlkem768x25519-sha256` first, but OpenSSH 9.6 does not implement it, so the two settle on `sntrup761x25519-sha512@openssh.com`.

Homebrew downloads each archive from the release and refuses to install it unless its SHA-256 matches the `sha256` in the cask.
The tap job writes those values only after `gh attestation verify` has checked each archive's SHA-512 against the release workflow's provenance attestation.

## Release egress allowlist

The tap job runs with harden-runner's egress policy set to block, and allows only the hosts its steps need: the GitHub API, the release asset host, the attestation bundle store, the two Sigstore TUF repositories, and `github.com:22` for the push.
The allowlist has limits:

- `github.com:22` reaches every repository on GitHub, not just the tap, so it cannot stop a compromised step from pushing to another repository with credentials of its own. The deploy key itself can only write to the tap.
- `api.github.com:443` likewise reaches the whole API.
- harden-runner implicitly allows its own endpoints and the runner's Azure blob storage under a wildcard, which a compromised step could also reach.
- The release job runs in audit mode, not block mode, since GoReleaser and the attestation steps talk to more hosts.
