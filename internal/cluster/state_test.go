// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestClassify(t *testing.T) {
	gr := schema.GroupResource{Group: "ate.dev", Resource: "workerpools"}
	refused := &url.Error{Op: "Get", URL: "https://127.0.0.1:6443", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	tests := []struct {
		name   string
		err    error
		want   Cause
		failed bool
	}{
		{"nil", nil, 0, false},
		{"grpc Unavailable", status.Error(codes.Unavailable, "x"), Unreachable, true},
		{"grpc DeadlineExceeded", status.Error(codes.DeadlineExceeded, "x"), Unreachable, true},
		{"grpc Unauthenticated", status.Error(codes.Unauthenticated, "x"), Unauthenticated, true},
		{"grpc PermissionDenied", status.Error(codes.PermissionDenied, "x"), Forbidden, true},
		{"wrapped grpc PermissionDenied", fmt.Errorf("suspend: %w", status.Error(codes.PermissionDenied, "x")), Forbidden, true},
		{"grpc NotFound answered", status.Error(codes.NotFound, "x"), 0, false},
		{"grpc ResourceExhausted answered", status.Error(codes.ResourceExhausted, "no worker has room"), 0, false},
		{"kube 403", apierrors.NewForbidden(gr, "", errors.New("denied")), Forbidden, true},
		{"kube 401", apierrors.NewUnauthorized("expired"), Unauthenticated, true},
		{"kube 503", apierrors.NewServiceUnavailable("down"), Unreachable, true},
		{"kube 404 answered", apierrors.NewNotFound(gr, "x"), 0, false},
		{"connection refused", refused, Unreachable, true},
		{"deadline", context.DeadlineExceeded, Unreachable, true},
		{"other", errors.New("decode"), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, failed := Classify(tt.err)
			if failed != tt.failed || (failed && got != tt.want) {
				t.Fatalf("Classify = (%v, %v), want (%v, %v)", got, failed, tt.want, tt.failed)
			}
			for _, b := range Backends() {
				got, failed := Classify(Translate(b, tt.err))
				if failed != tt.failed || (failed && got != tt.want) {
					t.Fatalf("Classify(Translate(%s)) = (%v, %v), want (%v, %v)", b, got, failed, tt.want, tt.failed)
				}
			}
		})
	}
}

type recorder struct{ remints atomic.Int32 }

func (r *recorder) remint() { r.remints.Add(1) }

type step struct {
	after   time.Duration
	source  string
	err     error
	want    State
	remints int32
}

var (
	errUnavailable = status.Error(codes.Unavailable, "connection refused")
	errUnauth      = status.Error(codes.Unauthenticated, "token expired")
	errDenied      = status.Error(codes.PermissionDenied, "list denied")
	errNotFound    = status.Error(codes.NotFound, "no actor")
)

