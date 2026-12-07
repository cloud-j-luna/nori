// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

func loadTemplates(t *testing.T) map[string]*ateapi.ActorTemplate {
	t.Helper()
	out := map[string]*ateapi.ActorTemplate{}
	for _, rel := range []string{"kind/actor-template.json", "states/actor-templates.json"} {
		ts, err := fakeate.LoadTemplates(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, tpl := range ts {
			out[tpl.GetMetadata().GetName()] = tpl
		}
	}
	return out
}

func TestTemplateHealth(t *testing.T) {
	byName := loadTemplates(t)
	tests := []struct {
		name, template string
		want           Health
	}{
		{"delete_time beats error", "deleting", Progressing},
		{"golden error", "broken", Failed},
		{"golden disabled", "golden-off", Idle},
		{"golden tag set", "opencode-agent", OK},
		{"unspecified mode is enabled", "golden-unspecified", OK},
		{"no config and no tag yet", "opencode-agent-v2", Progressing},
		{"unknown mode", "future-mode", Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := templateHealth(testCtx, byName[tt.template]); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTemplateCells(t *testing.T) {
	byName := loadTemplates(t)
	if got, want := columnTitles(TemplateKind().Columns), []string{"NAME", "GOLDEN", "ERROR", "CPU", "MEMORY", "ATESPACE", "AGE"}; !slices.Equal(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}
	tests := []struct {
		template string
		want     []string
	}{
		{"opencode-agent", []string{"opencode-agent", "Ready", "", "1000m", "2.0Gi", "opencode-agents", "1d"}},
		{"broken", []string{"broken", "Failed", "image pull failed: not found", "", "", "opencode-agents", "1d"}},
		{"golden-off", []string{"golden-off", "Disabled", "", "", "", "opencode-agents", "1d"}},
		{"opencode-agent-v2", []string{"opencode-agent-v2", "Building", "", "500m", "512Mi", "opencode-agents", "1d"}},
		{"future-mode", []string{"future-mode", "MODE(9)", "", "", "", "opencode-agents", "1d"}},
	}
	k := TemplateKind().erase()
	for _, tt := range tests {
		t.Run(tt.template, func(t *testing.T) {
			if got := k.Cells(testCtx, Row{obj: byName[tt.template]}); !slices.Equal(got, tt.want) {
				t.Fatalf("cells = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTemplateList(t *testing.T) {
	ts, err := fakeate.LoadTemplates("kind/actor-template.json")
	if err != nil {
		t.Fatal(err)
	}
	_, ctl := fakeate.Start(t, fakeate.Fixtures{Templates: ts}, fakeate.WithPageSize(1), fakeate.WithEmptyPage())
	rows, err := TemplateKind().erase().List(t.Context(), &cluster.Clients{Control: ctl})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	want := Key{Kind: Templates, Scope: "opencode-agents", Name: "opencode-agent"}
	if !slices.ContainsFunc(rows, func(r Row) bool { return r.Key == want }) {
		t.Fatalf("rows %v missing %v", rows, want)
	}
}
