// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

var (
	lunaKey  = kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "luna"}
	atlasKey = kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "atlas"}
)

func loadedStore(t *testing.T, opts ...fakeate.Option) (*Store, *fakeate.Server) {
	t.Helper()
	s, srv := newTestStore(t, opts...)
	s.Apply(run(t, s.Tick()[0]))
	return s, srv
}

// shown is the row for k as the store holds it now, or a bare Key when it
// holds none.
func shown(s *Store, k kinds.Key) kinds.Row {
	if r, ok := s.Row(k); ok {
		return r
	}
	return kinds.Row{Key: k}
}

func startAction(t *testing.T, s *Store, k kinds.Key, action string) tea.Cmd {
	t.Helper()
	cmd, err := s.StartAction(shown(s, k), action, "")
	if err != nil {
		t.Fatalf("StartAction(%v, %s): %v", k, action, err)
	}
	if _, ok := s.ActionState(k).(kinds.InFlight); !ok {
		t.Fatalf("state after start = %#v, want InFlight", s.ActionState(k))
	}
	return cmd
}

func done(t *testing.T, cmd tea.Cmd) ActionDone {
	t.Helper()
	m, ok := cmd().(ActionDone)
	if !ok {
		t.Fatalf("cmd returned %T", m)
	}
	return m
}

func actor(t *testing.T, s *Store, k kinds.Key) *ateapi.Actor {
	t.Helper()
	for a := range kinds.RowsOf(s, kinds.ActorsRef) {
		if a.GetMetadata().GetAtespace() == k.Scope && a.GetMetadata().GetName() == k.Name {
			return a
		}
	}
	t.Fatalf("no row for %v", k)
	return nil
}

func refresh(t *testing.T, s *Store) {
	t.Helper()
	cmds := s.Tick()
	if len(cmds) != 1 {
		t.Fatalf("tick started %d fetches", len(cmds))
	}
	s.Apply(run(t, cmds[0]))
}

func TestActionSucceeds(t *testing.T) {
	tests := []struct {
		name      string
		key       kinds.Key
		action    string
		wantState ateapi.ActorState
	}{
		{"resume", lunaKey, "ctrl+r", ateapi.ActorState_ACTOR_STATE_RUNNING},
		{"suspend", atlasKey, "ctrl+s", ateapi.ActorState_ACTOR_STATE_SUSPENDED},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := loadedStore(t)
			cmd := startAction(t, s, tt.key, tt.action)
			if got := s.ActionState(tt.key).(kinds.InFlight).Action; got != tt.action {
				t.Fatalf("in flight action = %q, want %q", got, tt.action)
			}
			inFlight := s.Tick()[0]
			m := done(t, cmd)
			if m.Err != nil || m.Note != "" {
				t.Fatalf("done = %+v", m)
			}
			if refetch := s.ApplyAction(m); refetch == nil {
				t.Fatal("success returned no refetch")
			}
			if _, ok := s.ActionState(tt.key).(kinds.NoAction); !ok {
				t.Fatalf("state = %#v", s.ActionState(tt.key))
			}
			if got := actor(t, s, tt.key).GetStatus().GetState(); got != tt.wantState {
				t.Fatalf("state in store = %v, want %v", got, tt.wantState)
			}
			s.Apply(run(t, inFlight))
			if got := actor(t, s, tt.key).GetStatus().GetState(); got != tt.wantState {
				t.Fatalf("overtaken fetch replaced the response: %v", got)
			}
		})
	}
}

// fetches runs a batch of fetch commands and returns their results by kind.
func fetches(t *testing.T, cmd tea.Cmd) map[kinds.KindID]Loaded {
	t.Helper()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("refetch is not a batch")
	}
	out := map[kinds.KindID]Loaded{}
	for _, c := range batch {
		m := run(t, c)
		out[m.Kind] = m
	}
	return out
}

