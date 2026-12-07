// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

// viewSpec is what one frame of the table shows: one kind narrowed by Drill,
// the structured predicate Enter set, and Text, a case-insensitive substring
// over every cell. The atespace scope lives on the Model, so it persists
// across views.
type viewSpec struct {
	Kind  kinds.KindID
	Drill *kinds.Drill
	Text  string
}

func (v viewSpec) filtered() bool { return v.Drill != nil || v.Text != "" }

// inScope reports whether r is in the atespace scope. Kinds without an
// atespace ignore it.
func inScope(k kinds.Kind, r kinds.Row, scope string) bool {
	return scope == "" || !k.Scoped || r.Key.Scope == scope
}

func (v viewSpec) keep(r kinds.Row, cells []string) bool {
	if v.Drill != nil && !v.Drill.Match(r) {
		return false
	}
	if v.Text == "" {
		return true
	}
	text := strings.ToLower(v.Text)
	for _, c := range cells {
		if strings.Contains(strings.ToLower(c), text) {
			return true
		}
	}
	return false
}

// frame is one view on the stack with its own selection, so popping back
// returns to the row the operator left.
type frame struct {
	viewSpec
	sel selection
}

// stack is the view history. It is never empty; its first frame is the root.
type stack []frame

func (s stack) top() *frame { return &s[len(s)-1] }

func (s stack) root() bool { return len(s) == 1 }

func (s stack) pop() stack {
	if s.root() {
		return s
	}
	return s[:len(s)-1]
}
