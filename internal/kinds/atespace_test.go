// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

func loadAtespaces(t *testing.T) map[string]*ateapi.Atespace {
	t.Helper()
	out := map[string]*ateapi.Atespace{}
	for _, rel := range []string{"kind/atespace.json", "states/atespaces.json"} {
		as, err := fakeate.LoadAtespaces(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range as {
			out[a.GetMetadata().GetName()] = a
		}
	}
	return out
}

func actorRows(t *testing.T, rels ...string) []Row {
	t.Helper()
	var rows []Row
	for _, rel := range rels {
		actors, err := fakeate.LoadActors(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range actors {
			rows = append(rows, ActorKind().Row(a))
		}
	}
	return rows
}

func TestAtespaceHealth(t *testing.T) {
	byName := loadAtespaces(t)
	tests := []struct {
		name, atespace string
		want           Health
	}{
		{"delete_time", "leaving", Progressing},
		{"otherwise ok", "opencode-agents", OK},
		{"empty is ok", "empty-space", OK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AtespaceKind().Health(testCtx, byName[tt.atespace]); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAtespaceCells(t *testing.T) {
	byName := loadAtespaces(t)
	if got, want := columnTitles(AtespaceKind().Columns), []string{"NAME", "ACTORS", "AGE"}; !slices.Equal(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}
	lk := fakeLookup{rows: map[KindID][]Row{Actors: actorRows(t, "kind/actor.json")}}
	tests := []struct {
		name, atespace string
		lookup         Lookup
		want           []string
	}{
		{"capture", "opencode-agents", lk, []string{"opencode-agents", "1 running / 4", "1d"}},
		{"no actors", "empty-space", lk, []string{"empty-space", "0 running / 0", "6h"}},
	}
	k := AtespaceKind().erase()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := k.Cells(Ctx{Now: testNow, Lookup: tt.lookup}, Row{obj: byName[tt.atespace]})
			if !slices.Equal(got, tt.want) {
				t.Fatalf("cells = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAtespaceList(t *testing.T) {
	as, err := fakeate.LoadAtespaces("kind/atespace.json")
	if err != nil {
		t.Fatal(err)
	}
	_, ctl := fakeate.Start(t, fakeate.Fixtures{Atespaces: as})
	rows, err := AtespaceKind().erase().List(t.Context(), &cluster.Clients{Control: ctl})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	if want := (Key{Kind: Atespaces, Name: "opencode-agents"}); rows[0].Key != want {
		t.Fatalf("key = %+v, want %+v", rows[0].Key, want)
	}
}
