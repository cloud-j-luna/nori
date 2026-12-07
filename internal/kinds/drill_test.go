// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

func drilled(t *testing.T, d Drill, ok bool, rows []Row) []string {
	t.Helper()
	if !ok {
		t.Fatal("no drill")
	}
	var out []string
	for _, r := range rows {
		if d.Match(r) {
			out = append(out, r.Key.Name)
		}
	}
	slices.Sort(out)
	return out
}

func workerRows(t *testing.T, rels ...string) []Row {
	t.Helper()
	var rows []Row
	for _, rel := range rels {
		ws, err := fakeate.LoadWorkers(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			rows = append(rows, WorkerKind().Row(w))
		}
	}
	return rows
}

func workerByPod(t *testing.T, rows []Row, pod string) Row {
	t.Helper()
	i := slices.IndexFunc(rows, func(r Row) bool { return workerPod(object[*ateapi.Worker](r)) == pod })
	if i < 0 {
		t.Fatalf("no worker %s", pod)
	}
	return rows[i]
}

func TestWorkerDrill(t *testing.T) {
	actors := actorRows(t, "kind/actor.json", "states/actors.json")
	workers := workerRows(t, "kind/worker.json")
	k := WorkerKind().erase()

	d, ok := k.Drill(workerByPod(t, workers, "opencode-workers-86d57d44bf-x6cz7"))
	if got := drilled(t, d, ok, actors); !slices.Equal(got, []string{"atlas"}) {
		t.Fatalf("x6cz7 drill = %v, want [atlas]", got)
	}
	if d.Target != Actors || d.Label != "worker opencode-workers-86d57d44bf-x6cz7" {
		t.Fatalf("drill = %s %q", d.Target, d.Label)
	}
	d, ok = k.Drill(workerByPod(t, workers, "opencode-workers-86d57d44bf-7kcvq"))
	if got := drilled(t, d, ok, actors); len(got) != 0 {
		t.Fatalf("7kcvq drill = %v, want none", got)
	}
}

func TestTemplateDrillMatchesExactRef(t *testing.T) {
	actors := actorRows(t, "kind/actor.json", "states/actors.json")
	templates := map[string]*ateapi.ActorTemplate{}
	for _, rel := range []string{"kind/actor-template.json", "states/actor-templates.json"} {
		ts, err := fakeate.LoadTemplates(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, tpl := range ts {
			templates[tpl.GetMetadata().GetName()] = tpl
		}
	}
	k := TemplateKind().erase()
	for _, tt := range []struct {
		template string
		want     []string
	}{
		{"opencode-agent", []string{"crashed", "deleting", "future-state", "luna", "mars", "orion", "resuming"}},
		{"opencode-agent-v2", []string{"cross-space"}},
		{"opencode-server", []string{"atlas"}},
	} {
		t.Run(tt.template, func(t *testing.T) {
			d, ok := k.Drill(Row{obj: templates[tt.template]})
			if got := drilled(t, d, ok, actors); !slices.Equal(got, tt.want) {
				t.Fatalf("actors = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPoolDrill(t *testing.T) {
	workers := workerRows(t, "kind/worker.json", "states/workers.json")
	pools := listPools(t)
	k := WorkerPoolKind().erase()

	d, ok := k.Drill(pools["opencode-workers"])
	if got := drilled(t, d, ok, workers); len(got) != len(workers) {
		t.Fatalf("opencode-workers drill kept %d of %d workers", len(got), len(workers))
	}
	d, ok = k.Drill(pools["rolling"])
	if got := drilled(t, d, ok, workers); len(got) != 0 {
		t.Fatalf("rolling drill = %v, want none", got)
	}
}

func TestAtespaceDrillScopes(t *testing.T) {
	d, ok := AtespaceKind().erase().Drill(Row{obj: loadAtespaces(t)["opencode-agents"]})
	if !ok || d.Target != Actors || d.Scope != "opencode-agents" || d.Match != nil {
		t.Fatalf("drill = %+v, %v; want actors scoped to opencode-agents", d, ok)
	}
}

func TestNavs(t *testing.T) {
	actors := actorRows(t, "kind/actor.json")
	byName := func(n string) Row {
		return actors[slices.IndexFunc(actors, func(r Row) bool { return r.Key.Name == n })]
	}
	ak := ActorKind().erase()

	key, reason := ak.Nav("w", byName("atlas"))
	if reason != "" || key != (Key{Kind: Workers, Name: "f0cec56d-348e-41ae-8d0d-1a64bf922538"}) {
		t.Fatalf("w on atlas = %+v %q", key, reason)
	}
	if _, reason := ak.Nav("w", byName("luna")); reason != "luna has no worker" {
		t.Fatalf("w on suspended luna: reason %q", reason)
	}

	w := workerByPod(t, workerRows(t, "kind/worker.json"), "opencode-workers-86d57d44bf-x6cz7")
	key, reason = WorkerKind().erase().Nav("p", w)
	if reason != "" || key != (Key{Kind: WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"}) {
		t.Fatalf("p on x6cz7 = %+v %q", key, reason)
	}
	if _, reason := WorkerKind().erase().Nav("p", Row{obj: &ateapi.Worker{WorkerPod: "lonely"}}); reason != "lonely has no pool" {
		t.Fatalf("p without a pool: reason %q", reason)
	}
}
