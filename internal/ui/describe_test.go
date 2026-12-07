// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDescribeTemplate(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	tm := start(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	tm.Type(":tpl")
	tm.Send(enter)
	tm.waitFor(t, "opencode-server")
	tm.Type("jd")
	final := finish(t, tm)
	if !final.describe.open() || final.describe.name != "template opencode-agents/opencode-server" {
		t.Fatalf("describe %+v", final.describe.name)
	}
	if !strings.Contains(final.describe.content, "[redacted]") || strings.Contains(final.describe.content, "scrubbed") {
		t.Fatal("env values are not redacted")
	}
	requireGolden(t, final.View().Content)
}

func TestEnterDescribesWithoutDrill(t *testing.T) {
	m, _ := newTestModel(t, kindFixtures(t))
	final := run(t, m, script{width: 120, height: 40, waitFor: "atlas"})
	final = update(t, final, enter)
	if final.describe.name != "actor opencode-agents/atlas" {
		t.Fatalf("enter on atlas described %q", final.describe.name)
	}
	final = update(t, final, esc)
	if final.describe.open() || len(final.stack) != 1 {
		t.Fatalf("esc left describe open %v, stack %v", final.describe.open(), kindsOnStack(final))
	}
}

func actorsWith(fx fixtures, name string, change func(*ateapi.Actor)) []*ateapi.Actor {
	out := make([]*ateapi.Actor, 0, len(fx.Actors))
	for _, a := range fx.Actors {
		if a.GetMetadata().GetName() == name {
			a = proto.CloneOf(a)
			if change == nil {
				continue
			}
			change(a)
		}
		out = append(out, a)
	}
	return out
}

// refresh runs one store tick synchronously, so a test can change the fake
// server and see the result without racing a program's renderer.
func refresh(t *testing.T, m Model) Model {
	t.Helper()
	for _, cmd := range m.store.Tick() {
		m = update(t, m, cmd())
	}
	return m
}

func TestDescribeKeepsScrollAcrossRefresh(t *testing.T) {
	fx := kindFixtures(t)
	m, env := newTestModel(t, fx)
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("d"), key("j"), key("j"), key("j"))
	env.srv.SetActors(actorsWith(fx, "atlas", func(a *ateapi.Actor) {
		a.Metadata.UpdateTime = timestamppb.New(time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC))
		a.Metadata.Version++
	}))
	m = refresh(t, m)
	if !strings.Contains(m.describe.content, "2031-01-01") || m.describe.vp.y != 3 {
		t.Fatalf("after refresh: offset %d, content %q", m.describe.vp.y, m.describe.content)
	}
}

func TestDescribeClosesWhenRowChanges(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*ateapi.Actor)
		note   string
	}{
		{"gone", nil, "actor opencode-agents/atlas is gone, describe closed"},
		{"replaced", func(a *ateapi.Actor) { a.Metadata.Uid = "another" }, "actor opencode-agents/atlas was replaced, describe closed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fx := kindFixtures(t)
			m, env := newTestModel(t, fx)
			m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
			m = update(t, m, key("d"))
			if !m.describe.open() {
				t.Fatal("describe did not open")
			}
			env.srv.SetActors(actorsWith(fx, "atlas", tt.change))
			final := refresh(t, m)
			if final.describe.open() || final.status.text != tt.note {
				t.Fatalf("describe open %v, status %q", final.describe.open(), final.status.text)
			}
			requireGolden(t, final.View().Content)
		})
	}
}

func TestDescribeRendersOnlyOnChange(t *testing.T) {
	fx := kindFixtures(t)
	m, env := newTestModel(t, fx)
	m = refresh(t, update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
	m = update(t, m, key("d"))
	before := m.describe.content
	env.srv.SetActors(actorsWith(fx, "atlas", func(a *ateapi.Actor) {
		a.Metadata.UpdateTime = timestamppb.New(time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC))
	}))
	m = refresh(t, m)
	if m.describe.content != before {
		t.Fatal("describe re-rendered a row whose version did not change")
	}
	m = update(t, m, tea.BackgroundColorMsg{Color: color.White})
	if m.describe.content == before || !strings.Contains(m.describe.content, "2031-01-01") {
		t.Fatal("describe did not re-render for a new theme")
	}
}

func TestViewportScrollsWithinContent(t *testing.T) {
	vp := viewport{width: 4, height: 3}
	vp.setContent("a\nbbbbbbbbbb\nc\nd\ne")
	for _, tt := range []struct {
		name string
		f    func(*viewport)
		y, x int
		view string
	}{
		{"start", func(*viewport) {}, 0, 0, "a   \nbbbb\nc   "},
		{"up at the top stays", func(vp *viewport) { vp.scrollY(-1) }, 0, 0, "a   \nbbbb\nc   "},
		{"page down stops at the last page", func(vp *viewport) { vp.scrollY(vp.height) }, 2, 0, "c   \nd   \ne   "},
		{"down at the bottom stays", func(vp *viewport) { vp.scrollY(1) }, 2, 0, "c   \nd   \ne   "},
		{"right stops at the widest line", func(vp *viewport) { vp.y = 0; vp.scrollX(8) }, 0, 6, "    \nbbbb\n    "},
		{"left stops at the margin", func(vp *viewport) { vp.scrollX(-8) }, 0, 0, "a   \nbbbb\nc   "},
		{"shorter content pulls y back", func(vp *viewport) { vp.y = 2; vp.setContent("a\nb\nc\nd") }, 1, 0, "b   \nc   \nd   "},
		{"empty content has no lines", func(vp *viewport) { vp.setContent("") }, 0, 0, "    \n    \n    "},
	} {
		tt.f(&vp)
		if vp.y != tt.y || vp.x != tt.x || vp.view() != tt.view {
			t.Fatalf("%s: y %d x %d view %q, want y %d x %d view %q", tt.name, vp.y, vp.x, vp.view(), tt.y, tt.x, tt.view)
		}
	}
	if len(vp.lines) != 0 {
		t.Fatalf("empty content kept %d lines", len(vp.lines))
	}
}
