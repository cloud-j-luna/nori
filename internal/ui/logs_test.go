// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/logs"
)

const atlasLabels = `"ate.actor.name":"atlas","ate.actor.uid":"64fa5030-a4bb-4bf8-8e8c-ff93721c3441","ate.atespace":"opencode-agents"`

// atlasLog is the log of atlas's worker pod: atlas's lines among another
// actor's and the worker's own.
func atlasLog() string {
	line := func(at, raw string) string { return "2026-12-05T17:" + at + "Z " + raw + "\n" }
	return line("58:00", `{"message":"Actor restored","labels":{`+atlasLabels+`}}`) +
		line("58:01", `{"message":"opencode server listening on :4096","labels":{"ate.actor.container.name":"opencode",`+atlasLabels+`}}`) +
		line("58:02", `{"message":"not atlas","labels":{"ate.actor.container.name":"opencode","ate.actor.name":"luna","ate.atespace":"opencode-agents"}}`) +
		line("58:03", `{"time":"2026-12-05T17:58:03.5Z","level":"error","msg":"session failed","attempt":2,"session":"s-17","labels":{"ate.actor.container.name":"opencode",`+atlasLabels+`}}`) +
		line("58:04", `{"message":"runsc: restore done","labels":{"ate.actor.container.name":"_sandbox",`+atlasLabels+`}}`) +
		line("58:05", `{"time":"2026-12-05T17:58:05Z","level":"INFO","msg":"Handle RPC","method":"/ateworker.Worker/GetActiveWorkloadStats"}`)
}

func logFixtures(t *testing.T) fixtures {
	fx := kindFixtures(t)
	fx.podLogs = map[string]string{"opencode-agents": atlasLog()}
	return fx
}

func TestLogsView(t *testing.T) {
	for _, size := range []struct{ width, height int }{{120, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m, _ := newTestModel(t, logFixtures(t))
			tm := start(t, m, script{width: size.width, height: size.height, waitFor: "atlas"})
			tm.Type("l")
			tm.waitFor(t, "session=s-17")
			final := finish(t, tm)
			defer final.closeLogs()
			content := ansi.Strip(final.View().Content)
			for _, absent := range []string{"not atlas", "runsc", "Handle RPC"} {
				if strings.Contains(content, absent) {
					t.Errorf("logs show %q:\n%s", absent, content)
				}
			}
			requireGolden(t, final.View().Content)
		})
	}
}

// openLogsOn opens the logs view on the first actor row and returns the
// model without running its follower, so a test feeds events itself.
func openLogsOn(t *testing.T, width, height int) Model {
	t.Helper()
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: width, Height: height}))
	next, cmd := m.Update(key("l"))
	m = next.(Model)
	if !m.logs.open() || cmd == nil {
		t.Fatal("l did not open the logs view")
	}
	m.logs.follower.Stop()
	return m
}

func feed(t *testing.T, m Model, evs ...logs.Event) Model {
	t.Helper()
	for _, ev := range evs {
		m = update(t, m, logMsg{seq: m.logs.seq, ev: ev, ok: true})
	}
	return m
}

func at(sec int) time.Time { return time.Date(2026, 12, 5, 18, 0, sec, 0, time.UTC) }

