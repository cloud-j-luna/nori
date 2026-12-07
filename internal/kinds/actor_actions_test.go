// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/proto"
)

func TestActorActionEnabled(t *testing.T) {
	k := ActorKind().erase()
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
		{"ctrl+v", ateapi.ActorState_ACTOR_STATE_RUNNING, true, ""},
		{"ctrl+v", ateapi.ActorState_ACTOR_STATE_CRASHED, true, ""},
		{"ctrl+v", ateapi.ActorState_ACTOR_STATE_SUSPENDED, false, "nothing to revert: already at its uploaded snapshot"},
		{"ctrl+v", ateapi.ActorState_ACTOR_STATE_RESUMING, false, "revert needs Running, Crashed, or Suspended with a node-local snapshot"},
		{"ctrl+v", ateapi.ActorState_ACTOR_STATE_REVERTING, false, "revert needs Running, Crashed, or Suspended with a node-local snapshot"},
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
	want := []KeyInfo{
		{"ctrl+r", "resume", "Resuming…", "resumed", ""},
		{"ctrl+s", "suspend", "Suspending…", "suspended", ""},
		{"ctrl+v", "revert", "Reverting…", "reverted", ""},
		{"ctrl+d", "delete", "Deleting…", "deleted", "name"},
	}
	if got := k.Actions; !slices.Equal(got, want) {
		t.Fatalf("actions = %v", got)
	}
	local := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	local.Status.LastAssignedGeneration = 2
	local.Status.Snapshots = []*ateapi.Snapshot{{Generation: 1, Locality: "old-node"}, {Generation: 2, Locality: "node-a"}}
	if ok, reason := k.ActionEnabled("ctrl+v", Row{obj: local}); !ok {
		t.Fatalf("revert of a suspended actor with a node-local latest snapshot: %q", reason)
	}
	local.Status.Snapshots[1].Locality = ""
	if ok, _ := k.ActionEnabled("ctrl+v", Row{obj: local}); ok {
		t.Fatal("revert is enabled when only an older snapshot is on a node")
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
		{"revert", "ctrl+v", current("atlas"), nil, ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", 31},
		{"revert stale version", "ctrl+v", stale("atlas", func(m *ateapi.ResourceMetadata) { m.Version-- }), cluster.ErrConflict, ateapi.ActorState_ACTOR_STATE_RUNNING, "", 30},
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
			_, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: actors, Workers: workers})
			c := &cluster.Clients{Control: ctl}
			a := tt.row(byName)

			row, note, err := ActorKind().erase().RunAction(t.Context(), c, tt.key, ActorKind().Row(a), "")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				got := object[*ateapi.Actor](row)
				if row.Key != ActorKind().Row(a).Key || got.GetStatus().GetState() != tt.wantState || note != tt.wantNote {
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
		{"ctrl+v", "RevertActor", "atlas"},
	} {
		t.Run(tt.method, func(t *testing.T) {
			actors, err := fakeate.LoadActors("kind/actor.json")
			if err != nil {
				t.Fatal(err)
			}
			_, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: actors}, fakeate.WithFault(tt.method, fakeate.Fault{Empty: true}))
			i := slices.IndexFunc(actors, func(a *ateapi.Actor) bool { return a.GetMetadata().GetName() == tt.actor })
			a := actors[i]
			row, _, err := ActorKind().erase().RunAction(t.Context(), &cluster.Clients{Control: ctl}, tt.key, ActorKind().Row(a), "")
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
		templateRows = append(templateRows, TemplateKind().Row(tpl))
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
			got, ok := ActorKind().erase().Preview(ctx, "ctrl+r", Row{obj: tt.actor}, "")
			if !ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v %v, want %+v", got, ok, tt.want)
			}
		})
	}
	if _, ok := ActorKind().erase().Preview(testCtx, "ctrl+s", Row{obj: luna}, ""); ok {
		t.Fatal("suspend has a preview")
	}
}

