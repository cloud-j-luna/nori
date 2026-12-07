// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build kind && soak

package cluster

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// soakTTL is the shortest lifetime TokenRequest accepts.
const soakTTL = 10 * time.Minute

func (c *serviceAccountCreds) currentToken() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

// TestSoakTokenRefresh polls past the first token's expiry without feeding
// the Monitor, so the only way to keep working is the scheduled re-mint.
func TestSoakTokenRefresh(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	c, sa, err := dial(ctx, Config{Kubeconfig: filepath.Join(home, ".kube", "config"), KubeContext: "kind-kind"}, soakTTL)
	cancel()
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	start := time.Now()
	tokens := map[string]bool{sa.currentToken(): true}
	var calls, failures, okAfterExpiry int
	for time.Since(start) < 12*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := c.Control.ListActors(ctx, &ateapi.ListActorsRequest{})
		cancel()
		calls++
		tokens[sa.currentToken()] = true
		elapsed := time.Since(start)
		switch {
		case status.Code(err) == codes.Unauthenticated:
			t.Fatalf("ListActors at %s: %v", elapsed.Round(time.Second), err)
		case err != nil:
			failures++
			t.Logf("ListActors at %s: %v", elapsed.Round(time.Second), err)
		case elapsed > soakTTL:
			okAfterExpiry++
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("%d calls, %d failed, %d mints, %d succeeded after %s", calls, failures, len(tokens), okAfterExpiry, soakTTL)
	if len(tokens) < 2 {
		t.Errorf("minted %d tokens in 12m with a %s TTL, want at least 2", len(tokens), soakTTL)
	}
	if okAfterExpiry == 0 {
		t.Errorf("no ListActors succeeded after the first token expired at %s", soakTTL)
	}
}
