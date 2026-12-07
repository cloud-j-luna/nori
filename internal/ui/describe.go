// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// describe is the YAML view of one row. It re-renders when the row's
// version or the theme changes, keeps its scroll position, and closes when
// the row is gone or replaced by an object with another UID. version and
// dark are what content was rendered from.
type describe struct {
	key     kinds.Key
	uid     string
	name    string
	content string
	version string
	dark    bool
	vp      viewport
}

func (d describe) open() bool { return d.key != (kinds.Key{}) }

func (m Model) openDescribe() (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	k := m.kind()
	name := kinds.Key{Scope: r.Key.Scope, Name: k.Cells(m.store.Ctx(), r)[roleColumn(k.Columns, kinds.RoleName)]}.String()
	m.describe = describe{key: r.Key, uid: r.UID, name: k.Singular + " " + name}
	return m, nil
}

// syncDescribe renders the described row into the viewport, or closes the
// view with a note when the row is gone or its UID changed.
func (m *Model) syncDescribe() tea.Cmd {
	d := &m.describe
	r, ok := m.store.Row(d.key)
	var reason string
	switch {
	case !ok:
		reason = d.name + " is gone"
	case r.UID != d.uid:
		reason = d.name + " was replaced"
	}
	if reason != "" {
		m.describe = describe{}
		var cmd tea.Cmd
		*m, cmd = m.setStatus(statusInfo, reason+", describe closed")
		return cmd
	}
	d.vp.width = max(m.width-4, 0)
	d.vp.height = max(m.bodyHeight()-2, 0)
	if d.content != "" && d.version == r.Version && d.dark == m.theme.dark {
		return nil
	}
	text, err := m.registry.Kind(d.key.Kind).Describe(r)
	if err != nil {
		text = termtext.Sanitize(err.Error())
	}
	d.content = highlightYAML(m.theme, strings.TrimRight(text, "\n"))
	d.version, d.dark = r.Version, m.theme.dark
	d.vp.setContent(d.content)
	return nil
}

// yamlKey matches a mapping key at the start of a line, after its indent and
// any list markers.
var yamlKey = regexp.MustCompile(`^(\s*(?:- )*)([^\s'"#-][^:]*?):(\s|$)`)

func highlightYAML(th theme, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if m := yamlKey.FindStringSubmatchIndex(l); m != nil {
			lines[i] = th.fg(th.text).Render(l[:m[3]]) + th.fg(th.accent).Render(l[m[4]:m[5]]) + th.fg(th.text).Render(l[m[5]:])
			continue
		}
		lines[i] = th.fg(th.text).Render(l)
	}
	return strings.Join(lines, "\n")
}

func (m Model) describeBindings() []binding {
	scroll := func(keys []string, title string, f func(*viewport)) binding {
		return binding{keys: keys, title: title, movement: true, run: func(m Model) (Model, tea.Cmd) {
			f(&m.describe.vp)
			return m, nil
		}}
	}
	return []binding{
		{keys: []string{"esc"}, title: "close", footer: true, rank: 8, run: func(m Model) (Model, tea.Cmd) {
			m.describe = describe{}
			return m, nil
		}},
		{keys: []string{"?"}, title: "help", footer: true, rank: 7, run: func(m Model) (Model, tea.Cmd) {
			m.help = true
			return m, nil
		}},
		scroll([]string{"j", "down"}, "down", func(vp *viewport) { vp.scrollY(1) }),
		scroll([]string{"k", "up"}, "up", func(vp *viewport) { vp.scrollY(-1) }),
		scroll([]string{"ctrl+f", "pgdown"}, "page down", func(vp *viewport) { vp.scrollY(vp.height) }),
		scroll([]string{"ctrl+b", "pgup"}, "page up", func(vp *viewport) { vp.scrollY(-vp.height) }),
		scroll([]string{"g", "home"}, "top", func(vp *viewport) { vp.y = 0 }),
		scroll([]string{"G", "end"}, "bottom", func(vp *viewport) { vp.y = vp.maxY() }),
		scroll([]string{"l", "right"}, "scroll right", func(vp *viewport) { vp.scrollX(8) }),
		scroll([]string{"h", "left"}, "scroll left", func(vp *viewport) { vp.scrollX(-8) }),
		{keys: []string{"ctrl+c"}, title: "quit", run: quit},
	}
}

// describeBody renders the box around the viewport, titled with the object
// and the visible line range.
func (m Model) describeBody(height int) string {
	th := m.theme
	d := m.describe
	total := len(d.vp.lines)
	title := th.fg(th.accent).Bold(true).Render("Describe") + " " + th.fg(th.text).Render(d.name) +
		" " + th.fg(th.muted).Render(fmt.Sprintf("%d-%d/%d", d.vp.y+1, min(d.vp.y+d.vp.height, total), total))
	lines := strings.Split(d.vp.view(), "\n")
	for i, l := range lines {
		lines[i] = " " + l
	}
	return box(th, th.border, title, lines, m.width, height)
}

// viewport is a width by height window over lines that scrolls both ways.
// y may sit past the bottom after the window grows, until the next scroll or
// content change.
type viewport struct {
	lines         []string
	widest        int
	width, height int
	y, x          int
}

func (v *viewport) setContent(s string) {
	v.lines = strings.Split(s, "\n")
	if len(v.lines) == 1 && ansi.StringWidth(v.lines[0]) == 0 {
		v.lines = nil
	}
	v.widest = 0
	for _, l := range v.lines {
		v.widest = max(v.widest, ansi.StringWidth(l))
	}
	v.y = min(v.y, v.maxY())
}

func (v *viewport) maxY() int { return max(len(v.lines)-v.height, 0) }

// scrollY moves by n lines, and leaves y alone when it is already at or past
// the end it moves toward.
func (v *viewport) scrollY(n int) {
	if n > 0 && v.y >= v.maxY() || n < 0 && v.y <= 0 {
		return
	}
	v.y = min(max(v.y+n, 0), v.maxY())
}

func (v *viewport) scrollX(n int) {
	v.x = min(max(v.x+n, 0), max(v.widest-v.width, 0))
}

func (v viewport) view() string {
	if v.width == 0 || v.height == 0 {
		return ""
	}
	top := min(v.y, len(v.lines))
	lines := slices.Clone(v.lines[top:min(top+v.height, len(v.lines))])
	if v.x > 0 || v.widest > v.width {
		for i, l := range lines {
			lines[i] = ansi.Cut(l, v.x, v.x+v.width)
		}
	}
	return lipgloss.NewStyle().Width(v.width).Height(v.height).Render(strings.Join(lines, "\n"))
}
