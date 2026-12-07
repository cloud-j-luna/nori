// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/store"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

const segmentGap = "  "

// attention lists the healths the header counts, most severe first, with the
// word it shows for each.
var attention = []struct {
	health kinds.Health
	word   string
}{
	{kinds.Failed, "failed"},
	{kinds.Warning, "warning"},
}

// header renders the two header lines. When the kinds' summaries do not fit
// on the second line, it drops whole summary groups from the end. When the
// first line does not fit, or no group does, it collapses to one line of the
// backends, their identities, and the scope, dropping the scope, then the
// identities, then the post-quantum markers until the attention summary fits
// beside them. A classical key exchange stays marked.
func (m Model) header() []string {
	th := m.theme
	ctx := th.fg(th.text).Bold(true).Render(termtext.Sanitize(m.clients.KubeContext))
	var withIdentity, short, bare []string
	for _, b := range cluster.Backends() {
		s := m.backend(b)
		withIdentity, short, bare = append(withIdentity, s.withIdentity), append(short, s.short), append(bare, s.bare)
	}
	left := func(backends []string, more ...string) string {
		return join(slices.Concat([]string{ctx}, backends, more)...)
	}
	attention := m.attention()
	scope := m.scopeSegment()

	if first, ok := spread(left(withIdentity), attention, m.width); ok {
		settings := join(scope, th.fg(th.muted).Render("refresh "+m.refresh.String()))
		sums := m.summaries()
		total := 0
		for _, s := range sums {
			total += len(s.groups)
		}
		for n := total; n >= min(total, 1); n-- {
			if second, ok := spread(settings, m.counts(sums, n), m.width); ok {
				return []string{first, second}
			}
		}
	}
	for _, l := range []string{left(withIdentity, scope), left(withIdentity), left(short, scope), left(short)} {
		if line, ok := spread(l, attention, m.width); ok {
			return []string{line}
		}
	}
	line, _ := spread(left(bare), attention, m.width)
	return []string{line}
}

func join(segments ...string) string {
	var out []string
	for _, s := range segments {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, segmentGap)
}

// spread places left and right on one line of width with a one cell margin,
// and reports whether they fit apart. When they do not, left is truncated.
func spread(left, right string, width int) (string, bool) {
	inner := width - 2
	gap := inner - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 0 || (right != "" && gap < len(segmentGap)) {
		return " " + ansi.Truncate(left, max(inner, 0), "…"), false
	}
	return " " + left + strings.Repeat(" ", gap) + right, true
}

// backendSegment is one backend's part of the header: bare drops a
// post-quantum marker, short keeps it, and withIdentity adds the identity.
// Only a live backend carries a key exchange marker.
type backendSegment struct{ bare, short, withIdentity string }

func (m Model) backend(b cluster.Backend) backendSegment {
	th := m.theme
	var glyph, state string
	color := th.muted
	live := false
	switch st := m.clients.Monitor.State(b).(type) {
	case cluster.Live:
		glyph, state, color, live = "●", "live", th.health[kinds.OK], true
	case cluster.Degraded:
		glyph, state = "●", st.Cause.String()+" "+kinds.Age(m.store.Ctx().Now, st.Since)
		color = th.health[kinds.Failed]
		if st.Cause == cluster.Unreachable {
			color = th.health[kinds.Warning]
		}
	default:
		glyph, state = "◌", "connecting"
	}
	status := th.fg(th.muted).Render(b.String()+" ") + th.fg(color).Render(glyph+" "+state)
	short, bare := status, status
	switch id := m.clients.Monitor.KeyExchange(b); {
	case id == 0, !live:
	case cluster.PostQuantum(id):
		short += th.fg(th.muted).Render(" pq")
	default:
		short += th.fg(th.health[kinds.Warning]).Render(" classical kx")
		bare = short
	}
	return backendSegment{bare: bare, short: short, withIdentity: short + th.fg(th.muted).Render(" as "+m.identity(b))}
}

func (m Model) identity(b cluster.Backend) string {
	if b == cluster.Kube || m.clients.Identity == nil {
		return termtext.Sanitize(m.clients.KubeUser)
	}
	return termtext.Sanitize(m.clients.Identity.String())
}

