// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/logs"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// maxLogEntries is how many lines and markers the logs view keeps. Older
// ones are dropped first.
const maxLogEntries = 10000

// logSource picks a class of lines, as kubectl ate logs --source does.
type logSource int

const (
	sourceAll logSource = iota
	sourceContainers
	sourceLifecycle
)

func (s logSource) String() string {
	switch s {
	case sourceContainers:
		return "containers"
	case sourceLifecycle:
		return "lifecycle"
	case sourceAll:
	}
	return "all"
}

// logEntry is a line, or a marker the view writes between lines, such as
// where the actor moved.
type logEntry struct {
	line   logs.Line
	marker string
}

// logView follows one actor's lines. Only the view holds them; the store
// never sees logs. seq tells its events from those of a view closed before.
type logView struct {
	key        kinds.Key
	name       string
	seq        int
	follower   *logs.Follower
	entries    []logEntry
	dropped    bool
	containers []string
	// where is the follower's last word on where the actor is, and tone
	// how it reads.
	where     string
	whereTone kinds.Health
	ended     bool
	source    logSource
	container string
	follow    bool
	wrap      bool
	vp        viewport
	dirty     bool
	// built are the viewport width and theme the content was built for.
	builtWidth int
	builtDark  bool
}

func (l logView) open() bool { return l.key != (kinds.Key{}) }

// logMsg carries one event of the follower of the view with seq. ok is false
// once the follower has stopped.
type logMsg struct {
	seq int
	ev  logs.Event
	ok  bool
}

func waitLog(f *logs.Follower, seq int) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-f.Events()
		return logMsg{seq: seq, ev: ev, ok: ok}
	}
}

// openLogs starts following the selected row's actor.
func (m Model) openLogs() (Model, tea.Cmd) {
	r, ok := m.selected()
	if !ok {
		return m, nil
	}
	k := m.kind()
	target, ok := k.Logs(r)
	if !ok {
		return m, nil
	}
	m.logSeq++
	f := logs.Follow(m.clients, target, m.logOptions)
	m.logs = logView{
		key:       r.Key,
		name:      k.Singular + " " + r.Key.String(),
		seq:       m.logSeq,
		follower:  f,
		where:     "connecting",
		whereTone: kinds.Progressing,
		follow:    true,
		wrap:      true,
		dirty:     true,
	}
	return m, waitLog(f, m.logSeq)
}

// closeLogs stops the follower without waiting for it. Its last event
// arrives with an old seq and is dropped.
func (m Model) closeLogs() Model {
	if f := m.logs.follower; f != nil {
		go f.Stop()
	}
	m.logs = logView{}
	return m
}

// logEvent applies an event of the open view's follower and waits for the
// next one.
func (m Model) logEvent(msg logMsg) (Model, tea.Cmd) {
	l := &m.logs
	if !l.open() || msg.seq != l.seq {
		return m, nil
	}
	if !msg.ok {
		return m, nil
	}
	switch ev := msg.ev.(type) {
	case logs.Lines:
		for _, line := range ev {
			l.add(logEntry{line: line})
			if c := line.Container; c != "" && !slices.Contains(l.containers, c) {
				l.containers = append(l.containers, c)
				slices.Sort(l.containers)
			}
		}
	case logs.Attached:
		l.where, l.whereTone = "on "+ev.Pod, kinds.OK
		l.add(logEntry{marker: "running on pod " + ev.Namespace + "/" + ev.Pod})
	case logs.Waiting:
		l.where, l.whereTone = "is "+ev.State+", waiting for it to run", kinds.Idle
		if len(l.entries) > 0 {
			l.add(logEntry{marker: l.key.Name + " is " + ev.State})
		}
	case logs.Retrying:
		l.where, l.whereTone = "retrying: "+ev.Err.Error(), kinds.Warning
	case logs.Ended:
		l.where, l.whereTone, l.ended = ev.Reason, kinds.Failed, true
		l.add(logEntry{marker: l.key.Name + " " + ev.Reason})
	}
	l.dirty = true
	return m, waitLog(l.follower, l.seq)
}

func (l *logView) add(e logEntry) {
	l.entries = append(l.entries, e)
	if over := len(l.entries) - maxLogEntries; over > 0 {
		l.entries = slices.Delete(l.entries, 0, over)
		l.dropped = true
	}
}

