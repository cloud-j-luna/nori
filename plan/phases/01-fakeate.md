# Phase 1: fake ateapi server and fixtures

[Back to milestone 3](../m3-phasing.md)

**Goal.** One importable test server every later package uses.

**Changes.** `internal/fakeate/server.go`, a bufconn `ControlServer` embedding `UnimplementedControlServer`, with page size control and injected faults per method. `testdata/` holds the env-scrubbed capture from kind plus the hand-written state fixtures listed in [testing](../testing.md).

**Data structures.** `Fault{Method string; Code codes.Code; Hang bool}`.

**Verification.** Tests page through a multi-page fixture (including an empty page with a token) with the real generated client, and hit each fault.
