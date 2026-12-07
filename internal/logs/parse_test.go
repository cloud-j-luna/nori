// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var luna = Target{Atespace: "opencode-agents", Name: "luna", UID: "528471f3"}

func envelope(labels, rest string) string {
	return `{"labels":{` + labels + `}` + rest + `}`
}

const lunaLabels = `"ate.actor.container.name":"opencode","ate.actor.name":"luna","ate.actor.uid":"528471f3","ate.atespace":"opencode-agents","ate.template.atespace":"opencode-agents","ate.template.name":"opencode-agent"`

func TestParse(t *testing.T) {
	stamp := time.Date(2026, 12, 7, 18, 17, 16, 0, time.UTC)
	at := time.Date(2026, 12, 7, 18, 17, 15, 344294721, time.UTC)
	tests := []struct {
		name string
		raw  string
		want Line
		ok   bool
	}{
		{"container message", envelope(lunaLabels, `,"message":"hello","time":"2026-12-07T18:17:15.344294721Z"`),
			Line{Time: at, Container: "opencode", Message: "hello"}, true},
		{"structured record", envelope(lunaLabels, `,"time":"2026-12-07T18:17:15.344294721Z","level":"INFO","msg":"Count","count":3,"ok":true,"fshash":"mCY7"`),
			Line{Time: at, Container: "opencode", Level: "INFO", Message: "Count", Fields: []Field{{"count", "3"}, {"fshash", "mCY7"}, {"ok", "true"}}}, true},
		{"message and msg", envelope(lunaLabels, `,"message":"wrapped","msg":"inner"`),
			Line{Time: stamp, Container: "opencode", Message: "wrapped", Fields: []Field{{"msg", "inner"}}}, true},
		{"lifecycle event", `{"time":"2026-12-07T18:17:15.344294721Z","message":"Actor restored","trace_id":"e617","span_id":"c475","trace_flags":"01","labels":{"ate.actor.name":"luna","ate.actor.uid":"528471f3","ate.atespace":"opencode-agents"}}`,
			Line{Time: at, Message: "Actor restored"}, true},
		{"GCE labels", `{"message":"hi","logging.googleapis.com/labels":{"ate.actor.name":"luna","ate.atespace":"opencode-agents","ate.actor.container.name":"opencode"}}`,
			Line{Time: stamp, Container: "opencode", Message: "hi"}, true},
		{"no uid label", `{"message":"hi","labels":{"ate.actor.name":"luna","ate.atespace":"opencode-agents","ate.actor.container.name":"opencode"}}`,
			Line{Time: stamp, Container: "opencode", Message: "hi"}, true},
		{"a bad time falls back to the kubelet's", envelope(lunaLabels, `,"message":"hi","time":"yesterday"`),
			Line{Time: stamp, Container: "opencode", Message: "hi"}, true},
		{"another actor", envelope(strings.ReplaceAll(lunaLabels, `"luna"`, `"mars"`), `,"message":"hi"`), Line{}, false},
		{"another atespace", envelope(strings.ReplaceAll(lunaLabels, `"ate.atespace":"opencode-agents"`, `"ate.atespace":"other"`), `,"message":"hi"`), Line{}, false},
		{"an earlier actor of the same name", envelope(strings.ReplaceAll(lunaLabels, "528471f3", "0ld"), `,"message":"hi"`), Line{}, false},
		{"a worker record with flat keys", `{"time":"2026-12-07T18:17:20Z","level":"INFO","msg":"Actor usage sampled","ate.atespace":"opencode-agents","ate.actor.name":"luna"}`, Line{}, false},
		{"not JSON", `I1207 18:17:20 worker.go:12] started`, Line{}, false},
		{"JSON that is not an object", `["luna"]`, Line{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Parse(tt.raw, luna, stamp)
			if ok != tt.ok || (ok && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("Parse = %+v %v, want %+v %v", got, ok, tt.want, tt.ok)
			}
		})
	}
	if _, ok := Parse(envelope(lunaLabels, `,"message":"hi"`), Target{Atespace: "opencode-agents", Name: "luna"}, stamp); !ok {
		t.Fatal("a target without a UID rejects the actor's line")
	}
}

func TestSplitKubeletTimestamp(t *testing.T) {
	at, rest, ok := splitKubeletTimestamp(`2026-12-07T18:17:15.344340888Z {"message":"a b"}`)
	if !ok || rest != `{"message":"a b"}` || !at.Equal(time.Date(2026, 12, 7, 18, 17, 15, 344340888, time.UTC)) {
		t.Fatalf("got %v %q %v", at, rest, ok)
	}
	if _, rest, ok := splitKubeletTimestamp(`{"message":"a b"}`); ok || rest != `{"message":"a b"}` {
		t.Fatalf("a line without a timestamp split as %q %v", rest, ok)
	}
}

func TestReadLines(t *testing.T) {
	long := strings.Repeat("x", maxLine+10)
	var got []string
	err := readLines(strings.NewReader("one\n"+long+"\nlast"), func(s string) bool {
		got = append(got, s)
		return true
	})
	if err != nil || len(got) != 3 || got[0] != "one" || len(got[1]) != maxLine || got[2] != "last" {
		t.Fatalf("err %v, %d lines, second %d bytes", err, len(got), len(got[1]))
	}
	got = nil
	_ = readLines(strings.NewReader("a\nb\nc\n"), func(s string) bool {
		got = append(got, s)
		return len(got) < 2
	})
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("emit returning false did not stop: %v", got)
	}
}
