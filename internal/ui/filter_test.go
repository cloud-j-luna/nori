// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

func key(s string) tea.KeyPressMsg {
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func TestEscPrecedence(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type(":wk")
	tm.Send(enter)
	tm.waitFor(t, "Workers[2]")
	tm.Type("j")
	tm.Send(enter)
	tm.Type("/atl")
	tm.Send(enter)
	tm.Type("?")
	m = finish(t, tm)
	if !m.help || m.stack.top().Text != "atl" || len(m.stack) != 2 {
		t.Fatalf("setup: help %v, text %q, stack %v", m.help, m.stack.top().Text, kindsOnStack(m))
	}

	m = update(t, m, esc)
	if m.help || m.stack.top().Text != "atl" {
		t.Fatalf("esc 1 should close help only: help %v, text %q", m.help, m.stack.top().Text)
	}

	m = update(t, m, key("/"), tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if m.prompt.kind != promptFilter || m.prompt.input != "atl" || m.status.text != "" {
		t.Fatalf("ctrl+r in the filter: prompt %+v, status %q", m.prompt, m.status.text)
	}
	m = update(t, m, esc)
	if m.prompt.open() || m.stack.top().Text != "atl" {
		t.Fatalf("esc 2 should close the input only: prompt %+v, text %q", m.prompt, m.stack.top().Text)
	}

	m = update(t, m, esc)
	if m.stack.top().Text != "" || len(m.stack) != 2 {
		t.Fatalf("esc 3 should clear the filter: text %q, stack %v", m.stack.top().Text, kindsOnStack(m))
	}

	m = update(t, m, esc)
	if got := kindsOnStack(m); !slices.Equal(got, []kinds.KindID{kinds.Workers}) {
		t.Fatalf("esc 4 should pop: stack %v", got)
	}
}

func TestFilterIsLive(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	final := run(t, m, script{width: 120, height: 24, waitFor: "atlas", keys: "/mar"})
	if got := rowNames(final); !slices.Equal(got, []string{"mars"}) {
		t.Fatalf("rows = %v, want [mars]", got)
	}
	requireGolden(t, final.View().Content)
}

func TestFilterMatchesHiddenColumns(t *testing.T) {
	m, _ := newTestModel(t, stateFixtures(t))
	tm := start(t, m, script{width: 80, height: 24, waitFor: "atlas"})
	tm.Type("/other")
	tm.Send(enter)
	final := finish(t, tm)
	if got := rowNames(final); !slices.Equal(got, []string{"cross-space"}) {
		t.Fatalf("rows = %v, want [cross-space] matched by its hidden ATESPACE", got)
	}
}

func TestFilterInputCapturesKeys(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type("/qw?:")
	final := finish(t, tm)
	if final.prompt.input != "qw?:" || len(final.stack) != 1 || final.help || final.status.text != "" {
		t.Fatalf("input %q, stack %v, help %v, status %q", final.prompt.input, kindsOnStack(final), final.help, final.status.text)
	}
}

func TestFilterCancelRestores(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type("/atl")
	tm.Send(enter)
	tm.Type("/x")
	tm.Send(esc)
	final := finish(t, tm)
	if final.stack.top().Text != "atl" || final.prompt.open() {
		t.Fatalf("text %q, prompt %+v; want atl restored", final.stack.top().Text, final.prompt)
	}
}

func TestHelp(t *testing.T) {
	for _, sc := range []struct {
		name string
		script
	}{
		{"120x40", script{width: 120, height: 40, waitFor: "atlas", keys: "?"}},
		{"80x24", script{width: 80, height: 24, waitFor: "atlas", keys: "?"}},
	} {
		t.Run(sc.name, func(t *testing.T) {
			m, _ := newTestModel(t, kindFixtures(t))
			requireGolden(t, run(t, m, sc.script).View().Content)
		})
	}
}

func TestPasteIntoInputs(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))

	filtered := update(t, m, key("/"), tea.PasteMsg{Content: "mar\n"})
	if got := rowNames(filtered); !slices.Equal(got, []string{"mars"}) || filtered.prompt.input != "mar" {
		t.Fatalf("after pasting into the filter: input %q, rows %v", filtered.prompt.input, got)
	}

	switched := update(t, m, key(":"), tea.PasteMsg{Content: "wk"}, enter)
	if got := switched.stack.top().Kind; got != kinds.Workers {
		t.Fatalf("view = %s after pasting wk into the prompt", got)
	}

	if got := update(t, m, tea.PasteMsg{Content: "q"}); len(got.stack) != 1 || got.prompt.open() {
		t.Fatal("a paste with no input open did something")
	}
}
