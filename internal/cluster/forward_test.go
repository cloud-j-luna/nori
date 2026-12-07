// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// tunnel stands in for a client-go port-forward: a local listener relaying to
// backend, whose death closes the listener and every relayed connection. A
// half-open tunnel accepts connections and never relays them.
type tunnel struct {
	ln       net.Listener
	halfOpen atomic.Bool
	mu       sync.Mutex
	conns    []net.Conn
	killed   bool
	once     sync.Once
}

func openTunnel(t *testing.T, backend string) *tunnel {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tn := &tunnel{ln: ln}
	go func() {
		for {
			local, err := ln.Accept()
			if err != nil {
				return
			}
			if tn.halfOpen.Load() {
				tn.hold(local)
				continue
			}
			remote, err := net.Dial("tcp", backend)
			if err != nil {
				_ = local.Close()
				continue
			}
			if !tn.hold(local, remote) {
				continue
			}
			go func() { _, _ = io.Copy(remote, local); _ = remote.Close() }()
			go func() { _, _ = io.Copy(local, remote); _ = local.Close() }()
		}
	}()
	return tn
}

// hold tracks conns for kill, closing them instead when the tunnel is
// already dead so no relay outlives it.
func (tn *tunnel) hold(conns ...net.Conn) bool {
	tn.mu.Lock()
	defer tn.mu.Unlock()
	if tn.killed {
		for _, c := range conns {
			_ = c.Close()
		}
		return false
	}
	tn.conns = append(tn.conns, conns...)
	return true
}

func (tn *tunnel) port() int { return tn.ln.Addr().(*net.TCPAddr).Port }

func (tn *tunnel) kill() {
	tn.once.Do(func() {
		_ = tn.ln.Close()
		tn.mu.Lock()
		defer tn.mu.Unlock()
		tn.killed = true
		for _, c := range tn.conns {
			_ = c.Close()
		}
	})
}

type tunnels struct {
	t       *testing.T
	backend string
	mu      sync.Mutex
	opened  []*tunnel
	fail    atomic.Bool
}

func newForwarder(t *testing.T) (*forwarder, *tunnels) {
	t.Helper()
	ts := &tunnels{t: t, backend: startControlServer(t)}
	fwd := &forwarder{establish: ts.establish}
	t.Cleanup(fwd.close)
	return fwd, ts
}

// dialAndClose sends the HTTP/2 preface and waits for the server's SETTINGS,
// the same first exchange a gRPC transport makes.
func dialAndClose(t *testing.T, fwd *forwarder) {
	t.Helper()
	c, err := fwd.dial(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := io.WriteString(c, "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != nil {
		t.Fatalf("no reply through the tunnel: %v", err)
	}
}

func (ts *tunnels) establish(context.Context) (int, func(), error) {
	if ts.fail.Load() {
		return 0, nil, errors.New("no ready api pods in ate-system")
	}
	tn := openTunnel(ts.t, ts.backend)
	ts.mu.Lock()
	ts.opened = append(ts.opened, tn)
	ts.mu.Unlock()
	return tn.port(), tn.kill, nil
}

func (ts *tunnels) count() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return len(ts.opened)
}

func (ts *tunnels) last() *tunnel {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.opened[len(ts.opened)-1]
}

func startControlServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	ateapi.RegisterControlServer(srv, ateapi.UnimplementedControlServer{})
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	return ln.Addr().String()
}

func TestForwarderRecoversFromDeadTunnel(t *testing.T) {
	fwd, ts := newForwarder(t)
	if err := fwd.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient("passthrough:///"+apiServerName,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(fwd.dial))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	m := newMonitor(nil, nil)
	control := ateapi.NewControlClient(conn)
	clock := newFakeClock()

	call := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := control.ListActors(ctx, &ateapi.ListActorsRequest{})
		m.Observe(ATEAPI, "actors", err, clock.Now())
		clock.Advance(time.Second)
	}
	awaitLive := func(what string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			call()
			if _, ok := m.State(ATEAPI).(Live); ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: state = %#v, want Live", what, m.State(ATEAPI))
	}

	awaitLive("first call")
	if got := ts.count(); got != 1 {
		t.Fatalf("tunnels = %d, want 1", got)
	}

	ts.last().kill()
	awaitLive("after tunnel death")
	if got := ts.count(); got != 2 {
		t.Fatalf("tunnels after death = %d, want 2", got)
	}

	ts.last().kill()
	ts.fail.Store(true)
	call()
	if d, ok := m.State(ATEAPI).(Degraded); !ok || d.Cause != Unreachable {
		t.Fatalf("state with no tunnel = %#v, want Degraded Unreachable", m.State(ATEAPI))
	}
	ts.fail.Store(false)
	awaitLive("after the api pod returns")
}

func TestForwarderReusesLiveTunnel(t *testing.T) {
	fwd, ts := newForwarder(t)
	dialAndClose(t, fwd)
	dialAndClose(t, fwd)
	if got := ts.count(); got != 1 {
		t.Fatalf("tunnels = %d, want 1", got)
	}
}

func TestForwarderRebuildsOnlyOnRefused(t *testing.T) {
	fwd, ts := newForwarder(t)
	dialAndClose(t, fwd)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fwd.dial(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("dial with canceled ctx = %v, want context.Canceled", err)
	}
	if got := ts.count(); got != 1 {
		t.Fatalf("tunnels after a canceled dial = %d, want 1", got)
	}
	probe, err := dialLocal(context.Background(), ts.last().port())
	if err != nil {
		t.Fatalf("a canceled dial tore the tunnel down: %v", err)
	}
	_ = probe.Close()

	ts.last().kill()
	dialAndClose(t, fwd)
	if got := ts.count(); got != 2 {
		t.Fatalf("tunnels after refused = %d, want 2", got)
	}
}

func TestForwarderClosedRefusesToDial(t *testing.T) {
	fwd, ts := newForwarder(t)
	dialAndClose(t, fwd)
	fwd.close()
	if probe, err := dialLocal(context.Background(), ts.last().port()); err == nil {
		_ = probe.Close()
		t.Fatal("close left the tunnel open")
	}
	if _, err := fwd.dial(context.Background(), ""); !errors.Is(err, errForwarderClosed) {
		t.Fatalf("dial after close = %v, want errForwarderClosed", err)
	}
	if err := fwd.start(context.Background()); !errors.Is(err, errForwarderClosed) {
		t.Fatalf("start after close = %v, want errForwarderClosed", err)
	}
	if got := ts.count(); got != 1 {
		t.Fatalf("tunnels after close = %d, want 1", got)
	}
}

func TestForwarderRebuildsHalfOpenTunnel(t *testing.T) {
	fwd, ts := newForwarder(t)
	dialAndClose(t, fwd)
	ts.last().halfOpen.Store(true)

	c, err := fwd.dial(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if got := ts.count(); got != 1 {
		t.Fatalf("tunnels before the silent connection is noticed = %d, want 1", got)
	}

	dialAndClose(t, fwd)
	if got := ts.count(); got != 2 {
		t.Fatalf("tunnels after a silent connection = %d, want 2", got)
	}
	dialAndClose(t, fwd)
	if got := ts.count(); got != 2 {
		t.Fatalf("tunnels after a healthy connection = %d, want 2", got)
	}
}
