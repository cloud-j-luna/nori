package kinds

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/proto"
)

func TestActorActionEnabled(t *testing.T) {
	k := ActorKind.erase()
	tests := []struct {
		key        string
		state      ateapi.ActorState
		want       bool
		wantReason string
	}{
		{"ctrl+r", ateapi.ActorState_ACTOR_STATE_SUSPENDED, true, ""},
		{"ctrl+r", ateapi.ActorState_ACTOR_STATE_RUNNING, false, "resume needs Suspended"},
		{"ctrl+r", ateapi.ActorState_ACTOR_STATE_RESUMING, false, "resume needs Suspended"},
		{"ctrl+r", ateapi.ActorState_ACTOR_STATE_CRASHED, false, "resume needs Suspended"},
		{"ctrl+s", ateapi.ActorState_ACTOR_STATE_RUNNING, true, ""},
		{"ctrl+s", ateapi.ActorState_ACTOR_STATE_SUSPENDED, false, "suspend needs Running"},
		{"ctrl+s", ateapi.ActorState_ACTOR_STATE_SUSPENDING, false, "suspend needs Running"},
		{"x", ateapi.ActorState_ACTOR_STATE_RUNNING, false, "no x here"},
	}
	for _, tt := range tests {
		t.Run(tt.key+" "+tt.state.String(), func(t *testing.T) {
			ok, reason := k.ActionEnabled(tt.key, Row{obj: actorWith(tt.state)})
			if ok != tt.want || reason != tt.wantReason {
				t.Fatalf("got %v %q, want %v %q", ok, reason, tt.want, tt.wantReason)
			}
		})
	}
	if got := k.Actions; len(got) != 2 || got[0] != (KeyInfo{"ctrl+r", "resume", "Resuming…", "resumed"}) || got[1] != (KeyInfo{"ctrl+s", "suspend", "Suspending…", "suspended"}) {
		t.Fatalf("actions = %v", got)
	}
}

func TestActorActionRun(t *testing.T) {
	stale := func(name string, mutate func(*ateapi.ResourceMetadata)) func(map[string]*ateapi.Actor) *ateapi.Actor {
		return func(m map[string]*ateapi.Actor) *ateapi.Actor {
			a := proto.CloneOf(m[name])
			mutate(a.Metadata)
			return a
		}
	}
	current := func(name string) func(map[string]*ateapi.Actor) *ateapi.Actor {
		return func(m map[string]*ateapi.Actor) *ateapi.Actor { return m[name] }
	}
	tests := []struct {
		name        string
		key         string
		row         func(map[string]*ateapi.Actor) *ateapi.Actor
		wantErr     error
		wantState   ateapi.ActorState
		wantNote    string
		wantVersion int64
	}{
		{"resume", "ctrl+r", current("luna"), nil, ateapi.ActorState_ACTOR_STATE_RUNNING, "", 26},
		{"resume already running", "ctrl+r", current("atlas"), nil, ateapi.ActorState_ACTOR_STATE_RUNNING, "already running", 30},
		{"suspend", "ctrl+s", current("atlas"), nil, ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", 31},
		{"stale version", "ctrl+r", stale("luna", func(m *ateapi.ResourceMetadata) { m.Version-- }), cluster.ErrConflict, ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", 25},
		{"recreated actor", "ctrl+s", stale("atlas", func(m *ateapi.ResourceMetadata) { m.Uid = "old-uid" }), cluster.ErrConflict, ateapi.ActorState_ACTOR_STATE_RUNNING, "", 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actors, err := fakeate.LoadActors("kind/actor.json")
			if err != nil {
				t.Fatal(err)
			}
			workers, err := fakeate.LoadWorkers("kind/worker.json")
			if err != nil {
				t.Fatal(err)
			}
			byName := map[string]*ateapi.Actor{}
			for _, a := range actors {
				byName[a.GetMetadata().GetName()] = a
			}
			_, ctl, done := fakeate.Start(fakeate.Fixtures{Actors: actors, Workers: workers})
			defer done()
			c := &cluster.Clients{Control: ctl}
			a := tt.row(byName)

			row, note, err := ActorKind.erase().RunAction(t.Context(), c, tt.key, ActorKind.Row(a))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				got := object[*ateapi.Actor](row)
				if row.Key != ActorKind.Row(a).Key || got.GetStatus().GetState() != tt.wantState || note != tt.wantNote {
					t.Fatalf("row %+v state %v note %q", row.Key, got.GetStatus().GetState(), note)
				}
			}
			server, err := ctl.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: actorRef(a)})
			if err != nil {
				t.Fatal(err)
			}
			if server.GetStatus().GetState() != tt.wantState || server.GetMetadata().GetVersion() != tt.wantVersion {
				t.Fatalf("server actor %v version %d, want %v version %d",
					server.GetStatus().GetState(), server.GetMetadata().GetVersion(), tt.wantState, tt.wantVersion)
			}
		})
	}
}

