// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/cloud-j-luna/nori/internal/termtext"
)

// ErrConflict means the object changed since the caller read it, so the call
// did nothing.
var ErrConflict = errors.New("the object changed since it was read")

// backendError is a failed call in domain terms: the backend's own message,
// and whether the backend reported a conflict. It unwraps to the original
// error, so Classify reads the same cause from either.
type backendError struct {
	msg      string
	conflict bool
	err      error
}

func (e backendError) Error() string { return e.msg }

func (e backendError) Is(target error) bool { return e.conflict && target == ErrConflict }

func (e backendError) Unwrap() error { return e.err }

// Translate turns an error from a call to b into one whose text is the
// backend's plain message, sanitized for the terminal, and which matches
// ErrConflict when the backend reported one: gRPC Aborted from ateapi, 409
// from Kubernetes.
func Translate(b Backend, err error) error {
	if err == nil {
		return nil
	}
	switch b {
	case ATEAPI:
		s := status.Convert(err)
		return backendError{msg: termtext.Sanitize(s.Message()), conflict: s.Code() == codes.Aborted, err: err}
	case Kube:
		return backendError{msg: termtext.Sanitize(err.Error()), conflict: apierrors.IsConflict(err), err: err}
	}
	return err
}
