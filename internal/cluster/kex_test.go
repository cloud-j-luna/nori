// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	certsv1 "k8s.io/api/certificates/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func testBundlePEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestServerTLSConfigKeepsPostQuantumDefaults(t *testing.T) {
	kube := fake.NewClientset(&certsv1.ClusterTrustBundle{
		ObjectMeta: metav1.ObjectMeta{Name: "live", Labels: map[string]string{"podcert.ate.dev/canarying": "live"}},
		Spec:       certsv1.ClusterTrustBundleSpec{SignerName: serviceDNSSignerName, TrustBundle: testBundlePEM(t)},
	})
	kube.Resources = []*metav1.APIResourceList{{
		GroupVersion: certsv1.SchemeGroupVersion.String(),
		APIResources: []metav1.APIResource{{Name: "clustertrustbundles"}},
	}}
	cfg, err := serverTLSConfig(context.Background(), kube, apiServerName)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CurvePreferences != nil {
		t.Fatalf("CurvePreferences = %v; nil keeps Go's post-quantum hybrid defaults", cfg.CurvePreferences)
	}
	if cfg.MinVersion != tls.VersionTLS13 {
		t.Fatalf("MinVersion = %#x, want TLS 1.3", cfg.MinVersion)
	}
}

func TestPostQuantum(t *testing.T) {
	for id, want := range map[tls.CurveID]bool{
		tls.X25519MLKEM768:     true,
		tls.SecP256r1MLKEM768:  true,
		tls.SecP384r1MLKEM1024: true,
		mlkem1024:              true,
		tls.X25519:             false,
		tls.CurveP256:          false,
		tls.CurveP384:          false,
		0:                      false,
	} {
		if got := PostQuantum(id); got != want {
			t.Errorf("PostQuantum(%v) = %t, want %t", id, got, want)
		}
	}
}

func TestKexRoundTripperObservesHandshake(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	m := &Monitor{}
	rt := kexRoundTripper{rt: srv.Client().Transport, observe: func(id tls.CurveID) { m.ObserveKeyExchange(Kube, id) }}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := m.KeyExchange(Kube); got != tls.X25519MLKEM768 {
		t.Fatalf("observed %v, want Go's default X25519MLKEM768", got)
	}
	if got := m.KeyExchange(ATEAPI); got != 0 {
		t.Fatalf("ateapi observed %v before any handshake", got)
	}
}

func TestClassicalKeyExchangeSticks(t *testing.T) {
	m := &Monitor{}
	for _, id := range []tls.CurveID{tls.X25519MLKEM768, tls.X25519, tls.X25519MLKEM768} {
		m.ObserveKeyExchange(ATEAPI, id)
	}
	if got := m.KeyExchange(ATEAPI); got != tls.X25519 {
		t.Fatalf("KeyExchange = %v, want the classical X25519 to stick", got)
	}
	m.ObserveKeyExchange(Kube, tls.X25519MLKEM768)
	m.ObserveKeyExchange(Kube, tls.SecP384r1MLKEM1024)
	if got := m.KeyExchange(Kube); got != tls.SecP384r1MLKEM1024 {
		t.Fatalf("KeyExchange = %v, want the latest post-quantum group", got)
	}
}

// testServerCert returns a CA pool and a serving certificate for name signed
// by that CA.
func testServerCert(t *testing.T, name string) (*x509.CertPool, tls.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return pool, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// handshake runs ateapi's client credentials against a TLS server with cfg
// and returns the client's error.
func handshake(t *testing.T, pool *x509.CertPool, cfg *tls.Config, mon *Monitor) error {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_ = c.(*tls.Conn).HandshakeContext(t.Context())
		_ = c.Close()
	}()
	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	creds := ateapiCredentials(&tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, ServerName: apiServerName}, mon)
	_, _, err = creds.Clone().ClientHandshake(t.Context(), apiServerName, raw)
	return err
}

func TestAteapiKeyExchangeOnlyFromAcceptedHandshakes(t *testing.T) {
	pool, cert := testServerCert(t, apiServerName)
	_, untrusted := testServerCert(t, apiServerName)
	for _, tt := range []struct {
		name    string
		server  *tls.Config
		wantErr bool
		want    tls.CurveID
	}{
		{"accepted", &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2"}}, false, tls.X25519MLKEM768},
		{"untrusted certificate", &tls.Config{Certificates: []tls.Certificate{untrusted}, NextProtos: []string{"h2"}}, true, 0},
		{"no h2 ALPN", &tls.Config{Certificates: []tls.Certificate{cert}}, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mon := newMonitor(nil, nil)
			err := handshake(t, pool, tt.server, mon)
			if (err != nil) != tt.wantErr {
				t.Fatalf("handshake error %v, want one: %t", err, tt.wantErr)
			}
			if got := mon.KeyExchange(ATEAPI); got != tt.want {
				t.Fatalf("recorded %v, want %v", got, tt.want)
			}
		})
	}
}

func TestZeroKeyExchangeIsIgnored(t *testing.T) {
	m := &Monitor{}
	m.ObserveKeyExchange(ATEAPI, tls.X25519MLKEM768)
	m.ObserveKeyExchange(ATEAPI, 0)
	if got := m.KeyExchange(ATEAPI); got != tls.X25519MLKEM768 {
		t.Fatalf("KeyExchange = %v after a zero observation, want X25519MLKEM768 kept", got)
	}
}
