// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package store holds the latest rows of every kind and refreshes them.
//
// A Store is owned by the bubbletea update loop and is not safe for
// concurrent use. Fetch commands run on other goroutines but only read the
// immutable clients and clock; their results come back through Apply.
package store

import (
	"fmt"
	"time"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

type Entry struct {
	Rows      []kinds.Row
	FetchedAt time.Time
	// Err is the last fetch error. The rows are kept, so a non-nil Err
	// means they are stale since FetchedAt.
	Err error

	gen      uint64
	inFlight uint64
}

func (e *Entry) Loaded() bool { return !e.FetchedAt.IsZero() }

type Store struct {
	clients  *cluster.Clients
	registry *kinds.Registry
	entries  map[kinds.KindID]*Entry
	actions  map[kinds.Key]kinds.ActionState
	failures map[kinds.Key]failure
	settling map[kinds.Key]settle
	now      func() time.Time

	timeout       time.Duration
	actionTimeout time.Duration
}

func New(c *cluster.Clients, r *kinds.Registry, now func() time.Time) *Store {
	s := &Store{
		clients:  c,
		registry: r,
		entries:  make(map[kinds.KindID]*Entry, len(r.Kinds())),
		actions:  map[kinds.Key]kinds.ActionState{},
		failures: map[kinds.Key]failure{},
		settling: map[kinds.Key]settle{},
		now:      now,

		timeout:       fetchTimeout,
		actionTimeout: actionTimeout,
	}
	for _, k := range r.Kinds() {
		s.entries[k.ID] = &Entry{}
	}
	return s
}

// Entry returns the entry of kind id. An unregistered id is a programming
// error, and it panics naming the kind.
func (s *Store) Entry(id kinds.KindID) *Entry {
	e, ok := s.entries[id]
	if !ok {
		panic(fmt.Sprintf("store: %s is not registered", id))
	}
	return e
}

func (s *Store) Ctx() kinds.Ctx { return kinds.Ctx{Now: s.now(), Lookup: s} }

func (s *Store) Rows(id kinds.KindID) []kinds.Row { return s.Entry(id).Rows }

func (s *Store) Fresh(id kinds.KindID) bool {
	e := s.Entry(id)
	return e.Loaded() && e.Err == nil
}

func (s *Store) ActionState(k kinds.Key) kinds.ActionState {
	if a, ok := s.actions[k]; ok {
		return a
	}
	return kinds.NoAction{}
}

// Apply records a fetch result. Every result is reported to the connection
// monitor, but only the latest generation replaces the rows: a fetch that
// was overtaken by put carries older data.
func (s *Store) Apply(m Loaded) {
	e := s.Entry(m.Kind)
	if e.inFlight == m.Gen {
		e.inFlight = 0
	}
	s.clients.Monitor.Observe(s.registry.Kind(m.Kind).Backend, string(m.Kind), m.Err, m.At)
	if m.Gen != e.gen {
		return
	}
	if m.Err != nil {
		e.Err = m.Err
		return
	}
	e.Rows, e.FetchedAt, e.Err = m.Rows, m.At, nil
	s.settleFailures(m.Kind, m.Gen)
	s.catchUp(m.Kind, m.Gen)
}

// put replaces one row with a newer object, such as an action response, and
// supersedes any fetch of that kind already in flight. It copies the rows,
// so slices already returned by Rows never change underneath a caller.
func (s *Store) put(r kinds.Row) {
	e := s.Entry(r.Key.Kind)
	e.gen++
	rows := make([]kinds.Row, 0, len(e.Rows)+1)
	replaced := false
	for _, old := range e.Rows {
		if old.Key == r.Key {
			old, replaced = r, true
		}
		rows = append(rows, old)
	}
	if !replaced {
		rows = append(rows, r)
	}
	e.Rows = rows
}
