// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	authv1 "k8s.io/api/authentication/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type tokenMinter struct {
	clock    *fakeClock
	lifetime time.Duration
	mu       sync.Mutex
	requests []k8stesting.CreateActionImpl
}

func (m *tokenMinter) react(action k8stesting.Action) (bool, runtime.Object, error) {
	create := action.(k8stesting.CreateActionImpl)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, create)
	req := create.GetObject().(*authv1.TokenRequest)
	lifetime := m.lifetime
	if lifetime == 0 {
		lifetime = time.Duration(*req.Spec.ExpirationSeconds) * time.Second
	}
	return true, &authv1.TokenRequest{Status: authv1.TokenRequestStatus{
		Token:               fmt.Sprintf("token-%d", len(m.requests)),
		ExpirationTimestamp: metav1.NewTime(m.clock.Now().Add(lifetime)),
	}}, nil
}

func (m *tokenMinter) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func newTestCreds(t *testing.T, ttl, serverLifetime time.Duration) (*serviceAccountCreds, *tokenMinter, *fakeClock) {
	t.Helper()
	clock := newFakeClock()
	minter := &tokenMinter{clock: clock, lifetime: serverLifetime}
	kube := fake.NewClientset()
	kube.PrependReactor("create", "serviceaccounts", minter.react)
	sa := SharedServiceAccount{Namespace: systemNamespace, Name: clientServiceAccount}
	return newServiceAccountCreds(kube, sa, ttl, clock.Now), minter, clock
}

func authHeader(t *testing.T, c *serviceAccountCreds) string {
	t.Helper()
	md, err := c.GetRequestMetadata(context.Background())
	if err != nil {
		t.Fatalf("GetRequestMetadata: %v", err)
	}
	return md["authorization"]
}

func TestServiceAccountCredsRefreshAt80PercentOfTTL(t *testing.T) {
	creds, minter, clock := newTestCreds(t, time.Hour, 0)

	if got := authHeader(t, creds); got != "Bearer token-1" {
		t.Fatalf("first header = %q", got)
	}
	clock.Advance(48*time.Minute - time.Second)
	if got := authHeader(t, creds); got != "Bearer token-1" {
		t.Fatalf("header before 80%% of TTL = %q, want the cached token", got)
	}
	clock.Advance(time.Second)
	if got := authHeader(t, creds); got != "Bearer token-2" {
		t.Fatalf("header at 80%% of TTL = %q, want a re-minted token", got)
	}
	if got := minter.count(); got != 2 {
		t.Fatalf("TokenRequests = %d, want 2", got)
	}

	req := minter.requests[0]
	if req.GetNamespace() != "ate-system" || req.Name != "ate-client" || req.GetSubresource() != "token" {
		t.Fatalf("TokenRequest target = %s/%s/%s", req.GetNamespace(), req.Name, req.GetSubresource())
	}
	spec := req.GetObject().(*authv1.TokenRequest).Spec
	if len(spec.Audiences) != 1 || spec.Audiences[0] != "api.ate-system.svc" {
		t.Fatalf("audiences = %v", spec.Audiences)
	}
	if *spec.ExpirationSeconds != 3600 {
		t.Fatalf("expirationSeconds = %d", *spec.ExpirationSeconds)
	}
}

func TestServiceAccountCredsHonorServerExpiration(t *testing.T) {
	creds, minter, clock := newTestCreds(t, time.Hour, 10*time.Minute)

	authHeader(t, creds)
	clock.Advance(8*time.Minute - time.Second)
	authHeader(t, creds)
	if got := minter.count(); got != 1 {
		t.Fatalf("TokenRequests before 80%% of the server lifetime = %d, want 1", got)
	}
	clock.Advance(time.Second)
	authHeader(t, creds)
	if got := minter.count(); got != 2 {
		t.Fatalf("TokenRequests at 80%% of the server lifetime = %d, want 2", got)
	}
}

func TestServiceAccountCredsConcurrentCallsMintOnce(t *testing.T) {
	creds, minter, _ := newTestCreds(t, time.Hour, 0)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() { authHeader(t, creds) })
	}
	wg.Wait()
	if got := minter.count(); got != 1 {
		t.Fatalf("TokenRequests = %d, want 1", got)
	}
}

