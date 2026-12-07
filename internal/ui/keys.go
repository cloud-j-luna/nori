// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

// binding is one key the table screen handles. The same list drives the
// dispatch, the footer, and the help screen, so none of them can disagree.
type binding struct {
	keys  []string
	title string
	// footer bindings show in the footer; the rest only in help.
	footer bool
	// rank orders which footer keys hide first when the footer is too
	// narrow for all of them, as column priority does in the table: lower
	// hides first.
	rank int
	// movement bindings list under Movement in help, the rest under the
	// view's title.
	movement bool
	run      func(Model) (Model, tea.Cmd)
}

func (b binding) label() string { return strings.Join(b.keys, "/") }

// tableKey is one entry of tableKeys: keys the table screen binds itself,
// and the bindings the entry makes for the current model.
type tableKey struct {
	keys []string
	bind func(Model) []binding
}

// tableKeys is every binding of the table screen, in the order the footer and
// help list them. An entry without keys binds the kind's own action or nav
// keys. bindings reads it to dispatch, and New reads it to reject a kind key
// that reuses a key of another entry.
var tableKeys = []tableKey{
	{bind: Model.actionBindings},
	{keys: []string{"enter"}, bind: func(m Model) []binding {
		r, ok := m.selected()
		if !ok {
			return nil
		}
		if d, ok := m.kind().Drill(r); ok {
			return []binding{{keys: []string{"enter"}, title: string(d.Target), footer: true, rank: 4, run: Model.drill}}
		}
		return []binding{{keys: []string{"enter"}, title: "describe", run: Model.openDescribe}}
	}},
	{keys: []string{"d"}, bind: always(binding{keys: []string{"d"}, title: "describe", footer: true, rank: 3, run: Model.openDescribe})},
	{keys: []string{"l"}, bind: func(m Model) []binding {
		if !m.kind().HasLogs {
			return nil
		}
		return []binding{{keys: []string{"l"}, title: "logs", footer: true, rank: 4, run: Model.openLogs}}
	}},
	{bind: Model.navBindings},
	{keys: []string{"/"}, bind: always(binding{keys: []string{"/"}, title: "filter", footer: true, rank: 5, run: func(m Model) (Model, tea.Cmd) {
		text := m.stack.top().Text
		m.prompt = prompt{kind: promptFilter, input: text, restore: text}
		return m, nil
	}})},
	{keys: []string{"0"}, bind: func(m Model) []binding {
		if m.scope == "" {
			return nil
		}
		return []binding{{keys: []string{"0"}, title: "all atespaces", footer: true, rank: 2, run: func(m Model) (Model, tea.Cmd) {
			m.scope = ""
			return m, nil
		}}}
	}},
	{keys: []string{":"}, bind: always(binding{keys: []string{":"}, title: "command", footer: true, rank: 5, run: func(m Model) (Model, tea.Cmd) {
		m.prompt = prompt{kind: promptCommand}
		return m, nil
	}})},
	{keys: []string{"?"}, bind: always(binding{keys: []string{"?"}, title: "help", footer: true, rank: 7, run: func(m Model) (Model, tea.Cmd) {
		m.help = true
		return m, nil
	}})},
	{keys: []string{"esc"}, bind: func(m Model) []binding {
		switch {
		case m.stack.top().Text != "":
			return []binding{{keys: []string{"esc"}, title: "clear filter", footer: true, rank: 8, run: func(m Model) (Model, tea.Cmd) {
				m.stack.top().Text = ""
				return m, nil
			}}}
		case !m.stack.root():
			return []binding{{keys: []string{"esc"}, title: "back", footer: true, rank: 8, run: func(m Model) (Model, tea.Cmd) {
				m.stack = m.stack.pop()
				return m, nil
			}}}
		}
		return nil
	}},
	{keys: []string{"q"}, bind: func(m Model) []binding {
		if m.stack.top().Text != "" || !m.stack.root() {
			return nil
		}
		return []binding{{keys: []string{"q"}, title: "quit", footer: true, rank: 8, run: quit}}
	}},
	move([]string{"j", "down"}, "down", func(Model) int { return 1 }),
	move([]string{"k", "up"}, "up", func(Model) int { return -1 }),
	move([]string{"ctrl+f", "pgdown"}, "page down", Model.page),
	move([]string{"ctrl+b", "pgup"}, "page up", func(m Model) int { return -m.page() }),
	move([]string{"g", "home"}, "top", func(m Model) int { return -len(m.rows) }),
	move([]string{"G", "end"}, "bottom", func(m Model) int { return len(m.rows) }),
	{keys: []string{"ctrl+c"}, bind: always(binding{keys: []string{"ctrl+c"}, title: "quit", run: quit})},
}

