package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/kinds"
)

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	tab   = tea.KeyPressMsg{Code: tea.KeyTab}
)

func TestCommandSwitchesView(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Type(":wk")
	tm.Send(enter)
	waitFor(t, tm, "Workers[2]")
	golden.RequireEqual(t, finish(t, tm).View().Content)
}

func TestPromptCapturesQ(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Type(":q")
	tm.Send(esc)
	tm.Type(":wo")
	tm.Send(tab)
	tm.Send(enter)
	final := finish(t, tm)
	if got := final.stack.top().Kind; got != kinds.Workers {
		t.Fatalf("view = %s after q in the prompt, want workers", got)
	}
}

func TestPromptGolden(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	golden.RequireEqual(t, run(t, m, script{width: 80, height: 24, waitFor: "atlas", keys: ":wo"}).View().Content)
}

func update(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func TestEscClosesPromptBeforePopping(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.stack = append(m.stack, frame{View: View{Kind: kinds.Workers}})

	m = update(t, m, tea.KeyPressMsg{Code: ':', Text: ":"})
	if !m.prompt.open() {
		t.Fatal("prompt did not open")
	}
	m = update(t, m, esc)
	if m.prompt.open() || len(m.stack) != 2 {
		t.Fatalf("first esc: prompt open %v, stack %d; want closed and 2", m.prompt.open(), len(m.stack))
	}
	m = update(t, m, esc)
	if len(m.stack) != 1 || m.stack.top().Kind != kinds.Actors {
		t.Fatalf("second esc: stack %d at %s; want the actors root", len(m.stack), m.stack.top().Kind)
	}
	if _, cmd := m.Update(esc); cmd != nil {
		t.Fatal("esc at the root returned a command")
	}
}

func TestQuitsOnlyAtRootWithoutFilter(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	q := tea.KeyPressMsg{Code: 'q', Text: "q"}
	quits := func(m Model) bool {
		_, cmd := m.Update(q)
		return cmd != nil && cmd() == tea.Quit()
	}
	if !quits(m) {
		t.Fatal("q at the root did not quit")
	}
	m.stack.top().Text = "luna"
	if quits(m) {
		t.Fatal("q quit with a text filter set")
	}
	m.stack = stack{{View: View{Kind: kinds.Actors}}, {View: View{Kind: kinds.Workers}}}
	if quits(m) {
		t.Fatal("q quit below the root")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+c did not quit")
	}
}

func TestUnknownViewNote(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, r := range ":nope" {
		m = update(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m = update(t, m, enter)
	if m.status.text != `no view named "nope"` || m.stack.top().Kind != kinds.Actors {
		t.Fatalf("status %q on %s", m.status.text, m.stack.top().Kind)
	}
	first := m.status.seq

	m, _ = m.setStatus(statusError, "newer")
	m = update(t, m, statusExpired{seq: first})
	if m.status.text != "newer" {
		t.Fatalf("an older note's expiry cleared %q", m.status.text)
	}
	m = update(t, m, statusExpired{seq: m.status.seq})
	if m.status.text != "" {
		t.Fatalf("note %q outlived its expiry", m.status.text)
	}
}

func TestSuggestion(t *testing.T) {
	ns := names(kinds.Default())
	for _, tt := range []struct{ in, want string }{
		{"", ""},
		{"w", "k"},
		{"wo", "rkers"},
		{"workers", ""},
		{"workerp", "ools"},
		{"x", ""},
	} {
		if got := (prompt{input: tt.in}).suggestion(ns); got != tt.want {
			t.Errorf("suggestion(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestEveryView(t *testing.T) {
	for _, tt := range []struct{ command, row string }{
		{"workers", "86d57d44bf-drain"},
		{"templates", "golden-off"},
		{"tags", "no-snapshot"},
		{"pools", "scaled-down"},
		{"atespaces", "empty-space"},
	} {
		t.Run(tt.command, func(t *testing.T) {
			m, _ := newTestModel(t, stateFixtures(t))
			tm := start(t, m, script{width: 140, height: 24, waitFor: "atlas"})
			tm.Type(":" + tt.command)
			tm.Send(enter)
			waitFor(t, tm, tt.row)
			golden.RequireEqual(t, finish(t, tm).View().Content)
		})
	}
}

func TestNewRejectsAKindKeyTheTableBinds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*kinds.Def[*ateapi.Actor])
		want   string
	}{
		{"action on d", func(d *kinds.Def[*ateapi.Actor]) { d.Actions[0].Key = "d" }, `actors binds "d", which the table already binds`},
		{"nav on j", func(d *kinds.Def[*ateapi.Actor]) { d.Nav[0].Key = "j" }, `actors binds "j", which the table already binds`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			actors := kinds.ActorKind
			actors.Actions, actors.Nav = slices.Clone(actors.Actions), slices.Clone(actors.Nav)
			tt.change(&actors)
			r, err := kinds.NewRegistry(actors, kinds.WorkerKind, kinds.TemplateKind, kinds.TagKind, kinds.WorkerPoolKind, kinds.AtespaceKind)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := New(&cluster.Clients{}, nil, r, time.Second); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