func TestInFlightReplacesState(t *testing.T) {
	a := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	lk := fakeLookup{actions: map[Key]ActionState{ActorKind().Row(a).Key: InFlight{Action: "ctrl+r"}}}
	if got := ActorKind().erase().Cells(Ctx{Now: testNow, Lookup: lk}, ActorKind().Row(a))[1]; got != "Resuming…" {
		t.Fatalf("STATE = %q while resuming", got)
	}
}

func TestResumePreviewBooksResumesAhead(t *testing.T) {
	templates, err := fakeate.LoadTemplates("kind/actor-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var templateRows []Row
	for _, tpl := range templates {
		templateRows = append(templateRows, TemplateKind().Row(tpl))
	}
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*ateapi.Actor{}
	for _, a := range actors {
		byName[a.GetMetadata().GetName()] = a
	}
	const roomy = "404af243-3bd2-4778-a02b-baaff8805d96"
	landed := proto.CloneOf(byName["mars"])
	landed.Status.State = ateapi.ActorState_ACTOR_STATE_RUNNING
	landed.Status.WorkerAssignment = &ateapi.WorkerAssignment{Worker: &ateapi.ObjectRef{Name: roomy}}
	orphan := proto.CloneOf(byName["mars"])
	orphan.ActorTemplate = &ateapi.ObjectRef{Atespace: "other", Name: "gone"}
	actorRows := func(mars *ateapi.Actor) []Row {
		return []Row{ActorKind().Row(byName["luna"]), ActorKind().Row(mars), ActorKind().Row(byName["atlas"])}
	}
	bothFree := workerRows(t, "kind/worker.json")
	for i, r := range bothFree {
		w := proto.CloneOf(object[*ateapi.Worker](r))
		w.Status.Allocated = nil
		bothFree[i].obj = w
	}
	marsKey := Key{Kind: Actors, Scope: "opencode-agents", Name: "mars"}
	template := []string{"template opencode-agent", "1000m", "2.0Gi"}
	ahead := []string{"1 resume in flight", "1000m", "2.0Gi"}
	tests := []struct {
		name     string
		mars     *ateapi.Actor
		workers  []Row
		actions  map[Key]ActionState
		settling map[Key]string
		want     Preview
	}{
		{"a resume in flight takes the only room", byName["mars"], workerRows(t, "kind/worker.json"),
			map[Key]ActionState{marsKey: InFlight{Action: "ctrl+r"}}, nil, Preview{
				Rows:    [][]string{template, ahead, {"largest free after them", "0m", "448Mi"}},
				Verdict: VerdictWarn, Reason: "Will not fit: no worker has 1000m and 2.0Gi free",
			}},
		{"a resume that landed before the worker rows", landed, workerRows(t, "kind/worker.json"),
			nil, map[Key]string{marsKey: "ctrl+r"}, Preview{
				Rows:    [][]string{template, ahead, {"largest free after them", "0m", "448Mi"}},
				Verdict: VerdictWarn, Reason: "Will not fit: no worker has 1000m and 2.0Gi free",
			}},
		{"worker rows that show the landed resume", landed, workerRows(t, "kind/worker.json"),
			nil, nil, Preview{
				Rows:    [][]string{template, {"largest free worker", "1000m", "2.4Gi"}},
				Verdict: VerdictProceed, Reason: "Fits on a worker",
			}},
		{"room left for both", byName["mars"], bothFree,
			map[Key]ActionState{marsKey: InFlight{Action: "ctrl+r"}}, nil, Preview{
				Rows:    [][]string{template, ahead, {"largest free after them", "1000m", "2.4Gi"}},
				Verdict: VerdictProceed, Reason: "Fits on a worker",
			}},
		{"a suspend in flight books nothing", byName["mars"], workerRows(t, "kind/worker.json"),
			map[Key]ActionState{marsKey: InFlight{Action: "ctrl+s"}}, map[Key]string{marsKey: "ctrl+s"}, Preview{
				Rows:    [][]string{template, {"largest free worker", "1000m", "2.4Gi"}},
				Verdict: VerdictProceed, Reason: "Fits on a worker",
			}},
		{"a failed resume books nothing", byName["mars"], workerRows(t, "kind/worker.json"),
			map[Key]ActionState{marsKey: ActionFailed{Action: "ctrl+r"}}, nil, Preview{
				Rows:    [][]string{template, {"largest free worker", "1000m", "2.4Gi"}},
				Verdict: VerdictProceed, Reason: "Fits on a worker",
			}},
		{"a resume in flight with an unknown template", orphan, workerRows(t, "kind/worker.json"),
			map[Key]ActionState{marsKey: InFlight{Action: "ctrl+r"}}, nil, Preview{
				Rows:    [][]string{template, {"largest free worker", "1000m", "2.4Gi"}},
				Verdict: VerdictUnknown, Reason: "Fit unknown: template other/gone is not listed",
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lk := fakeLookup{
				rows:     map[KindID][]Row{Templates: templateRows, Workers: tt.workers, Actors: actorRows(tt.mars)},
				actions:  tt.actions,
				settling: tt.settling,
			}
			got, ok := ActorKind().erase().Preview(Ctx{Now: testNow, Lookup: lk}, "ctrl+r", ActorKind().Row(byName["luna"]), "")
			if !ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v %v, want %+v", got, ok, tt.want)
			}
		})
	}
}

