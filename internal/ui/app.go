// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package ui is the bubbletea front end. It reads everything it shows from
// the store and never calls a backend itself.
package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/logs"
	"github.com/cloud-j-luna/nori/internal/store"
)

type tickMsg struct{}

type Model struct {
	clients  *cluster.Clients
	store    *store.Store
	registry *kinds.Registry
	names    []string
	refresh  time.Duration

	width, height int
	// headerHeight is how many lines the header took when last measured,
	// once per Update and once per View.
	headerHeight int
	theme        theme

	// scope is the atespace every scoped kind is narrowed to, or empty for
	// all of them.
	scope    string
	stack    stack
	rows     []tableRow
	total    int
	prompt   prompt
	help     bool
	describe describe
	confirm  confirm
	status   status
	// logs is the open logs view, and logSeq the seq of the last one opened.
	logs       logView
	logSeq     int
	logOptions logs.Options
}

// New returns the root model showing the first kind of r across all
// atespaces. It fails when a kind binds a key the table already binds.
func New(c *cluster.Clients, s *store.Store, r *kinds.Registry, refresh time.Duration) (Model, error) {
	if err := checkKeys(r); err != nil {
		return Model{}, err
	}
	return Model{
		clients:    c,
		store:      s,
		registry:   r,
		names:      names(r),
		refresh:    refresh,
		theme:      newTheme(true),
		logOptions: logs.DefaultOptions,
		stack:      stack{{viewSpec: viewSpec{Kind: r.Kinds()[0].ID}}},
	}, nil
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { return tickMsg{} }, tea.RequestBackgroundColor)
}

func (m Model) nextTick() tea.Cmd {
	return tea.Tick(m.refresh, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tickMsg:
		cmd = tea.Batch(append(m.store.Tick(), m.nextTick())...)
	case store.Loaded:
		m.store.Apply(msg)
	case store.ActionDone:
		m, cmd = m.actionDone(msg)
	case logMsg:
		m, cmd = m.logEvent(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.theme = newTheme(msg.IsDark())
	case statusExpired:
		if msg.seq == m.status.seq {
			m.status.text = ""
		}
	case tea.KeyPressMsg:
		m, cmd = m.key(msg)
	case tea.PasteMsg:
		m = m.paste(msg.Content)
	}
	synced := m.sync()
	return m, tea.Batch(cmd, synced)
}

// key routes a keypress. ctrl+c quits from anywhere; otherwise the open
// modal or input takes every key before the table sees any.
func (m Model) key(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch {
	case msg.String() == "ctrl+c":
		return m, tea.Quit
	case m.confirm.open():
		return m.confirmKey(msg)
	case m.help:
		return m.helpKey(msg.String()), nil
	case m.prompt.open():
		return m.promptKey(msg)
	}
	return m.runTableKey(msg.String())
}

// selected returns the store row under the cursor.
func (m Model) selected() (kinds.Row, bool) {
	if len(m.rows) == 0 {
		return kinds.Row{}, false
	}
	return m.store.Row(m.stack.top().sel.key)
}

// drill pushes the child view of the selected row: a structured filter on
// another kind, or the atespace scope.
func (m Model) drill() (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	d, ok := m.kind().Drill(r)
	if !ok {
		return m, nil
	}
	f := frame{viewSpec: viewSpec{Kind: d.Target}}
	if d.Scope != "" {
		m.scope = d.Scope
	} else {
		f.Drill = &d
	}
	m.stack = append(m.stack, f)
	return m, nil
}

// nav jumps from the selected row to the row a nav key names, or explains
// why it cannot.
func (m Model) nav(key string) (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	target, reason := m.kind().Nav(key, r)
	if reason != "" {
		return m.setStatus(statusInfo, reason)
	}
	if _, ok := m.store.Row(target); !ok {
		return m.setStatus(statusError, fmt.Sprintf("%s %s is not listed", m.noun(target.Kind, 1), target.Name))
	}
	m.stack = append(m.stack, frame{viewSpec: viewSpec{Kind: target.Kind}, sel: selection{key: target}})
	return m, nil
}

// paste appends pasted text to the open input as one line. The filter
// applies it at once, as it does typed keys.
func (m Model) paste(text string) Model {
	if m.confirm.open() && m.confirm.action.Input != "" {
		m.confirm.input += strings.TrimSpace(printable(text))
		return m
	}
	if !m.prompt.open() {
		return m
	}
	m.prompt.input += strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text))
	if m.prompt.kind == promptFilter {
		m.stack.top().Text = m.prompt.input
	}
	return m
}

