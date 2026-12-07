// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
)

// crateKind is a kind outside the built-in six, listed from memory, whose
// action has a preview unlike resume's.
func crateKind() kinds.Def[string] {
	d := namedKind(map[string]kinds.Health{"oak": kinds.OK})
	d.ID, d.Singular, d.Title = "crates", "crate", "Crates"
	d.List = func(context.Context, *cluster.Clients) ([]string, error) { return []string{"oak"}, nil }
	d.Summary = func(_ kinds.Ctx, crates []string) []kinds.Segment {
		return []kinds.Segment{{Label: "crates"}, {Value: fmt.Sprintf("%d heavy", len(crates)), Tone: kinds.ToneMuted}}
	}
	d.Actions = []kinds.Action[string]{{
		Key:     "ctrl+o",
		Title:   "open",
		Doing:   "Opening…",
		Done:    "opened",
		Enabled: func(string) (bool, string) { return true, "" },
		Run: func(_ context.Context, _ *cluster.Clients, n, _ string) (string, string, error) {
			return n, "", nil
		},
		Preview: func(kinds.Ctx, string, string) kinds.Preview {
			return kinds.Preview{
				Rows:    [][]string{{"lid", "nailed"}, {"contents", "12 boxes"}},
				Verdict: kinds.VerdictWarn,
				Reason:  "Heavy: lift with two",
			}
		},
	}}
	return d
}

func typed(text string) []tea.Msg {
	var out []tea.Msg
	for _, r := range text {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

func TestModalRendersAKindsOwnPreview(t *testing.T) {
	m, _ := newTestModelWith(t, kindFixtures(t), []kinds.Definition{crateKind()})
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, typed(":crates")...)
	m = update(t, m, enter, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	content := ansi.Strip(m.View().Content)
	for _, want := range []string{"Open crate oak?", "lid         nailed", "contents  12 boxes", "✗ Heavy: lift with two", "enter/y open"} {
		if !strings.Contains(content, want) {
			t.Errorf("modal lacks %q:\n%s", want, content)
		}
	}
}

func TestHeaderShowsAKindsOwnSummary(t *testing.T) {
	m, _ := newTestModelWith(t, kindFixtures(t), []kinds.Definition{crateKind()})
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 160, Height: 40}))
	second := strings.Split(m.View().Content, "\n")[1]
	if !strings.Contains(ansi.Strip(second), "largest free 1000m 2.4Gi  crates 1 heavy") {
		t.Fatalf("second header line lacks the crates summary: %q", ansi.Strip(second))
	}
	if muted := m.theme.fg(m.theme.muted).Render(" 1 heavy"); !strings.Contains(second, muted) {
		t.Fatalf("the crates count is not muted: %q", second)
	}
}

func TestAKindsOwnDrillsAndNav(t *testing.T) {
	open := func(t *testing.T, d kinds.Def[string], keys ...tea.Msg) Model {
		t.Helper()
		m, _ := newTestModelWith(t, kindFixtures(t), []kinds.Definition{d})
		m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
		m = update(t, m, typed(":crates")...)
		return update(t, m, append([]tea.Msg{enter}, keys...)...)
	}
	t.Run("drill", func(t *testing.T) {
		d := crateKind()
		d.Drill = kinds.DrillTo(kinds.ActorsRef, "atespace", func(n string) string { return "crate " + n },
			func(_ string, a *ateapi.Actor) bool { return a.GetMetadata().GetName() == "atlas" })
		m := open(t, d, enter)
		content := ansi.Strip(m.View().Content)
		if m.stack.top().Kind != kinds.Actors || len(m.rows) != 1 || m.rows[0].key.Name != "atlas" {
			t.Fatalf("view %s rows %v, want actors with atlas alone", m.stack.top().Kind, m.rows)
		}
		if !strings.Contains(content, "crate oak") || strings.Contains(content, "ATESPACE") {
			t.Fatalf("drill lacks its label or shows the hidden column:\n%s", content)
		}
	})
	t.Run("scope drill", func(t *testing.T) {
		d := crateKind()
		d.Drill = kinds.ScopeDrill[string](kinds.ActorsRef)
		m := open(t, d, enter)
		if content := ansi.Strip(m.View().Content); m.scope != "oak" || !strings.Contains(content, "Actors(oak)") {
			t.Fatalf("scope %q:\n%s", m.scope, content)
		}
	})
	t.Run("nav", func(t *testing.T) {
		worker := kinds.Key{Kind: kinds.Workers, Name: "f0cec56d-348e-41ae-8d0d-1a64bf922538"}
		d := crateKind()
		d.Nav = []kinds.Nav[string]{{Key: "w", Title: "worker", Target: kinds.Workers, Go: func(string) (kinds.Key, string) {
			return kinds.Key{Name: worker.Name}, ""
		}}}
		m := open(t, d, key("w"))
		if got := m.stack.top(); got.Kind != kinds.Workers || got.sel.key != worker {
			t.Fatalf("view %s selection %v, want %v", got.Kind, got.sel.key, worker)
		}
	})
}