func (m Model) scopeSegment() string {
	if s := m.scope; s != "" {
		return m.theme.fg(m.theme.muted).Render("atespace ") + m.theme.fg(m.theme.text).Render(termtext.Sanitize(s))
	}
	return m.theme.fg(m.theme.muted).Render("all atespaces")
}

// stale renders s dimmed with the entry's age when its last fetch failed.
func (m Model) stale(s string, e *store.Entry) string {
	if e.Err == nil {
		return s
	}
	th := m.theme
	return th.fg(th.muted).Faint(true).Render(ansi.Strip(s)) + " " +
		th.fg(th.health[kinds.Warning]).Render("stale "+kinds.Age(m.store.Ctx().Now, e.FetchedAt))
}

// attention counts Failed and Warning rows in every kind the store holds. It
// claims "all healthy" only once every kind has loaded.
func (m Model) attention() string {
	th := m.theme
	ctx := m.store.Ctx()
	var parts []string
	worst := kinds.OK
	complete := true
	var stalest *store.Entry
	for _, k := range m.registry.Kinds() {
		e := m.store.Entry(k.ID)
		if !e.Loaded() {
			complete = false
			continue
		}
		if e.Err != nil && (stalest == nil || e.FetchedAt.Before(stalest.FetchedAt)) {
			stalest = e
		}
		counts := map[kinds.Health]int{}
		for _, r := range e.Rows {
			counts[k.Health(ctx, r)]++
		}
		for _, a := range attention {
			if n := counts[a.health]; n > 0 {
				parts = append(parts, th.fg(th.health[a.health]).Render(fmt.Sprintf("%d %s %s", n, m.noun(k.ID, n), a.word)))
				worst = max(worst, a.health)
			}
		}
	}
	var out string
	switch {
	case len(parts) > 0:
		out = th.fg(th.health[worst]).Render("⚠ ") + strings.Join(parts, segmentGap)
	case complete:
		out = th.fg(th.health[kinds.OK]).Render("✓ all healthy")
	default:
		return ""
	}
	if stalest != nil {
		return m.stale(out, stalest)
	}
	return out
}

// noun names n objects of a kind: "1 actor", "2 actors".
func (m Model) noun(id kinds.KindID, n int) string {
	if n == 1 {
		return m.registry.Kind(id).Singular
	}
	return string(id)
}

// summary is one kind's header summary split into groups, each a labeled
// segment and the unlabeled ones that continue it, with the kind's entry.
type summary struct {
	groups [][]kinds.Segment
	entry  *store.Entry
}

// summaries returns the summary of every loaded kind that has one, in
// registry order.
func (m Model) summaries() []summary {
	ctx := m.store.Ctx()
	var out []summary
	for _, k := range m.registry.Kinds() {
		e := m.store.Entry(k.ID)
		if !e.Loaded() {
			continue
		}
		var groups [][]kinds.Segment
		for i, s := range k.Summary(ctx, e.Rows) {
			if i == 0 || s.Label != "" {
				groups = append(groups, nil)
			}
			groups[len(groups)-1] = append(groups[len(groups)-1], s)
		}
		if len(groups) > 0 {
			out = append(out, summary{groups: groups, entry: e})
		}
	}
	return out
}

// counts renders the first n groups of sums, each kind's dimmed with its age
// when its last fetch failed.
func (m Model) counts(sums []summary, n int) string {
	var out []string
	for _, s := range sums {
		if n <= 0 {
			break
		}
		kept := s.groups[:min(n, len(s.groups))]
		n -= len(kept)
		out = append(out, m.stale(m.segments(slices.Concat(kept...)), s.entry))
	}
	return join(out...)
}

// segments renders one kind's summary: each labeled segment starts a group
// set apart by segmentGap, and an unlabeled one continues it after a space.
func (m Model) segments(segs []kinds.Segment) string {
	th := m.theme
	var out string
	for i, s := range segs {
		value := th.fg(th.tone(s.Tone))
		switch {
		case s.Label == "":
			out += value.Render(" " + s.Value)
			continue
		case i > 0:
			out += segmentGap
		}
		if s.Value == "" {
			out += th.fg(th.muted).Render(s.Label)
			continue
		}
		out += th.fg(th.muted).Render(s.Label+" ") + value.Render(s.Value)
	}
	return out
}
