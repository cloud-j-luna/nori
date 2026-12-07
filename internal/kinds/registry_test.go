// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"slices"
	"strings"
	"testing"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/cloud-j-luna/nori/internal/cluster"
)

func columnTitles[T any](cols []Column[T]) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Title
	}
	return out
}

func TestDefaultRegistry(t *testing.T) {
	r := Default()
	var got []KindID
	for _, k := range r.Kinds() {
		got = append(got, k.ID)
	}
	want := []KindID{Actors, Workers, Templates, Tags, WorkerPools, Atespaces}
	if !slices.Equal(got, want) {
		t.Fatalf("Kinds() = %v, want %v", got, want)
	}
}

func TestByName(t *testing.T) {
	r := Default()
	tests := []struct {
		name string
		want KindID
	}{
		{"actors", Actors},
		{"tpl", Templates},
		{"templates", Templates},
		{"tags", Tags},
		{"wp", WorkerPools},
		{"pools", WorkerPools},
		{"as", Atespaces},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k, ok := r.ByName(tt.name)
			if !ok || k.ID != tt.want {
				t.Fatalf("ByName(%q) = %v, %v; want %v", tt.name, k.ID, ok, tt.want)
			}
		})
	}
	if _, ok := r.ByName("nope"); ok {
		t.Fatal("ByName found an unknown kind")
	}
}

type box struct{ name, crate string }

type crate struct{ name string }

var (
	boxesRef  = Ref[*box]{"boxes"}
	cratesRef = Ref[*crate]{"crates"}
	// fixtureRefs stand in for the declared refs, which name the built-in
	// kinds.
	fixtureRefs = []ref{boxesRef.erase(), cratesRef.erase()}
)

// boxKind is a valid kind that navs to crateKind.
func boxKind() Def[*box] {
	return Def[*box]{
		ID:       boxesRef.id,
		Singular: "box",
		Title:    "Boxes",
		Aliases:  []string{"bx"},
		Backend:  cluster.Kube,
		Key:      func(b *box) Key { return Key{Name: b.name} },
		UID:      func(b *box) string { return b.name },
		Version:  func(*box) string { return "1" },
		Columns: []Column[*box]{
			{ID: "name", Title: "NAME", Priority: 3, Role: RoleName, Cell: func(_ Ctx, b *box) string { return b.name }},
			{ID: "state", Title: "STATE", Priority: 2, Role: RoleHealth, Cell: func(Ctx, *box) string { return "Packed" }},
			{ID: "crate", Title: "CRATE", Priority: 1, Cell: func(_ Ctx, b *box) string { return b.crate }},
		},
		Health: func(Ctx, *box) Health { return OK },
		List:   func(context.Context, *cluster.Clients) ([]*box, error) { return nil, nil },
		Nav: []Nav[*box]{{Key: "c", Title: "crate", Target: cratesRef.id, Go: func(b *box) (Key, string) {
			return Key{Name: b.crate}, ""
		}}},
		Actions: []Action[*box]{{
			Key:     "ctrl+o",
			Title:   "open",
			Doing:   "Opening…",
			Done:    "opened",
			Enabled: func(*box) (bool, string) { return true, "" },
			Run: func(_ context.Context, _ *cluster.Clients, b *box, _ string) (*box, string, error) {
				return b, "", nil
			},
		}},
	}
}

func crateKind() Def[*crate] {
	return Def[*crate]{
		ID:       cratesRef.id,
		Singular: "crate",
		Title:    "Crates",
		Backend:  cluster.Kube,
		Key:      func(c *crate) Key { return Key{Name: c.name} },
		UID:      func(c *crate) string { return c.name },
		Version:  func(*crate) string { return "1" },
		Columns: []Column[*crate]{
			{ID: "name", Title: "NAME", Priority: 1, Role: RoleName, Cell: func(_ Ctx, c *crate) string { return c.name }},
		},
		Health: func(Ctx, *crate) Health { return OK },
		List:   func(context.Context, *cluster.Clients) ([]*crate, error) { return nil, nil },
		Drill: DrillTo(boxesRef, "crate", func(c *crate) string { return "crate " + c.name },
			func(c *crate, b *box) bool { return b.crate == c.name }),
	}
}

func TestNewRegistryAcceptsTheFixture(t *testing.T) {
	if _, err := newRegistry(fixtureRefs, boxKind(), crateKind()); err != nil {
		t.Fatal(err)
	}
}