func TestActionSettlesUntilEveryKindIsRefetched(t *testing.T) {
	s, _ := newTestStore(t)
	early := map[kinds.KindID]Loaded{}
	for _, c := range s.Tick() {
		m := run(t, c)
		early[m.Kind] = m
	}
	s.Apply(early[kinds.Actors])
	before := s.Tick()
	if len(before) != 1 {
		t.Fatalf("tick started %d fetches", len(before))
	}
	stale := run(t, before[0])

	refetch := s.ApplyAction(done(t, startAction(t, s, lunaKey, "ctrl+r")))
	for _, id := range []kinds.KindID{kinds.Actors, kinds.Workers, kinds.Templates} {
		if a, ok := s.Settling(lunaKey, id); !ok || a != "ctrl+r" {
			t.Fatalf("Settling(luna, %s) = %q %v right after the answer", id, a, ok)
		}
	}
	if _, ok := s.Settling(atlasKey, kinds.Workers); ok {
		t.Fatal("atlas is settling without an action")
	}

	s.Apply(early[kinds.Workers])
	s.Apply(stale)
	if _, ok := s.Settling(lunaKey, kinds.Workers); !ok {
		t.Fatal("a fetch started before the answer caught workers up")
	}

	fresh := fetches(t, refetch)
	if len(fresh) != len(kinds.Default().Kinds()) {
		t.Fatalf("refetched %d kinds, want every kind", len(fresh))
	}
	s.Apply(fresh[kinds.Workers])
	if _, ok := s.Settling(lunaKey, kinds.Workers); ok {
		t.Fatal("workers are still behind after a fetch started after the answer")
	}
	if _, ok := s.Settling(lunaKey, kinds.Templates); !ok {
		t.Fatal("templates caught up without a fetch")
	}
	failed := fresh[kinds.Templates]
	failed.Rows, failed.Err = nil, errors.New("down")
	s.Apply(failed)
	if _, ok := s.Settling(lunaKey, kinds.Templates); !ok {
		t.Fatal("a failed fetch caught templates up")
	}
	for _, m := range fresh {
		s.Apply(m)
	}
	if len(s.settling) != 0 {
		t.Fatalf("still settling after every kind was refetched: %v", s.settling)
	}
}

func TestActionStartEndsSettling(t *testing.T) {
	s, _ := loadedStore(t)
	s.ApplyAction(done(t, startAction(t, s, atlasKey, "ctrl+s")))
	startAction(t, s, atlasKey, "ctrl+r")
	if a, ok := s.Settling(atlasKey, kinds.Workers); ok {
		t.Fatalf("still settling %q while the next action runs", a)
	}
}

func TestActionRejected(t *testing.T) {
	tests := []struct {
		name    string
		key     kinds.Key
		action  string
		prepare func(*Store)
		want    string
	}{
		{"second action in flight", lunaKey, "ctrl+r", func(s *Store) { _, _ = s.StartAction(shown(s, lunaKey), "ctrl+r", "") }, errActionInFlight.Error()},
		{"disabled", atlasKey, "ctrl+r", func(*Store) {}, "resume needs Suspended"},
		{"row gone", kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "nope"}, "ctrl+r", func(*Store) {}, errRowGone.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := loadedStore(t)
			tt.prepare(s)
			before := s.ActionState(tt.key)
			cmd, err := s.StartAction(shown(s, tt.key), tt.action, "")
			if err == nil || err.Error() != tt.want || cmd != nil {
				t.Fatalf("StartAction = %v, %v; want error %q", cmd != nil, err, tt.want)
			}
			if after := s.ActionState(tt.key); after != before {
				t.Fatalf("rejected start changed the state from %#v to %#v", before, after)
			}
		})
	}
}

func TestActionRunsAgainstTheShownRow(t *testing.T) {
	t.Run("replaced", func(t *testing.T) {
		s, _ := loadedStore(t)
		pinned := shown(s, lunaKey)
		pinned.UID = "another"
		if cmd, err := s.StartAction(pinned, "ctrl+r", ""); !errors.Is(err, ErrReplaced) || cmd != nil {
			t.Fatalf("StartAction = %v, %v; want ErrReplaced", cmd != nil, err)
		}
		if _, ok := s.ActionState(lunaKey).(kinds.NoAction); !ok {
			t.Fatalf("state = %#v, want NoAction", s.ActionState(lunaKey))
		}
	})
	t.Run("newer version", func(t *testing.T) {
		s, srv := loadedStore(t)
		pinned := shown(s, lunaKey)
		a := proto.CloneOf(actor(t, s, lunaKey))
		a.Metadata.Version++
		srv.SetActors([]*ateapi.Actor{a})
		refresh(t, s)
		cmd, err := s.StartAction(pinned, "ctrl+r", "")
		if err != nil {
			t.Fatal(err)
		}
		if m := done(t, cmd); !errors.Is(m.Err, cluster.ErrConflict) {
			t.Fatalf("err = %v, want ErrConflict", m.Err)
		}
	})
}