// shows reports whether the view's source and container let e through. A
// marker always shows. Without a container, the sandbox's own output is
// left out, as kubectl ate logs does.
func (l logView) shows(e logEntry) bool {
	if e.marker != "" {
		return true
	}
	c := e.line.Container
	switch {
	case l.container != "":
		return c == l.container
	case l.source == sourceLifecycle:
		return e.line.Lifecycle()
	case l.source == sourceContainers && e.line.Lifecycle():
		return false
	}
	return c != logs.SandboxContainer
}

// syncLogs sizes the viewport and rebuilds its content when lines, the
// filter, the width, or the theme changed. Following keeps the last line in
// view.
func (m *Model) syncLogs() {
	l := &m.logs
	l.vp.width = max(m.width-4, 0)
	l.vp.height = max(m.bodyHeight()-2, 0)
	if !l.dirty && l.builtWidth == l.vp.width && l.builtDark == m.theme.dark {
		return
	}
	l.dirty, l.builtWidth, l.builtDark = false, l.vp.width, m.theme.dark
	l.vp.setContent(strings.Join(m.logLines(), "\n"))
	if l.follow {
		l.vp.y = l.vp.maxY()
	}
}

// logLines renders the entries the filter shows, wrapped to the viewport
// when wrap is on, or a note when it shows none.
func (m Model) logLines() []string {
	th := m.theme
	l := m.logs
	width := 0
	for _, c := range l.containers {
		width = max(width, ansi.StringWidth(termtext.Sanitize(c)))
	}
	if l.source != sourceContainers && l.container == "" {
		width = max(width, len("lifecycle"))
	}
	var out []string
	for _, e := range l.entries {
		if !l.shows(e) {
			continue
		}
		var s string
		if e.marker != "" {
			s = th.fg(th.muted).Render("── " + termtext.Sanitize(e.marker) + " ──")
		} else {
			s = m.logLine(e.line, width)
		}
		if l.wrap && l.vp.width > 0 {
			out = append(out, strings.Split(ansi.Wrap(s, l.vp.width, ""), "\n")...)
		} else {
			out = append(out, s)
		}
	}
	if !slices.ContainsFunc(l.entries, func(e logEntry) bool { return e.marker == "" && l.shows(e) }) {
		out = append(out, "", th.fg(th.muted).Render(m.logsEmpty()))
	}
	return out
}

// logLine renders one line: its time in UTC, its container or "lifecycle"
// in a column width wide, its level, its message, and its other fields.
func (m Model) logLine(line logs.Line, width int) string {
	th := m.theme
	parts := []string{th.fg(th.muted).Render(line.Time.UTC().Format("15:04:05"))}
	if width > 0 {
		c, style := termtext.Sanitize(line.Container), th.fg(th.accent)
		if line.Lifecycle() {
			c, style = "lifecycle", th.fg(th.muted)
		}
		parts = append(parts, style.Render(c+strings.Repeat(" ", max(width-ansi.StringWidth(c), 0))))
	}
	if line.Level != "" {
		level := strings.ToUpper(termtext.Sanitize(line.Level))
		style := th.fg(th.muted)
		switch level {
		case "ERROR", "FATAL", "PANIC":
			style = th.fg(th.health[kinds.Failed])
		case "WARN", "WARNING":
			style = th.fg(th.health[kinds.Warning])
		}
		parts = append(parts, style.Render(level))
	}
	if line.Message != "" {
		parts = append(parts, th.fg(th.text).Render(termtext.Sanitize(line.Message)))
	}
	for _, f := range line.Fields {
		parts = append(parts, th.fg(th.muted).Render(termtext.Sanitize(f.Key)+"=")+th.fg(th.text).Render(termtext.Sanitize(f.Value)))
	}
	return strings.Join(parts, " ")
}

// logsEmpty says why the view shows no line.
func (m Model) logsEmpty() string {
	l := m.logs
	actor := l.key.Name
	switch {
	case l.ended:
		return "No lines from " + actor + "."
	case slices.ContainsFunc(l.entries, func(e logEntry) bool { return e.marker == "" }):
		return "No " + l.filterText() + " lines from " + actor + " yet."
	case l.whereTone == kinds.Idle:
		return actor + " writes no lines until it runs. They show here once it does."
	}
	return "No lines from " + actor + " yet."
}

// filterText names the filter, such as "lifecycle" or "container opencode".
func (l logView) filterText() string {
	if l.container != "" {
		return "container " + termtext.Sanitize(l.container)
	}
	return l.source.String()
}

