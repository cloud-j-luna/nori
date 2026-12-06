package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/kinds"
	"github.com/cloud-j-luna/nori/store"
)

// confirm is the open action modal: which action on which row. row is the
// row as it was when the modal opened, so confirming acts on what the
// operator saw. The preview it shows is read from the store on every render.
type confirm struct {
	row    kinds.Row
	action kinds.KeyInfo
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
	m.confirm = confirm{row: r, action: action}
	return m, nil
}

// confirmKey handles a key while the modal is open. Confirming checks the
// action again against the latest row, since the row may have changed while
// the modal was open.
func (m Model) confirmKey(key string) (Model, tea.Cmd) {
	c := m.confirm
	switch key {
	case "enter", "y":
	case "esc", "n":
		m.confirm = confirm{}
		return m, nil
	default:
		return m, nil
	}
	m.confirm = confirm{}
	name := c.action.Title + " " + c.row.Key.String()
	run, err := m.store.StartAction(c.row, c.action.Key)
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
	title := strings.ToUpper(c.action.Title[:1]) + c.action.Title[1:]
	lines := []string{"", th.fg(th.text).Bold(true).Render(fmt.Sprintf("%s %s %s?", title, m.noun(c.row.Key.Kind, 1), c.row.Key.String()))}
	if r, ok := m.store.Row(c.row.Key); ok {
		if p, ok := m.registry.Kind(c.row.Key.Kind).Preview(m.store.Ctx(), c.action.Key, r); ok {
			lines = append(lines, "")
			lines = append(lines, m.previewLines(p)...)
		}
	}
	lines = append(lines, "",
		th.fg(th.accent).Render("enter/y")+" "+th.fg(th.muted).Render(c.action.Title)+"    "+
			th.fg(th.accent).Render("esc/n")+" "+th.fg(th.muted).Render("cancel"),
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
	kinds.VerdictProceed: {"✓", kinds.Ok},
	kinds.VerdictWarn:    {"✗", kinds.Failed},
}

// previewLines renders a preview's rows as a table, labels left and values
// right aligned, then its verdict.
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
			values[i] = strings.Repeat(" ", widths[i+1]-lipgloss.Width(cell)) + cell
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
