# Phase 2: copy upstream dial code

[Back to milestone 3](../m3-phasing.md)

**Goal.** The internal packages we need, copied from v1.0.1 unchanged apart from import paths.

**Changes.** `cluster/upstream/portforward` and `cluster/upstream/clustertrustbundle`, each file with its Apache header and provenance line. `hack/check-upstream.sh` diffs each copy against the v1.0.1 module cache, ignoring import paths.

**Verification.** `make build lint` and `hack/check-upstream.sh` both pass. The script is the lever for future upgrades.
