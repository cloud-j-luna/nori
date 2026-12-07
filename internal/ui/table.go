// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"cmp"
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

const (
	// cellPadding is one space on each side of every cell.
	cellPadding = 2
	// truncateFloor is the width a long column may shrink to before columns
	// start hiding.
	truncateFloor = 40
	// minTruncate is the least room a column that does not fit whole may be
	// truncated into. With less, it hides, so short cells such as states are
	// never cut.
	minTruncate = 16
	// progressingGlyph marks Progressing rows without relying on color.
	progressingGlyph = "◐ "
)

// tableRow is one row as displayed: its identity, its health, and the text of
// every column, hidden ones included.
type tableRow struct {
	key    kinds.Key
	health kinds.Health
	cells  []string
}

// roleColumn is the index of the column with role, or -1.
func roleColumn(cols []kinds.ColumnInfo, role kinds.Role) int {
	return slices.IndexFunc(cols, func(c kinds.ColumnInfo) bool { return c.Role == role })
}

// viewRows computes the rows of one kind in scope that v keeps, sorted by
// attention and then by the name column, so healthy rows keep their place as
// their state changes. total counts the rows in scope before v narrows them.
func viewRows(ctx kinds.Ctx, k kinds.Kind, rows []kinds.Row, scope string, v viewSpec) (out []tableRow, total int) {
	state := roleColumn(k.Columns, kinds.RoleHealth)
	name := roleColumn(k.Columns, kinds.RoleName)
	out = make([]tableRow, 0, len(rows))
	for _, r := range rows {
		if !inScope(k, r, scope) {
			continue
		}
		total++
		cells := k.Cells(ctx, r)
		if !v.keep(r, cells) {
			continue
		}
		tr := tableRow{key: r.Key, health: k.Health(ctx, r), cells: cells}
		if state >= 0 && tr.health == kinds.Progressing {
			tr.cells[state] = progressingGlyph + tr.cells[state]
		}
		out = append(out, tr)
	}
	slices.SortStableFunc(out, func(a, b tableRow) int {
		return cmp.Or(
			cmp.Compare(attentionRank(a.health), attentionRank(b.health)),
			cmp.Compare(a.cells[name], b.cells[name]),
			cmp.Compare(a.key.Scope, b.key.Scope),
		)
	})
	return out, total
}

func attentionRank(h kinds.Health) int {
	switch h {
	case kinds.Failed:
		return 0
	case kinds.Warning:
		return 1
	case kinds.Unknown, kinds.OK, kinds.Idle, kinds.Progressing:
	}
	return 2
}

// selection is the cursor over a view's rows. It follows the row's Key, so
// the same object stays selected while rows reorder or appear.
type selection struct {
	key    kinds.Key
	cursor int
	offset int
}

// resolve re-finds the selected Key in rows. When the row is gone the cursor
// keeps its position, so the next row down takes its place.
func (s selection) resolve(rows []tableRow, page int) selection {
	if i := slices.IndexFunc(rows, func(r tableRow) bool { return r.key == s.key }); i >= 0 {
		s.cursor = i
	}
	return s.place(rows, page)
}

func (s selection) move(delta int, rows []tableRow, page int) selection {
	s.cursor += delta
	return s.place(rows, page)
}

func (s selection) place(rows []tableRow, page int) selection {
	if len(rows) == 0 {
		return selection{}
	}
	s.cursor = min(max(s.cursor, 0), len(rows)-1)
	s.key = rows[s.cursor].key
	page = max(page, 1)
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+page {
		s.offset = s.cursor - page + 1
	}
	s.offset = min(max(s.offset, 0), max(len(rows)-page, 0))
	return s
}

// shownColumn is a column that fits, with its index into the row cells and
// its content width.
type shownColumn struct {
	index int
	title string
	width int
}