func TestLogsFilters(t *testing.T) {
	m := openLogsOn(t, 120, 40)
	m = feed(t, m,
		logs.Attached{Namespace: "opencode-agents", Pod: "opencode-workers-86d57d44bf-x6cz7"},
		logs.Lines{
			{Time: at(0), Message: "Actor restored"},
			{Time: at(1), Container: "opencode", Message: "from opencode"},
			{Time: at(2), Container: "proxy", Message: "from proxy"},
			{Time: at(3), Container: logs.SandboxContainer, Message: "from the sandbox"},
		})
	check := func(when string, want, absent []string) {
		t.Helper()
		content := ansi.Strip(m.View().Content)
		for _, w := range want {
			if !strings.Contains(content, w) {
				t.Errorf("%s: lacks %q:\n%s", when, w, content)
			}
		}
		for _, a := range absent {
			if strings.Contains(content, a) {
				t.Errorf("%s: shows %q:\n%s", when, a, content)
			}
		}
	}
	check("all", []string{"lifecycle Actor restored", "opencode  from opencode", "proxy     from proxy", "running on pod opencode-agents/opencode-workers-86d57d44bf-x6cz7", "s source all", "c container all"},
		[]string{"from the sandbox"})
	m = update(t, m, key("s"))
	check("containers", []string{"from opencode", "from proxy", "[containers]"}, []string{"Actor restored", "from the sandbox"})
	m = update(t, m, key("s"))
	check("lifecycle", []string{"Actor restored", "[lifecycle]"}, []string{"from opencode", "from proxy"})
	m = update(t, m, key("s"), key("c"))
	check("_sandbox", []string{"from the sandbox", "[container _sandbox]"}, []string{"from opencode", "Actor restored"})
	m = update(t, m, key("c"))
	check("opencode", []string{"from opencode", "[container opencode]"}, []string{"from proxy", "from the sandbox"})
	m = update(t, m, key("c"), key("c"))
	check("back to all", []string{"from opencode", "from proxy", "Actor restored", "c container all"}, []string{"from the sandbox", "[container"})
	m = update(t, m, key("c"), key("s"))
	check("source resets the container", []string{"[containers]", "from opencode", "from proxy", "c container all"}, []string{"from the sandbox"})
}

func TestLogsStates(t *testing.T) {
	for _, tt := range []struct {
		name string
		evs  []logs.Event
		want []string
	}{
		{"connecting", nil, []string{"Logs actor opencode-agents/atlas connecting", "No lines from atlas yet."}},
		{"suspended", []logs.Event{logs.Waiting{State: "Suspended"}},
			[]string{"Logs actor opencode-agents/atlas is Suspended, waiting for it to run", "atlas writes no lines until it runs. They show here once it does."}},
		{"suspended after lines", []logs.Event{
			logs.Attached{Namespace: "ns", Pod: "w-1"}, logs.Lines{{Time: at(0), Container: "opencode", Message: "hi"}}, logs.Waiting{State: "Suspended"},
		}, []string{"── atlas is Suspended ──", "hi"}},
		{"retrying", []logs.Event{logs.Retrying{Err: fmt.Errorf("read the log of pod ns/w-1: forbidden")}},
			[]string{"retrying: read the log of pod ns/w-1: forbidden"}},
		{"deleted", []logs.Event{logs.Ended{Reason: "was deleted"}}, []string{"Logs actor opencode-agents/atlas was deleted", "── atlas was deleted ──", "No lines from atlas."}},
		{"filtered out", []logs.Event{logs.Lines{{Time: at(0), Container: "opencode", Message: "hi"}}}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := feed(t, openLogsOn(t, 120, 40), tt.evs...)
			if tt.name == "filtered out" {
				m = update(t, m, key("s"), key("s"))
				tt.want = []string{"No lifecycle lines from atlas yet."}
			}
			content := ansi.Strip(m.View().Content)
			for _, w := range tt.want {
				if !strings.Contains(content, w) {
					t.Errorf("lacks %q:\n%s", w, content)
				}
			}
		})
	}
}

