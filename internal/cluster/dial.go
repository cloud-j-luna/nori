// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/cloud-j-luna/nori/internal/cluster/upstream/clustertrustbundle"
	"github.com/cloud-j-luna/nori/internal/cluster/upstream/portforward"
)

const (
	systemNamespace      = "ate-system"
	apiServiceName       = "api"
	apiServicePort       = 443
	clientServiceAccount = "ate-client"

	// apiServerName is both the name on ateapi's serving cert and the audience
	// of the token minted for it.
	apiServerName = apiServiceName + "." + systemNamespace + ".svc"

	// serviceDNSSignerName and liveBundleSelector mirror the
	// clusterTrustBundle projected-volume sources that in-cluster clients
	// mount to verify ateapi's serving cert.
	serviceDNSSignerName = "servicedns.podcert.ate.dev/identity"
	liveBundleSelector   = "podcert.ate.dev/canarying=live"

	// roundRobinServiceConfig spreads RPCs over every replica a headless
	// Service resolves to; gRPC's default pick_first would pin all traffic
	// to one.
	roundRobinServiceConfig = `{"loadBalancingConfig": [{"round_robin":{}}]}`
)

// keepaliveParams detect a half-open transport so gRPC reconnects through the
// dialer instead of waiting on a dead connection. Pings stay off without an
// active stream, because ateapi answers those with GOAWAY too_many_pings.
var keepaliveParams = keepalive.ClientParameters{
	Time:                10 * time.Second,
	Timeout:             5 * time.Second,
	PermitWithoutStream: false,
}

// Dial connects both backends from cfg.Context. It never falls back to the
// kubeconfig's current context, and it verifies ateapi's serving certificate
// against the cluster trust bundle before any token is attached.
func Dial(ctx context.Context, cfg Config) (*Clients, error) {
	c, _, err := dial(ctx, cfg, tokenTTL)
	return c, err
}

// dial is Dial with the token TTL as a parameter. It also returns the
// ServiceAccount credentials, nil for a token file, so the soak test can watch
// the token change.
func dial(ctx context.Context, cfg Config, ttl time.Duration) (*Clients, *serviceAccountCreds, error) {
	if cfg.KubeContext == "" {
		return nil, nil, errors.New("cluster: a kubeconfig context is required")
	}
	if cfg.TokenFile == "-" {
		return nil, nil, errStdinToken
	}

	restCfg, kubeUser, err := loadKubeconfig(cfg.Kubeconfig, cfg.KubeContext)
	if err != nil {
		return nil, nil, err
	}
	quietClientLibraries()
	// Older clusters serve only the deprecated beta ClusterTrustBundle API;
	// its warnings on fallback would land on the TUI's terminal.
	restCfg.WarningHandlerWithContext = rest.NoWarnings{}
	mon := newMonitor(nil, nil)
	restCfg.Wrap(func(rt http.RoundTripper) http.RoundTripper {
		return kexRoundTripper{rt: rt, observe: func(id tls.CurveID) { mon.ObserveKeyExchange(Kube, id) }}
	})

	kube, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("create Kubernetes client: %w", err)
	}
	ate, err := versioned.NewForConfig(restCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("create ate.dev client: %w", err)
	}

	tlsCfg, err := serverTLSConfig(ctx, kube, apiServerName)
	if err != nil {
		return nil, nil, err
	}

	identity, creds, err := bearerCreds(ctx, kube, cfg.TokenFile, ttl)
	if err != nil {
		return nil, nil, err
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(ateapiCredentials(tlsCfg, mon)),
		grpc.WithPerRPCCredentials(creds),
		grpc.WithKeepaliveParams(keepaliveParams),
	}
	target := cfg.Endpoint
	var fwd *forwarder
	if target == "" {
		fwd = &forwarder{establish: func(ctx context.Context) (int, func(), error) {
			port, stop, err := portforward.ServicePortForward(ctx, restCfg, kube, systemNamespace, apiServiceName, apiServicePort)
			if err != nil {
				return 0, nil, fmt.Errorf("port-forward to %s/%s: %w", systemNamespace, apiServiceName, err)
			}
			return port, stop, nil
		}}
		if err := fwd.start(ctx); err != nil {
			return nil, nil, err
		}
		target = "passthrough:///" + apiServerName
		opts = append(opts, grpc.WithContextDialer(fwd.dial))
	} else {
		opts = append(opts, grpc.WithDefaultServiceConfig(roundRobinServiceConfig))
	}

	conn, err := grpc.NewClient(target, opts...)
	if err != nil {
		if fwd != nil {
			fwd.close()
		}
		return nil, nil, fmt.Errorf("dial ateapi at %s: %w", target, err)
	}

	sa, _ := creds.(*serviceAccountCreds)
	if sa != nil {
		mon.setRemint(ATEAPI, sa.invalidate)
	}

	return &Clients{
		KubeContext: cfg.KubeContext,
		Control:     ateapi.NewControlClient(conn),
		Ate:         ate,
		Kube:        kube,
		Identity:    identity,
		KubeUser:    kubeUser,
		Monitor:     mon,
		conn:        conn,
		fwd:         fwd,
	}, sa, nil
}

