// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package logs

// The keys Substrate writes on every actor log line. The packages that
// define them are internal to Substrate, so they are repeated here, and
// make check-upstream fails when one no longer matches the line named in
// its trailing comment.

// Mirrored from go.ate.dev/substrate@v1.0.1/internal/ateattr/ateattr.go.
const (
	atespaceKey      = "ate.atespace"             // AtespaceKey
	actorNameKey     = "ate.actor.name"           // ActorNameKey
	actorUIDKey      = "ate.actor.uid"            // ActorUIDKey
	containerNameKey = "ate.actor.container.name" // ActorContainerNameKey
)

// Mirrored from go.ate.dev/substrate@v1.0.1/internal/actorlog/logger.go.
const (
	labelsKeyPlain = "labels"                        // labelsKeyPlain
	labelsKeyGCE   = "logging.googleapis.com/labels" // labelsKeyGCE
)

// Mirrored from go.ate.dev/substrate@v1.0.1/internal/ocispec/gvisor.go.
const (
	// SandboxContainer names the pseudo-container that carries the
	// sandbox runtime's own output, such as runsc's startup diagnostics.
	SandboxContainer = "_sandbox" // SandboxID
)
