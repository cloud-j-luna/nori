package fakeate_test

import (
	"context"
	"testing"
	"time"

	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func loadFixtures(t *testing.T) fakeate.Fixtures {
	t.Helper()
	var fx fakeate.Fixtures
	var err error
	if fx.Actors, err = fakeate.LoadActors("kind/actor.json"); err != nil {
		t.Fatal(err)
	}
	if fx.Workers, err = fakeate.LoadWorkers("kind/worker.json"); err != nil {
		t.Fatal(err)
	}
	if fx.Templates, err = fakeate.LoadTemplates("kind/actor-template.json"); err != nil {
		t.Fatal(err)
	}
	if fx.Tags, err = fakeate.LoadTags("kind/tag.json"); err != nil {
		t.Fatal(err)
	}
	if fx.Atespaces, err = fakeate.LoadAtespaces("kind/atespace.json"); err != nil {
		t.Fatal(err)
	}
	return fx
}

func pageActors(t *testing.T, c ateapi.ControlClient, atespace string) (names []string, pages int) {
	t.Helper()
	tok := ""
	for {
		resp, err := c.ListActors(t.Context(), &ateapi.ListActorsRequest{
			Atespace: atespace,
			Options:  &ateapi.ListOptions{PageSize: 1000, PageToken: tok},
		})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, a := range resp.GetActors() {
			names = append(names, a.GetMetadata().GetName())
		}
		if tok = resp.GetNextPageToken(); tok == "" {
			return names, pages
		}
	}
}

func TestPaging(t *testing.T) {
	fx := loadFixtures(t)
	tests := []struct {
		name      string
		opts      []fakeate.Option
		atespace  string
		wantNames []string
		wantPages int
	}{
		{"single page", nil, "", []string{"luna", "mars", "orion", "atlas"}, 1},
		{"page size 1", []fakeate.Option{fakeate.WithPageSize(1)}, "", []string{"luna", "mars", "orion", "atlas"}, 4},
		{"empty page after first", []fakeate.Option{fakeate.WithPageSize(3), fakeate.WithEmptyPage()}, "", []string{"luna", "mars", "orion", "atlas"}, 3},
		{"empty page, single page of data", []fakeate.Option{fakeate.WithEmptyPage()}, "", []string{"luna", "mars", "orion", "atlas"}, 2},
		{"atespace filter", nil, "nowhere", nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, c, done := fakeate.Start(fx, tt.opts...)
			defer done()
			names, pages := pageActors(t, c, tt.atespace)
			if len(names) != len(tt.wantNames) {
				t.Fatalf("names = %v, want %v", names, tt.wantNames)
			}
			for i := range names {
				if names[i] != tt.wantNames[i] {
					t.Fatalf("names = %v, want %v", names, tt.wantNames)
				}
			}
			if pages != tt.wantPages {
				t.Fatalf("pages = %d, want %d", pages, tt.wantPages)
			}
		})
	}
}

func TestListAndGetAllKinds(t *testing.T) {
	_, c, done := fakeate.Start(loadFixtures(t))
	defer done()
	ctx := t.Context()

	if r, err := c.ListWorkers(ctx, &ateapi.ListWorkersRequest{}); err != nil || len(r.GetWorkers()) != 2 {
		t.Fatalf("workers = %v, %v", r, err)
	}
	if r, err := c.ListActorTemplates(ctx, &ateapi.ListActorTemplatesRequest{}); err != nil || len(r.GetActorTemplates()) != 2 {
		t.Fatalf("templates = %v, %v", r, err)
	}
	if r, err := c.ListTags(ctx, &ateapi.ListTagsRequest{}); err != nil || len(r.GetTags()) != 2 {
		t.Fatalf("tags = %v, %v", r, err)
	}
	if r, err := c.ListAtespaces(ctx, &ateapi.ListAtespacesRequest{}); err != nil || len(r.GetAtespaces()) != 1 {
		t.Fatalf("atespaces = %v, %v", r, err)
	}

	a, err := c.GetActor(ctx, &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "atlas"}})
	if err != nil || a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_RUNNING {
		t.Fatalf("get atlas = %v, %v", a, err)
	}
	_, err = c.GetActor(ctx, &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "nope"}})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("get missing = %v", err)
	}
}