func TestActionInFlightOnOtherRow(t *testing.T) {
	s, _ := loadedStore(t)
	startAction(t, s, lunaKey, "ctrl+r")
	startAction(t, s, atlasKey, "ctrl+s")
}

func TestActionAlreadyRunning(t *testing.T) {
	s, _ := loadedStore(t)
	stale := proto.CloneOf(actor(t, s, atlasKey))
	stale.Status.State = ateapi.ActorState_ACTOR_STATE_SUSPENDED
	s.put(kinds.ActorKind().Row(stale))

	m := done(t, startAction(t, s, atlasKey, "ctrl+r"))
	if m.Err != nil || m.Note != "already running" {
		t.Fatalf("done = %+v, want note %q", m, "already running")
	}
	s.ApplyAction(m)
	if got := actor(t, s, atlasKey).GetStatus().GetState(); got != ateapi.ActorState_ACTOR_STATE_RUNNING {
		t.Fatalf("state = %v", got)
	}
}

func TestActionAborted(t *testing.T) {
	tests := []struct {
		name        string
		prepare     func(*testing.T, *Store, *fakeate.Server)
		wantVersion int64
	}{
		{"actor changed since the last fetch", func(t *testing.T, s *Store, _ *fakeate.Server) {
			if _, err := s.clients.Control.SuspendActor(t.Context(), &ateapi.SuspendActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "atlas"}}); err != nil {
				t.Fatal(err)
			}
		}, 31},
		{"server version conflict", func(_ *testing.T, _ *Store, srv *fakeate.Server) {
			srv.SetFault("SuspendActor", fakeate.Fault{Code: codes.Aborted})
		}, 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, srv := loadedStore(t)
			tt.prepare(t, s, srv)

			m := done(t, startAction(t, s, atlasKey, "ctrl+s"))
			if !errors.Is(m.Err, cluster.ErrConflict) {
				t.Fatalf("done = %+v, want ErrConflict", m)
			}
			refetch := s.ApplyAction(m)
			if _, ok := s.ActionState(atlasKey).(kinds.NoAction); !ok {
				t.Fatalf("state = %#v, want NoAction", s.ActionState(atlasKey))
			}
			if refetch == nil {
				t.Fatal("Aborted returned no refetch")
			}
			if len(s.Tick()) != 0 {
				t.Fatal("tick started a second fetch while the refetch was in flight")
			}
			s.Apply(run(t, refetch))
			if got := actor(t, s, atlasKey).GetMetadata().GetVersion(); got != tt.wantVersion {
				t.Fatalf("version after refetch = %d, want %d", got, tt.wantVersion)
			}
		})
	}
}

func TestActionFailedUntilActorChanges(t *testing.T) {
	s, srv := loadedStore(t, fakeate.WithFault("ResumeActor", fakeate.Fault{Code: codes.ResourceExhausted}))

	m := done(t, startAction(t, s, lunaKey, "ctrl+r"))
	if m.Err == nil || m.Err.Error() != "fakeate: injected ResourceExhausted" {
		t.Fatalf("done = %+v", m)
	}
	if refetch := s.ApplyAction(m); refetch != nil {
		t.Fatal("failure returned a refetch")
	}
	assertFailed := func(when string) {
		t.Helper()
		f, ok := s.ActionState(lunaKey).(kinds.ActionFailed)
		if !ok || f.Action != "ctrl+r" || f.Err.Error() != "fakeate: injected ResourceExhausted" {
			t.Fatalf("%s: state = %#v, want ActionFailed resume", when, s.ActionState(lunaKey))
		}
		r, _ := s.Row(lunaKey)
		k := kinds.Default().Kind(kinds.Actors)
		if h := k.Health(s.Ctx(), r); h != kinds.Warning {
			t.Fatalf("%s: health = %v, want Warning", when, h)
		}
	}
	assertFailed("after the failure")
	refresh(t, s)
	assertFailed("after the baseline fetch")
	refresh(t, s)
	assertFailed("after an unchanged fetch")

	srv.SetFault("ResumeActor", fakeate.Fault{})
	if _, err := s.clients.Control.ResumeActor(t.Context(), &ateapi.ResumeActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "luna"}}); err != nil {
		t.Fatal(err)
	}
	refresh(t, s)
	if _, ok := s.ActionState(lunaKey).(kinds.NoAction); !ok {
		t.Fatalf("state after the actor changed = %#v, want NoAction", s.ActionState(lunaKey))
	}
}

