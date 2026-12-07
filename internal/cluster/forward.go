// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
)

var errForwarderClosed = errors.New("port-forward to ateapi is closed")

// forwarder is gRPC's context dialer for the port-forward. gRPC calls it on
// every reconnect, so the tunnel is rebuilt without rebuilding the ClientConn.
// It rebuilds on two signals. client-go closes the local listener when the
// tunnel's stream dies, so a refused local dial means the tunnel is gone. A
// half-open tunnel keeps its listener, but a connection through it never
// receives a byte; gRPC keepalive or the connect timeout closes that
// connection, and the next dial rebuilds.
type forwarder struct {
	establish func(context.Context) (port int, stop func(), err error)

	mu     sync.Mutex
	port   int
	stop   func()
	gen    int
	silent bool
	closed bool
}

func (f *forwarder) dial(ctx context.Context, _ string) (net.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, errForwarderClosed
	}
	if f.stop != nil && !f.silent {
		conn, err := dialLocal(ctx, f.port)
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return f.track(conn), err
		}
	}
	f.stopLocked()
	if err := f.startLocked(ctx); err != nil {
		return nil, err
	}
	conn, err := dialLocal(ctx, f.port)
	return f.track(conn), err
}

func (f *forwarder) track(conn net.Conn) net.Conn {
	if conn == nil {
		return nil
	}
	return &trackedConn{Conn: conn, gen: f.gen, f: f}
}

func (f *forwarder) connClosed(gen int, received bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if gen == f.gen && !received {
		f.silent = true
	}
}

func (f *forwarder) start(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return errForwarderClosed
	}
	if f.stop != nil {
		return nil
	}
	return f.startLocked(ctx)
}

func (f *forwarder) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.stopLocked()
}

func (f *forwarder) startLocked(ctx context.Context) error {
	port, stop, err := f.establish(ctx)
	if err != nil {
		return err
	}
	f.port, f.stop = port, sync.OnceFunc(stop)
	f.gen++
	f.silent = false
	return nil
}

func (f *forwarder) stopLocked() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
}

func dialLocal(ctx context.Context, port int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

type trackedConn struct {
	net.Conn
	gen      int
	f        *forwarder
	received atomic.Bool
	once     sync.Once
}

func (c *trackedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		c.received.Store(true)
	}
	return n, err
}

func (c *trackedConn) Close() error {
	c.once.Do(func() { c.f.connClosed(c.gen, c.received.Load()) })
	return c.Conn.Close()
}