func TestFaults(t *testing.T) {
	tests := []struct {
		name string
		code codes.Code
	}{
		{"unauthenticated", codes.Unauthenticated},
		{"permission denied", codes.PermissionDenied},
		{"unavailable", codes.Unavailable},
		{"aborted", codes.Aborted},
		{"resource exhausted", codes.ResourceExhausted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, c, done := fakeate.Start(loadFixtures(t), fakeate.WithFault("ListActors", fakeate.Fault{Code: tt.code}))
			defer done()
			_, err := c.ListActors(t.Context(), &ateapi.ListActorsRequest{})
			if got := status.Code(err); got != tt.code {
				t.Fatalf("code = %v, want %v", got, tt.code)
			}
			if _, err := c.ListWorkers(t.Context(), &ateapi.ListWorkersRequest{}); err != nil {
				t.Fatalf("other method affected: %v", err)
			}
		})
	}
}

func TestSetFaultClears(t *testing.T) {
	s, c, done := fakeate.Start(loadFixtures(t))
	defer done()
	s.SetFault("ListActors", fakeate.Fault{Code: codes.Unavailable})
	if _, err := c.ListActors(t.Context(), &ateapi.ListActorsRequest{}); status.Code(err) != codes.Unavailable {
		t.Fatalf("err = %v", err)
	}
	s.SetFault("ListActors", fakeate.Fault{})
	if _, err := c.ListActors(t.Context(), &ateapi.ListActorsRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestHangEndsAtDeadline(t *testing.T) {
	_, c, done := fakeate.Start(loadFixtures(t), fakeate.WithFault("ListActors", fakeate.Fault{Hang: true}))
	defer done()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.ListActors(ctx, &ateapi.ListActorsRequest{})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("hang outlived deadline: %v", time.Since(start))
	}
}

func TestStateFixturesDecode(t *testing.T) {
	actors, err := fakeate.LoadActors("states/actors.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := actors[len(actors)-1].GetStatus().GetState(); got != 9 {
		t.Fatalf("out-of-range enum = %d, want 9", got)
	}
	if _, err := fakeate.LoadWorkers("states/workers.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := fakeate.LoadTemplates("states/actor-templates.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := fakeate.LoadTags("states/tags.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := fakeate.LoadAtespaces("states/atespaces.json"); err != nil {
		t.Fatal(err)
	}
}

func ref(name string) *ateapi.ObjectRef {
	return &ateapi.ObjectRef{Atespace: "opencode-agents", Name: name}
}

func TestSuspendResume(t *testing.T) {
	type call func(context.Context, ateapi.ControlClient, string) (*ateapi.Actor, bool, error)
	resume := func(ctx context.Context, c ateapi.ControlClient, name string) (*ateapi.Actor, bool, error) {
		r, err := c.ResumeActor(ctx, &ateapi.ResumeActorRequest{Actor: ref(name)})
		return r.GetActor(), r.GetResumed(), err
	}
	suspend := func(ctx context.Context, c ateapi.ControlClient, name string) (*ateapi.Actor, bool, error) {
		r, err := c.SuspendActor(ctx, &ateapi.SuspendActorRequest{Actor: ref(name)})
		return r.GetActor(), false, err
	}
	tests := []struct {
		name        string
		call        call
		actor       string
		wantState   ateapi.ActorState
		wantVersion int64
		wantResumed bool
		wantWorker  string
		wantCode    codes.Code
	}{
		{"resume suspended", resume, "luna", ateapi.ActorState_ACTOR_STATE_RUNNING, 26, true, "opencode-workers-86d57d44bf-7kcvq", codes.OK},
		{"resume running", resume, "atlas", ateapi.ActorState_ACTOR_STATE_RUNNING, 30, false, "opencode-workers-86d57d44bf-x6cz7", codes.OK},
		{"suspend running", suspend, "atlas", ateapi.ActorState_ACTOR_STATE_SUSPENDED, 31, false, "", codes.OK},
		{"suspend suspended", suspend, "mars", ateapi.ActorState_ACTOR_STATE_SUSPENDED, 11, false, "", codes.OK},
		{"resume missing", resume, "nope", 0, 0, false, "", codes.NotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, c, done := fakeate.Start(loadFixtures(t))
			defer done()
			a, resumed, err := tt.call(t.Context(), c, tt.actor)
			if status.Code(err) != tt.wantCode {
				t.Fatalf("err = %v, want %v", err, tt.wantCode)
			}
			if err != nil {
				return
			}
			if a.GetStatus().GetState() != tt.wantState || a.GetMetadata().GetVersion() != tt.wantVersion || resumed != tt.wantResumed {
				t.Fatalf("got %v version %d resumed %v", a.GetStatus().GetState(), a.GetMetadata().GetVersion(), resumed)
			}
			if got := a.GetStatus().GetWorkerAssignment().GetWorkerPod(); got != tt.wantWorker {
				t.Fatalf("worker = %q, want %q", got, tt.wantWorker)
			}
			got, err := c.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: ref(tt.actor)})
			if err != nil || got.GetMetadata().GetVersion() != tt.wantVersion || got.GetStatus().GetState() != tt.wantState {
				t.Fatalf("stored actor = %v, %v", got, err)
			}
		})
	}
}

