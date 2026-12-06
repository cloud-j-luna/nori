package ui

import (
	"bytes"
	"image/color"
	"slices"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"google.golang.org/grpc/codes"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	"github.com/cloud-j-luna/nori/kinds"
	"github.com/cloud-j-luna/nori/store"
)

var testNow = time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)

// clock is a fixed test clock that a test can advance while fetches read it.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func load[T any](t *testing.T, f func(string) ([]T, error), path string) []T {
	t.Helper()
	v, err := f(path)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// fixtures is everything both backends serve: ateapi through fakeate and
// WorkerPools through the fake clientset.
type fixtures struct {
	fakeate.Fixtures
	pools []*atev1.WorkerPool
}

func kindFixtures(t *testing.T) fixtures {
	return fixtures{
		Fixtures: fakeate.Fixtures{
			Actors:    load(t, fakeate.LoadActors, "kind/actor.json"),
			Workers:   load(t, fakeate.LoadWorkers, "kind/worker.json"),
			Templates: load(t, fakeate.LoadTemplates, "kind/actor-template.json"),
			Tags:      load(t, fakeate.LoadTags, "kind/tag.json"),
			Atespaces: load(t, fakeate.LoadAtespaces, "kind/atespace.json"),
		},
		pools: load(t, fakeate.LoadWorkerPools, "kind/workerpool.json"),
	}
}

func stateFixtures(t *testing.T) fixtures {
	fx := kindFixtures(t)
	fx.Actors = append(fx.Actors, load(t, fakeate.LoadActors, "states/actors.json")...)
	fx.Workers = append(fx.Workers, load(t, fakeate.LoadWorkers, "states/workers.json")...)
	fx.Templates = append(fx.Templates, load(t, fakeate.LoadTemplates, "states/actor-templates.json")...)
	fx.Tags = append(fx.Tags, load(t, fakeate.LoadTags, "states/tags.json")...)
	fx.Atespaces = append(fx.Atespaces, load(t, fakeate.LoadAtespaces, "states/atespaces.json")...)
	fx.pools = append(fx.pools, load(t, fakeate.LoadWorkerPools, "states/workerpools.json")...)
	return fx
}

type env struct {
	srv   *fakeate.Server
	clock *clock
}

func newTestModel(t *testing.T, fx fixtures, opts ...fakeate.Option) (Model, env) {
	t.Helper()
	return newTestModelWith(t, fx, nil, opts...)
}

// newTestModelWith is newTestModel with extra kinds registered after the
// built-in ones.
func newTestModelWith(t *testing.T, fx fixtures, extra []kinds.Definition, opts ...fakeate.Option) (Model, env) {
	t.Helper()
	srv, client, cleanup := fakeate.Start(fx.Fixtures, opts...)
	t.Cleanup(cleanup)
	pools := make([]runtime.Object, len(fx.pools))
	for i, p := range fx.pools {
		pools[i] = p
	}
	c := &cluster.Clients{
		Context:  "kind-kind",
		Control:  client,
		Ate:      fake.NewSimpleClientset(pools...),
		Identity: cluster.SharedServiceAccount{Namespace: "ate-system", Name: "ate-client"},
		KubeUser: "kind-kind",
		Monitor:  &cluster.Monitor{},
	}
	r, err := kinds.NewRegistry(append(kinds.Builtins(), extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{now: testNow}
	m, err := New(c, store.New(c, r, clk.Now), r, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return m, env{srv: srv, clock: clk}
}

type script struct {
	width, height int
	light         bool
	// hanging is a kind whose list never answers, so start waits only for
	// the first fetch of every other kind.
	hanging kinds.KindID
	waitFor string
	keys    string
}

// settling runs a Model in a teatest program and closes settled once the
// first fetch of every kind but hanging has returned. It checks the store
// inside Update, on the program's goroutine.
type settling struct {
	Model
	hanging kinds.KindID
	settled chan struct{}
	once    *sync.Once
}

func (s settling) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := s.Model.Update(msg)
	s.Model = next.(Model)
	if !slices.ContainsFunc(s.registry.Kinds(), func(k kinds.Kind) bool {
		e := s.store.Entry(k.ID)
		return k.ID != s.hanging && !e.Loaded() && e.Err == nil
	}) {
		s.once.Do(func() { close(s.settled) })
	}
	return s, cmd
}

func start(t *testing.T, m Model, sc script) *teatest.TestModel {
	t.Helper()
	s := settling{Model: m, hanging: sc.hanging, settled: make(chan struct{}), once: &sync.Once{}}
	tm := teatest.NewTestModel(t, s, teatest.WithInitialTermSize(sc.width, sc.height))
	if sc.light {
		tm.Send(tea.BackgroundColorMsg{Color: color.White})
	}
	select {
	case <-s.settled:
	case <-time.After(5 * time.Second):
		t.Fatal("some kind never finished its first fetch")
	}
	waitFor(t, tm, sc.waitFor)
	return tm
}

func waitFor(t *testing.T, tm *teatest.TestModel, text string) {
	t.Helper()
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(text)) },
		teatest.WithDuration(5*time.Second), teatest.WithCheckInterval(10*time.Millisecond))
}