// A failed call can itself mutate the actor. A fetch started before the
// failure must not become the baseline, or that mutation would clear the
// failure on the next fetch.
func TestActionFailedIgnoresMutationByTheFailedCall(t *testing.T) {
	s, srv := loadedStore(t, fakeate.WithFault("ResumeActor", fakeate.Fault{Code: codes.ResourceExhausted}))
	cmd := startAction(t, s, lunaKey, "ctrl+r")
	early := run(t, s.Tick()[0])
	m := done(t, cmd)

	srv.SetFault("ResumeActor", fakeate.Fault{})
	if _, err := s.clients.Control.ResumeActor(t.Context(), &ateapi.ResumeActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "luna"}}); err != nil {
		t.Fatal(err)
	}
	s.ApplyAction(m)
	s.Apply(early)
	refresh(t, s)
	if _, ok := s.ActionState(lunaKey).(kinds.ActionFailed); !ok {
		t.Fatalf("state = %#v, want ActionFailed", s.ActionState(lunaKey))
	}
}

func TestActionHangsUntilDeadline(t *testing.T) {
	s, _ := loadedStore(t, fakeate.WithFault("ResumeActor", fakeate.Fault{Hang: true}))
	s.actionTimeout = 50 * time.Millisecond
	start := time.Now()
	m := done(t, startAction(t, s, lunaKey, "ctrl+r"))
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hang outlived the deadline: %v", elapsed)
	}
	if m.Err == nil || m.Err.Error() != "context deadline exceeded" {
		t.Fatalf("err = %v, want the deadline", m.Err)
	}
	s.ApplyAction(m)
	if f, ok := s.ActionState(lunaKey).(kinds.ActionFailed); !ok || !errors.Is(f.Err, m.Err) {
		t.Fatalf("state = %#v, want ActionFailed", s.ActionState(lunaKey))
	}
	if _, ok := s.clients.Monitor.State(cluster.ATEAPI).(cluster.Live); !ok {
		t.Fatalf("an action outcome reached the monitor: %#v", s.clients.Monitor.State(cluster.ATEAPI))
	}
	if _, err := s.StartAction(shown(s, lunaKey), "ctrl+r", ""); err != nil {
		t.Fatalf("retry after a failure: %v", err)
	}
}

func TestKubeConflictRefetches(t *testing.T) {
	pools, err := fakeate.LoadWorkerPools("kind/workerpool.json")
	if err != nil {
		t.Fatal(err)
	}
	objs := make([]runtime.Object, len(pools))
	for i, p := range pools {
		objs[i] = p
	}
	def := kinds.WorkerPoolKind()
	def.Actions = []kinds.Action[*atev1.WorkerPool]{{
		Key:     "ctrl+t",
		Title:   "touch",
		Doing:   "Touching…",
		Done:    "touched",
		Enabled: func(*atev1.WorkerPool) (bool, string) { return true, "" },
		Run: func(_ context.Context, _ *cluster.Clients, p *atev1.WorkerPool, _ string) (*atev1.WorkerPool, string, error) {
			return nil, "", apierrors.NewConflict(schema.GroupResource{Group: "ate.dev", Resource: "workerpools"}, p.Name, errors.New("modified"))
		},
	}}
	defs := []kinds.Definition{def}
	for _, d := range kinds.Builtins() {
		if _, pool := d.(kinds.Def[*atev1.WorkerPool]); !pool {
			defs = append(defs, d)
		}
	}
	r, err := kinds.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	s := New(&cluster.Clients{Ate: fake.NewSimpleClientset(objs...), Monitor: &cluster.Monitor{}}, r, func() time.Time { return testNow })
	s.Apply(run(t, s.Tick()[0]))
	key := kinds.Key{Kind: kinds.WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"}

	m := done(t, startAction(t, s, key, "ctrl+t"))
	if !errors.Is(m.Err, cluster.ErrConflict) {
		t.Fatalf("done = %+v, want ErrConflict", m)
	}
	refetch := s.ApplyAction(m)
	if _, ok := s.ActionState(key).(kinds.NoAction); !ok {
		t.Fatalf("state = %#v, want NoAction", s.ActionState(key))
	}
	if refetch == nil {
		t.Fatal("a Kubernetes conflict returned no refetch")
	}
	s.Apply(run(t, refetch))
	if _, ok := s.Row(key); !ok {
		t.Fatal("the refetch lost the pool")
	}
}
