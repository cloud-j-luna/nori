// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"cmp"
	"context"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

// TemplateKind returns a new definition of actor templates, so a caller can
// change it without affecting the built-ins.
func TemplateKind() Def[*ateapi.ActorTemplate] {
	return Def[*ateapi.ActorTemplate]{
		ID:       Templates,
		Singular: "template",
		Title:    "ActorTemplates",
		Aliases:  []string{"tpl"},
		Scoped:   true,
		Backend:  cluster.ATEAPI,
		Key: func(t *ateapi.ActorTemplate) Key {
			return Key{Scope: t.GetMetadata().GetAtespace(), Name: t.GetMetadata().GetName()}
		},
		UID:     ateUID[*ateapi.ActorTemplate],
		Version: ateVersion[*ateapi.ActorTemplate],
		Columns: []Column[*ateapi.ActorTemplate]{
			{ID: "name", Title: "NAME", Priority: 7, Role: RoleName, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string { return t.GetMetadata().GetName() }},
			{ID: "golden", Title: "GOLDEN", Priority: 6, Role: RoleHealth, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string { return templateGolden(t).text(t) }},
			{ID: "error", Title: "ERROR", Priority: 5, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string {
				return t.GetStatus().GetGoldenSnapshotStatus().GetErrorMessage()
			}},
			{ID: "cpu", Title: "CPU", Priority: 4, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string {
				if t.GetResources().GetLimits() == nil {
					return ""
				}
				return cpu(t.GetResources().GetLimits().GetCpuMillicores())
			}},
			{ID: "memory", Title: "MEMORY", Priority: 3, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string {
				if t.GetResources().GetLimits() == nil {
					return ""
				}
				return memory(t.GetResources().GetLimits().GetMemoryBytes())
			}},
			{ID: "atespace", Title: "ATESPACE", Priority: 2, Role: RoleAtespace, Cell: func(_ Ctx, t *ateapi.ActorTemplate) string { return t.GetMetadata().GetAtespace() }},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, t *ateapi.ActorTemplate) string {
				return Age(c.Now, t.GetMetadata().GetCreateTime().AsTime())
			}},
		},
		Health: templateHealth,
		Drill: DrillTo(ActorsRef, "template",
			func(t *ateapi.ActorTemplate) string {
				return "template " + Key{Scope: t.GetMetadata().GetAtespace(), Name: t.GetMetadata().GetName()}.String()
			},
			func(t *ateapi.ActorTemplate, a *ateapi.Actor) bool {
				ref := a.GetActorTemplate()
				return ref.GetName() == t.GetMetadata().GetName() &&
					cmp.Or(ref.GetAtespace(), a.GetMetadata().GetAtespace()) == t.GetMetadata().GetAtespace()
			}),
		List: func(ctx context.Context, c *cluster.Clients) ([]*ateapi.ActorTemplate, error) {
			return listPages(func(o *ateapi.ListOptions) ([]*ateapi.ActorTemplate, string, error) {
				r, err := c.Control.ListActorTemplates(ctx, &ateapi.ListActorTemplatesRequest{Options: o})
				return r.GetActorTemplates(), r.GetNextPageToken(), err
			})
		},
	}
}

// golden is the state of a template's golden snapshot build. The GOLDEN cell
// and the health rules both read it, so they cannot disagree.
type golden int

const (
	goldenUnknown golden = iota
	goldenBuilding
	goldenReady
	goldenDisabled
	goldenFailed
)

func templateGolden(t *ateapi.ActorTemplate) golden {
	st := t.GetStatus().GetGoldenSnapshotStatus()
	if st.GetErrorMessage() != "" {
		return goldenFailed
	}
	switch t.GetSnapshotConfig().GetGoldenSnapshotConfig().GetMode() {
	case ateapi.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_DISABLED:
		return goldenDisabled
	case ateapi.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_UNSPECIFIED, ateapi.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_ENABLED:
		if st.GetGoldenTag().GetName() != "" {
			return goldenReady
		}
		return goldenBuilding
	}
	return goldenUnknown
}

func (g golden) text(t *ateapi.ActorTemplate) string {
	switch g {
	case goldenBuilding:
		return "Building"
	case goldenReady:
		return "Ready"
	case goldenDisabled:
		return "Disabled"
	case goldenFailed:
		return "Failed"
	case goldenUnknown:
	}
	return enumText(t.GetSnapshotConfig().GetGoldenSnapshotConfig().GetMode(), "GOLDEN_SNAPSHOT_MODE_", "MODE")
}

var goldenHealth = map[golden]Health{
	goldenUnknown:  Unknown,
	goldenBuilding: Progressing,
	goldenReady:    OK,
	goldenDisabled: Idle,
	goldenFailed:   Failed,
}

func templateHealth(_ Ctx, t *ateapi.ActorTemplate) Health {
	if t.GetMetadata().GetDeleteTime() != nil {
		return Progressing
	}
	return goldenHealth[templateGolden(t)]
}
