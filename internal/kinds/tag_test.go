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

func loadTags(t *testing.T) map[string]*ateapi.Tag {
	t.Helper()
	out := map[string]*ateapi.Tag{}
	for _, rel := range []string{"kind/tag.json", "states/tags.json"} {
		tags, err := fakeate.LoadTags(rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range tags {
			out[tag.GetMetadata().GetName()] = tag
		}
	}
	return out
}

const goldenTagName = "dc5a6c10-317e-4842-88b2-9516280eed1c"

func TestTagHealth(t *testing.T) {
	byName := loadTags(t)
	tests := []struct {
		name, tag string
		want      Health
	}{
		{"delete_time beats ready", "deleting", Progressing},
		{"completed with uri", goldenTagName, OK},
		{"upload pending", "pending-upload", Progressing},
		{"completed without uri", "completed-no-uri", Progressing},
		{"no snapshot", "no-snapshot", Progressing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tagHealth(testCtx, byName[tt.tag]); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTagCells(t *testing.T) {
	byName := loadTags(t)
	if got, want := columnTitles(TagKind().Columns), []string{"NAME", "STATE", "SCOPE", "FIDELITY", "SOURCE ACTOR", "ATESPACE", "AGE"}; !slices.Equal(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}
	tests := []struct {
		tag  string
		want []string
	}{
		{goldenTagName, []string{goldenTagName, "Ready", "Published", "memory", goldenTagName, "opencode-agents", "1d"}},
		{"pending-upload", []string{"pending-upload", "Pending", "Atespace", "", "", "opencode-agents", "1d"}},
		{"completed-no-uri", []string{"completed-no-uri", "Pending", "Atespace", "", "", "opencode-agents", "1d"}},
		{"deleting", []string{"deleting", "Ready", "Published", "volumes", "opencode-agents/luna", "other-space", "1d"}},
	}
	k := TagKind().erase()
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			if got := k.Cells(testCtx, Row{obj: byName[tt.tag]}); !slices.Equal(got, tt.want) {
				t.Fatalf("cells = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTagList(t *testing.T) {
	tags, err := fakeate.LoadTags("kind/tag.json")
	if err != nil {
		t.Fatal(err)
	}
	_, ctl := fakeate.Start(t, fakeate.Fixtures{Tags: tags}, fakeate.WithPageSize(1))
	rows, err := TagKind().erase().List(t.Context(), &cluster.Clients{Control: ctl})
	if err != nil || len(rows) != len(tags) {
		t.Fatalf("rows = %d, %v; want %d", len(rows), err, len(tags))
	}
	for _, r := range rows {
		if r.Key.Kind != Tags || r.Key.Scope != "opencode-agents" {
			t.Fatalf("key = %+v", r.Key)
		}
	}
}
