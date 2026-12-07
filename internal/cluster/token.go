// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const tokenTTL = time.Hour

// refreshFraction of a token's lifetime elapses before it is re-minted, so a
// TUI left open for hours never sends an expired token.
const refreshFraction = 0.8

// minTokenLifetime bounds how far a skewed local clock can shrink a token's
// apparent lifetime; without it a clock running ahead of the API server would
// mint on every RPC.
const minTokenLifetime = time.Minute

// serviceAccountCreds mints ateapi bearer tokens for a ServiceAccount through
// TokenRequest and re-mints them before they expire.
type serviceAccountCreds struct {
	client kubernetes.Interface
	sa     SharedServiceAccount
	ttl    time.Duration
	now    func() time.Time

	mu        sync.Mutex
	token     string
	refreshAt time.Time
}

var _ credentials.PerRPCCredentials = (*serviceAccountCreds)(nil)

func newServiceAccountCreds(client kubernetes.Interface, sa SharedServiceAccount, ttl time.Duration, now func() time.Time) *serviceAccountCreds {
	return &serviceAccountCreds{client: client, sa: sa, ttl: ttl, now: now}
}

func (c *serviceAccountCreds) GetRequestMetadata(ctx context.Context, _ ...string) (map[string]string, error) {
	token, err := c.current(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]string{"authorization": "Bearer " + token}, nil
}

func (c *serviceAccountCreds) RequireTransportSecurity() bool { return true }

func (c *serviceAccountCreds) current(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.now().Before(c.refreshAt) {
		return c.token, nil
	}
	issued := c.now()
	seconds := int64(c.ttl / time.Second)
	resp, err := c.client.CoreV1().ServiceAccounts(c.sa.Namespace).CreateToken(ctx, c.sa.Name, &authv1.TokenRequest{
		Spec: authv1.TokenRequestSpec{
			Audiences:         []string{apiServerName},
			ExpirationSeconds: &seconds,
		},
	}, metav1.CreateOptions{})
	if err != nil {
		return "", mintStatus(fmt.Errorf("mint ateapi token for %s/%s: %w", c.sa.Namespace, c.sa.Name, err))
	}
	if resp.Status.Token == "" {
		return "", fmt.Errorf("mint ateapi token for %s/%s: empty token", c.sa.Namespace, c.sa.Name)
	}
	lifetime := c.ttl
	if exp := resp.Status.ExpirationTimestamp.Time; !exp.IsZero() {
		lifetime = max(min(lifetime, exp.Sub(issued)), minTokenLifetime)
	}
	c.token = resp.Status.Token
	c.refreshAt = issued.Add(time.Duration(float64(lifetime) * refreshFraction))
	return c.token, nil
}

// invalidate makes the next RPC mint a fresh token.
func (c *serviceAccountCreds) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshAt = time.Time{}
}

// mintStatus gives a TokenRequest failure the gRPC code of its cause. gRPC
// reports any other per-RPC credentials error as Unauthenticated, which would
// hide a forbidden or unreachable API server behind a re-mint.
func mintStatus(err error) error {
	if errors.Is(err, context.Canceled) {
		return status.Error(codes.Canceled, err.Error())
	}
	code := codes.Unauthenticated
	if cause, ok := Classify(err); ok {
		switch cause {
		case Unreachable:
			code = codes.Unavailable
		case Forbidden:
			code = codes.PermissionDenied
		case Unauthenticated:
		}
	}
	return status.Error(code, err.Error())
}

// maxTokenFileSize is far above any bearer token, and stops a mistaken path
// such as a log or a device from being read on every RPC.
const maxTokenFileSize = 64 << 10

// fileTokenCreds re-reads the token file on every RPC, so a rotated token is
// picked up without restarting.
type fileTokenCreds string

func (c fileTokenCreds) GetRequestMetadata(_ context.Context, _ ...string) (map[string]string, error) {
	b, err := readTokenFile(string(c))
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return nil, fmt.Errorf("bearer token file %q is empty", string(c))
	}
	return map[string]string{"authorization": "Bearer " + token}, nil
}

func (c fileTokenCreds) RequireTransportSecurity() bool { return true }

// readTokenFile reads path, which after resolving symlinks must be a regular
// file: a FIFO would block every RPC, and a device or directory is a mistake.
// The stat before opening keeps a FIFO from blocking the open; the one after
// covers a swap in between.
func readTokenFile(path string) ([]byte, error) {
	if err := requireRegular(path, os.Stat); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read bearer token file %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if err := requireRegular(path, func(string) (os.FileInfo, error) { return f.Stat() }); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxTokenFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read bearer token file %q: %w", path, err)
	}
	if len(b) > maxTokenFileSize {
		return nil, fmt.Errorf("bearer token file %q is larger than %d KiB", path, maxTokenFileSize>>10)
	}
	return b, nil
}

func requireRegular(path string, stat func(string) (os.FileInfo, error)) error {
	fi, err := stat(path)
	if err != nil {
		return fmt.Errorf("read bearer token file %q: %w", path, err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("bearer token file %q is not a regular file", path)
	}
	return nil
}

var errStdinToken = errors.New("--token-file - is not supported: the TUI owns stdin")
