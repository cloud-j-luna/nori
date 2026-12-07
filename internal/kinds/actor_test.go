// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/cloud-j-luna/nori/internal/cluster"
)

var testNow = time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)

// testCtx is a context whose lookup holds no rows and no actions.
var testCtx = Ctx{Now: testNow, Lookup: fakeLookup{}}

type fakeLookup struct {
	rows    map[KindID][]Row
	actions map[Key]ActionState
	stale   map[KindID]bool
	// settling maps a key to the action that succeeded on it, which no kind
	// has been fetched since.
	settling map[Key]string
}

func (l fakeLookup) Settling(k Key, _ KindID) (string, bool) {
	a, ok := l.settling[k]
	return a, ok
}

func (l fakeLookup) Rows(k KindID) []Row { return l.rows[k] }

func (l fakeLookup) Fresh(k KindID) bool { return l.rows[k] != nil && !l.stale[k] }

func (l fakeLookup) ActionState(k Key) ActionState {
	if s, ok := l.actions[k]; ok {
		return s
	}
	return NoAction{}
}

func actorWith(state ateapi.ActorState) *ateapi.Actor {
	return &ateapi.Actor{
		Metadata: &ateapi.ResourceMetadata{Atespace: "ns", Name: "a", Uid: "u1"},
		Status:   &ateapi.ActorStatus{State: state},
	}
}

