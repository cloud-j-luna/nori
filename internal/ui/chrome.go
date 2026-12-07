// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// body renders the table box for the current view, or the screen state that
// replaces the table: loading, failed first load, denied, or empty.
func (m Model) body(height int) string {
	th := m.theme
	if m.describe.open() && !m.help {
		return m.describeBody(height)
	}
	if m.logs.open() && !m.help {
		return m.logsBody(height)
	}
	if m.help {
		title := th.fg(th.accent).Bold(true).Render("Help")
		return box(th, th.border, title, m.helpBody(m.width-2, height-2), m.width, height)
	}
	k := m.kind()
	top := m.stack.top()
	e := m.store.Entry(k.ID)
	inner := m.width - 2
	name := k.Title
	if k.Scoped {
		name += "(" + cmp.Or(termtext.Sanitize(m.scope), "all") + ")"
	}
	title := th.fg(th.accent).Bold(true).Render(name)
	if e.Loaded() {
		count := fmt.Sprintf("[%d]", len(m.rows))
		if top.filtered() {
			count = fmt.Sprintf("[%d/%d]", len(m.rows), m.total)
		}
		title += th.fg(th.accent).Bold(true).Render(count)
		var tail string
		if top.Text != "" {
			tail += " " + th.fg(th.text).Render("/"+top.Text)
		}
		if e.Err != nil {
			tail += " " + th.fg(th.health[kinds.Warning]).Render("stale "+kinds.Age(m.store.Ctx().Now, e.FetchedAt))
		}
		if top.Drill != nil {
			room := inner - 3 - lipgloss.Width(title) - lipgloss.Width(tail) - 1
			title += " " + th.fg(th.text).Render(truncateMiddle(top.Drill.Label, max(room, 1)))
		}
		title += tail
	}
	if msg := m.notice(); msg != nil {
		return box(th, th.border, title, centered(msg, inner, height-2), m.width, height)
	}

	cols := k.Columns
	sel := top.sel
	end := min(sel.offset+m.page(), len(m.rows))
	hide := func(c kinds.ColumnInfo) bool {
		return (c.Role == kinds.RoleAtespace && m.scope != "" && k.Scoped) || (top.Drill != nil && c.ID == top.Drill.Hide)
	}
	tv := tableView{
		cols:     fitColumns(cols, m.rows, inner, hide),
		state:    roleColumn(cols, kinds.RoleHealth),
		rows:     m.rows[sel.offset:end],
		selected: sel.cursor - sel.offset,
		width:    inner,
		height:   height - 2,
	}
	return box(th, th.border, title, renderTable(th, tv), m.width, height)
}

// notice returns the lines that replace the table when it has nothing to
// show: the list was denied, the first load failed or is pending, or no row
// is left after narrowing. It is nil when the table shows.
func (m Model) notice() []string {
	th := m.theme
	k := m.kind()
	e := m.store.Entry(k.ID)
	noun := string(k.ID)
	detail := func() string {
		return th.fg(th.muted).Render(ansi.Truncate(termtext.Sanitize(e.Err.Error()), max(m.width-4, 0), "…"))
	}
	cause, failed := cluster.Classify(e.Err)
	switch {
	case failed && cause == cluster.Forbidden:
		return []string{th.fg(th.health[kinds.Failed]).Render(fmt.Sprintf("listing %s was denied for %s", noun, m.identity(k.Backend))), detail()}
	case !e.Loaded() && e.Err != nil:
		return []string{th.fg(th.health[kinds.Warning]).Render(fmt.Sprintf("listing %s failed, retrying", noun)), detail()}
	case !e.Loaded():
		return []string{th.fg(th.muted).Render("loading from " + termtext.Sanitize(m.clients.KubeContext))}
	case len(m.rows) == 0:
		empty := "No " + noun
		if k.Scoped && m.scope != "" {
			empty += " in " + termtext.Sanitize(m.scope)
		}
		return []string{th.fg(th.muted).Render(empty)}
	}
	return nil
}

