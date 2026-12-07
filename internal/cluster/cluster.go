// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package cluster connects to one Substrate cluster: the ateapi Control
// service and the ate.dev Kubernetes API, from one explicit kubeconfig context.
package cluster

import (
	"fmt"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned"
	"google.golang.org/grpc"
	"k8s.io/client-go/kubernetes"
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
	Kubeconfig  string
	KubeContext string
	TokenFile   string
	Endpoint    string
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
	KubeContext string
	Control     ateapi.ControlClient
	Ate         versioned.Interface
	// Kube is the core Kubernetes API, which nori reads worker pod logs
	// through.
	Kube     kubernetes.Interface
	Identity Identity
	// KubeUser is the kubeconfig user the Kubernetes backend acts as.
	KubeUser string
	Monitor  *Monitor

	conn *grpc.ClientConn
	fwd  *forwarder
}

// Cause is why a backend failed. It starts at 1 so the zero value is no
// cause.
type Cause int

const (
	Unreachable Cause = iota + 1
	Unauthenticated
	Forbidden
)

// String names the cause as the header shows it.
func (c Cause) String() string {
	switch c {
	case Unreachable:
		return "unreachable"
	case Unauthenticated:
		return "unauthenticated"
	case Forbidden:
		return "forbidden"
	}
	return fmt.Sprintf("Cause(%d)", int(c))
}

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
