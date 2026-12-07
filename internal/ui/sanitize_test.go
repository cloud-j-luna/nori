// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// auditPayload holds one of each terminal attack server text could carry: an
// OSC window title, an OSC 52 clipboard write, an OSC 8 hyperlink, a screen
// clear, APC, PM, SOS, and DCS strings, C1 CSI and OSC, bidi overrides and
// isolates, zero-width characters, BEL, and a carriage return.
const auditPayload = "\x1b]0;pwned\x07" +
	"\x1b]52;c;cm0gLXJmIH4=\x07" +
	"\x1b]8;;https://evil.example\x1b\\click\x1b]8;;\x1b\\" +
	"\x1b[2J\x1b[H" +
	"\x1b_Gf=100;AAAA\x1b\\" +
	"\x1b^pm\x1b\\" +
	"\x1bXsos\x1b\\" +
	"\x1bP+q544e\x1b\\" +
	"\u009b2J" +
	"\u009d0;c1\u009c" +
	"\u202Eexe.sh" +
	"\u2066iso\u2069" +
	"zero\u200bwidth\ufeff" +
	"bell\x07" +
	"cr\r"

var sgr = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// requireTerminalSafe fails when content, without the theme's own color
// sequences, still holds a character the sanitizer escapes, other than a
// newline.
func requireTerminalSafe(t *testing.T, where, content string) {
	t.Helper()
	for i, line := range strings.Split(sgr.ReplaceAllString(content, ""), "\n") {
		if termtext.Sanitize(line) != line {
			t.Fatalf("%s: line %d holds an unsafe character:\n%q", where, i, line)
		}
	}
}

func payloadFixtures(t *testing.T) fixtures {
	fx := kindFixtures(t)
	fx.Actors = actorsWith(fx, "atlas", func(a *ateapi.Actor) {
		a.Metadata.Name = "atlas\x1b[2J"
		a.Status.Crash = &ateapi.ActorCrash{Message: auditPayload}
	})
	pool := fx.pools[0].DeepCopy()
	pool.Annotations = map[string]string{"note": auditPayload}
	fx.pools[0] = pool
	return fx
}

func TestServerTextIsSanitized(t *testing.T) {
	m, _ := newTestModel(t, payloadFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 160, Height: 20}))
	requireTerminalSafe(t, "actors", m.View().Content)
	if !strings.Contains(ansi.Strip(m.View().Content), `atlas\x1b[2J`) {
		t.Fatalf("the sanitized atlas row is missing:\n%s", ansi.Strip(m.View().Content))
	}
	requireGolden(t, m.View().Content)

	m = update(t, m, key("d"))
	m = refresh(t, m)
	if d := ansi.Strip(m.describe.content); !strings.Contains(d, "message: ") || !strings.Contains(d, "pwned") {
		t.Fatalf("describe lost the crash message:\n%s", ansi.Strip(m.describe.content))
	}
	requireTerminalSafe(t, "describe actor", m.View().Content)

	m = update(t, m, esc)
	m = update(t, m, typed(":workerpools")...)
	m = update(t, m, enter, key("d"))
	m = refresh(t, m)
	if d := ansi.Strip(m.describe.content); !strings.Contains(d, "note: ") || !strings.Contains(d, "kind: WorkerPool") {
		t.Fatalf("describe lost the workerpool annotation:\n%s", ansi.Strip(m.describe.content))
	}
	requireTerminalSafe(t, "describe workerpool", m.View().Content)
}