func TestFileTokenCredsRereadPerRPC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	creds := fileTokenCreds(path)
	for _, token := range []string{"first", "second"} {
		if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		md, err := creds.GetRequestMetadata(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got, want := md["authorization"], "Bearer "+token; got != want {
			t.Fatalf("header = %q, want %q", got, want)
		}
	}
	if err := os.WriteFile(path, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.GetRequestMetadata(context.Background()); err == nil {
		t.Fatal("empty token file accepted")
	}
}

func TestFileTokenCredsSizeCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	creds := fileTokenCreds(path)
	if err := os.WriteFile(path, []byte(strings.Repeat("a", maxTokenFileSize)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.GetRequestMetadata(context.Background()); err != nil {
		t.Fatalf("a token at the cap was refused: %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", maxTokenFileSize+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.GetRequestMetadata(context.Background()); err == nil || !strings.Contains(err.Error(), "larger than 64 KiB") {
		t.Fatalf("an oversized token file gave %v", err)
	}
}

func TestServiceAccountCredsInvalidateMintsOnce(t *testing.T) {
	creds, minter, _ := newTestCreds(t, time.Hour, 0)
	authHeader(t, creds)
	creds.invalidate()
	if got := authHeader(t, creds); got != "Bearer token-2" {
		t.Fatalf("header after invalidate = %q", got)
	}
	authHeader(t, creds)
	if got := minter.count(); got != 2 {
		t.Fatalf("TokenRequests = %d, want 2", got)
	}
}

func TestServiceAccountCredsMintFailureCodes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"forbidden", apierrors.NewForbidden(schema.GroupResource{Resource: "serviceaccounts/token"}, "ate-client", errors.New("denied")), codes.PermissionDenied},
		{"unreachable", apierrors.NewServiceUnavailable("down"), codes.Unavailable},
		{"not found", apierrors.NewNotFound(schema.GroupResource{Resource: "serviceaccounts"}, "ate-client"), codes.Unauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kube := fake.NewClientset()
			kube.PrependReactor("create", "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, tt.err
			})
			creds := newServiceAccountCreds(kube, SharedServiceAccount{Namespace: systemNamespace, Name: clientServiceAccount}, time.Hour, newFakeClock().Now)
			_, err := creds.GetRequestMetadata(context.Background())
			if got := status.Code(err); got != tt.want {
				t.Fatalf("code = %v, want %v (%v)", got, tt.want, err)
			}
		})
	}
}

func TestServiceAccountCredsLifetimeClamp(t *testing.T) {
	tests := []struct {
		name           string
		ttl            time.Duration
		serverLifetime time.Duration
		wantRefresh    time.Duration
	}{
		{"server lifetime longer than requested uses the TTL", 30 * time.Minute, 24 * time.Hour, 24 * time.Minute},
		{"server lifetime shorter than requested is honored", time.Hour, 10 * time.Minute, 8 * time.Minute},
		{"skewed clock past expiry floors at one minute", time.Hour, -time.Hour, 48 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creds, minter, clock := newTestCreds(t, tt.ttl, tt.serverLifetime)
			authHeader(t, creds)
			clock.Advance(tt.wantRefresh - time.Second)
			authHeader(t, creds)
			if got := minter.count(); got != 1 {
				t.Fatalf("TokenRequests just before refresh = %d, want 1", got)
			}
			clock.Advance(time.Second)
			authHeader(t, creds)
			if got := minter.count(); got != 2 {
				t.Fatalf("TokenRequests at refresh = %d, want 2", got)
			}
		})
	}
}

func TestServiceAccountCredsCanceledMint(t *testing.T) {
	kube := fake.NewClientset()
	kube.PrependReactor("create", "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, fmt.Errorf("post: %w", context.Canceled)
	})
	creds := newServiceAccountCreds(kube, SharedServiceAccount{Namespace: systemNamespace, Name: clientServiceAccount}, time.Hour, newFakeClock().Now)
	_, err := creds.GetRequestMetadata(context.Background())
	if got := status.Code(err); got != codes.Canceled {
		t.Fatalf("code = %v, want Canceled (%v)", got, err)
	}
	var m Monitor
	m.Observe(ATEAPI, "actors", err, newFakeClock().Now())
	if _, ok := m.State(ATEAPI).(Connecting); !ok {
		t.Fatalf("canceled mint moved state to %#v", m.State(ATEAPI))
	}
}
