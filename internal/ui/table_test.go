// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/store"
)

func TestTruncateMiddle(t *testing.T) {
	tests := []struct {
		in   string
		w    int
		want string
	}{
		{"opencode-workers-86d57d44bf-x6cz7", 40, "opencode-workers-86d57d44bf-x6cz7"},
		{"opencode-workers-86d57d44bf-x6cz7", 20, "opencode-…44bf-x6cz7"},
		{"abcdef", 5, "ab…ef"},
		{"abcdef", 4, "a…ef"},
		{"abcdef", 1, "…"},
		{"abcdef", 0, ""},
	}
	for _, tt := range tests {
		if got := truncateMiddle(tt.in, tt.w); got != tt.want {
			t.Errorf("truncateMiddle(%q, %d) = %q, want %q", tt.in, tt.w, got, tt.want)
		}
	}
}

var testCols = []kinds.ColumnInfo{
	{Title: "NAME", Priority: 4},
	{Title: "STATE", Priority: 3},
	{Title: "MESSAGE", Priority: 2},
	{Title: "AGE", Priority: 1},
}

func row(name string, cells ...string) tableRow {
	return tableRow{key: kinds.Key{Name: name}, cells: append([]string{name}, cells...)}
}

func titles(cols []shownColumn) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.title
	}
	return out
}

func TestFitColumns(t *testing.T) {
	long := "a crash message that is much longer than the truncation floor allows"
	tests := []struct {
		name   string
		rows   []tableRow
		width  int
		want   []string
		widths []int
		hide   string
	}{
		{
			name:  "all fit, empty column hidden",
			rows:  []tableRow{row("luna", "Suspended", "", "1d")},
			width: 80,
			want:  []string{"NAME", "STATE", "AGE"},
		},
		{
			name:  "lowest priority hides first",
			rows:  []tableRow{row("luna", "Suspended", "oom", "1d")},
			width: 6 + 11 + 9,
			want:  []string{"NAME", "STATE", "MESSAGE"},
		},
		{
			name:  "a wide column hides while a narrower lower one fits",
			rows:  []tableRow{row("luna", "Suspended", "exited with code 137", "1d")},
			width: 6 + 11 + 5,
			want:  []string{"NAME", "STATE", "AGE"},
		},
		{
			name:   "a long column truncates to the floor before hiding others",
			rows:   []tableRow{row("luna", "Suspended", long, "1d")},
			width:  6 + 11 + truncateFloor + 2 + 5,
			want:   []string{"NAME", "STATE", "MESSAGE", "AGE"},
			widths: []int{4, 9, truncateFloor, 3},
		},
		{
			name:   "the top column truncates when nothing else fits",
			rows:   []tableRow{row("opencode-agents-luna", "Suspended", "", "1d")},
			width:  10,
			want:   []string{"NAME"},
			widths: []int{8},
		},
		{
			name:  "a hidden column frees its width",
			rows:  []tableRow{row("luna", "Suspended", "oom", "1d")},
			width: 6 + 11 + 5,
			hide:  "MESSAGE",
			want:  []string{"NAME", "STATE", "AGE"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fitColumns(testCols, tt.rows, tt.width, func(c kinds.ColumnInfo) bool { return c.Title == tt.hide })
			if !slices.Equal(titles(got), tt.want) {
				t.Fatalf("columns = %v, want %v", titles(got), tt.want)
			}
			for i, w := range tt.widths {
				if got[i].width != w {
					t.Errorf("%s width = %d, want %d", got[i].title, got[i].width, w)
				}
			}
		})
	}
}

func TestSelectionFollowsKey(t *testing.T) {
	rows := []tableRow{row("atlas"), row("luna"), row("mars"), row("orion")}
	s := selection{}.resolve(rows, 10).move(2, rows, 10)
	if s.key.Name != "mars" {
		t.Fatalf("selected %q, want mars", s.key.Name)
	}

	crashed := row("crashed")
	s = s.resolve(append([]tableRow{crashed}, rows...), 10)
	if s.key.Name != "mars" || s.cursor != 3 {
		t.Fatalf("after a row floated up: selected %q at %d, want mars at 3", s.key.Name, s.cursor)
	}

	s = s.resolve([]tableRow{crashed, row("atlas"), row("luna"), row("orion")}, 10)
	if s.key.Name != "orion" {
		t.Fatalf("after the selected row vanished: selected %q, want orion", s.key.Name)
	}

	if s = s.resolve(nil, 10); s != (selection{}) {
		t.Fatalf("empty rows: selection = %+v", s)
	}
}

func TestSelectionScrolls(t *testing.T) {
	var rows []tableRow
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		rows = append(rows, row(n))
	}
	s := selection{}.resolve(rows, 3).move(4, rows, 3)
	if s.cursor != 4 || s.offset != 2 {
		t.Fatalf("down: cursor %d offset %d, want 4 and 2", s.cursor, s.offset)
	}
	s = s.move(-3, rows, 3)
	if s.cursor != 1 || s.offset != 1 {
		t.Fatalf("up: cursor %d offset %d, want 1 and 1", s.cursor, s.offset)
	}
	s = s.move(100, rows, 3)
	if s.cursor != 5 || s.offset != 3 {
		t.Fatalf("end: cursor %d offset %d, want 5 and 3", s.cursor, s.offset)
	}
}

func TestAttentionSort(t *testing.T) {
	health := map[string]kinds.Health{"zeta": kinds.Failed, "beta": kinds.Warning, "alpha": kinds.OK, "gamma": kinds.Progressing}
	def := namedKind(health)
	var rows []kinds.Row
	for _, n := range []string{"alpha", "beta", "gamma", "zeta"} {
		rows = append(rows, def.Row(n))
	}
	r, err := kinds.NewRegistry(append(kinds.Builtins(), def)...)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	shown, _ := viewRows(store.New(&cluster.Clients{}, r, time.Now).Ctx(), r.Kind(def.ID), rows, "", viewSpec{})
	for _, r := range shown {
		got = append(got, r.key.Name)
	}
	if want := []string{"zeta", "beta", "alpha", "gamma"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// namedKind is a kind of bare names with one STATE column and health by name.
func namedKind(health map[string]kinds.Health) kinds.Def[string] {
	return kinds.Def[string]{
		ID:       "names",
		Singular: "name",
		Title:    "Names",
		Backend:  cluster.Kube,
		Key:      func(n string) kinds.Key { return kinds.Key{Name: n} },
		UID:      func(n string) string { return n },
		Version:  func(string) string { return "1" },
		List:     func(context.Context, *cluster.Clients) ([]string, error) { return nil, nil },
		Columns: []kinds.Column[string]{
			{ID: "name", Title: "NAME", Priority: 2, Role: kinds.RoleName, Cell: func(_ kinds.Ctx, n string) string { return n }},
			{ID: "state", Title: "STATE", Priority: 1, Cell: func(kinds.Ctx, string) string { return "state" }},
		},
		Health: func(_ kinds.Ctx, n string) kinds.Health { return health[n] },
	}
}
