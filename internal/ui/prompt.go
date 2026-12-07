// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

// promptKind is which line input is open: none, the ":" command, or the "/"
// filter.
type promptKind int

const (
	promptNone promptKind = iota
	promptCommand
	promptFilter
)

// prompt is the line input at the bottom of the screen. While open it takes
// every key. restore is the filter text from before the input opened, put
// back when the input is cancelled.
type prompt struct {
	kind    promptKind
	input   string
	restore string
}

func (p prompt) open() bool { return p.kind != promptNone }

// promptResult is what a key did to the prompt: nothing final yet,
// cancelled, or submitted.
type promptResult int

const (
	promptEditing promptResult = iota
	promptCancelled
	promptSubmitted
)

// names lists every kind ID and alias, sorted, for completion.
func names(r *kinds.Registry) []string {
	var out []string
	for _, k := range r.Kinds() {
		out = append(out, string(k.ID))
		out = append(out, k.Aliases...)
	}
	slices.Sort(out)
	return out
}

// suggestion returns the rest of the shortest name the input is a prefix
// of, so "wo" completes to workers and "workerp" to workerpools.
func (p prompt) suggestion(names []string) string {
	best := ""
	for _, n := range names {
		rest, ok := strings.CutPrefix(n, p.input)
		if ok && rest != "" && p.input != "" && (best == "" || len(rest) < len(best)) {
			best = rest
		}
	}
	return best
}

// update edits the input. Backspace on an empty input submits it, so it
// closes the command line and clears the filter.
func (p prompt) update(msg tea.KeyPressMsg, names []string) (prompt, promptResult) {
	switch msg.String() {
	case "esc":
		return p, promptCancelled
	case "enter":
		p.input = strings.TrimSpace(p.input)
		return p, promptSubmitted
	case "tab":
		p.input += p.suggestion(names)
	case "backspace":
		if p.input == "" {
			return p, promptSubmitted
		}
		r := []rune(p.input)
		p.input = string(r[:len(r)-1])
	case "ctrl+u":
		p.input = ""
	default:
		p.input += msg.Text
	}
	return p, promptEditing
}
