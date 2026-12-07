// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// helpKey closes help on esc, ? or q. Help is modal, so every other key is
// ignored.
func (m Model) helpKey(key string) Model {
	switch key {
	case "esc", "?", "q":
		m.help = false
	}
	return m
}

// helpBody lists every binding of the current view: its keys under the
// view's title, then the movement keys, in a block centered in width.
// When the two sections do not fit one above the other they sit side by
// side.
func (m Model) helpBody(width, height int) []string {
	th := m.theme
	bs := m.bindings()
	keyWidth := 0
	for _, b := range bs {
		keyWidth = max(keyWidth, lipgloss.Width(b.label()))
	}
	section := func(title string, movement bool) []string {
		lines := []string{th.fg(th.muted).Bold(true).Render(title)}
		for _, b := range bs {
			if b.movement == movement {
				pad := strings.Repeat(" ", keyWidth-lipgloss.Width(b.label()))
				lines = append(lines, th.fg(th.accent).Render(b.label())+pad+"  "+th.fg(th.text).Render(b.title))
			}
		}
		return lines
	}
	title := m.kind().Title
	if m.describe.open() {
		title = "Describe"
	}
	if m.logs.open() {
		title = "Logs"
	}
	keys, movement := section(title, false), section("Movement", true)
	lines := append(append(keys, ""), movement...)
	if len(lines)+1 > height {
		lines = sideBySide(keys, movement)
	}

	block := 0
	for _, l := range lines {
		block = max(block, lipgloss.Width(l))
	}
	indent := strings.Repeat(" ", max((width-block)/2, 1))
	out := make([]string, 0, height)
	out = append(out, "")
	for _, l := range lines {
		if len(out) == height {
			break
		}
		out = append(out, indent+l)
	}
	return out
}

func sideBySide(left, right []string) []string {
	width := 0
	for _, l := range left {
		width = max(width, lipgloss.Width(l))
	}
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = l + strings.Repeat(" ", width-lipgloss.Width(l)+4) + r
	}
	return out
}