func finish(t *testing.T, tm *teatest.TestModel) Model {
	t.Helper()
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	return tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(settling).Model
}

// run drives m in a teatest program until waitFor is on screen, types keys,
// and returns the final model.
func run(t *testing.T, m Model, sc script) Model {
	t.Helper()
	tm := start(t, m, sc)
	tm.Type(sc.keys)
	return finish(t, tm)
}

func TestFirstScreen(t *testing.T) {
	for _, sc := range []struct {
		name string
		script
	}{
		{"120x40/dark", script{width: 120, height: 40, waitFor: "atlas"}},
		{"120x40/light", script{width: 120, height: 40, light: true, waitFor: "atlas"}},
		{"80x24/dark", script{width: 80, height: 24, waitFor: "atlas"}},
		{"80x24/light", script{width: 80, height: 24, light: true, waitFor: "atlas"}},
		{"60x20/dark", script{width: 60, height: 20, waitFor: "atlas"}},
	} {
		t.Run(sc.name, func(t *testing.T) {
			m, _ := newTestModel(t, kindFixtures(t))
			golden.RequireEqual(t, run(t, m, sc.script).View().Content)
		})
	}
}

func TestAttentionStates(t *testing.T) {
	m, _ := newTestModel(t, stateFixtures(t))
	golden.RequireEqual(t, run(t, m, script{width: 120, height: 40, waitFor: "crashed", keys: "jj"}).View().Content)
}

func TestScreenStates(t *testing.T) {
	denied := fakeate.Fault{Code: codes.PermissionDenied}
	for _, tt := range []struct {
		name    string
		fx      fixtures
		opts    []fakeate.Option
		hanging kinds.KindID
		waitFor string
	}{
		{"loading", kindFixtures(t), []fakeate.Option{fakeate.WithFault("ListActors", fakeate.Fault{Hang: true})}, kinds.Actors, "loading from kind-kind"},
		{"empty", fixtures{Fixtures: fakeate.Fixtures{Workers: kindFixtures(t).Workers}}, nil, "", "No actors"},
		{"forbidden", kindFixtures(t), []fakeate.Option{fakeate.WithFault("ListActors", denied)}, "", "was denied"},
		{"first-load-failed", kindFixtures(t), []fakeate.Option{fakeate.WithFault("ListActors", fakeate.Fault{Code: codes.Unavailable})}, "", "retrying"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newTestModel(t, tt.fx, tt.opts...)
			golden.RequireEqual(t, run(t, m, script{width: 120, height: 16, hanging: tt.hanging, waitFor: tt.waitFor}).View().Content)
		})
	}
}

func TestStaleAfterFailedRefresh(t *testing.T) {
	m, env := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 16, waitFor: "atlas"})
	env.srv.SetFault("ListActors", fakeate.Fault{Code: codes.Unavailable})
	env.clock.Advance(14 * time.Second)
	tm.Send(tickMsg{})
	waitFor(t, tm, "stale 14s")
	golden.RequireEqual(t, finish(t, tm).View().Content)
}

func TestInitLeavesTheStoreToUpdate(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m.Init()
	if n := len(m.store.Tick()); n != len(m.registry.Kinds()) {
		t.Fatalf("a tick after Init started %d fetches, want %d", n, len(m.registry.Kinds()))
	}
}
