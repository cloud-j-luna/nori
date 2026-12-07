// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

func rowNames(m Model) []string {
	out := make([]string, len(m.rows))
	for i, r := range m.rows {
		out[i] = r.key.Name
	}
	return out
}

func kindsOnStack(m Model) []kinds.KindID {
	out := make([]kinds.KindID, len(m.stack))
	for i, f := range m.stack {
		out[i] = f.Kind
	}
	return out
}

func TestWorkerDrill(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type(":wk")
	tm.Send(enter)
	tm.waitFor(t, "Workers[2]")
	tm.Type("j")
	tm.Send(enter)
	final := finish(t, tm)
	if got := rowNames(final); !slices.Equal(got, []string{"atlas"}) {
		t.Fatalf("actors on x6cz7 = %v, want [atlas]", got)
	}
	requireGolden(t, final.View().Content)
}

func TestNarrowDrillKeepsPodSuffix(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 60, Height: 20}))
	m = update(t, m, key(":"), key("w"), key("k"), enter, key("j"), enter)
	title := strings.SplitN(ansi.Strip(m.View().Content), "\n", 3)[1]
	if !strings.Contains(title, "worker opencode-") || !strings.Contains(title, "…") || !strings.Contains(title, "bf-x6cz7 ┐") {
		t.Fatalf("title %q", title)
	}
}

func TestEscPopsDrillToTheRowLeft(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type(":wk")
	tm.Send(enter)
	tm.waitFor(t, "Workers[2]")
	tm.Type("j")
	tm.Send(enter)
	tm.Send(esc)
	final := finish(t, tm)
	if got := kindsOnStack(final); !slices.Equal(got, []kinds.KindID{kinds.Workers}) {
		t.Fatalf("stack = %v, want [workers]", got)
	}
	if r := final.rows[final.stack.top().sel.cursor]; r.cells[0] != "opencode-workers-86d57d44bf-x6cz7" {
		t.Fatalf("selected %s after esc, want x6cz7", r.cells[0])
	}
}

func TestTemplateDrillIsExact(t *testing.T) {
	m, _ := newTestModel(t, stateFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type(":tpl")
	tm.Send(enter)
	tm.waitFor(t, "golden-off")
	tm.Type("jjjjj")
	tm.Send(enter)
	final := finish(t, tm)
	want := []string{"crashed", "deleting", "future-state", "luna", "mars", "orion", "resuming"}
	got := rowNames(final)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("actors using opencode-agent = %v, want %v", got, want)
	}
}

func TestNavKeys(t *testing.T) {
	nav := func(t *testing.T, keys string) Model {
		t.Helper()
		m, _ := newTestModel(t, kindFixtures(t))
		return run(t, m, script{width: 120, height: 24, waitFor: "atlas", keys: keys})
	}
	t.Run("disabled", func(t *testing.T) {
		final := nav(t, "jw")
		if final.status.text != "luna has no worker" || len(final.stack) != 1 {
			t.Fatalf("w on luna: status %q, stack %v", final.status.text, kindsOnStack(final))
		}
		requireGolden(t, final.View().Content)
	})
	t.Run("worker", func(t *testing.T) {
		final := nav(t, "w")
		if got := final.stack.top().sel.key; got != (kinds.Key{Kind: kinds.Workers, Name: "f0cec56d-348e-41ae-8d0d-1a64bf922538"}) {
			t.Fatalf("w on atlas selected %+v", got)
		}
		requireGolden(t, final.View().Content)
	})
	t.Run("pool", func(t *testing.T) {
		final := nav(t, "wp")
		if got := kindsOnStack(final); !slices.Equal(got, []kinds.KindID{kinds.Actors, kinds.Workers, kinds.WorkerPools}) {
			t.Fatalf("stack = %v", got)
		}
		if got := final.stack.top().sel.key; got != (kinds.Key{Kind: kinds.WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"}) {
			t.Fatalf("p selected %+v", got)
		}
	})
}

func TestScopeCommandPersistsAndClears(t *testing.T) {
	scoped := func(t *testing.T, keys ...string) Model {
		t.Helper()
		m, _ := newTestModel(t, stateFixtures(t))
		tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
		for _, k := range keys {
			tm.Type(k)
			if k[0] == ':' {
				tm.Send(enter)
			}
		}
		return finish(t, tm)
	}

	final := scoped(t, ":actors other")
	if got := rowNames(final); final.scope != "other" || !slices.Equal(got, []string{"cross-space"}) {
		t.Fatalf("scope %q rows %v", final.scope, got)
	}
	requireGolden(t, final.View().Content)

	final = scoped(t, ":actors other", ":wk")
	if final.scope != "other" || len(final.rows) != 5 {
		t.Fatalf("workers under scope %q show %d rows, want all 5", final.scope, len(final.rows))
	}

	final = scoped(t, ":actors other", ":wk", ":ac")
	if got := rowNames(final); !slices.Equal(got, []string{"cross-space"}) {
		t.Fatalf("scope did not persist back to actors: %v", got)
	}

	final = scoped(t, ":actors other", "0")
	if final.scope != "" || len(final.rows) != 9 {
		t.Fatalf("after 0: scope %q, %d rows", final.scope, len(final.rows))
	}
}

func TestAtespaceEnterScopes(t *testing.T) {
	m, _ := newTestModel(t, stateFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type(":as")
	tm.Send(enter)
	tm.waitFor(t, "empty-space")
	tm.Type("jj")
	tm.Send(enter)
	final := finish(t, tm)
	if final.scope != "opencode-agents" || final.stack.top().Kind != kinds.Actors || final.stack.top().Drill != nil {
		t.Fatalf("scope %q on %s", final.scope, final.stack.top().Kind)
	}
	requireGolden(t, final.View().Content)
}