// ateapiCredentials is TLS with tlsCfg that records each accepted
// handshake's key exchange in mon.
func ateapiCredentials(tlsCfg *tls.Config, mon *Monitor) credentials.TransportCredentials {
	return kexCreds{TransportCredentials: credentials.NewTLS(tlsCfg), observe: func(id tls.CurveID) { mon.ObserveKeyExchange(ATEAPI, id) }}
}

func (c *Clients) Close() error {
	err := c.conn.Close()
	if c.fwd != nil {
		c.fwd.close()
	}
	return err
}

func loadKubeconfig(path, kubeContext string) (*rest.Config, string, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = path
	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: kubeContext})
	raw, err := loader.RawConfig()
	if err != nil {
		return nil, "", fmt.Errorf("load kubeconfig: %w", err)
	}
	kc, ok := raw.Contexts[kubeContext]
	if !ok {
		return nil, "", fmt.Errorf("kubeconfig has no context %q", kubeContext)
	}
	restCfg, err := loader.ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("load kubeconfig context %q: %w", kubeContext, err)
	}
	if restCfg.ExecProvider != nil {
		restCfg.ExecProvider.StdinUnavailable = true
		restCfg.ExecProvider.StdinUnavailableMessage = "nori owns the terminal's input; use a credential plugin that does not prompt"
	}
	return restCfg, kc.AuthInfo, nil
}

// serverTLSConfig trusts only the live servicedns ClusterTrustBundle, so the
// token is never sent to a server the cluster did not issue a cert for.
func serverTLSConfig(ctx context.Context, kube kubernetes.Interface, serverName string) (*tls.Config, error) {
	bundles, err := clustertrustbundle.NewClient(kube, nil)
	if err != nil {
		return nil, fmt.Errorf("discover ClusterTrustBundle API: %w", err)
	}
	ctbs, err := bundles.List(ctx, metav1.ListOptions{LabelSelector: liveBundleSelector})
	if err != nil {
		return nil, fmt.Errorf("list ClusterTrustBundles: %w", err)
	}
	pool := x509.NewCertPool()
	found := false
	for _, ctb := range ctbs.Items {
		if ctb.Spec.SignerName != serviceDNSSignerName {
			continue
		}
		if !pool.AppendCertsFromPEM([]byte(ctb.Spec.TrustBundle)) {
			return nil, fmt.Errorf("ClusterTrustBundle %q contains no valid certificates", ctb.Name)
		}
		found = true
	}
	if !found {
		return nil, fmt.Errorf("no live ClusterTrustBundle found for signer %q", serviceDNSSignerName)
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    pool,
		ServerName: serverName,
	}, nil
}

// bearerCreds mints the first token eagerly so a missing ServiceAccount or
// RBAC grant fails Dial instead of the first poll.
func bearerCreds(ctx context.Context, kube kubernetes.Interface, tokenFile string, ttl time.Duration) (Identity, credentials.PerRPCCredentials, error) {
	if tokenFile != "" {
		creds := fileTokenCreds(tokenFile)
		if _, err := creds.GetRequestMetadata(ctx); err != nil {
			return nil, nil, err
		}
		return TokenFile{Path: tokenFile}, creds, nil
	}
	sa := SharedServiceAccount{Namespace: systemNamespace, Name: clientServiceAccount}
	creds := newServiceAccountCreds(kube, sa, ttl, time.Now)
	if _, err := creds.current(ctx); err != nil {
		return nil, nil, err
	}
	return sa, creds, nil
}