func TestResumeWithoutRoom(t *testing.T) {
	fx := loadFixtures(t)
	for i, w := range fx.Workers {
		w = proto.CloneOf(w)
		w.Status.Allocated = proto.CloneOf(w.Status.Capacity)
		fx.Workers[i] = w
	}
	_, c, done := fakeate.Start(fx)
	defer done()
	_, err := c.ResumeActor(t.Context(), &ateapi.ResumeActorRequest{Actor: ref("luna")})
	if st := status.Convert(err); st.Code() != codes.ResourceExhausted || st.Message() != "no worker has room for the actor" {
		t.Fatalf("resume with every worker full = %v", err)
	}
	a, err := c.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: ref("luna")})
	if err != nil || a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED || a.GetMetadata().GetVersion() != 25 {
		t.Fatalf("luna after a resume with no room = %v, %v", a, err)
	}
}

func TestSuspendResumeLeaveFixturesAlone(t *testing.T) {
	fx := loadFixtures(t)
	_, c, done := fakeate.Start(fx)
	defer done()
	if _, err := c.ResumeActor(t.Context(), &ateapi.ResumeActorRequest{Actor: ref("luna")}); err != nil {
		t.Fatal(err)
	}
	for _, a := range fx.Actors {
		if a.GetMetadata().GetName() == "luna" && (a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED || a.GetMetadata().GetVersion() != 25) {
			t.Fatalf("fixture luna changed: %v version %d", a.GetStatus().GetState(), a.GetMetadata().GetVersion())
		}
	}
}

func TestSuspendResumeRejectTransitionalStates(t *testing.T) {
	actors, err := fakeate.LoadActors("states/actors.json")
	if err != nil {
		t.Fatal(err)
	}
	_, c, done := fakeate.Start(fakeate.Fixtures{Actors: actors})
	defer done()
	if _, err := c.ResumeActor(t.Context(), &ateapi.ResumeActorRequest{Actor: ref("crashed")}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("resume crashed = %v", err)
	}
	if _, err := c.SuspendActor(t.Context(), &ateapi.SuspendActorRequest{Actor: ref("resuming")}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("suspend resuming = %v", err)
	}
}

func TestActionFaults(t *testing.T) {
	tests := []struct {
		name   string
		method string
		fault  fakeate.Fault
		want   codes.Code
	}{
		{"resume exhausted", "ResumeActor", fakeate.Fault{Code: codes.ResourceExhausted}, codes.ResourceExhausted},
		{"resume aborted", "ResumeActor", fakeate.Fault{Code: codes.Aborted}, codes.Aborted},
		{"suspend hangs", "SuspendActor", fakeate.Fault{Hang: true}, codes.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, c, done := fakeate.Start(loadFixtures(t), fakeate.WithFault(tt.method, tt.fault))
			defer done()
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			var err error
			if tt.method == "ResumeActor" {
				_, err = c.ResumeActor(ctx, &ateapi.ResumeActorRequest{Actor: ref("luna")})
			} else {
				_, err = c.SuspendActor(ctx, &ateapi.SuspendActorRequest{Actor: ref("atlas")})
			}
			if status.Code(err) != tt.want {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			for _, name := range []string{"luna", "atlas"} {
				a, err := c.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: ref(name)})
				if err != nil {
					t.Fatal(err)
				}
				if v := a.GetMetadata().GetVersion(); v != 25 && v != 30 {
					t.Fatalf("%s version %d changed under a fault", name, v)
				}
			}
		})
	}
}
