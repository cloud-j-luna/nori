// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package fakeate serves ateapi Control in-process over bufconn for tests.
package fakeate

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Fault makes a method fail with Code and Message, block until the request
// context ends when Hang is set, or answer an empty response when Empty is
// set.
type Fault struct {
	Code    codes.Code
	Message string
	Hang    bool
	Empty   bool
}

type Fixtures struct {
	Actors    []*ateapi.Actor
	Workers   []*ateapi.Worker
	Templates []*ateapi.ActorTemplate
	Tags      []*ateapi.Tag
	Atespaces []*ateapi.Atespace
}

type Option func(*Server)

// WithPageSize forces every list to pages of n items, overriding the request.
func WithPageSize(n int) Option { return func(s *Server) { s.pageSize = n } }

// WithEmptyPage inserts an empty page that still carries a next token after
// the first page of every list.
func WithEmptyPage() Option { return func(s *Server) { s.emptyPage = true } }

// WithLoopingPages answers the last page of every list with a token back to
// the first.
func WithLoopingPages() Option { return func(s *Server) { s.looping = true } }

// WithEndlessPages answers every page of every list with a fresh next token,
// serving empty pages past the last.
func WithEndlessPages() Option { return func(s *Server) { s.endless = true } }

// WithFault injects f into the named method, such as "ListActors".
func WithFault(method string, f Fault) Option {
	return func(s *Server) { s.faults[method] = f }
}

type Server struct {
	ateapi.UnimplementedControlServer

	fx        Fixtures
	pageSize  int
	emptyPage bool
	looping   bool
	endless   bool

	// mu guards faults and fx.Actors. Actors are replaced, never mutated in
	// place, because responses are marshaled after the lock is released.
	mu     sync.Mutex
	faults map[string]Fault
}

// SetFault changes a method's fault while the server runs. A zero Fault
// clears it.
func (s *Server) SetFault(method string, f Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f == (Fault{}) {
		delete(s.faults, method)
		return
	}
	s.faults[method] = f
}

// SetActors replaces every actor the server lists.
func (s *Server) SetActors(actors []*ateapi.Actor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fx.Actors = slices.Clone(actors)
}

// Start serves fx over bufconn and returns a client wired to it. The server
// stops and the client closes when t ends.
func Start(t testing.TB, fx Fixtures, opts ...Option) (*Server, ateapi.ControlClient) {
	t.Helper()
	fx.Actors = slices.Clone(fx.Actors)
	s := &Server{fx: fx, faults: map[string]Fault{}}
	for _, o := range opts {
		o(s)
	}
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer(grpc.UnaryInterceptor(s.intercept))
	ateapi.RegisterControlServer(srv, s)
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///fakeate",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		srv.Stop()
		t.Fatalf("fakeate: dial bufconn: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		srv.Stop()
	})
	return s, ateapi.NewControlClient(conn)
}

func (s *Server) intercept(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
	method := info.FullMethod[strings.LastIndex(info.FullMethod, "/")+1:]
	s.mu.Lock()
	f, ok := s.faults[method]
	s.mu.Unlock()
	switch {
	case !ok:
		return h(ctx, req)
	case f.Hang:
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	case f.Empty:
		return emptyResponse(info.FullMethod)
	}
	return nil, status.Error(f.Code, cmp.Or(f.Message, "fakeate: injected "+f.Code.String()))
}

// emptyResponse returns a zero value of the response type of fullMethod,
// such as "/ate.api.v1.Control/ResumeActor".
func emptyResponse(fullMethod string) (any, error) {
	service, method, _ := strings.Cut(strings.TrimPrefix(fullMethod, "/"), "/")
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service))
	if err != nil {
		return nil, err
	}
	out := d.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(method)).Output()
	mt, err := protoregistry.GlobalTypes.FindMessageByName(out.FullName())
	if err != nil {
		return nil, err
	}
	return mt.New().Interface(), nil
}

