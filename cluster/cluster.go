// Package cluster connects to one Substrate cluster: the ateapi Control
// service and the ate.dev Kubernetes API, from one explicit kubeconfig context.
package cluster

import (
	"fmt"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned"
	"google.golang.org/grpc"
)

// Backend is a service the cluster is reached through. It has no zero value,
// so a kind that leaves its Backend unset is caught by the registry.
type Backend int

const (
	ATEAPI Backend = iota + 1
	Kube
)

// Backends lists every backend in the order the header shows them.
func Backends() []Backend { return []Backend{ATEAPI, Kube} }

// String names the backend as the header shows it.
func (b Backend) String() string {
	switch b {
	case ATEAPI:
		return "ateapi"
	case Kube:
		return "kube"
	}
	return fmt.Sprintf("Backend(%d)", int(b))
}

type Config struct {
	Kubeconfig string
	Context    string
	TokenFile  string
	Endpoint   string
}

// Identity is SharedServiceAccount or TokenFile.
type Identity interface {
	isIdentity()
	String() string
}

type SharedServiceAccount struct{ Namespace, Name string }

type TokenFile struct{ Path string }

func (SharedServiceAccount) isIdentity() {}
func (TokenFile) isIdentity()            {}

func (s SharedServiceAccount) String() string { return s.Name + " (shared SA)" }
func (t TokenFile) String() string            { return "token " + t.Path }

type Clients struct {
	Context  string
	Control  ateapi.ControlClient
	Ate      versioned.Interface
	Identity Identity
	// KubeUser is the kubeconfig user the Kubernetes backend acts as.
	KubeUser string
	Monitor  *Monitor

	conn *grpc.ClientConn
	fwd  *forwarder
	// sa is nil when the identity is a token file.
	sa *serviceAccountCreds
}

type Cause int

const (
	Unreachable Cause = iota
	Unauthenticated
	Forbidden
)

// State is Connecting, Live, or Degraded.
type State interface{ isState() }

type Connecting struct{}

type Live struct{}

// Degraded names the Source, such as a kind ID, whose call produced the
// backend's worst outcome.
type Degraded struct {
	Cause  Cause
	Source string
	Err    error
	Since  time.Time
}

func (Connecting) isState() {}
func (Live) isState()       {}
func (Degraded) isState()   {}