func TestLogsFollow(t *testing.T) {
	m := openLogsOn(t, 120, 20)
	var batch logs.Lines
	for i := range 40 {
		batch = append(batch, logs.Line{Time: at(i), Container: "opencode", Message: fmt.Sprintf("line %02d", i)})
	}
	m = feed(t, m, batch)
	content := ansi.Strip(m.View().Content)
	if !strings.Contains(content, "line 39") || strings.Contains(content, "line 00") || !strings.Contains(content, "f pause") {
		t.Fatalf("following does not show the last line:\n%s", content)
	}
	m = update(t, m, key("k"))
	if m.logs.follow || !strings.Contains(ansi.Strip(m.View().Content), "f follow") {
		t.Fatal("scrolling up kept following")
	}
	y := m.logs.vp.y
	m = feed(t, m, logs.Lines{{Time: at(50), Container: "opencode", Message: "line 50"}})
	if m.logs.vp.y != y {
		t.Fatal("a new line moved the view while paused")
	}
	m = update(t, m, key("G"))
	if !m.logs.follow || !strings.Contains(ansi.Strip(m.View().Content), "line 50") {
		t.Fatal("G did not follow again")
	}
	m = update(t, m, key("g"), key("f"))
	if !m.logs.follow || !strings.Contains(ansi.Strip(m.View().Content), "line 50") {
		t.Fatal("f did not jump to the last line")
	}
}

func TestLogsWrap(t *testing.T) {
	m := openLogsOn(t, 60, 20)
	long := strings.Repeat("word ", 30) + "END"
	m = feed(t, m, logs.Lines{{Time: at(0), Container: "opencode", Message: long}})
	if !strings.Contains(ansi.Strip(m.View().Content), "END") {
		t.Fatal("a wrapped line lost its end")
	}
	m = update(t, m, key("w"))
	if strings.Contains(ansi.Strip(m.View().Content), "END") {
		t.Fatal("without wrap the end of a long line shows")
	}
	for range 30 {
		m = update(t, m, key("l"))
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "END") {
		t.Fatal("scrolling right did not reach the end")
	}
}

func TestLogsCloseIgnoresLateEvents(t *testing.T) {
	m := openLogsOn(t, 120, 40)
	seq := m.logs.seq
	m = update(t, m, esc)
	if m.logs.open() {
		t.Fatal("esc did not close the logs view")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Actors(all)[4]") {
		t.Fatal("closing the logs view did not return to the table")
	}
	m = update(t, m, logMsg{seq: seq, ev: logs.Lines{{Message: "late"}}, ok: true})
	if m.logs.open() || strings.Contains(ansi.Strip(m.View().Content), "late") {
		t.Fatal("an event of a closed view reopened it")
	}
}

func TestLogsHelp(t *testing.T) {
	m := update(t, openLogsOn(t, 120, 40), key("?"))
	content := ansi.Strip(m.View().Content)
	for _, want := range []string{"Logs", "f              pause", "s              source all", "w              no wrap", "G/end          bottom and follow"} {
		if !strings.Contains(content, want) {
			t.Errorf("help lacks %q:\n%s", want, content)
		}
	}
	if m = update(t, m, esc); !m.logs.open() || m.help {
		t.Fatal("esc in help left the logs view")
	}
}

func TestLogsKeyOnlyOnActors(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, typed(":workers")...)
	m = update(t, m, enter, key("l"))
	if m.logs.open() {
		t.Fatal("l opened logs on a worker")
	}
	if m.stack.top().Kind != kinds.Workers || strings.Contains(ansi.Strip(m.View().Content), "l logs") {
		t.Fatal("the workers footer offers logs")
	}
}

func TestLogLinesAreSanitized(t *testing.T) {
	m := openLogsOn(t, 160, 30)
	m = feed(t, m,
		logs.Attached{Namespace: "ns", Pod: "w-1" + auditPayload},
		logs.Lines{
			{Time: at(0), Container: "c" + auditPayload, Level: auditPayload, Message: auditPayload, Fields: []logs.Field{{Key: auditPayload, Value: auditPayload}}},
			{Time: at(1), Message: "lifecycle " + auditPayload},
		},
		logs.Retrying{Err: fmt.Errorf("%s", auditPayload)},
	)
	for _, wrap := range []bool{true, false} {
		requireTerminalSafe(t, fmt.Sprintf("logs, wrap %v", wrap), m.View().Content)
		m = update(t, m, key("w"))
	}
	m = update(t, m, key("c"))
	requireTerminalSafe(t, "logs with a container", m.View().Content)
}
