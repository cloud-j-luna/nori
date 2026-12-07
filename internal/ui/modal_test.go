// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/cloud-j-luna/nori/internal/fakeate"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

var (
	ctrlR   = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	ctrlS   = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	lunaKey = kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "luna"}
)

func fullWorkers(fx fixtures) fixtures {
	workers := make([]*ateapi.Worker, len(fx.Workers))
	for i, w := range fx.Workers {
		w = proto.CloneOf(w)
		w.Status.Allocated = proto.CloneOf(w.Status.Capacity)
		workers[i] = w
	}
	fx.Workers = workers
	return fx
}

// quiet stops the periodic refresh, so a test that changes the fake server
// decides when the store sees it.
func quiet(m Model) Model {
	m.refresh = time.Hour
	return m
}

func TestResumeModal(t *testing.T) {
	for _, tt := range []struct {
		name          string
		fx            fixtures
		width, height int
		want          string
	}{
		{"fits", kindFixtures(t), 120, 40, "✓ Fits on a worker"},
		{"will-not-fit", fullWorkers(kindFixtures(t)), 120, 40, "✗ Will not fit: no worker has 1000m and 2.0Gi free"},
		{"will-not-fit-80x24", fullWorkers(kindFixtures(t)), 80, 24, "✗ Will not fit"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newTestModel(t, tt.fx)
			tm := start(t, m, script{width: tt.width, height: tt.height, waitFor: "atlas"})
			tm.Type("j")
			tm.Send(ctrlR)
			tm.waitFor(t, tt.want)
			final := finish(t, tm)
			if !strings.Contains(final.View().Content, "Resume actor opencode-agents/luna?") {
				t.Fatal("modal does not ask about luna")
			}
			requireGolden(t, final.View().Content)
		})
	}
}

func TestSuspendModal(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Send(ctrlS)
	tm.waitFor(t, "Suspend actor opencode-agents/atlas?")
	requireGolden(t, finish(t, tm).View().Content)
}

func TestRevertModal(t *testing.T) {
	for _, size := range []struct{ width, height int }{{120, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m, _ := newTestModel(t, kindFixtures(t))
			tm := start(t, m, script{width: size.width, height: size.height, waitFor: "atlas"})
			tm.Send(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
			tm.waitFor(t, "Work since snapshot 6")
			final := finish(t, tm)
			if !strings.Contains(ansi.Strip(final.View().Content), "Revert actor opencode-agents/atlas?") {
				t.Fatal("modal does not ask about atlas")
			}
			requireGolden(t, final.View().Content)
		})
	}
}

func TestModalCancels(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{esc, key("n")} {
		t.Run(k.String(), func(t *testing.T) {
			m, env := newTestModel(t, kindFixtures(t))
			m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
			m = update(t, m, key("j"), ctrlR)
			if !m.confirm.open() {
				t.Fatal("ctrl+r on luna did not open the modal")
			}
			m = update(t, m, key("q"), key("d"), k)
			if m.confirm.open() || m.describe.open() || len(m.stack) != 1 {
				t.Fatalf("modal open %v, describe open %v after %s", m.confirm.open(), m.describe.open(), k)
			}
			if _, busy := m.store.ActionState(lunaKey).(kinds.InFlight); busy {
				t.Fatal("cancel started the action")
			}
			if a, _ := env.srv.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "luna"}}); a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED {
				t.Fatalf("luna is %v on the server after cancel", a.GetStatus().GetState())
			}
		})
	}
}

func TestDisabledActionExplains(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, ctrlR)
	if m.confirm.open() || m.status.text != "resume needs Suspended" {
		t.Fatalf("ctrl+r on running atlas: modal %v, status %q", m.confirm.open(), m.status.text)
	}
}

func TestConfirmRechecksLatestRow(t *testing.T) {
	fx := kindFixtures(t)
	m, env := newTestModel(t, fx)
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("j"), ctrlR)
	env.srv.SetActors(actorsWith(fx, "luna", func(a *ateapi.Actor) {
		a.Status.State = ateapi.ActorState_ACTOR_STATE_RUNNING
		a.Metadata.Version++
	}))
	m = update(t, refresh(t, m), enter)
	if m.confirm.open() || m.status.text != "resume opencode-agents/luna not sent: resume needs Suspended" {
		t.Fatalf("modal %v, status %q", m.confirm.open(), m.status.text)
	}
	if _, busy := m.store.ActionState(lunaKey).(kinds.InFlight); busy {
		t.Fatal("a stale confirm started the action")
	}
}

func TestActionInFlight(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t), fakeate.WithFault("ResumeActor", fakeate.Fault{Hang: true}))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type("j")
	tm.Send(ctrlR)
	tm.waitFor(t, "Resume actor opencode-agents/luna?")
	tm.Type("y")
	tm.waitFor(t, "◐ Resuming…")
	tm.Type(":wk")
	tm.Send(enter)
	tm.waitFor(t, "Workers[2]")
	tm.Type(":ac")
	tm.Send(enter)
	tm.waitFor(t, "Actors(all)[4]")
	tm.Type("j")
	tm.Send(ctrlR)
	tm.waitFor(t, "an action is already running on this row")
	requireGolden(t, finish(t, tm).View().Content)
}

