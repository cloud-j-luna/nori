// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build kind

package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

func TestKindFullPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := cluster.Dial(ctx, cluster.Config{Kubeconfig: filepath.Join(home, ".kube", "config"), KubeContext: "kind-kind"})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	s := New(c, kinds.Default(), time.Now)
	for _, cmd := range s.Tick() {
		s.Apply(cmd().(Loaded))
	}
	for _, id := range []kinds.KindID{kinds.Actors, kinds.Workers} {
		if e := s.Entry(id); e.Err != nil {
			t.Fatalf("%s: %v", id, e.Err)
		}
	}
	if _, ok := c.Monitor.State(cluster.ATEAPI).(cluster.Live); !ok {
		t.Fatalf("ateapi state = %#v", c.Monitor.State(cluster.ATEAPI))
	}

	ctxv := s.Ctx()
	wantHealth := map[ateapi.ActorState]kinds.Health{
		ateapi.ActorState_ACTOR_STATE_RUNNING:    kinds.OK,
		ateapi.ActorState_ACTOR_STATE_SUSPENDED:  kinds.Idle,
		ateapi.ActorState_ACTOR_STATE_RESUMING:   kinds.Progressing,
		ateapi.ActorState_ACTOR_STATE_SUSPENDING: kinds.Progressing,
		ateapi.ActorState_ACTOR_STATE_CRASHED:    kinds.Failed,
	}
	seen := map[string]bool{}
	for a := range kinds.RowsOf(s, kinds.ActorsRef) {
		r, _ := s.Row(kinds.Key{Kind: kinds.Actors, Scope: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName()})
		seen[r.Key.Name] = true
		state := a.GetStatus().GetState()
		want, ok := wantHealth[state]
		if !ok {
			continue
		}
		if got := kinds.Default().Kind(kinds.Actors).Health(ctxv, r); got != want {
			t.Errorf("%s in %v: health = %v, want %v", r.Key.Name, state, got, want)
		}
	}
	for _, name := range []string{"atlas", "luna", "mars", "orion"} {
		if !seen[name] {
			t.Errorf("actor %s missing from live rows", name)
		}
	}

	workers := s.Rows(kinds.Workers)
	if len(workers) != 2 {
		t.Fatalf("got %d workers, want 2", len(workers))
	}
	free := kinds.LargestFree(kinds.RowsOf(s, kinds.WorkersRef))
	found := false
	for w := range kinds.RowsOf(s, kinds.WorkersRef) {
		st := w.GetStatus()
		if st.GetState() != ateapi.WorkerState_WORKER_STATE_ACTIVE {
			continue
		}
		cpu := st.GetCapacity().GetCpuMillicores() - st.GetAllocated().GetCpuMillicores()
		mem := st.GetCapacity().GetMemoryBytes() - st.GetAllocated().GetMemoryBytes()
		if cpu > free.CPUMillicores {
			t.Errorf("worker %s has %dm free, more than the largest free %+v", w.GetMetadata().GetName(), cpu, free)
		}
		found = found || (cpu == free.CPUMillicores && mem == free.MemoryBytes)
	}
	if !found {
		t.Errorf("largest free %+v matches no active worker", free)
	}
}

func TestKindEveryKindLoadsAndRenders(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := cluster.Dial(ctx, cluster.Config{Kubeconfig: filepath.Join(home, ".kube", "config"), KubeContext: "kind-kind"})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	s := New(c, kinds.Default(), time.Now)
	for _, cmd := range s.Tick() {
		s.Apply(cmd().(Loaded))
	}
	for _, k := range kinds.Default().Kinds() {
		e := s.Entry(k.ID)
		if e.Err != nil || len(e.Rows) == 0 {
			t.Fatalf("%s: %d rows, %v", k.ID, len(e.Rows), e.Err)
		}
		for _, r := range e.Rows {
			if h := k.Health(s.Ctx(), r); h == kinds.Unknown {
				t.Errorf("%s %v: health Unknown", k.ID, r.Key)
			}
			out, err := k.Describe(r)
			if err != nil {
				t.Fatalf("%s %v: render: %v", k.ID, r.Key, err)
			}
			if strings.Contains(out, "managedFields") {
				t.Errorf("%s %v: rendered managedFields", k.ID, r.Key)
			}
			if k.ID == kinds.Templates && !strings.Contains(out, "'[redacted]'") {
				t.Errorf("template %v: no redacted env value", r.Key)
			}
		}
	}
	pool := kinds.Key{Kind: kinds.WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"}
	for _, r := range s.Rows(kinds.WorkerPools) {
		if r.Key == pool {
			if cells := kinds.Default().Kind(kinds.WorkerPools).Cells(s.Ctx(), r); cells[1] != "2/2" || cells[2] != "True" {
				t.Errorf("opencode-workers cells = %q", cells)
			}
			return
		}
	}
	t.Errorf("WorkerPool %v missing", pool)
}
