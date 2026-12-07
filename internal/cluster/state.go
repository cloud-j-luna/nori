// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

var grpcCauses = map[codes.Code]Cause{
	codes.Unavailable:      Unreachable,
	codes.DeadlineExceeded: Unreachable,
	codes.Unauthenticated:  Unauthenticated,
	codes.PermissionDenied: Forbidden,
}

// Classify reports which connection failure err is. It returns false for nil
// and for errors that prove the backend answered, such as NotFound.
func Classify(err error) (Cause, bool) {
	if err == nil {
		return 0, false
	}
	if s, ok := status.FromError(err); ok {
		cause, failed := grpcCauses[s.Code()]
		return cause, failed
	}
	switch {
	case apierrors.IsForbidden(err):
		return Forbidden, true
	case apierrors.IsUnauthorized(err):
		return Unauthenticated, true
	case apierrors.IsServiceUnavailable(err), apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return Unreachable, true
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) {
		return Unreachable, true
	}
	return 0, false
}

func canceled(err error) bool {
	return errors.Is(err, context.Canceled) || status.Code(err) == codes.Canceled
}

// severity orders causes for picking a backend's worst outcome.
var severity = map[Cause]int{
	Unreachable:     1,
	Unauthenticated: 2,
	Forbidden:       3,
}

// outcome is one source's latest result. A zero cause is live.
type outcome struct {
	cause Cause
	err   error
	since time.Time
}

type backendState struct {
	sources  map[string]outcome
	reminted bool
}

// Monitor tracks each backend's State from the outcome of every call and
// drives one token re-mint on Unauthenticated. Unreachable recovers through
// the forwarder and gRPC's own reconnect; Forbidden needs the operator.
//
// Each source, such as one kind's fetch, keeps its own latest outcome, so one
// kind succeeding cannot hide another kind being denied.
type Monitor struct {
	mu       sync.Mutex
	backends map[Backend]*backendState
	kex      map[Backend]tls.CurveID
	remint   map[Backend]func()
	// run starts a recovery action. Recovery can block on a token being
	// minted, and Observe is called from the UI loop.
	run func(func())
}

func newMonitor(ateRemint, kubeRemint func()) *Monitor {
	return &Monitor{
		remint: map[Backend]func(){ATEAPI: ateRemint, Kube: kubeRemint},
		run:    func(f func()) { go f() },
	}
}

// setRemint sets how b recovers from Unauthenticated. Dial sets it after the
// monitor already observes calls, so it takes the lock.
func (m *Monitor) setRemint(b Backend, remint func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.remint[b] = remint
}

// Observe records the outcome of one call to b made on behalf of source. A
// canceled call says nothing about the backend and is ignored.
func (m *Monitor) Observe(b Backend, source string, err error, now time.Time) {
	if err != nil && canceled(err) {
		return
	}
	if action := m.transition(b, source, err, now); action != nil {
		m.run(action)
	}
}

func (m *Monitor) transition(b Backend, source string, err error, now time.Time) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.backends == nil {
		m.backends = map[Backend]*backendState{}
	}
	st := m.backends[b]
	if st == nil {
		st = &backendState{sources: map[string]outcome{}}
		m.backends[b] = st
	}
	cause, failed := Classify(err)
	if !failed {
		st.sources[source] = outcome{}
		if worst(st.sources) == nil {
			st.reminted = false
		}
		return nil
	}
	since := now
	if prev := st.sources[source]; prev.cause == cause {
		since = prev.since
	}
	st.sources[source] = outcome{cause: cause, err: err, since: since}
	if cause == Unauthenticated && !st.reminted {
		st.reminted = true
		return m.remint[b]
	}
	return nil
}

func (m *Monitor) State(b Backend) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.backends[b]
	if st == nil {
		return Connecting{}
	}
	if d := worst(st.sources); d != nil {
		return *d
	}
	return Live{}
}

// ObserveKeyExchange records the key exchange of one successful TLS
// connection to b. A classical one sticks, so a downgraded replica or proxy
// among post-quantum ones stays visible. Zero, which a connection without a
// key exchange such as a resumed TLS 1.2 session reports, says nothing and is
// ignored.
func (m *Monitor) ObserveKeyExchange(b Backend, id tls.CurveID) {
	if id == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kex == nil {
		m.kex = map[Backend]tls.CurveID{}
	}
	if prev, ok := m.kex[b]; ok && !PostQuantum(prev) {
		return
	}
	m.kex[b] = id
}

// KeyExchange returns what ObserveKeyExchange kept for b, or zero before the
// first handshake.
func (m *Monitor) KeyExchange(b Backend) tls.CurveID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kex[b]
}

// worst returns the most severe failing source, the longest failing on a tie,
// or nil when every source is Live.
func worst(sources map[string]outcome) *Degraded {
	var best *Degraded
	for name, o := range sources {
		if o.cause == 0 {
			continue
		}
		d := Degraded{Cause: o.cause, Source: name, Err: o.err, Since: o.since}
		if best == nil || worse(d, *best) {
			best = &d
		}
	}
	return best
}

func worse(a, b Degraded) bool {
	if sa, sb := severity[a.Cause], severity[b.Cause]; sa != sb {
		return sa > sb
	}
	if !a.Since.Equal(b.Since) {
		return a.Since.Before(b.Since)
	}
	return a.Source < b.Source
}