func TestRevertPreview(t *testing.T) {
	uploaded := func(gen int32, locality string) *ateapi.Snapshot {
		return &ateapi.Snapshot{
			Generation: gen, Fidelity: ateapi.SnapshotFidelity_SNAPSHOT_FIDELITY_MEMORY, Locality: locality,
			DurableSnapshot: &ateapi.SnapshotStorage{State: ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_COMPLETED},
		}
	}
	pending := func(gen int32, locality string) *ateapi.Snapshot {
		s := uploaded(gen, locality)
		s.DurableSnapshot.State = ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_PENDING
		return s
	}
	actor := func(state ateapi.ActorState, last int32, snaps ...*ateapi.Snapshot) *ateapi.Actor {
		a := actorWith(state)
		a.Status.LastAssignedGeneration = last
		a.Status.Snapshots = snaps
		return a
	}
	running := actor(ateapi.ActorState_ACTOR_STATE_RUNNING, 6, uploaded(5, ""), uploaded(6, "node-a"))
	running.Status.WorkerAssignment = &ateapi.WorkerAssignment{WorkerPod: "pool-abc"}
	tests := []struct {
		name  string
		actor *ateapi.Actor
		want  Preview
	}{
		{"running", running, Preview{
			Words: true, Rows: [][]string{{"discards", "the running sandbox on pool-abc"}, {"returns to", "snapshot 6, memory"}},
			Verdict: VerdictWarn, Reason: "Work since snapshot 6 is lost",
		}},
		{"crashed", actor(ateapi.ActorState_ACTOR_STATE_CRASHED, 3, uploaded(3, "")), Preview{
			Words: true, Rows: [][]string{{"discards", "the crashed sandbox"}, {"returns to", "snapshot 3, memory"}},
			Verdict: VerdictProceed, Reason: "Work since snapshot 3 was lost in the crash",
		}},
		{"suspended with an uploaded local snapshot", actor(ateapi.ActorState_ACTOR_STATE_SUSPENDED, 4, uploaded(4, "node-a")), Preview{
			Words: true, Rows: [][]string{{"discards", "the node copy of snapshot 4 on node node-a"}, {"returns to", "snapshot 4, memory"}},
			Verdict: VerdictProceed, Reason: "Snapshot 4 is uploaded, so no work is lost",
		}},
		{"suspended before the upload", actor(ateapi.ActorState_ACTOR_STATE_SUSPENDED, 4, uploaded(3, ""), pending(4, "node-a")), Preview{
			Words: true, Rows: [][]string{{"discards", "snapshot 4 on node node-a"}, {"returns to", "snapshot 3, memory"}},
			Verdict: VerdictWarn, Reason: "Snapshot 4 is not uploaded yet and is lost",
		}},
		{"nothing uploaded", actor(ateapi.ActorState_ACTOR_STATE_CRASHED, 0), Preview{
			Words: true, Rows: [][]string{{"discards", "the crashed sandbox"}, {"returns to", "no uploaded snapshot"}},
			Verdict: VerdictUnknown, Reason: "No uploaded snapshot is listed to return to",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ActorKind().erase().Preview(testCtx, "ctrl+v", Row{obj: tt.actor}, "")
			if !ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v %v, want %+v", got, ok, tt.want)
			}
		})
	}
}