func TestMonitorSequences(t *testing.T) {
	t0 := newFakeClock().Now()
	at := t0.Add
	const a, w = "actors", "workers"
	tests := []struct {
		name  string
		steps []step
	}{
		{"connecting until first call", []step{
			{0, a, errNotFound, Live{}, 0},
		}},
		{"unreachable keeps since and recovers", []step{
			{0, a, nil, Live{}, 0},
			{time.Second, a, errUnavailable, Degraded{Unreachable, a, errUnavailable, at(time.Second)}, 0},
			{2 * time.Second, a, errUnavailable, Degraded{Unreachable, a, errUnavailable, at(time.Second)}, 0},
			{3 * time.Second, a, nil, Live{}, 0},
			{4 * time.Second, a, errUnavailable, Degraded{Unreachable, a, errUnavailable, at(4 * time.Second)}, 0},
		}},
		{"unauthenticated re-mints exactly once", []step{
			{0, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{time.Second, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{time.Hour, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
		}},
		{"unauthenticated recovers after re-mint and can re-mint again later", []step{
			{0, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{time.Second, a, nil, Live{}, 1},
			{time.Hour, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, at(time.Hour)}, 2},
		}},
		{"forbidden never re-mints", []step{
			{0, a, nil, Live{}, 0},
			{time.Second, a, errDenied, Degraded{Forbidden, a, errDenied, at(time.Second)}, 0},
			{time.Minute, a, errDenied, Degraded{Forbidden, a, errDenied, at(time.Second)}, 0},
		}},
		{"cause change resets since", []step{
			{0, a, errUnavailable, Degraded{Unreachable, a, errUnavailable, t0}, 0},
			{time.Second, a, errDenied, Degraded{Forbidden, a, errDenied, at(time.Second)}, 0},
		}},
		{"canceled calls are ignored", []step{
			{0, a, nil, Live{}, 0},
			{time.Second, a, context.Canceled, Live{}, 0},
			{2 * time.Second, a, status.Error(codes.Canceled, "x"), Live{}, 0},
			{3 * time.Second, a, errDenied, Degraded{Forbidden, a, errDenied, at(3 * time.Second)}, 0},
			{4 * time.Second, a, fmt.Errorf("poll: %w", context.Canceled), Degraded{Forbidden, a, errDenied, at(3 * time.Second)}, 0},
		}},
		{"one source forbidden stays degraded while another is live", []step{
			{0, a, nil, Live{}, 0},
			{time.Second, w, errDenied, Degraded{Forbidden, w, errDenied, at(time.Second)}, 0},
			{2 * time.Second, a, nil, Degraded{Forbidden, w, errDenied, at(time.Second)}, 0},
			{3 * time.Second, w, errDenied, Degraded{Forbidden, w, errDenied, at(time.Second)}, 0},
			{4 * time.Second, w, nil, Live{}, 0},
		}},
		{"worst cause wins across sources", []step{
			{0, a, errUnavailable, Degraded{Unreachable, a, errUnavailable, t0}, 0},
			{time.Second, w, errDenied, Degraded{Forbidden, w, errDenied, at(time.Second)}, 0},
			{2 * time.Second, w, nil, Degraded{Unreachable, a, errUnavailable, t0}, 0},
		}},
		{"tie goes to the longest failing source", []step{
			{0, w, errUnavailable, Degraded{Unreachable, w, errUnavailable, t0}, 0},
			{time.Second, a, errUnavailable, Degraded{Unreachable, w, errUnavailable, t0}, 0},
			{2 * time.Second, w, nil, Degraded{Unreachable, a, errUnavailable, at(time.Second)}, 0},
		}},
		{"mixed successes do not reset reminted", []step{
			{0, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{time.Second, w, nil, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{2 * time.Second, w, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{3 * time.Second, w, nil, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{4 * time.Second, a, errUnauth, Degraded{Unauthenticated, a, errUnauth, t0}, 1},
			{5 * time.Second, a, nil, Live{}, 1},
			{6 * time.Second, w, errUnauth, Degraded{Unauthenticated, w, errUnauth, at(6 * time.Second)}, 2},
		}},
	}
	for _, tt := range tests {
		for _, translated := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s translated %v", tt.name, translated), func(t *testing.T) {
				monitorSequence(t, t0, tt.steps, translated)
			})
		}
	}
}

// monitorSequence observes steps in order. Translated, each error first goes
// through Translate, as a fetch's does, and the states must not change.
func monitorSequence(t *testing.T, t0 time.Time, steps []step, translated bool) {
	t.Helper()
	var rec recorder
	m := newMonitor(rec.remint, nil)
	m.run = func(f func()) { f() }
	if _, ok := m.State(ATEAPI).(Connecting); !ok {
		t.Fatalf("initial state = %#v", m.State(ATEAPI))
	}
	for i, s := range steps {
		if translated {
			s.err = Translate(ATEAPI, s.err)
			if d, ok := s.want.(Degraded); ok {
				d.Err = Translate(ATEAPI, d.Err)
				s.want = d
			}
		}
		m.Observe(ATEAPI, s.source, s.err, t0.Add(s.after))
		if got := m.State(ATEAPI); got != s.want {
			t.Fatalf("step %d: state = %#v, want %#v", i, got, s.want)
		}
		if got := rec.remints.Load(); got != s.remints {
			t.Fatalf("step %d: remints = %d, want %d", i, got, s.remints)
		}
	}
	if _, ok := m.State(Kube).(Connecting); !ok {
		t.Fatalf("Kube state moved without observations: %#v", m.State(Kube))
	}
}

func TestMonitorBackendsAreIndependent(t *testing.T) {
	var m Monitor
	now := newFakeClock().Now()
	m.Observe(Kube, "workerpools", apierrors.NewForbidden(schema.GroupResource{Resource: "workerpools"}, "", errors.New("denied")), now)
	m.Observe(ATEAPI, "actors", nil, now)
	if d, ok := m.State(Kube).(Degraded); !ok || d.Cause != Forbidden || d.Source != "workerpools" {
		t.Fatalf("Kube state = %#v", m.State(Kube))
	}
	if _, ok := m.State(ATEAPI).(Live); !ok {
		t.Fatalf("ATEAPI state = %#v", m.State(ATEAPI))
	}
}

func TestMonitorConcurrentObserve(t *testing.T) {
	var rec recorder
	m := newMonitor(rec.remint, rec.remint)
	m.run = func(f func()) { f() }
	now := newFakeClock().Now()
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			b := Backends()[i%len(Backends())]
			m.Observe(b, fmt.Sprintf("kind-%d", i%5), errUnauth, now)
			_ = m.State(b)
		})
	}
	wg.Wait()
	if got := rec.remints.Load(); got != int32(len(Backends())) {
		t.Fatalf("remints = %d, want one per backend", got)
	}
}