func TestActionOutcomes(t *testing.T) {
	for _, tt := range []struct {
		name string
		fx   fixtures
		opts []fakeate.Option
		// wait is part of want that the renderer writes in one run, since it
		// skips cells the previous note already drew.
		wait, want string
	}{
		{"resumed", kindFixtures(t), nil, "resumed", "resumed opencode-agents/luna"},
		{"aborted", kindFixtures(t), []fakeate.Option{fakeate.WithFault("ResumeActor", fakeate.Fault{Code: codes.Aborted})},
			"changed, refreshed", "actor opencode-agents/luna changed, refreshed"},
		{"no-room", fullWorkers(kindFixtures(t)), nil,
			"failed: no worker", "resume opencode-agents/luna failed: no worker has room for the actor"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newTestModel(t, tt.fx, tt.opts...)
			tm := start(t, quiet(m), script{width: 120, height: 24, waitFor: "atlas"})
			tm.Type("j")
			tm.Send(ctrlR)
			tm.waitFor(t, "Resume actor opencode-agents/luna?")
			tm.Send(enter)
			tm.waitFor(t, tt.wait)
			final := finish(t, tm)
			if final.status.text != tt.want {
				t.Fatalf("status %q, want %q", final.status.text, tt.want)
			}
			requireGolden(t, final.View().Content)
		})
	}
}

func TestActionAlreadyRunning(t *testing.T) {
	fx := kindFixtures(t)
	m, env := newTestModel(t, fx)
	tm := start(t, quiet(m), script{width: 120, height: 24, waitFor: "atlas"})
	env.srv.SetActors(actorsWith(fx, "luna", func(a *ateapi.Actor) { a.Status.State = ateapi.ActorState_ACTOR_STATE_RUNNING }))
	tm.Type("j")
	tm.Send(ctrlR)
	tm.waitFor(t, "Resume actor opencode-agents/luna?")
	tm.Send(enter)
	tm.waitFor(t, "already running")
	if got := finish(t, tm).status.text; got != "opencode-agents/luna already running" {
		t.Fatalf("status %q", got)
	}
}

func TestModalClosesWhenItsRowIsNotShown(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*env, fixtures)
	}{
		{"gone", func(e *env, fx fixtures) { e.srv.SetActors(actorsWith(fx, "luna", nil)) }},
		{"empty", func(e *env, _ fixtures) { e.srv.SetActors(nil) }},
		{"forbidden", func(e *env, _ fixtures) {
			e.srv.SetFault("ListActors", fakeate.Fault{Code: codes.PermissionDenied})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fx := kindFixtures(t)
			m, env := newTestModel(t, fx)
			m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
			m = update(t, m, key("j"), ctrlR)
			if !m.confirm.open() {
				t.Fatal("ctrl+r on luna did not open the modal")
			}
			tt.change(&env, fx)
			m = refresh(t, m)
			if m.confirm.open() || m.status.text != "actor opencode-agents/luna is no longer shown, resume closed" {
				t.Fatalf("modal open %v, status %q", m.confirm.open(), m.status.text)
			}
		})
	}
}

func TestConfirmSendsNothingForAReplacedActor(t *testing.T) {
	fx := kindFixtures(t)
	m, env := newTestModel(t, fx)
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("j"), ctrlR)
	env.srv.SetActors(actorsWith(fx, "luna", func(a *ateapi.Actor) { a.Metadata.Uid = "another" }))
	m = update(t, refresh(t, m), enter)
	if m.confirm.open() || m.status.text != "actor opencode-agents/luna changed, refreshed" {
		t.Fatalf("modal %v, status %q", m.confirm.open(), m.status.text)
	}
	if _, busy := m.store.ActionState(lunaKey).(kinds.InFlight); busy {
		t.Fatal("confirm started the action on a replaced actor")
	}
}

func TestResumeModalWithStaleWorkers(t *testing.T) {
	m, env := newTestModel(t, fullWorkers(kindFixtures(t)))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("j"), ctrlR)
	env.srv.SetFault("ListWorkers", fakeate.Fault{Code: codes.Unavailable})
	content := refresh(t, m).View().Content
	if !strings.Contains(content, "? Fit unknown: worker capacity unknown") || strings.Contains(content, "Will not fit") {
		t.Fatalf("modal over stale workers:\n%s", content)
	}
}

func TestPreviewWithAnEmptyRow(t *testing.T) {
	m := Model{theme: newTheme(true)}
	got := m.previewLines(kinds.Preview{Rows: [][]string{{}, {"lid", "nailed"}}, Verdict: kinds.VerdictProceed, Reason: "Fits"})
	if len(got) != 4 || got[0] != "" || !strings.Contains(ansi.Strip(got[1]), "lid  nailed") {
		t.Fatalf("lines = %q", got)
	}
}

func TestResumeModalBooksResumesInFlight(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("j"), ctrlR, enter, key("j"), ctrlR)
	if _, busy := m.store.ActionState(lunaKey).(kinds.InFlight); !busy {
		t.Fatal("luna's resume is not in flight")
	}
	content := ansi.Strip(m.View().Content)
	for _, want := range []string{"Resume actor opencode-agents/mars?", "1 resume in flight", "largest free after them", "✗ Will not fit"} {
		if !strings.Contains(content, want) {
			t.Errorf("modal lacks %q:\n%s", want, content)
		}
	}
}
