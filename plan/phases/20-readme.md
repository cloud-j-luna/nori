# Phase 20: README and narrow terminals

[Back to milestone 3](../m3-phasing.md)

**Goal.** Ship-ready docs and a final width check.

**Changes.** `README.md` covering install, flags, keys, and the shared identity caveat.

**Verification.** `make e2e` resizes the pane to 80x24 and 60x20 and asserts column hiding and header collapse. The light theme is checked by eye in a real light terminal, since detached tmux does not answer the background query.
