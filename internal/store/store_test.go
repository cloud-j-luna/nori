// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"google.golang.org/grpc/codes"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

var testNow = time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)

// newTestStore holds the built-in kinds. Actors comes first, so Tick()[0] is
// its fetch. Tests run only that fetch and leave the others in flight, so
// every later tick starts the Actors fetch alone.
func newTestStore(t *testing.T, opts ...fakeate.Option) (*Store, *fakeate.Server) {
	t.Helper()
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	workers, err := fakeate.LoadWorkers("kind/worker.json")
	if err != nil {
		t.Fatal(err)
	}
	srv, client := fakeate.Start(t, fakeate.Fixtures{Actors: actors, Workers: workers}, opts...)
	c := &cluster.Clients{Control: client, Ate: fake.NewSimpleClientset(), Monitor: &cluster.Monitor{}}
	return New(c, kinds.Default(), func() time.Time { return testNow }), srv
}

func run(t *testing.T, cmd tea.Cmd) Loaded {
	t.Helper()
	m, ok := cmd().(Loaded)
	if !ok {
		t.Fatalf("cmd returned %T", m)
	}
	return m
}

func names(rows []kinds.Row) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		out[r.Key.Name] = true
	}
	return out
}

func TestTickLoadsRows(t *testing.T) {
	s, _ := newTestStore(t)
	cmds := s.Tick()
	if want := len(kinds.Default().Kinds()); len(cmds) != want {
		t.Fatalf("got %d fetches, want %d", len(cmds), want)
	}
	s.Apply(run(t, cmds[0]))
	e := s.Entry(kinds.Actors)
	if got := names(e.Rows); !got["atlas"] || !got["luna"] || len(got) != 4 {
		t.Fatalf("rows = %v", got)
	}
	if e.Err != nil || !e.Loaded() {
		t.Fatalf("entry err = %v, loaded = %v", e.Err, e.Loaded())
	}
	if _, ok := s.clients.Monitor.State(cluster.ATEAPI).(cluster.Live); !ok {
		t.Fatalf("monitor state = %#v", s.clients.Monitor.State(cluster.ATEAPI))
	}
}

func TestTickSkipsKindInFlight(t *testing.T) {
	s, _ := newTestStore(t)
	first := s.Tick()
	if again := s.Tick(); len(again) != 0 {
		t.Fatalf("second tick started %d fetches while one was in flight", len(again))
	}
	s.Apply(run(t, first[0]))
	if next := s.Tick(); len(next) != 1 {
		t.Fatalf("tick after apply started %d fetches, want 1", len(next))
	}
}

func TestHangingFetchTimesOutAndKeepsRows(t *testing.T) {
	s, srv := newTestStore(t)
	s.Apply(run(t, s.Tick()[0]))

	s.timeout = 50 * time.Millisecond
	srv.SetFault("ListActors", fakeate.Fault{Hang: true})
	s.Apply(run(t, s.Tick()[0]))

	e := s.Entry(kinds.Actors)
	if e.Err == nil {
		t.Fatal("entry has no error after a timed-out fetch")
	}
	if len(e.Rows) != 4 {
		t.Fatalf("stale entry kept %d rows, want 4", len(e.Rows))
	}
	d, ok := s.clients.Monitor.State(cluster.ATEAPI).(cluster.Degraded)
	if !ok || d.Cause != cluster.Unreachable {
		t.Fatalf("monitor state = %#v, want Degraded Unreachable", s.clients.Monitor.State(cluster.ATEAPI))
	}
	if len(s.Tick()) != 1 {
		t.Fatal("timed-out fetch left the kind in flight")
	}
}

func TestFailureThenSuccessClearsError(t *testing.T) {
	s, srv := newTestStore(t, fakeate.WithFault("ListActors", fakeate.Fault{Code: codes.Unavailable}))
	s.Apply(run(t, s.Tick()[0]))
	if e := s.Entry(kinds.Actors); e.Err == nil || e.Loaded() {
		t.Fatalf("first failed fetch: err = %v, loaded = %v", e.Err, e.Loaded())
	}
	srv.SetFault("ListActors", fakeate.Fault{})
	s.Apply(run(t, s.Tick()[0]))
	if e := s.Entry(kinds.Actors); e.Err != nil || len(e.Rows) != 4 {
		t.Fatalf("after recovery: err = %v, rows = %d", e.Err, len(e.Rows))
	}
}

func TestPutSupersedesFetchInFlight(t *testing.T) {
	s, _ := newTestStore(t)
	s.Apply(run(t, s.Tick()[0]))

	inFlight := s.Tick()[0]
	luna := kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "luna"}
	resumed := &ateapi.Actor{
		Metadata: &ateapi.ResourceMetadata{Atespace: "opencode-agents", Name: "luna", Uid: "luna-uid"},
		Status:   &ateapi.ActorStatus{State: ateapi.ActorState_ACTOR_STATE_RUNNING},
	}
	s.put(kinds.ActorKind().Row(resumed))

	s.Apply(run(t, inFlight))
	var got *ateapi.Actor
	for a := range kinds.RowsOf(s, kinds.ActorsRef) {
		if a.GetMetadata().GetName() == luna.Name {
			got = a
		}
	}
	if got.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_RUNNING {
		t.Fatalf("luna state = %v; the overtaken fetch replaced the action result", got.GetStatus().GetState())
	}
	if len(s.Tick()) != 1 {
		t.Fatal("overtaken fetch left the kind in flight")
	}
}

func TestActionStateDefaultsToNone(t *testing.T) {
	s, _ := newTestStore(t)
	k := kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "mars"}
	if _, ok := s.ActionState(k).(kinds.NoAction); !ok {
		t.Fatalf("default = %#v", s.ActionState(k))
	}
	s.setActionState(k, kinds.ActionFailed{Action: "resume", Err: errors.New("no room")})
	if _, ok := s.ActionState(k).(kinds.ActionFailed); !ok {
		t.Fatalf("after set = %#v", s.ActionState(k))
	}
	s.setActionState(k, kinds.NoAction{})
	if _, ok := s.ActionState(k).(kinds.NoAction); !ok {
		t.Fatalf("after clear = %#v", s.ActionState(k))
	}
}

func TestUnregisteredKindPanicsNamingIt(t *testing.T) {
	s, _ := newTestStore(t)
	defer func() {
		if r := recover(); r != "store: pallets is not registered" {
			t.Fatalf("recovered %v", r)
		}
	}()
	s.Rows("pallets")
}