func TestNewRegistryRejects(t *testing.T) {
	tests := []struct {
		name  string
		box   func(*Def[*box])
		crate func(*Def[*crate])
		only  bool
		refs  []ref
		want  string
	}{
		{name: "duplicate id", crate: func(c *Def[*crate]) { c.ID = boxesRef.id }, want: `name "boxes" is already taken`},
		{name: "duplicate alias", crate: func(c *Def[*crate]) { c.Aliases = []string{"bx"} }, want: `name "bx" is already taken`},
		{name: "alias that is another id", crate: func(c *Def[*crate]) { c.Aliases = []string{"boxes"} }, want: `name "boxes" is already taken`},
		{name: "nil Key", box: func(b *Def[*box]) { b.Key = nil }, want: "boxes: Key is nil"},
		{name: "nil UID", box: func(b *Def[*box]) { b.UID = nil }, want: "boxes: UID is nil"},
		{name: "nil Version", box: func(b *Def[*box]) { b.Version = nil }, want: "boxes: Version is nil"},
		{name: "nil List", box: func(b *Def[*box]) { b.List = nil }, want: "boxes: List is nil"},
		{name: "nil Health", box: func(b *Def[*box]) { b.Health = nil }, want: "boxes: Health is nil"},
		{name: "nil Cell", box: func(b *Def[*box]) { b.Columns[2].Cell = nil }, want: "boxes: column CRATE Cell is nil"},
		{name: "nil Enabled", box: func(b *Def[*box]) { b.Actions[0].Enabled = nil }, want: "boxes: action ctrl+o Enabled is nil"},
		{name: "nil Run", box: func(b *Def[*box]) { b.Actions[0].Run = nil }, want: "boxes: action ctrl+o Run is nil"},
		{name: "no Title", box: func(b *Def[*box]) { b.Title = "" }, want: "boxes: Title is empty"},
		{name: "no Singular", box: func(b *Def[*box]) { b.Singular = "" }, want: "boxes: Singular is empty"},
		{name: "no Backend", box: func(b *Def[*box]) { b.Backend = 0 }, want: "boxes: Backend is not set"},
		{name: "action with no Title", box: func(b *Def[*box]) { b.Actions[0].Title = "" }, want: "boxes: action ctrl+o Title is empty"},
		{name: "action with no Doing", box: func(b *Def[*box]) { b.Actions[0].Doing = "" }, want: "boxes: action ctrl+o Doing is empty"},
		{name: "action with no Done", box: func(b *Def[*box]) { b.Actions[0].Done = "" }, want: "boxes: action ctrl+o Done is empty"},
		{name: "nav with no Title", box: func(b *Def[*box]) { b.Nav[0].Title = "" }, want: "boxes: nav c Title is empty"},
		{name: "nil Go", box: func(b *Def[*box]) { b.Nav[0].Go = nil }, want: "boxes: nav c Go is nil"},
		{name: "drill target not registered", only: true, crate: func(c *Def[*crate]) {}, want: "crates: drill target boxes is not registered"},
		{name: "drill hides a column the target lacks", crate: func(c *Def[*crate]) { c.Drill.to.hide = "lid" }, want: `crates: drill hides column "lid", which boxes lacks`},
		{name: "drill target of another type", crate: func(c *Def[*crate]) {
			c.Drill = DrillTo(Ref[*crate]{"boxes"}, "", func(*crate) string { return "" }, func(*crate, *crate) bool { return false })
		}, want: "crates: drill target boxes holds *kinds.crate, but the kind holds *kinds.box"},
		{name: "scope drill to an unscoped target", crate: func(c *Def[*crate]) { c.Drill = ScopeDrill[*crate](boxesRef) }, want: "crates: scope drill target boxes is not scoped"},
		{name: "nav target not registered", box: func(b *Def[*box]) { b.Nav[0].Target = "pallets" }, want: "boxes: nav target pallets is not registered"},
		{name: "ref not registered", refs: []ref{Ref[*crate]{"pallets"}.erase()}, want: "ref pallets names no registered kind"},
		{name: "ref of another type", refs: []ref{Ref[*box]{"crates"}.erase()}, want: "ref crates holds *kinds.box, but the kind holds *kinds.crate"},
		{name: "key bound twice", box: func(b *Def[*box]) { b.Nav[0].Key = "ctrl+o" }, want: `boxes: key "ctrl+o" is bound twice`},
		{name: "no name column", box: func(b *Def[*box]) { b.Columns[0].Role = RoleNone }, want: "boxes: has 0 name columns, want 1"},
		{name: "two name columns", box: func(b *Def[*box]) { b.Columns[2].Role = RoleName }, want: "boxes: has 2 name columns, want 1"},
		{name: "two health columns", box: func(b *Def[*box]) { b.Columns[2].Role = RoleHealth }, want: "boxes: has 2 health columns, want at most 1"},
		{name: "repeated priority", box: func(b *Def[*box]) { b.Columns[2].Priority = 2 }, want: "boxes: column priority 2 is used twice"},
		{name: "repeated column id", box: func(b *Def[*box]) { b.Columns[2].ID = "state" }, want: `boxes: column ID "state" is used twice`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, c := boxKind(), crateKind()
			if tt.box != nil {
				tt.box(&b)
			}
			if tt.crate != nil {
				tt.crate(&c)
			}
			ks := []Definition{b, c}
			if tt.only {
				ks = ks[1:]
			}
			_, err := newRegistry(append(fixtureRefs, tt.refs...), ks...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRowSetsTheKind(t *testing.T) {
	if got, want := boxKind().Row(&box{name: "b"}).Key, (Key{Kind: boxesRef.id, Name: "b"}); got != want {
		t.Fatalf("Row key = %+v, want %+v", got, want)
	}
}

func TestNewRegistryChecksTheDeclaredRefs(t *testing.T) {
	var noTemplates []Definition
	for _, d := range Builtins() {
		if _, ok := d.(Def[*ateapi.ActorTemplate]); !ok {
			noTemplates = append(noTemplates, d)
		}
	}
	if _, err := NewRegistry(noTemplates...); err == nil || !strings.Contains(err.Error(), "ref templates names no registered kind") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewRegistryRejectsNoKinds(t *testing.T) {
	if _, err := NewRegistry(); err == nil {
		t.Fatal("an empty registry was accepted")
	}
}

func TestRegistryMissingANavTarget(t *testing.T) {
	if _, err := newRegistry(nil, boxKind()); err == nil || !strings.Contains(err.Error(), "nav target crates is not registered") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunActionRejectsAResponseWithoutItsObject(t *testing.T) {
	b := boxKind()
	b.Actions[0].Run = func(context.Context, *cluster.Clients, *box, string) (*box, string, error) { return nil, "", nil }
	r, err := newRegistry(fixtureRefs, b, crateKind())
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = r.Kind(boxesRef.id).RunAction(t.Context(), nil, "ctrl+o", b.Row(&box{name: "b"}), "")
	if err == nil || err.Error() != "kube answered without the box" {
		t.Fatalf("err = %v", err)
	}
}
