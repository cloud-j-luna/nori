// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"slices"

	"google.golang.org/grpc/credentials"
)

// mlkem1024 is the IANA code point for pure ML-KEM-1024, the CNSA 2.0 key
// establishment. crypto/tls has no constant for it.
const mlkem1024 tls.CurveID = 0x0202

var postQuantumGroups = []tls.CurveID{tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, mlkem1024}

// PostQuantum reports whether a negotiated TLS key exchange resists a
// quantum adversary recording the traffic today.
func PostQuantum(id tls.CurveID) bool { return slices.Contains(postQuantumGroups, id) }

// kexRoundTripper reports the key exchange of the TLS connection behind every
// response, so only a connection the API server answered on counts.
type kexRoundTripper struct {
	rt      http.RoundTripper
	observe func(tls.CurveID)
}

func (k kexRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := k.rt.RoundTrip(req)
	if err == nil && resp.TLS != nil {
		k.observe(resp.TLS.CurveID)
	}
	return resp, err
}

// kexCreds reports the key exchange of every ateapi handshake that gRPC
// accepted, read from the completed connection, so a handshake that failed
// verification or ALPN never counts.
type kexCreds struct {
	credentials.TransportCredentials
	observe func(tls.CurveID)
}

func (k kexCreds) ClientHandshake(ctx context.Context, authority string, raw net.Conn) (net.Conn, credentials.AuthInfo, error) {
	conn, info, err := k.TransportCredentials.ClientHandshake(ctx, authority, raw)
	if err != nil {
		return conn, info, err
	}
	if t, ok := info.(credentials.TLSInfo); ok {
		k.observe(t.State.CurveID)
	}
	return conn, info, nil
}

func (k kexCreds) Clone() credentials.TransportCredentials {
	return kexCreds{TransportCredentials: k.TransportCredentials.Clone(), observe: k.observe}
}
