// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestTinyTerminals(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	states := []struct {
		name string
		m    Model
	}{
		{"table", m},
		{"help", update(t, m, key("?"))},
		{"describe", update(t, m, key("d"))},
		{"modal", update(t, m, key("j"), ctrlR)},
	}
	for _, s := range states {
		for w := 1; w <= 80; w++ {
			for h := 1; h <= 10; h++ {
				sized := update(t, s.m, tea.WindowSizeMsg{Width: w, Height: h})
				content := sized.View().Content
				if sized.tooSmall() && w >= 19 && content != " terminal too small" {
					t.Fatalf("%s at %dx%d is below the minimum size: %q", s.name, w, h, content)
				}
				lines := strings.Split(content, "\n")
				if len(lines) > h {
					t.Fatalf("%s at %dx%d has %d lines", s.name, w, h, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) > w {
						t.Fatalf("%s at %dx%d has a line wider than the terminal: %q", s.name, w, h, l)
					}
				}
			}
		}
	}
}
