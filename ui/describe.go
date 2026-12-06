package ui

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/kinds"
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
	vp      viewport.Model
}

func (d describe) open() bool { return d.key != (kinds.Key{}) }

func (m Model) openDescribe() (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	k := m.kind()
	name := kinds.Key{Scope: r.Key.Scope, Name: k.Cells(m.store.Ctx(), r)[roleColumn(k.Columns, kinds.RoleName)]}.String()
	m.describe = describe{key: r.Key, uid: r.UID, name: k.Singular + " " + name, vp: viewport.New()}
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
	d.vp.SetWidth(max(m.width-4, 0))
	d.vp.SetHeight(max(m.bodyHeight()-2, 0))
	if d.content != "" && d.version == r.Version && d.dark == m.theme.dark {
		return nil
	}
	text, err := m.registry.Kind(d.key.Kind).Describe(r)
	if err != nil {
		text = err.Error()
	}
	d.content = highlightYAML(m.theme, strings.TrimRight(text, "\n"))
	d.version, d.dark = r.Version, m.theme.dark
	d.vp.SetContent(d.content)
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
	scroll := func(keys []string, title string, f func(*viewport.Model)) binding {
		return binding{keys: keys, title: title, movement: true, run: func(m Model) (Model, tea.Cmd) {
			f(&m.describe.vp)
			return m, nil
		}}
	}
	return []binding{
		{keys: []string{"esc"}, title: "close", footer: true, run: func(m Model) (Model, tea.Cmd) {
			m.describe = describe{}
			return m, nil
		}},
		{keys: []string{"?"}, title: "help", footer: true, run: func(m Model) (Model, tea.Cmd) {
			m.help = true
			return m, nil
		}},
		scroll([]string{"j", "down"}, "down", func(vp *viewport.Model) { vp.ScrollDown(1) }),
		scroll([]string{"k", "up"}, "up", func(vp *viewport.Model) { vp.ScrollUp(1) }),
		scroll([]string{"ctrl+f", "pgdown"}, "page down", (*viewport.Model).PageDown),
		scroll([]string{"ctrl+b", "pgup"}, "page up", (*viewport.Model).PageUp),
		scroll([]string{"g", "home"}, "top", func(vp *viewport.Model) { vp.GotoTop() }),
		scroll([]string{"G", "end"}, "bottom", func(vp *viewport.Model) { vp.GotoBottom() }),
		scroll([]string{"l", "right"}, "scroll right", func(vp *viewport.Model) { vp.ScrollRight(8) }),
		scroll([]string{"h", "left"}, "scroll left", func(vp *viewport.Model) { vp.ScrollLeft(8) }),
		{keys: []string{"ctrl+c"}, title: "quit", run: quit},
	}
}

// describeBody renders the box around the viewport, titled with the object
// and the visible line range.
func (m Model) describeBody(height int) string {
	th := m.theme
	d := m.describe
	first := d.vp.YOffset() + 1
	last := min(d.vp.YOffset()+d.vp.Height(), d.vp.TotalLineCount())
	title := th.fg(th.accent).Bold(true).Render("Describe") + " " + th.fg(th.text).Render(d.name) +
		" " + th.fg(th.muted).Render(fmt.Sprintf("%d-%d/%d", first, last, d.vp.TotalLineCount()))
	lines := strings.Split(d.vp.View(), "\n")
	for i, l := range lines {
		lines[i] = " " + l
	}
	return box(th, th.border, title, lines, m.width, height)
}