// fitColumns picks the columns that fit in width and their widths. Columns
// whose cells are all empty are hidden, and so are those hide names, such as
// a column every row repeats. The rest are placed by priority, highest
// first. A column that does not fit whole truncates into the room left when
// that holds minTruncate cells, or its title if wider, and hides otherwise,
// letting lower priority columns that fit stay. A long column takes at most
// truncateFloor until every column is placed, then grows into the spare
// width. The highest priority column always shows, truncated if it must be.
func fitColumns(cols []kinds.ColumnInfo, rows []tableRow, width int, hide func(kinds.ColumnInfo) bool) []shownColumn {
	natural := make([]int, len(cols))
	var byPriority []int
	for i, c := range cols {
		used := false
		natural[i] = lipgloss.Width(c.Title)
		for _, r := range rows {
			natural[i] = max(natural[i], lipgloss.Width(r.cells[i]))
			used = used || r.cells[i] != ""
		}
		if used && !hide(c) {
			byPriority = append(byPriority, i)
		}
	}
	slices.SortStableFunc(byPriority, func(a, b int) int { return cmp.Compare(cols[b].Priority, cols[a].Priority) })

	widths := map[int]int{}
	room := width
	for n, i := range byPriority {
		title := lipgloss.Width(cols[i].Title)
		w := min(natural[i], max(truncateFloor, title))
		switch avail := room - cellPadding; {
		case n == 0:
			w = max(min(w, avail), 1)
		case w <= avail:
		case avail >= max(min(w, minTruncate), title):
			w = avail
		default:
			continue
		}
		widths[i] = w
		room -= w + cellPadding
	}
	for _, i := range byPriority {
		if w, ok := widths[i]; ok {
			grow := max(min(room, natural[i]-w), 0)
			widths[i] += grow
			room -= grow
		}
	}

	var out []shownColumn
	for i, c := range cols {
		if w, ok := widths[i]; ok {
			out = append(out, shownColumn{index: i, title: c.Title, width: w})
		}
	}
	return out
}

// truncateMiddle shortens s to w cells by cutting its middle, keeping the end
// so pod suffixes stay visible.
func truncateMiddle(s string, w int) string {
	n := ansi.StringWidth(s)
	if n <= w {
		return s
	}
	if w <= 1 {
		return ansi.Truncate("…", w, "")
	}
	tail := w / 2
	head := w - 1 - tail
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, n-tail, "")
}

// tableView is everything renderTable draws: the rows of one page, which of
// them is selected, and the inner size of the box.
type tableView struct {
	cols     []shownColumn
	state    int
	rows     []tableRow
	selected int
	width    int
	height   int
}

// renderTable draws the column header and one page of rows, filling width
// and height. The last column takes the spare width so the selected row's
// highlight spans the whole box.
func renderTable(th theme, tv tableView) []string {
	headers := make([]string, len(tv.cols))
	widths := make([]int, len(tv.cols))
	used := 0
	for n, c := range tv.cols {
		headers[n] = c.title
		widths[n] = c.width + cellPadding
		used += widths[n]
	}
	if len(widths) > 0 {
		widths[len(widths)-1] += max(tv.width-used, 0)
	}

	data := make([][]string, 0, tv.height-1)
	for _, r := range tv.rows {
		cells := make([]string, len(tv.cols))
		for n, c := range tv.cols {
			cells[n] = truncateMiddle(r.cells[c.index], c.width)
		}
		data = append(data, cells)
	}
	for len(data) < tv.height-1 {
		data = append(data, make([]string, len(tv.cols)))
	}

	cell := lipgloss.NewStyle().Padding(0, 1).Foreground(th.text)
	t := table.New().
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderHeader(false).BorderColumn(false).
		Wrap(false).
		Headers(headers...).
		Rows(data...).
		StyleFunc(func(row, col int) lipgloss.Style {
			s := cell.Width(widths[col])
			if row == table.HeaderRow {
				return s.Foreground(th.muted).Bold(true)
			}
			if row == tv.selected {
				s = s.Background(th.selected)
			}
			if row < len(tv.rows) && tv.cols[col].index == tv.state {
				s = s.Foreground(th.health[tv.rows[row].health])
			}
			return s
		})
	return strings.Split(t.String(), "\n")
}

// box frames body lines in a border of the given color and outer size, with
// title set into the top edge.
func box(th theme, edge color.Color, title string, body []string, width, height int) string {
	border := th.fg(edge)
	inner := max(width-2, 0)
	title = ansi.Truncate(title, max(inner-3, 0), "…")
	fill := max(inner-3-lipgloss.Width(title), 0)
	lines := make([]string, 0, height)
	lines = append(lines, border.Render("┌─")+" "+title+" "+border.Render(strings.Repeat("─", fill)+"┐"))
	side := border.Render("│")
	for i := range max(height-2, 0) {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		if w := lipgloss.Width(line); w < inner {
			line += strings.Repeat(" ", inner-w)
		}
		lines = append(lines, side+ansi.Truncate(line, inner, "")+side)
	}
	lines = append(lines, border.Render("└"+strings.Repeat("─", inner)+"┘"))
	return strings.Join(lines, "\n")
}