func (m Model) promptKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.prompt.kind == promptFilter {
		p, result := m.prompt.update(msg, nil)
		top := m.stack.top()
		top.Text = p.input
		m.prompt = p
		switch result {
		case promptCancelled:
			top.Text = p.restore
			m.prompt = prompt{}
		case promptSubmitted:
			m.prompt = prompt{}
		case promptEditing:
		}
		return m, nil
	}
	p, result := m.prompt.update(msg, m.names)
	m.prompt = p
	if result == promptEditing {
		return m, nil
	}
	m.prompt = prompt{}
	if result == promptCancelled {
		return m, nil
	}
	args := strings.Fields(p.input)
	if len(args) == 0 {
		return m, nil
	}
	if len(args) > 2 {
		return m.setStatus(statusError, "usage: :view [atespace]")
	}
	k, ok := m.registry.ByName(args[0])
	if !ok {
		return m.setStatus(statusError, fmt.Sprintf("no view named %q", args[0]))
	}
	if len(args) == 2 {
		m.scope = args[1]
	}
	m.stack = stack{{viewSpec: viewSpec{Kind: k.ID}}}
	return m, nil
}

// kind is the kind the current view shows.
func (m Model) kind() kinds.Kind { return m.registry.Kind(m.stack.top().Kind) }

// sync measures the header, recomputes the current view's rows from the
// store, re-finds the selection in them, and refreshes an open modal or
// describe view.
func (m *Model) sync() tea.Cmd {
	m.headerHeight = len(m.header())
	top := m.stack.top()
	m.rows, m.total = viewRows(m.store.Ctx(), m.kind(), m.store.Rows(top.Kind), m.scope, top.viewSpec)
	top.sel = top.sel.resolve(m.rows, m.page())
	switch {
	case m.confirm.open():
		return m.syncConfirm()
	case m.describe.open():
		return m.syncDescribe()
	case m.logs.open():
		m.syncLogs()
	}
	return nil
}

// bodyHeight is the outer height of the table box: the screen below the
// header and above the footer and the status line.
func (m Model) bodyHeight() int { return max(m.height-m.headerHeight-2, 0) }

const (
	minWidth = 20
	// minBodyHeight fits the table box's two borders, the column header, and
	// one row.
	minBodyHeight = 4
)

func (m Model) tooSmall() bool { return m.width < minWidth || m.bodyHeight() < minBodyHeight }

// page is how many rows fit in the table box below its border and column
// header.
func (m Model) page() int { return max(m.bodyHeight()-3, 1) }

func (m Model) View() tea.View {
	header := m.header()
	m.headerHeight = len(header)
	v := tea.NewView(m.render(header))
	v.AltScreen = true
	if m.prompt.open() && !m.tooSmall() {
		v.Cursor = tea.NewCursor(2+lipgloss.Width(m.prompt.input), m.height-1)
	}
	return v
}

func (m Model) render(header []string) string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	if m.tooSmall() {
		return ansi.Truncate(" terminal too small", m.width, "…")
	}
	body := m.body(m.bodyHeight())
	if m.confirm.open() {
		body = overlay(m.dim(body), m.modal())
	}
	return strings.Join(append(header, body, m.footer(), m.bottom()), "\n")
}
