// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Target is the actor whose lines to follow. UID, when set, also rejects
// lines of an earlier actor that had the same name.
type Target struct {
	Atespace string
	Name     string
	UID      string
}

// Line is one record an actor's container wrote, or, with no Container, a
// lifecycle event Substrate wrote about the actor, such as "Actor restored".
// Its strings come from the actor and are not sanitized.
type Line struct {
	Time      time.Time
	Container string
	Level     string
	Message   string
	// Fields are the record's other keys, sorted, with values that are not
	// strings in JSON.
	Fields []Field
}

type Field struct {
	Key   string
	Value string
}

// Lifecycle reports whether the line is a lifecycle event rather than a
// container's output.
func (l Line) Lifecycle() bool { return l.Container == "" }

// hidden are keys that Line holds elsewhere or that only join a line to a
// trace, which the log view has no use for.
var hidden = []string{"time", "message", "msg", "level", labelsKeyPlain, labelsKeyGCE, "trace_id", "span_id", "trace_flags"}

// Parse reads one line of a worker pod's log and returns it when it belongs
// to t. A worker pod logs every actor it hosts and its own records, so most
// lines belong to someone else. stamp is the kubelet's time for the line,
// used when the record carries none.
func Parse(raw string, t Target, stamp time.Time) (Line, bool) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return Line{}, false
	}
	labels, _ := m[labelsKeyPlain].(map[string]any)
	if gce, ok := m[labelsKeyGCE].(map[string]any); ok {
		labels = gce
	}
	label := func(k string) string { s, _ := labels[k].(string); return s }
	if label(atespaceKey) != t.Atespace || label(actorNameKey) != t.Name || t.Name == "" {
		return Line{}, false
	}
	if uid := label(actorUIDKey); uid != "" && t.UID != "" && uid != t.UID {
		return Line{}, false
	}

	l := Line{Time: stamp, Container: label(containerNameKey)}
	if s, ok := m["time"].(string); ok {
		if at, err := time.Parse(time.RFC3339Nano, s); err == nil {
			l.Time = at
		}
	}
	l.Message = text(m["message"])
	if l.Message == "" {
		l.Message = text(m["msg"])
	} else if msg, ok := m["msg"]; ok {
		l.Fields = append(l.Fields, Field{"msg", text(msg)})
	}
	l.Level = text(m["level"])
	for k, v := range m {
		if !slices.Contains(hidden, k) {
			l.Fields = append(l.Fields, Field{k, text(v)})
		}
	}
	slices.SortFunc(l.Fields, func(a, b Field) int { return strings.Compare(a.Key, b.Key) })
	return l, true
}

// text renders a JSON value: a string as itself, anything else as JSON.
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// splitKubeletTimestamp splits the timestamp the kubelet prefixes to a log
// line when PodLogOptions.Timestamps is set from the line itself. ok is
// false for a line without one, which is returned whole.
func splitKubeletTimestamp(line string) (time.Time, string, bool) {
	stamp, rest, found := strings.Cut(line, " ")
	if !found {
		return time.Time{}, line, false
	}
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Time{}, line, false
	}
	return at, rest, true
}