func TestServerErrorsAreSanitized(t *testing.T) {
	t.Run("first load failed", func(t *testing.T) {
		m, _ := newTestModel(t, kindFixtures(t), fakeate.WithFault("ListActors", fakeate.Fault{Code: codes.Unavailable, Message: auditPayload}))
		m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 400, Height: 20}))
		if !strings.Contains(ansi.Strip(m.View().Content), "listing actors failed") {
			t.Fatalf("no failure notice:\n%s", ansi.Strip(m.View().Content))
		}
		requireTerminalSafe(t, "notice", m.View().Content)
	})
	t.Run("action failed", func(t *testing.T) {
		m, _ := newTestModel(t, kindFixtures(t), fakeate.WithFault("ResumeActor", fakeate.Fault{Code: codes.FailedPrecondition, Message: auditPayload}))
		tm := start(t, quiet(m), script{width: 400, height: 24, waitFor: "atlas"})
		tm.Type("j")
		tm.Send(ctrlR)
		tm.waitFor(t, "Resume actor opencode-agents/luna?")
		tm.Send(enter)
		tm.waitFor(t, "failed:")
		final := finish(t, tm)
		if !strings.Contains(final.status.text, "pwned") {
			t.Fatalf("status %q lacks the server's message", final.status.text)
		}
		requireTerminalSafe(t, "status and message column", final.View().Content)
	})
}

func TestNamesThatDisplayAlikeStayDistinct(t *testing.T) {
	fx := kindFixtures(t)
	luna := fx.Actors[slices.IndexFunc(fx.Actors, func(a *ateapi.Actor) bool { return a.GetMetadata().GetName() == "luna" })]
	names := []string{"luna", "luna\u200e", `luna\u200e`}
	for i, name := range names[1:] {
		a := proto.CloneOf(luna)
		a.Metadata.Name = name
		a.Metadata.Uid = fmt.Sprintf("0b7a1d1e-%d", i)
		fx.Actors = append(fx.Actors, a)
	}
	m, env := newTestModel(t, fx)
	tm := start(t, quiet(m), script{width: 120, height: 24, waitFor: "atlas"})
	tm.Type("jj")
	tm.Send(ctrlR)
	tm.waitFor(t, `Resume actor opencode-agents/luna\u200e?`)
	tm.Send(enter)
	tm.waitFor(t, "resumed")
	final := finish(t, tm)

	keys := map[kinds.Key]bool{}
	for _, r := range final.store.Rows(kinds.Actors) {
		if slices.Contains(names, r.Key.Name) {
			keys[r.Key] = true
		}
	}
	if len(keys) != len(names) {
		t.Fatalf("luna rows %v, want %d with distinct keys", keys, len(names))
	}
	selected := final.stack.top().sel.key.Name
	if selected == "luna" {
		t.Fatal("the cursor did not move past luna")
	}
	resp, err := env.srv.ListActors(t.Context(), &ateapi.ListActorsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range resp.GetActors() {
		name := a.GetMetadata().GetName()
		if !slices.Contains(names, name) {
			continue
		}
		want := ateapi.ActorState_ACTOR_STATE_SUSPENDED
		if name == selected {
			want = ateapi.ActorState_ACTOR_STATE_RUNNING
		}
		if got := a.GetStatus().GetState(); got != want {
			t.Errorf("actor %q is %v, want %v", name, got, want)
		}
	}
}

func TestScopeIsSanitized(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 160, Height: 20}))
	m.scope = "ns\x1b[2J\u202e"
	m = update(t, m, tea.WindowSizeMsg{Width: 160, Height: 20})
	requireTerminalSafe(t, "scoped view", m.View().Content)
	for _, want := range []string{`Actors(ns\x1b[2J\u202e)`, `No actors in ns\x1b[2J\u202e`, `atespace ns\x1b[2J\u202e`} {
		if !strings.Contains(ansi.Strip(m.View().Content), want) {
			t.Errorf("view lacks %q:\n%s", want, ansi.Strip(m.View().Content))
		}
	}
}

func TestLocalIdentitiesAreSanitized(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	m.clients.KubeContext = "kind\x1b]0;ctx\x07"
	m.clients.KubeUser = "user\u202e"
	m.clients.Identity = cluster.TokenFile{Path: "/tmp/tok\x1b[2J"}
	m = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 20})
	requireTerminalSafe(t, "header and loading", m.View().Content)
	for _, want := range []string{`kind\x1b]0;ctx\x07`, `as user\u202e`, `token /tmp/tok\x1b[2J`, `loading from kind\x1b]0;ctx\x07`} {
		if !strings.Contains(ansi.Strip(m.View().Content), want) {
			t.Errorf("view lacks %q:\n%s", want, ansi.Strip(m.View().Content))
		}
	}
}