func (m Model) logsBindings() []binding {
	l := m.logs
	scroll := func(keys []string, title string, f func(*logView)) binding {
		return binding{keys: keys, title: title, movement: true, run: func(m Model) (Model, tea.Cmd) {
			f(&m.logs)
			return m, nil
		}}
	}
	stopFollow := func(l *logView) { l.follow = false }
	followTitle := "follow"
	if l.follow {
		followTitle = "pause"
	}
	wrapTitle := "wrap"
	if l.wrap {
		wrapTitle = "no wrap"
	}
	bs := []binding{
		{keys: []string{"esc"}, title: "close", footer: true, rank: 8, run: func(m Model) (Model, tea.Cmd) {
			return m.closeLogs(), nil
		}},
		{keys: []string{"f"}, title: followTitle, footer: true, rank: 6, run: func(m Model) (Model, tea.Cmd) {
			m.logs.follow = !m.logs.follow
			if m.logs.follow {
				m.logs.vp.y = m.logs.vp.maxY()
			}
			return m, nil
		}},
		{keys: []string{"s"}, title: "source " + l.source.String(), footer: true, rank: 5, run: func(m Model) (Model, tea.Cmd) {
			m.logs.source = (m.logs.source + 1) % 3
			m.logs.container = ""
			m.logs.dirty = true
			return m, nil
		}},
	}
	if len(l.containers) > 0 {
		title := "container all"
		if l.container != "" {
			title = "container " + termtext.Sanitize(l.container)
		}
		bs = append(bs, binding{keys: []string{"c"}, title: title, footer: true, rank: 4, run: func(m Model) (Model, tea.Cmd) {
			lv := &m.logs
			i := slices.Index(lv.containers, lv.container)
			lv.container = ""
			if i+1 < len(lv.containers) {
				lv.container = lv.containers[i+1]
			}
			lv.dirty = true
			return m, nil
		}})
	}
	bs = append(bs,
		binding{keys: []string{"w"}, title: wrapTitle, footer: true, rank: 3, run: func(m Model) (Model, tea.Cmd) {
			m.logs.wrap = !m.logs.wrap
			m.logs.vp.x = 0
			m.logs.dirty = true
			return m, nil
		}},
		binding{keys: []string{"?"}, title: "help", footer: true, rank: 7, run: func(m Model) (Model, tea.Cmd) {
			m.help = true
			return m, nil
		}},
		scroll([]string{"j", "down"}, "down", func(l *logView) { l.vp.scrollY(1); l.follow = l.vp.y >= l.vp.maxY() }),
		scroll([]string{"k", "up"}, "up", func(l *logView) { l.vp.scrollY(-1); stopFollow(l) }),
		scroll([]string{"ctrl+f", "pgdown"}, "page down", func(l *logView) { l.vp.scrollY(l.vp.height); l.follow = l.vp.y >= l.vp.maxY() }),
		scroll([]string{"ctrl+b", "pgup"}, "page up", func(l *logView) { l.vp.scrollY(-l.vp.height); stopFollow(l) }),
		scroll([]string{"g", "home"}, "top", func(l *logView) { l.vp.y = 0; stopFollow(l) }),
		scroll([]string{"G", "end"}, "bottom and follow", func(l *logView) { l.vp.y = l.vp.maxY(); l.follow = true }),
	)
	if !l.wrap {
		bs = append(bs,
			scroll([]string{"l", "right"}, "scroll right", func(l *logView) { l.vp.scrollX(8) }),
			scroll([]string{"h", "left"}, "scroll left", func(l *logView) { l.vp.scrollX(-8) }),
		)
	}
	return append(bs, binding{keys: []string{"ctrl+c"}, title: "quit", run: quit})
}

// logsBody renders the box around the viewport, titled with the actor, where
// it is, and the filter when one is set.
func (m Model) logsBody(height int) string {
	th := m.theme
	l := m.logs
	title := th.fg(th.accent).Bold(true).Render("Logs") + " " + th.fg(th.text).Render(l.name) +
		" " + th.fg(th.health[l.whereTone]).Render(termtext.Sanitize(l.where))
	if l.container != "" || l.source != sourceAll {
		title += " " + th.fg(th.muted).Render("["+l.filterText()+"]")
	}
	if l.dropped {
		title += " " + th.fg(th.muted).Render(fmt.Sprintf("last %d", maxLogEntries))
	}
	lines := strings.Split(l.vp.view(), "\n")
	for i, line := range lines {
		lines[i] = " " + line
	}
	return box(th, th.border, title, lines, m.width, height)
}