// page cuts items into the page named by token. Tokens are page indexes.
func page[T any](s *Server, items []T, opts *ateapi.ListOptions) ([]T, string, error) {
	size := int(opts.GetPageSize())
	if s.pageSize > 0 {
		size = s.pageSize
	}
	if size <= 0 {
		size = max(len(items), 1)
	}
	var pages [][]T
	for i := 0; i < len(items); i += size {
		pages = append(pages, items[i:min(i+size, len(items))])
	}
	if len(pages) == 0 {
		pages = [][]T{nil}
	}
	if s.emptyPage {
		pages = append(pages[:1], append([][]T{nil}, pages[1:]...)...)
	}
	idx := 0
	if tok := opts.GetPageToken(); tok != "" {
		n, err := strconv.Atoi(tok)
		if err != nil || n < 0 || (n >= len(pages) && !s.endless) {
			return nil, "", status.Error(codes.InvalidArgument, "bad page token")
		}
		idx = n
	}
	var out []T
	if idx < len(pages) {
		out = pages[idx]
	}
	next := ""
	switch {
	case s.endless, idx+1 < len(pages):
		next = strconv.Itoa(idx + 1)
	case s.looping:
		next = "0"
	}
	return out, next, nil
}

func inAtespace(want string, md *ateapi.ResourceMetadata) bool {
	return want == "" || md.GetAtespace() == want
}

func find[T any](items []T, md func(T) *ateapi.ResourceMetadata, ref *ateapi.ObjectRef) (T, error) {
	for _, it := range items {
		if m := md(it); m.GetAtespace() == ref.GetAtespace() && m.GetName() == ref.GetName() {
			return it, nil
		}
	}
	var zero T
	return zero, status.Errorf(codes.NotFound, "%s/%s not found", ref.GetAtespace(), ref.GetName())
}

func filter[T any](items []T, md func(T) *ateapi.ResourceMetadata, atespace string) []T {
	var out []T
	for _, it := range items {
		if inAtespace(atespace, md(it)) {
			out = append(out, it)
		}
	}
	return out
}

func (s *Server) actors() []*ateapi.Actor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.fx.Actors)
}

func (s *Server) ListActors(_ context.Context, r *ateapi.ListActorsRequest) (*ateapi.ListActorsResponse, error) {
	items, next, err := page(s, filter(s.actors(), (*ateapi.Actor).GetMetadata, r.GetAtespace()), r.GetOptions())
	return &ateapi.ListActorsResponse{Actors: items, NextPageToken: next}, err
}

func (s *Server) GetActor(_ context.Context, r *ateapi.GetActorRequest) (*ateapi.Actor, error) {
	return find(s.actors(), (*ateapi.Actor).GetMetadata, r.GetActor())
}

// updateActor applies change to a copy of the actor and stores it with a
// bumped version when change reports a mutation.
func (s *Server) updateActor(ref *ateapi.ObjectRef, change func(*ateapi.Actor) (bool, error)) (*ateapi.Actor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.fx.Actors, func(a *ateapi.Actor) bool {
		return a.GetMetadata().GetAtespace() == ref.GetAtespace() && a.GetMetadata().GetName() == ref.GetName()
	})
	if i < 0 {
		return nil, status.Errorf(codes.NotFound, "%s/%s not found", ref.GetAtespace(), ref.GetName())
	}
	a := proto.CloneOf(s.fx.Actors[i])
	if a.Status == nil {
		a.Status = &ateapi.ActorStatus{}
	}
	changed, err := change(a)
	if err != nil || !changed {
		return s.fx.Actors[i], err
	}
	a.Metadata.Version++
	s.fx.Actors[i] = a
	return a, nil
}

