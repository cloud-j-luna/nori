// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"k8s.io/apimachinery/pkg/runtime"
)

func loadPools(t *testing.T, rels ...string) []*atev1.WorkerPool {
	t.Helper()
	var out []*atev1.WorkerPool
	for _, rel := range rels {
		pools, err := fakeate.LoadWorkerPools(rel)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, pools...)
	}
	return out
}

// listPools reads the fixtures back through the generated fake clientset, so
// the test covers the List call and not just the mapping.
func listPools(t *testing.T) map[string]Row {
	t.Helper()
	var objs []runtime.Object
	for _, p := range loadPools(t, "kind/workerpool.json", "states/workerpools.json") {
		objs = append(objs, p)
	}
	rows, err := WorkerPoolKind().erase().List(t.Context(), &cluster.Clients{Ate: fake.NewSimpleClientset(objs...)})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Row{}
	for _, r := range rows {
		out[r.Key.Name] = r
	}
	if len(out) != len(objs) {
		t.Fatalf("listed %d pools, want %d", len(out), len(objs))
	}
	return out
}

func TestWorkerPoolHealth(t *testing.T) {
	rows := listPools(t)
	k := WorkerPoolKind().erase()
	tests := []struct {
		name, pool string
		want       Health
	}{
		{"delete_time beats unresolved", "leaving", Progressing},
		{"resolved false", "unresolved", Failed},
		{"ready below replicas", "rolling", Progressing},
		{"no status yet", "new", Progressing},
		{"zero replicas", "scaled-down", Idle},
		{"capture", "opencode-workers", OK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := k.Health(testCtx, rows[tt.pool]); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWorkerPoolCells(t *testing.T) {
	rows := listPools(t)
	if got, want := columnTitles(WorkerPoolKind().Columns), []string{"NAME", "READY", "RESOLVED", "CLASSES", "NAMESPACE", "AGE"}; !slices.Equal(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}
	tests := []struct {
		pool string
		want []string
	}{
		{"opencode-workers", []string{"opencode-workers", "2/2", "True", "gvisor", "opencode-agents", "1d"}},
		{"unresolved", []string{"unresolved", "2/2", "False", "microvm", "opencode-agents", "1d"}},
		{"scaled-down", []string{"scaled-down", "0/0", "True", "gvisor", "opencode-agents", "1d"}},
		{"new", []string{"new", "0/1", "Unknown", "gvisor", "other-space", "30s"}},
	}
	k := WorkerPoolKind().erase()
	for _, tt := range tests {
		t.Run(tt.pool, func(t *testing.T) {
			if got := k.Cells(testCtx, rows[tt.pool]); !slices.Equal(got, tt.want) {
				t.Fatalf("cells = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWorkerPoolKey(t *testing.T) {
	r := listPools(t)["opencode-workers"]
	want := Key{Kind: WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"}
	if r.Key != want || r.UID != "aed716e1-8b62-47f4-ba5c-b60a313cce50" || r.Version != "2019" {
		t.Fatalf("key = %+v uid = %q version = %q", r.Key, r.UID, r.Version)
	}
}
