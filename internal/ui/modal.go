// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/store"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// confirm is the open action modal: which action on which row. row is the
// row as it was when the modal opened, so confirming acts on what the
// operator saw. The preview it shows is read from the store on every render.
// input is the text typed into the action's field, for an action with one.
type confirm struct {
	row    kinds.Row
	action kinds.KeyInfo
	input  string
}

func (c confirm) open() bool { return c.action.Key != "" }

// openConfirm opens the modal for action on the selected row, or writes why
// the action cannot run to the status line.
func (m Model) openConfirm(action kinds.KeyInfo) (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	if _, err := m.store.CheckAction(r.Key, action.Key); err != nil {
		return m.setStatus(statusInfo, err.Error())
	}
	m.confirm = confirm{row: r, action: action, input: m.kind().InputInitial(action.Key, r)}
	return m, nil
}

// inputProblem is why the modal's text cannot be confirmed, checked against
// the latest row, or "" when it can.
func (m Model) inputProblem() string {
	c := m.confirm
	r, ok := m.store.Row(c.row.Key)
	if !ok {
		r = c.row
	}
	return m.registry.Kind(c.row.Key.Kind).CheckInput(c.action.Key, r, c.input)
}

// confirmKey handles a key while the modal is open: enter or y confirms, and
// esc or n cancels. An action with a text field takes its keys from
// inputKey instead.
func (m Model) confirmKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.confirm.action.Input != "" {
		return m.inputKey(msg)
	}
	switch msg.String() {
	case "enter", "y":
		return m.confirmAction()
	case "esc", "n":
		m.confirm = confirm{}
	}
	return m, nil
}

// inputKey edits the modal's text field. Every printable key types, so y
// and n are text here; enter confirms only once the text checks.
func (m Model) inputKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.confirm = confirm{}
	case "enter":
		if m.inputProblem() == "" {
			return m.confirmAction()
		}
	case "backspace":
		r := []rune(m.confirm.input)
		m.confirm.input = string(r[:max(len(r)-1, 0)])
	case "ctrl+u":
		m.confirm.input = ""
	default:
		m.confirm.input += printable(msg.Text)
	}
	return m, nil
}

// confirmAction closes the modal and starts its action, which checks the
// action and its text again against the latest row, since the row may have
// changed while the modal was open.
func (m Model) confirmAction() (Model, tea.Cmd) {
	c := m.confirm
	m.confirm = confirm{}
	name := c.action.Title + " " + c.row.Key.String()
	run, err := m.store.StartAction(c.row, c.action.Key, c.input)
	switch {
	case errors.Is(err, store.ErrReplaced):
		return m.setStatus(statusInfo, m.changedNote(c.row.Key))
	case err != nil:
		return m.setStatus(statusInfo, fmt.Sprintf("%s not sent: %v", name, err))
	}
	m, expire := m.setStatus(statusInfo, name+" sent")
	return m, tea.Batch(run, expire)
}

// syncConfirm closes the modal with a note when its row is no longer shown,
// so a modal never takes keys while the screen hides it.
func (m *Model) syncConfirm() tea.Cmd {
	c := m.confirm
	if m.notice() == nil && slices.ContainsFunc(m.rows, func(r tableRow) bool { return r.key == c.row.Key }) {
		return nil
	}
	m.confirm = confirm{}
	var cmd tea.Cmd
	*m, cmd = m.setStatus(statusInfo, fmt.Sprintf("%s %s is no longer shown, %s closed", m.noun(c.row.Key.Kind, 1), c.row.Key.String(), c.action.Title))
	return cmd
}

// actionDone applies an action's result to the store and reports it on the
// status line. A failure also stays in the row's MESSAGE until the object
// changes.
func (m Model) actionDone(d store.ActionDone) (Model, tea.Cmd) {
	refetch := m.store.ApplyAction(d)
	name := d.Key.String()
	a, _ := m.registry.Kind(d.Key.Kind).Action(d.Action)
	var expire tea.Cmd
	switch {
	case d.Err == nil && d.Note != "":
		m, expire = m.setStatus(statusInfo, name+" "+d.Note)
	case d.Err == nil:
		m, expire = m.setStatus(statusOK, a.Done+" "+name)
	case errors.Is(d.Err, cluster.ErrConflict):
		m, expire = m.setStatus(statusInfo, m.changedNote(d.Key))
	default:
		m, expire = m.setStatus(statusError, fmt.Sprintf("%s %s failed: %v", a.Title, name, d.Err))
	}
	return m, tea.Batch(refetch, expire)
}

