// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

var (
	ctrlD     = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	backspace = tea.KeyPressMsg{Code: tea.KeyBackspace}
	atlasKey  = kinds.Key{Kind: kinds.Actors, Scope: "opencode-agents", Name: "atlas"}
)

func TestDeleteModal(t *testing.T) {
	for _, tt := range []struct {
		name  string
		typed string
		want  string
	}{
		{"empty", "", "type atlas to delete it"},
		{"typed", "atlas", "enter delete"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newTestModel(t, kindFixtures(t))
			m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
			m = update(t, m, append([]tea.Msg{ctrlD}, typed(tt.typed)...)...)
			content := ansi.Strip(m.View().Content)
			for _, want := range []string{"Delete actor opencode-agents/atlas?", "deletes  the actor and its snapshots", "stops    its sandbox on opencode-workers-86d57d44bf-x6cz7", "✗ This cannot be undone", tt.want} {
				if !strings.Contains(content, want) {
					t.Errorf("modal lacks %q:\n%s", want, content)
				}
			}
			requireGolden(t, m.View().Content)
		})
	}
}

func TestInputTakesTypedText(t *testing.T) {
	m, env := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, ctrlD, key("y"), key("n"), enter)
	if !m.confirm.open() || m.confirm.input != "yn" {
		t.Fatalf("y and n did not type into the field, or enter confirmed text that does not check: open %v input %q", m.confirm.open(), m.confirm.input)
	}
	m = update(t, m, backspace, backspace, backspace, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if m.confirm.input != "" {
		t.Fatalf("input %q after erasing", m.confirm.input)
	}
	m = update(t, m, tea.PasteMsg{Content: "at\x07las\n"})
	if m.confirm.input != "atlas" {
		t.Fatalf("paste gave %q", m.confirm.input)
	}
	m = update(t, m, esc)
	if m.confirm.open() {
		t.Fatal("esc did not cancel")
	}
	if _, err := env.srv.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "atlas"}}); err != nil {
		t.Fatalf("a cancelled delete deleted atlas: %v", err)
	}
}

func TestDeleteRuns(t *testing.T) {
	m, env := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Send(ctrlD)
	tm.waitFor(t, "type atlas to delete it")
	tm.Type("atlas")
	tm.Send(enter)
	tm.waitFor(t, "deleted opencode-agents/atlas")
	finish(t, tm)
	if _, err := env.srv.GetActor(t.Context(), &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: "opencode-agents", Name: "atlas"}}); err == nil {
		t.Fatal("atlas is still on the server")
	}
}

func openScale(t *testing.T, fx fixtures, width, height int) Model {
	t.Helper()
	m, _ := newTestModel(t, fx)
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: width, Height: height}))
	m = update(t, m, typed(":wp")...)
	return update(t, m, enter, key("s"))
}

func TestScaleModal(t *testing.T) {
	for _, tt := range []struct {
		name          string
		typed         string
		width, height int
		want          []string
	}{
		{"current", "", 120, 40, []string{"Scale workerpool opencode-agents/opencode-workers?", "scale to: 2", "the pool already has 2 replicas"}},
		{"down", "1", 120, 40, []string{"replicas  2 → 1", "running   1 actor on 1 of 2 workers", "removed   1 worker, picked by Kubernetes",
			"✗ Actors on a removed worker crash unless suspended within 30 minutes"}},
		{"down-80x24", "1", 80, 24, []string{"✗ Actors on a removed worker crash"}},
		{"up", "4", 120, 40, []string{"replicas  2 → 4", "✓ Adds 2 workers", "enter scale"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := openScale(t, kindFixtures(t), tt.width, tt.height)
			if tt.typed != "" {
				m = update(t, m, backspace)
				m = update(t, m, typed(tt.typed)...)
			}
			content := ansi.Strip(m.View().Content)
			for _, want := range tt.want {
				if !strings.Contains(content, want) {
					t.Errorf("modal lacks %q:\n%s", want, content)
				}
			}
			requireGolden(t, m.View().Content)
		})
	}
}

func TestScaleRuns(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Type(":wp")
	tm.Send(enter)
	tm.waitFor(t, "s scale")
	tm.Type("s")
	tm.waitFor(t, "the pool already has 2 replicas")
	tm.Send(backspace)
	tm.Type("3")
	tm.waitFor(t, "Adds 1 worker")
	tm.Send(enter)
	tm.waitFor(t, "scaled opencode-agents/opencode-workers")
	final := finish(t, tm)
	r, ok := final.store.Row(kinds.Key{Kind: kinds.WorkerPools, Scope: "opencode-agents", Name: "opencode-workers"})
	if !ok || !strings.Contains(ansi.Strip(final.View().Content), "2/3") {
		t.Fatalf("the pool row does not show 3 replicas: %v\n%s", ok, ansi.Strip(final.View().Content))
	}
	p, err := final.clients.Ate.AteV1().WorkerPools("opencode-agents").Get(t.Context(), "opencode-workers", metav1.GetOptions{})
	if err != nil || p.Spec.Replicas != 3 || r.Version != p.ResourceVersion {
		t.Fatalf("server pool %v %v, row version %s", p.Spec.Replicas, err, r.Version)
	}
}

func TestInputIsSanitized(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 160, Height: 40}))
	m = update(t, m, ctrlD, tea.PasteMsg{Content: auditPayload})
	requireTerminalSafe(t, "delete field", m.View().Content)
	if !strings.Contains(ansi.Strip(m.View().Content), fmt.Sprintf("type %s to delete it", atlasKey.Name)) {
		t.Fatal("the check line is missing")
	}
}