func always(b binding) func(Model) []binding {
	return func(Model) []binding { return []binding{b} }
}

// checkKeys rejects a kind key that reuses a key of tableKeys, which would
// otherwise shadow it.
func checkKeys(r *kinds.Registry) error {
	taken := map[string]bool{}
	for _, t := range tableKeys {
		for _, k := range t.keys {
			taken[k] = true
		}
	}
	var errs []error
	for _, k := range r.Kinds() {
		for _, info := range append(append([]kinds.KeyInfo{}, k.Actions...), k.Navs...) {
			if taken[info.Key] {
				errs = append(errs, fmt.Errorf("%s binds %q, which the table already binds", k.ID, info.Key))
			}
		}
	}
	return errors.Join(errs...)
}

func (m Model) bindings() []binding {
	if m.describe.open() {
		return m.describeBindings()
	}
	if m.logs.open() {
		return m.logsBindings()
	}
	var bs []binding
	for _, t := range tableKeys {
		bs = append(bs, t.bind(m)...)
	}
	return bs
}

// actionBindings binds every action of the kind. The footer shows only those
// the selected row allows, so it keeps room for the other keys; help lists
// them all, and a disabled one still answers with its reason.
func (m Model) actionBindings() []binding {
	r, selected := m.selected()
	var bs []binding
	for _, a := range m.kind().Actions {
		enabled := false
		if selected {
			enabled, _ = m.kind().ActionEnabled(a.Key, r)
		}
		bs = append(bs, binding{keys: []string{a.Key}, title: a.Title, footer: enabled, rank: 6, run: func(m Model) (Model, tea.Cmd) {
			return m.openConfirm(a)
		}})
	}
	return bs
}

func (m Model) navBindings() []binding {
	var bs []binding
	for _, n := range m.kind().Navs {
		bs = append(bs, binding{keys: []string{n.Key}, title: n.Title, footer: true, rank: 3, run: func(m Model) (Model, tea.Cmd) {
			return m.nav(n.Key)
		}})
	}
	return bs
}

// footerKeys lists the keys the footer shows: those of the open modal or
// input, which take every key, or the table's footer bindings.
func (m Model) footerKeys() []binding {
	show := func(key, title string) binding { return binding{keys: []string{key}, title: title} }
	switch {
	case m.confirm.open():
		return []binding{show("enter", "confirm"), show("esc", "cancel")}
	case m.help:
		return []binding{show("esc", "close")}
	case m.prompt.kind == promptCommand:
		return []binding{show("tab", "complete"), show("enter", "go"), show("esc", "cancel")}
	case m.prompt.kind == promptFilter:
		return []binding{show("enter", "apply"), show("esc", "cancel")}
	}
	var out []binding
	for _, b := range m.bindings() {
		if b.footer {
			out = append(out, b)
		}
	}
	return out
}

func quit(m Model) (Model, tea.Cmd) { return m, tea.Quit }

func move(keys []string, title string, delta func(Model) int) tableKey {
	return tableKey{keys: keys, bind: always(binding{keys: keys, title: title, movement: true, run: func(m Model) (Model, tea.Cmd) {
		top := m.stack.top()
		top.sel = top.sel.move(delta(m), m.rows, m.page())
		return m, nil
	}})}
}

// runTableKey runs the binding for key, if the table screen has one.
func (m Model) runTableKey(key string) (Model, tea.Cmd) {
	for _, b := range m.bindings() {
		if slices.Contains(b.keys, key) {
			return b.run(m)
		}
	}
	return m, nil
}