// centered places lines in the middle of a width by height area.
func centered(lines []string, width, height int) []string {
	out := make([]string, max((height-len(lines))/2, 0), height)
	for _, l := range lines {
		out = append(out, strings.Repeat(" ", max((width-lipgloss.Width(l))/2, 0))+l)
	}
	return out
}

// footer renders the breadcrumbs on the left and the current view's keys on
// the right, dropping keys from the end when they do not fit.
func (m Model) footer() string {
	th := m.theme
	crumbs := make([]string, len(m.stack))
	for i, f := range m.stack {
		style := th.fg(th.muted)
		if i == len(m.stack)-1 {
			style = th.fg(th.accent).Bold(true)
		}
		crumbs[i] = style.Render(string(f.Kind))
	}
	if m.describe.open() || m.logs.open() {
		crumbs[len(crumbs)-1] = th.fg(th.muted).Render(string(m.stack.top().Kind))
		screen := "describe"
		if m.logs.open() {
			screen = "logs"
		}
		crumbs = append(crumbs, th.fg(th.accent).Bold(true).Render(screen))
	}
	left := strings.Join(crumbs, th.fg(th.muted).Render(" › "))

	keys := m.footerKeys()
	for {
		rendered := make([]string, len(keys))
		for i, k := range keys {
			rendered[i] = th.fg(th.accent).Render(k.keys[0]) + " " + th.fg(th.muted).Render(k.title)
		}
		if line, ok := spread(left, join(rendered...), m.width); ok || len(keys) == 0 {
			return line
		}
		keys = slices.Delete(keys, lowestRank(keys), lowestRank(keys)+1)
	}
}

// lowestRank returns the index of the key that hides first: the lowest
// rank, and of those the rightmost.
func lowestRank(keys []binding) int {
	low := 0
	for i, k := range keys {
		if k.rank <= keys[low].rank {
			low = i
		}
	}
	return low
}

// statusTTL is how long a note stays on the status line unless replaced.
const statusTTL = 10 * time.Second

// statusLevel sets a status note's glyph and color.
type statusLevel int

const (
	// statusInfo is a neutral note, such as why a key did nothing, that an
	// action was sent, or that a view closed.
	statusInfo statusLevel = iota
	// statusOK reports a completed action.
	statusOK
	// statusError reports a failure.
	statusError
)

type status struct {
	text  string
	level statusLevel
	seq   int
}

type statusExpired struct{ seq int }

// setStatus writes a note to the status line and schedules its expiry. A
// later note replaces it, and its expiry then no longer applies.
func (m Model) setStatus(level statusLevel, text string) (Model, tea.Cmd) {
	seq := m.status.seq + 1
	m.status = status{text: termtext.Sanitize(text), level: level, seq: seq}
	return m, tea.Tick(statusTTL, func(time.Time) tea.Msg { return statusExpired{seq: seq} })
}

// bottom renders the last line: the open prompt, or the status note.
func (m Model) bottom() string {
	th := m.theme
	switch m.prompt.kind {
	case promptCommand:
		return " " + th.fg(th.accent).Bold(true).Render(":") + th.fg(th.text).Render(m.prompt.input) +
			th.fg(th.muted).Render(m.prompt.suggestion(m.names))
	case promptFilter:
		return " " + th.fg(th.accent).Bold(true).Render("/") + th.fg(th.text).Render(m.prompt.input)
	case promptNone:
	}
	if m.status.text == "" {
		return ""
	}
	glyph, color := "• ", th.accent
	switch m.status.level {
	case statusOK:
		glyph, color = "✓ ", th.health[kinds.OK]
	case statusError:
		glyph, color = "✗ ", th.health[kinds.Failed]
	case statusInfo:
	}
	return " " + th.fg(color).Render(glyph+ansi.Truncate(m.status.text, max(m.width-4, 0), "…"))
}