// SuspendActor checkpoints a RUNNING actor and returns a SUSPENDED one as it
// is, like ateapi.
func (s *Server) SuspendActor(_ context.Context, r *ateapi.SuspendActorRequest) (*ateapi.SuspendActorResponse, error) {
	a, err := s.updateActor(r.GetActor(), func(a *ateapi.Actor) (bool, error) {
		st := a.GetStatus().GetState()
		if st == ateapi.ActorState_ACTOR_STATE_SUSPENDED {
			return false, nil
		}
		if st != ateapi.ActorState_ACTOR_STATE_RUNNING {
			return false, status.Errorf(codes.FailedPrecondition, "cannot suspend an actor in state %s", st)
		}
		a.Status.State = ateapi.ActorState_ACTOR_STATE_SUSPENDED
		a.Status.WorkerAssignment = nil
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return &ateapi.SuspendActorResponse{Actor: a}, nil
}

// ResumeActor runs a SUSPENDED actor on the first ACTIVE worker with room
// for its template's limits and reports resumed=false for one already
// RUNNING, like ateapi. With no room it answers ResourceExhausted with
// ateapi's message.
func (s *Server) ResumeActor(_ context.Context, r *ateapi.ResumeActorRequest) (*ateapi.ResumeActorResponse, error) {
	resumed := false
	a, err := s.updateActor(r.GetActor(), func(a *ateapi.Actor) (bool, error) {
		st := a.GetStatus().GetState()
		if st == ateapi.ActorState_ACTOR_STATE_RUNNING {
			return false, nil
		}
		if st != ateapi.ActorState_ACTOR_STATE_SUSPENDED {
			return false, status.Errorf(codes.FailedPrecondition, "cannot resume an actor in state %s", st)
		}
		w := s.roomFor(a)
		if w == nil {
			return false, status.Error(codes.ResourceExhausted, "no worker has room for the actor")
		}
		a.Status.State = ateapi.ActorState_ACTOR_STATE_RUNNING
		a.Status.WorkerAssignment = &ateapi.WorkerAssignment{
			Worker:          &ateapi.ObjectRef{Name: w.GetMetadata().GetName()},
			WorkerNamespace: w.GetWorkerNamespace(),
			WorkerPod:       w.GetWorkerPod(),
		}
		resumed = true
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return &ateapi.ResumeActorResponse{Actor: a, Resumed: resumed}, nil
}

// RevertActor returns a RUNNING or CRASHED actor, or a SUSPENDED one whose
// latest snapshot is on a node, to SUSPENDED at its latest uploaded
// snapshot, like ateapi.
func (s *Server) RevertActor(_ context.Context, r *ateapi.RevertActorRequest) (*ateapi.RevertActorResponse, error) {
	a, err := s.updateActor(r.GetActor(), func(a *ateapi.Actor) (bool, error) {
		st := a.GetStatus()
		local := slices.ContainsFunc(st.GetSnapshots(), func(snap *ateapi.Snapshot) bool {
			return snap.GetGeneration() == st.GetLastAssignedGeneration() && snap.GetLocality() != ""
		})
		state := st.GetState()
		if state != ateapi.ActorState_ACTOR_STATE_RUNNING && state != ateapi.ActorState_ACTOR_STATE_CRASHED &&
			(state != ateapi.ActorState_ACTOR_STATE_SUSPENDED || !local) {
			return false, status.Errorf(codes.FailedPrecondition, "actor is not in a revertable state (got: %s)", state)
		}
		var kept *ateapi.Snapshot
		for _, snap := range st.GetSnapshots() {
			if snap.GetDurableSnapshot().GetState() == ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_COMPLETED &&
				(kept == nil || snap.GetGeneration() >= kept.GetGeneration()) {
				kept = snap
			}
		}
		st.Snapshots = nil
		if kept != nil {
			kept.Locality = ""
			st.Snapshots = []*ateapi.Snapshot{kept}
		}
		st.State = ateapi.ActorState_ACTOR_STATE_SUSPENDED
		st.WorkerAssignment, st.AssignedNode, st.Crash = nil, "", nil
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return &ateapi.RevertActorResponse{Actor: a}, nil
}

// DeleteActor removes an actor and returns it marked for deletion, after
// ateapi's uid and version preconditions, which answer Aborted on a
// mismatch.
func (s *Server) DeleteActor(_ context.Context, r *ateapi.DeleteActorRequest) (*ateapi.Actor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := r.GetActor()
	i := slices.IndexFunc(s.fx.Actors, func(a *ateapi.Actor) bool {
		return a.GetMetadata().GetAtespace() == ref.GetAtespace() && a.GetMetadata().GetName() == ref.GetName()
	})
	if i < 0 {
		return nil, status.Errorf(codes.NotFound, "Actor %s/%s not found", ref.GetAtespace(), ref.GetName())
	}
	a := proto.CloneOf(s.fx.Actors[i])
	opts := r.GetOptions()
	if uid := opts.GetUid(); uid != "" && uid != a.GetMetadata().GetUid() {
		return nil, status.Errorf(codes.Aborted, "Actor %s/%s does not have uid %s", ref.GetAtespace(), ref.GetName(), uid)
	}
	if v := opts.GetVersion(); v != 0 && v != a.GetMetadata().GetVersion() {
		return nil, status.Error(codes.Aborted, "concurrent update conflict, please retry")
	}
	s.fx.Actors = slices.Delete(s.fx.Actors, i, i+1)
	a.Metadata.DeleteTime = timestamppb.Now()
	if a.Status == nil {
		a.Status = &ateapi.ActorStatus{}
	}
	a.Status.State = ateapi.ActorState_ACTOR_STATE_DELETING
	return a, nil
}

// roomFor returns the first ACTIVE worker whose free capacity holds the
// limits of a's template, or nil. A template that is not listed needs
// nothing.
func (s *Server) roomFor(a *ateapi.Actor) *ateapi.Worker {
	var need *ateapi.Resources
	ref := a.GetActorTemplate()
	space := cmp.Or(ref.GetAtespace(), a.GetMetadata().GetAtespace())
	if t, err := find(s.fx.Templates, (*ateapi.ActorTemplate).GetMetadata, &ateapi.ObjectRef{Atespace: space, Name: ref.GetName()}); err == nil {
		need = t.GetResources().GetLimits()
	}
	for _, w := range s.fx.Workers {
		st := w.GetStatus()
		if st.GetState() == ateapi.WorkerState_WORKER_STATE_ACTIVE &&
			st.GetCapacity().GetCpuMillicores()-st.GetAllocated().GetCpuMillicores() >= need.GetCpuMillicores() &&
			st.GetCapacity().GetMemoryBytes()-st.GetAllocated().GetMemoryBytes() >= need.GetMemoryBytes() {
			return w
		}
	}
	return nil
}

func (s *Server) ListWorkers(_ context.Context, r *ateapi.ListWorkersRequest) (*ateapi.ListWorkersResponse, error) {
	items, next, err := page(s, s.fx.Workers, r.GetOptions())
	return &ateapi.ListWorkersResponse{Workers: items, NextPageToken: next}, err
}

func (s *Server) GetWorker(_ context.Context, r *ateapi.GetWorkerRequest) (*ateapi.Worker, error) {
	for _, w := range s.fx.Workers {
		if w.GetMetadata().GetName() == r.GetWorker().GetName() {
			return w, nil
		}
	}
	return nil, status.Errorf(codes.NotFound, "worker %s not found", r.GetWorker().GetName())
}

func (s *Server) ListActorTemplates(_ context.Context, r *ateapi.ListActorTemplatesRequest) (*ateapi.ListActorTemplatesResponse, error) {
	items, next, err := page(s, filter(s.fx.Templates, (*ateapi.ActorTemplate).GetMetadata, r.GetAtespace()), r.GetOptions())
	return &ateapi.ListActorTemplatesResponse{ActorTemplates: items, NextPageToken: next}, err
}

func (s *Server) GetActorTemplate(_ context.Context, r *ateapi.GetActorTemplateRequest) (*ateapi.ActorTemplate, error) {
	return find(s.fx.Templates, (*ateapi.ActorTemplate).GetMetadata, r.GetActorTemplate())
}

func (s *Server) ListTags(_ context.Context, r *ateapi.ListTagsRequest) (*ateapi.ListTagsResponse, error) {
	items, next, err := page(s, filter(s.fx.Tags, (*ateapi.Tag).GetMetadata, r.GetAtespace()), r.GetOptions())
	return &ateapi.ListTagsResponse{Tags: items, NextPageToken: next}, err
}

func (s *Server) GetTag(_ context.Context, r *ateapi.GetTagRequest) (*ateapi.Tag, error) {
	return find(s.fx.Tags, (*ateapi.Tag).GetMetadata, r.GetTag())
}

func (s *Server) ListAtespaces(_ context.Context, r *ateapi.ListAtespacesRequest) (*ateapi.ListAtespacesResponse, error) {
	items, next, err := page(s, s.fx.Atespaces, r.GetOptions())
	return &ateapi.ListAtespacesResponse{Atespaces: items, NextPageToken: next}, err
}

func (s *Server) GetAtespace(_ context.Context, r *ateapi.GetAtespaceRequest) (*ateapi.Atespace, error) {
	for _, a := range s.fx.Atespaces {
		if a.GetMetadata().GetName() == r.GetAtespace().GetName() {
			return a, nil
		}
	}
	return nil, status.Errorf(codes.NotFound, "atespace %s not found", r.GetAtespace().GetName())
}

// testdataPath resolves a path under the module's testdata directory.
func testdataPath(rel ...string) string {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata")
	return filepath.Join(append([]string{root}, rel...)...)
}

// loadJSON decodes a protojson file into msg.
func loadJSON(path string, msg proto.Message) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := protojson.Unmarshal(b, msg); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

// LoadActors reads the actors from a fixture under the module's testdata
// directory. Each fixture wraps its list in the List*Response shape that
// `kubectl ate get -o json` prints, and the other Load functions read theirs
// the same way.
func LoadActors(rel string) ([]*ateapi.Actor, error) {
	var r ateapi.ListActorsResponse
	err := loadJSON(testdataPath(rel), &r)
	return r.GetActors(), err
}

// LoadWorkers reads the workers from a fixture, as LoadActors does.
func LoadWorkers(rel string) ([]*ateapi.Worker, error) {
	var r ateapi.ListWorkersResponse
	err := loadJSON(testdataPath(rel), &r)
	return r.GetWorkers(), err
}

// LoadTemplates reads the actor templates from a fixture, as LoadActors does.
func LoadTemplates(rel string) ([]*ateapi.ActorTemplate, error) {
	var r ateapi.ListActorTemplatesResponse
	err := loadJSON(testdataPath(rel), &r)
	return r.GetActorTemplates(), err
}

// LoadTags reads the tags from a fixture, as LoadActors does.
func LoadTags(rel string) ([]*ateapi.Tag, error) {
	var r ateapi.ListTagsResponse
	err := loadJSON(testdataPath(rel), &r)
	return r.GetTags(), err
}

// LoadAtespaces reads the atespaces from a fixture, as LoadActors does.
func LoadAtespaces(rel string) ([]*ateapi.Atespace, error) {
	var r ateapi.ListAtespacesResponse
	err := loadJSON(testdataPath(rel), &r)
	return r.GetAtespaces(), err
}

// LoadWorkerPools decodes a `kubectl get workerpools -o json` list.
func LoadWorkerPools(rel string) ([]*atev1.WorkerPool, error) {
	b, err := os.ReadFile(testdataPath(rel))
	if err != nil {
		return nil, err
	}
	var list atev1.WorkerPoolList
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rel, err)
	}
	out := make([]*atev1.WorkerPool, len(list.Items))
	for i := range list.Items {
		out[i] = &list.Items[i]
	}
	return out, nil
}
