// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"errors"
	"fmt"
	"slices"

	"github.com/cloud-j-luna/nori/internal/cluster"
)

// Registry is the ordered set of kinds the UI shows, checked as a whole when
// it is built.
type Registry struct {
	kinds  []Kind
	byID   map[KindID]Kind
	byName map[string]Kind
}

// NewRegistry checks ds as a whole, with every declared ref, and returns them
// in order. The first kind is the startup view. TestNewRegistryRejects holds
// one case per rule.
func NewRegistry(ds ...Definition) (*Registry, error) { return newRegistry(declared, ds...) }

func newRegistry(refs []ref, ds ...Definition) (*Registry, error) {
	if len(ds) == 0 {
		return nil, errors.New("a registry needs at least one kind")
	}
	ks := make([]Kind, len(ds))
	for i, d := range ds {
		ks[i] = d.erase()
	}
	r := &Registry{kinds: ks, byID: map[KindID]Kind{}, byName: map[string]Kind{}}
	var errs []error
	for _, k := range ks {
		for _, name := range append([]string{string(k.ID)}, k.Aliases...) {
			if _, dup := r.byName[name]; dup {
				errs = append(errs, fmt.Errorf("%s: name %q is already taken", k.ID, name))
				continue
			}
			r.byName[name] = k
		}
		if _, dup := r.byID[k.ID]; !dup {
			r.byID[k.ID] = k
		}
	}
	for _, k := range ks {
		errs = append(errs, r.check(k)...)
	}
	for _, ref := range refs {
		if t, ok := r.byID[ref.id]; !ok {
			errs = append(errs, fmt.Errorf("ref %s names no registered kind", ref.id))
		} else if t.elem != ref.elem {
			errs = append(errs, fmt.Errorf("ref %s holds %s, but the kind holds %s", ref.id, ref.elem, t.elem))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Registry) check(k Kind) []error {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{k.ID}, args...)...))
	}
	for _, m := range k.missing {
		fail("%s is nil", m)
	}
	if k.Title == "" {
		fail("Title is empty")
	}
	if k.Singular == "" {
		fail("Singular is empty")
	}
	if !slices.Contains(cluster.Backends(), k.Backend) {
		fail("Backend is not set")
	}
	for _, a := range k.Actions {
		if a.Title == "" {
			fail("action %s Title is empty", a.Key)
		}
		if a.Doing == "" {
			fail("action %s Doing is empty", a.Key)
		}
		if a.Done == "" {
			fail("action %s Done is empty", a.Key)
		}
	}
	for _, n := range k.Navs {
		if n.Title == "" {
			fail("nav %s Title is empty", n.Key)
		}
	}
	if to := k.drillTo; to.ref.id != "" {
		t, ok := r.byID[to.ref.id]
		switch {
		case !ok:
			fail("drill target %s is not registered", to.ref.id)
		case t.elem != to.ref.elem:
			fail("drill target %s holds %s, but the kind holds %s", t.ID, to.ref.elem, t.elem)
		case to.scope && !t.Scoped:
			fail("scope drill target %s is not scoped", t.ID)
		case to.hide != "" && !hasColumn(t, to.hide):
			fail("drill hides column %q, which %s lacks", to.hide, t.ID)
		}
	}
	for _, target := range k.navTo {
		if _, ok := r.byID[target]; !ok {
			fail("nav target %s is not registered", target)
		}
	}
	keys := map[string]bool{}
	for _, info := range append(append([]KeyInfo{}, k.Actions...), k.Navs...) {
		if keys[info.Key] {
			fail("key %q is bound twice", info.Key)
		}
		keys[info.Key] = true
	}
	ids, priorities := map[ColumnID]bool{}, map[int]bool{}
	roles := map[Role]int{}
	for _, c := range k.Columns {
		if ids[c.ID] {
			fail("column ID %q is used twice", c.ID)
		}
		if priorities[c.Priority] {
			fail("column priority %d is used twice", c.Priority)
		}
		ids[c.ID], priorities[c.Priority] = true, true
		roles[c.Role]++
	}
	if roles[RoleName] != 1 {
		fail("has %d name columns, want 1", roles[RoleName])
	}
	if roles[RoleHealth] > 1 {
		fail("has %d health columns, want at most 1", roles[RoleHealth])
	}
	return errs
}

func hasColumn(k Kind, id ColumnID) bool {
	for _, c := range k.Columns {
		if c.ID == id {
			return true
		}
	}
	return false
}

// Kinds returns a copy of every kind in display order.
func (r *Registry) Kinds() []Kind { return slices.Clone(r.kinds) }

// Kind returns the registered kind id. An unregistered id is a programming
// error.
func (r *Registry) Kind(id KindID) Kind {
	k, ok := r.byID[id]
	if !ok {
		panic(fmt.Sprintf("kinds: %s is not registered", id))
	}
	return k
}

// ByName finds a kind by its ID or one of its aliases.
func (r *Registry) ByName(name string) (Kind, bool) {
	k, ok := r.byName[name]
	return k, ok
}

// Builtins returns the built-in kinds in display order.
func Builtins() []Definition {
	return []Definition{ActorKind(), WorkerKind(), TemplateKind(), TagKind(), WorkerPoolKind(), AtespaceKind()}
}

// Default returns a registry of the built-in kinds. It panics if they are
// invalid, which a test rules out.
func Default() *Registry {
	r, err := NewRegistry(Builtins()...)
	if err != nil {
		panic(err)
	}
	return r
}