func TestDeleteInput(t *testing.T) {
	k := ActorKind().erase()
	r := ActorKind().Row(actorWith(ateapi.ActorState_ACTOR_STATE_RUNNING))
	if got := k.InputInitial("ctrl+d", r); got != "" {
		t.Fatalf("initial %q", got)
	}
	for _, tt := range []struct{ text, want string }{
		{"", "type a to delete it"},
		{"A", "type a to delete it"},
		{"a ", "type a to delete it"},
		{"a", ""},
	} {
		if got := k.CheckInput("ctrl+d", r, tt.text); got != tt.want {
			t.Errorf("CheckInput(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
	if got := k.CheckInput("ctrl+r", r, "x"); got != "resume takes no text" {
		t.Fatalf("resume with text: %q", got)
	}
}

func TestDeletePreview(t *testing.T) {
	tags, err := fakeate.LoadTags("states/tags.json")
	if err != nil {
		t.Fatal(err)
	}
	var tagRows []Row
	for _, tg := range tags {
		tagRows = append(tagRows, TagKind().Row(tg))
	}
	running := actorWith(ateapi.ActorState_ACTOR_STATE_RUNNING)
	running.Metadata.Atespace, running.Metadata.Name = "opencode-agents", "luna"
	running.Status.WorkerAssignment = &ateapi.WorkerAssignment{WorkerPod: "pool-abc"}
	suspended := actorWith(ateapi.ActorState_ACTOR_STATE_SUSPENDED)
	lk := fakeLookup{rows: map[KindID][]Row{Tags: tagRows}}
	tests := []struct {
		name  string
		actor *ateapi.Actor
		want  Preview
	}{
		{"running with a tag", running, Preview{Words: true, Rows: [][]string{
			{"deletes", "the actor and its snapshots"}, {"stops", "its sandbox on pool-abc"}, {"keeps", "1 tag taken from it"},
		}, Verdict: VerdictWarn, Reason: "This cannot be undone"}},
		{"suspended", suspended, Preview{Words: true, Rows: [][]string{
			{"deletes", "the actor and its snapshots"},
		}, Verdict: VerdictWarn, Reason: "This cannot be undone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ActorKind().erase().Preview(Ctx{Now: testNow, Lookup: lk}, "ctrl+d", Row{obj: tt.actor}, "")
			if !ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDeleteRun(t *testing.T) {
	for _, tt := range []struct {
		name    string
		mutate  func(*ateapi.ResourceMetadata)
		wantErr error
		gone    bool
	}{
		{"deleted", func(*ateapi.ResourceMetadata) {}, nil, true},
		{"stale version", func(m *ateapi.ResourceMetadata) { m.Version-- }, cluster.ErrConflict, false},
		{"recreated actor", func(m *ateapi.ResourceMetadata) { m.Uid = "11111111-1111-1111-1111-111111111111" }, cluster.ErrConflict, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			actors, err := fakeate.LoadActors("kind/actor.json")
			if err != nil {
				t.Fatal(err)
			}
			_, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: actors})
			a := proto.CloneOf(actors[slices.IndexFunc(actors, func(a *ateapi.Actor) bool { return a.GetMetadata().GetName() == "atlas" })])
			tt.mutate(a.Metadata)
			row, _, err := ActorKind().erase().RunAction(t.Context(), &cluster.Clients{Control: ctl}, "ctrl+d", ActorKind().Row(a), "atlas")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && object[*ateapi.Actor](row).GetMetadata().GetDeleteTime() == nil {
				t.Fatal("the response is not marked for deletion")
			}
			_, getErr := ctl.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: actorRef(a)})
			if gone := getErr != nil; gone != tt.gone {
				t.Fatalf("gone = %v, want %v", gone, tt.gone)
			}
		})
	}
}