func TestActionResponseWithoutActor(t *testing.T) {
	for _, tt := range []struct{ key, method, actor string }{
		{"ctrl+r", "ResumeActor", "luna"},
		{"ctrl+s", "SuspendActor", "atlas"},
	} {
		t.Run(tt.method, func(t *testing.T) {
			actors, err := fakeate.LoadActors("kind/actor.json")
			if err != nil {
				t.Fatal(err)
			}
			_, ctl, done := fakeate.Start(fakeate.Fixtures{Actors: actors}, fakeate.WithFault(tt.method, fakeate.Fault{Empty: true}))
			defer done()
			i := slices.IndexFunc(actors, func(a *ateapi.Actor) bool { return a.GetMetadata().GetName() == tt.actor })
			a := actors[i]
			row, _, err := ActorKind.erase().RunAction(t.Context(), &cluster.Clients{Control: ctl}, tt.key, ActorKind.Row(a))
			if err == nil || err.Error() != "ateapi answered without the actor" {
				t.Fatalf("err = %v, row %+v", err, row.Key)
			}
		})
	}
}

func TestResumePreview(t *testing.T) {
	templates, err := fakeate.LoadTemplates("kind/actor-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var templateRows []Row
	for _, tpl := range templates {
		templateRows = append(templateRows, TemplateKind.Row(tpl))
	}
	full := workerRows(t, "kind/worker.json")
	for i, r := range full {
		w := proto.CloneOf(object[*ateapi.Worker](r))
		w.Status.Allocated = proto.CloneOf(w.Status.Capacity)
		full[i].obj = w
	}
	luna := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	luna.Metadata.Atespace = "opencode-agents"
	luna.ActorTemplate = &ateapi.ObjectRef{Name: "opencode-agent"}
	orphan := proto.CloneOf(luna)
	orphan.ActorTemplate = &ateapi.ObjectRef{Atespace: "other", Name: "gone"}
	template := []string{"template opencode-agent", "1000m", "2.0Gi"}
	tests := []struct {
		name    string
		actor   *ateapi.Actor
		workers []Row
		stale   bool
		want    Preview
	}{
		{"room on the empty worker", luna, workerRows(t, "kind/worker.json"), false, Preview{
			Rows:    [][]string{template, {"largest free worker", "1000m", "2.4Gi"}},
			Verdict: VerdictProceed, Reason: "Fits on a worker",
		}},
		{"every worker full", luna, full, false, Preview{
			Rows:    [][]string{template, {"largest free worker", "0m", "0Mi"}},
			Verdict: VerdictWarn, Reason: "Will not fit: no worker has 1000m and 2.0Gi free",
		}},
		{"template not listed", orphan, full, false, Preview{
			Rows:    [][]string{{"largest free worker", "0m", "0Mi"}},
			Verdict: VerdictUnknown, Reason: "Fit unknown: template other/gone is not listed",
		}},
		{"workers not loaded", luna, nil, false, Preview{
			Rows:    [][]string{template},
			Verdict: VerdictUnknown, Reason: "Fit unknown: worker capacity unknown",
		}},
		{"workers stale", luna, full, true, Preview{
			Rows:    [][]string{template},
			Verdict: VerdictUnknown, Reason: "Fit unknown: worker capacity unknown",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := Ctx{Now: testNow, Lookup: fakeLookup{rows: map[KindID][]Row{Templates: templateRows, Workers: tt.workers}, stale: map[KindID]bool{Workers: tt.stale}}}
			got, ok := ActorKind.erase().Preview(ctx, "ctrl+r", Row{obj: tt.actor})
			if !ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v %v, want %+v", got, ok, tt.want)
			}
		})
	}
	if _, ok := ActorKind.erase().Preview(testCtx, "ctrl+s", Row{obj: luna}); ok {
		t.Fatal("suspend has a preview")
	}
}

func TestInFlightReplacesState(t *testing.T) {
	a := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	lk := fakeLookup{actions: map[Key]ActionState{ActorKind.Row(a).Key: InFlight{Action: "ctrl+r"}}}
	if got := ActorKind.erase().Cells(Ctx{Now: testNow, Lookup: lk}, ActorKind.Row(a))[1]; got != "Resuming…" {
		t.Fatalf("STATE = %q while resuming", got)
	}
}