func (m Model) changedNote(k kinds.Key) string {
	return m.noun(k.Kind, 1) + " " + k.String() + " changed, refreshed"
}

// modal renders the confirm box: the question, the action's preview when it
// has one, and the keys.
func (m Model) modal() string {
	th := m.theme
	c := m.confirm
	first, size := utf8.DecodeRuneInString(c.action.Title)
	title := string(unicode.ToUpper(first)) + c.action.Title[size:]
	lines := []string{"", th.fg(th.text).Bold(true).Render(fmt.Sprintf("%s %s %s?", title, m.noun(c.row.Key.Kind, 1), c.row.Key.String()))}
	if r, ok := m.store.Row(c.row.Key); ok {
		if p, ok := m.registry.Kind(c.row.Key.Kind).Preview(m.store.Ctx(), c.action.Key, r, c.input); ok {
			lines = append(lines, "")
			lines = append(lines, m.previewLines(p)...)
		}
	}
	confirmKeys, cancelKeys := "enter/y", "esc/n"
	if c.action.Input != "" {
		confirmKeys, cancelKeys = "enter", "esc"
		cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
		lines = append(lines, "",
			th.fg(th.muted).Render(c.action.Input+": ")+th.fg(th.text).Render(termtext.Sanitize(c.input))+cursor)
		if problem := m.inputProblem(); problem != "" {
			lines = append(lines, th.fg(th.muted).Render(problem))
		}
	}
	lines = append(lines, "",
		th.fg(th.accent).Render(confirmKeys)+" "+th.fg(th.muted).Render(c.action.Title)+"    "+
			th.fg(th.accent).Render(cancelKeys)+" "+th.fg(th.muted).Render("cancel"),
		"")

	inner := 0
	for i, l := range lines {
		lines[i] = "  " + l
		inner = max(inner, lipgloss.Width(lines[i])+2)
	}
	width := min(inner+2, m.width-4)
	return box(th, th.accent, th.fg(th.accent).Bold(true).Render(title), lines, width, len(lines)+2)
}

// verdictMark is the glyph and health color of each preview verdict.
var verdictMark = map[kinds.Verdict]struct {
	glyph  string
	health kinds.Health
}{
	kinds.VerdictUnknown: {"?", kinds.Warning},
	kinds.VerdictProceed: {"✓", kinds.OK},
	kinds.VerdictWarn:    {"✗", kinds.Failed},
}

// previewLines renders a preview's rows as a table, labels left aligned and
// values right aligned unless the preview holds words, then its verdict.
func (m Model) previewLines(p kinds.Preview) []string {
	th := m.theme
	var widths []int
	for _, r := range p.Rows {
		for i, cell := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], lipgloss.Width(cell))
		}
	}
	var out []string
	for _, r := range p.Rows {
		if len(r) == 0 {
			out = append(out, "")
			continue
		}
		line := th.fg(th.muted).Render(r[0] + strings.Repeat(" ", widths[0]-lipgloss.Width(r[0])))
		values := make([]string, len(r)-1)
		for i, cell := range r[1:] {
			pad := strings.Repeat(" ", widths[i+1]-lipgloss.Width(cell))
			if p.Words {
				values[i] = cell + pad
			} else {
				values[i] = pad + cell
			}
		}
		if len(values) > 0 {
			line += "  " + th.fg(th.text).Render(strings.Join(values, "  "))
		}
		out = append(out, line)
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	mark := verdictMark[p.Verdict]
	return append(out, th.fg(th.health[mark.health]).Render(mark.glyph+" "+p.Reason))
}

// dim redraws s in the border color alone, so the modal over it stands out
// and the cells it cuts through recede.
func (m Model) dim(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = m.theme.fg(m.theme.border).Render(ansi.Strip(l))
	}
	return strings.Join(lines, "\n")
}

// overlay draws fg centered over bg. Both are lines joined by newlines, and
// bg keeps its styling on either side of fg.
func overlay(bg, fg string) string {
	back, front := strings.Split(bg, "\n"), strings.Split(fg, "\n")
	bw, fw := lipgloss.Width(bg), lipgloss.Width(fg)
	x, y := max((bw-fw)/2, 0), max((len(back)-len(front))/2, 0)
	for i, l := range front {
		if y+i >= len(back) {
			break
		}
		b := back[y+i]
		back[y+i] = ansi.Truncate(b, x, "") + ansi.ResetStyle + l + ansi.TruncateLeft(b, x+fw, "")
	}
	return strings.Join(back, "\n")
}

// printable is text with every control character left out, as typed or
// pasted into a one line field.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
