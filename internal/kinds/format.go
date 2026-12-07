// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

type protoEnum interface {
	~int32
	String() string
}

// enumText renders the enum without its type prefix, title-cased, so
// ACTOR_STATE_RUNNING reads Running. A number outside the known set renders
// as label(n), so version skew is visible.
func enumText[E protoEnum](e E, prefix, label string) string {
	name := e.String()
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return fmt.Sprintf("%s(%d)", label, int32(e))
	}
	words := strings.Split(strings.ToLower(rest), "_")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Age renders the time since t like kubectl, in whole units of the largest
// size that fits.
func Age(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := max(now.Sub(t), 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

// refText renders ref as its name when it lives in the referrer's atespace,
// and as atespace/name otherwise.
func refText(ref *ateapi.ObjectRef, atespace string) string {
	if ref.GetAtespace() != "" && ref.GetAtespace() != atespace {
		return ref.GetAtespace() + "/" + ref.GetName()
	}
	return ref.GetName()
}

// cpu renders millicores, such as 1000m.
func cpu(millicores int64) string { return strconv.FormatInt(millicores, 10) + "m" }

// memory renders bytes in Gi to one decimal, or in whole Mi below 1Gi, where
// a tenth of a Gi would lose most of the value.
func memory(bytes int64) string {
	n, unit := memoryParts(bytes)
	return n + unit
}

func memoryParts(bytes int64) (string, string) {
	if bytes >= 1<<30 {
		return fmt.Sprintf("%.1f", float64(bytes)/(1<<30)), "Gi"
	}
	return strconv.FormatInt(bytes/(1<<20), 10), "Mi"
}

// memoryRatio renders used/total, writing the unit once when both sides
// share it, such as 2.0/2.4Gi or 448Mi/2.4Gi.
func memoryRatio(used, total int64) string {
	un, uu := memoryParts(used)
	tn, tu := memoryParts(total)
	if uu == tu || used == 0 {
		uu = ""
	}
	return un + uu + "/" + tn + tu
}

type ateObject interface {
	GetMetadata() *ateapi.ResourceMetadata
}

func ateUID[T ateObject](o T) string { return o.GetMetadata().GetUid() }

func ateVersion[T ateObject](o T) string {
	return strconv.FormatInt(o.GetMetadata().GetVersion(), 10)
}

// stateSummary is the kind's ID followed by a count of objs per lowercased
// state, sorted by state, with objects an action is running on counted as
// "in flight".
func stateSummary[T any](c Ctx, id KindID, objs []T, key func(T) Key, state func(T) string) []Segment {
	counts := map[string]int{}
	for _, o := range objs {
		s := strings.ToLower(state(o))
		if _, busy := actionState(c, id, key(o)).(InFlight); busy {
			s = "in flight"
		}
		counts[s]++
	}
	segs := []Segment{{Label: string(id)}}
	if len(counts) == 0 {
		return append(segs, Segment{Value: "0"})
	}
	for _, s := range slices.Sorted(maps.Keys(counts)) {
		segs = append(segs, Segment{Value: fmt.Sprintf("%d %s", counts[s], s)})
	}
	return segs
}
