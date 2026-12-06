package cluster

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestTranslate(t *testing.T) {
	pools := schema.GroupResource{Group: "ate.dev", Resource: "workerpools"}
	tests := []struct {
		name     string
		backend  Backend
		err      error
		want     string
		conflict bool
	}{
		{"ateapi aborted", ATEAPI, status.Error(codes.Aborted, "version mismatch"), "version mismatch", true},
		{"ateapi other", ATEAPI, status.Error(codes.ResourceExhausted, "no worker has room for the actor"), "no worker has room for the actor", false},
		{"ateapi plain error", ATEAPI, errors.New("ateapi answered without the actor"), "ateapi answered without the actor", false},
		{"kube conflict", Kube, apierrors.NewConflict(pools, "opencode-workers", errors.New("modified")),
			`Operation cannot be fulfilled on workerpools.ate.dev "opencode-workers": modified`, true},
		{"kube forbidden", Kube, apierrors.NewForbidden(pools, "opencode-workers", errors.New("no")),
			`workerpools.ate.dev "opencode-workers" is forbidden: no`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Translate(tt.backend, tt.err)
			if got.Error() != tt.want || errors.Is(got, ErrConflict) != tt.conflict {
				t.Fatalf("Translate = %q, conflict %v; want %q, conflict %v", got, errors.Is(got, ErrConflict), tt.want, tt.conflict)
			}
		})
	}
	if Translate(ATEAPI, nil) != nil {
		t.Fatal("Translate(nil) is not nil")
	}
}