func TestActorHealth(t *testing.T) {
	key := Key{Kind: Actors, Scope: "ns", Name: "a"}
	deleting := actorWith(ateapi.ActorState_ACTOR_STATE_RUNNING)
	deleting.Metadata.DeleteTime = timestamppb.New(testNow)
	tests := []struct {
		name   string
		actor  *ateapi.Actor
		action ActionState
		want   Health
	}{
		{"delete_time beats everything", deleting, ActionFailed{Err: errors.New("x")}, Progressing},
		{"crashed", actorWith(ateapi.ActorState_ACTOR_STATE_CRASHED), nil, Failed},
		{"crashed beats failed action", actorWith(ateapi.ActorState_ACTOR_STATE_CRASHED), ActionFailed{Err: errors.New("x")}, Failed},
		{"action failed", actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED), ActionFailed{Err: errors.New("no room")}, Warning},
		{"action failed beats in flight state", actorWith(ateapi.ActorState_ACTOR_STATE_RUNNING), ActionFailed{Err: errors.New("x")}, Warning},
		{"action in flight", actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED), InFlight{Action: "ctrl+r"}, Progressing},
		{"resuming", actorWith(ateapi.ActorState_ACTOR_STATE_RESUMING), nil, Progressing},
		{"suspending", actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDING), nil, Progressing},
		{"reverting", actorWith(ateapi.ActorState_ACTOR_STATE_REVERTING), nil, Progressing},
		{"deleting", actorWith(ateapi.ActorState_ACTOR_STATE_DELETING), nil, Progressing},
		{"running", actorWith(ateapi.ActorState_ACTOR_STATE_RUNNING), nil, OK},
		{"suspended", actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED), nil, Idle},
		{"unspecified", actorWith(ateapi.ActorState_ACTOR_STATE_UNSPECIFIED), nil, Unknown},
		{"out of range", actorWith(ateapi.ActorState(9)), nil, Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lk := fakeLookup{actions: map[Key]ActionState{}}
			if tt.action != nil {
				lk.actions[key] = tt.action
			}
			ctx := Ctx{Now: testNow, Lookup: lk}
			if got := actorHealth(ctx, tt.actor); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestActorColumns(t *testing.T) {
	want := []string{"NAME", "STATE", "MESSAGE", "TEMPLATE", "WORKER", "ATESPACE", "SNAPSHOT", "AGE"}
	if got := columnTitles(ActorKind().Columns); !slices.Equal(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}
}

func cellsByName(t *testing.T, ctx Ctx, a *ateapi.Actor) map[string]string {
	t.Helper()
	k := ActorKind().erase()
	cells := k.Cells(ctx, Row{obj: a})
	out := map[string]string{}
	for i, ci := range k.Columns {
		out[ci.Title] = cells[i]
	}
	return out
}

func TestActorCellsCapture(t *testing.T) {
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*ateapi.Actor{}
	for _, a := range actors {
		byName[a.GetMetadata().GetName()] = a
	}
	tests := []struct {
		actor string
		want  map[string]string
	}{
		{"luna", map[string]string{"NAME": "luna", "STATE": "Suspended", "MESSAGE": "", "TEMPLATE": "opencode-agent", "WORKER": "", "ATESPACE": "opencode-agents", "SNAPSHOT": "memory", "AGE": "1d"}},
		{"atlas", map[string]string{"NAME": "atlas", "STATE": "Running", "MESSAGE": "", "TEMPLATE": "opencode-server", "WORKER": "opencode-workers-86d57d44bf-x6cz7", "ATESPACE": "opencode-agents", "SNAPSHOT": "memory", "AGE": "23h"}},
	}
	for _, tt := range tests {
		t.Run(tt.actor, func(t *testing.T) {
			got := cellsByName(t, testCtx, byName[tt.actor])
			for col, want := range tt.want {
				if got[col] != want {
					t.Errorf("%s = %q, want %q", col, got[col], want)
				}
			}
		})
	}
}

func TestActorCellsStates(t *testing.T) {
	actors, err := fakeate.LoadActors("states/actors.json")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*ateapi.Actor{}
	for _, a := range actors {
		byName[a.GetMetadata().GetName()] = a
	}
	failKey := Key{Kind: Actors, Scope: "opencode-agents", Name: "resuming"}
	lk := fakeLookup{actions: map[Key]ActionState{failKey: ActionFailed{Err: errors.New("no worker has room")}}}
	tests := []struct {
		name, actor, col, want string
	}{
		{"crash message", "crashed", "MESSAGE", "sandbox exited with code 137"},
		{"action error", "resuming", "MESSAGE", "no worker has room"},
		{"no message", "deleting", "MESSAGE", ""},
		{"cross atespace template", "cross-space", "TEMPLATE", "opencode-agents/opencode-agent-v2"},
		{"pending snapshot upload", "cross-space", "SNAPSHOT", "memory ↑"},
		{"no snapshot", "crashed", "SNAPSHOT", ""},
		{"unknown state", "future-state", "STATE", "STATE(9)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cellsByName(t, Ctx{Now: testNow, Lookup: lk}, byName[tt.actor])[tt.col]
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestActorList(t *testing.T) {
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	stale := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	stale.Metadata = &ateapi.ResourceMetadata{Atespace: "opencode-agents", Name: "luna", Uid: "dup"}
	withDup := slices.Concat(actors, []*ateapi.Actor{stale})

	tests := []struct {
		name     string
		actors   []*ateapi.Actor
		opts     []fakeate.Option
		wantRaw  int
		wantRows int
	}{
		{"single page", actors, nil, 4, 4},
		{"many pages", actors, []fakeate.Option{fakeate.WithPageSize(1)}, 4, 4},
		{"empty page with token", actors, []fakeate.Option{fakeate.WithPageSize(2), fakeate.WithEmptyPage()}, 4, 4},
		{"duplicate across pages", withDup, []fakeate.Option{fakeate.WithPageSize(1)}, 5, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: tt.actors}, tt.opts...)
			clients := &cluster.Clients{Control: ctl}

			raw, err := ActorKind().List(t.Context(), clients)
			if err != nil || len(raw) != tt.wantRaw {
				t.Fatalf("raw list = %d, %v; want %d", len(raw), err, tt.wantRaw)
			}
			rows, err := ActorKind().erase().List(t.Context(), clients)
			if err != nil || len(rows) != tt.wantRows {
				t.Fatalf("rows = %d, %v; want %d", len(rows), err, tt.wantRows)
			}
			for _, r := range rows {
				if r.Key.Name == "atlas" && r.Version != "30" {
					t.Fatalf("atlas version = %q, want 30", r.Version)
				}
			}
			if tt.wantRaw != tt.wantRows {
				for _, r := range rows {
					if r.Key.Name == "luna" && r.UID != "dup" {
						t.Fatalf("luna uid = %q, want the last occurrence", r.UID)
					}
				}
			}
		})
	}
}
