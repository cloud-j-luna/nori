// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"fmt"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

// AtespaceKind returns a new definition of atespaces, so a caller can change
// it without affecting the built-ins.
func AtespaceKind() Def[*ateapi.Atespace] {
	return Def[*ateapi.Atespace]{
		ID:       Atespaces,
		Singular: "atespace",
		Title:    "Atespaces",
		Aliases:  []string{"as"},
		Backend:  cluster.ATEAPI,
		Key: func(a *ateapi.Atespace) Key {
			return Key{Name: a.GetMetadata().GetName()}
		},
		UID:     ateUID[*ateapi.Atespace],
		Version: ateVersion[*ateapi.Atespace],
		Columns: []Column[*ateapi.Atespace]{
			{ID: "name", Title: "NAME", Priority: 3, Role: RoleName, Cell: func(_ Ctx, a *ateapi.Atespace) string { return a.GetMetadata().GetName() }},
			{ID: "actors", Title: "ACTORS", Priority: 2, Cell: atespaceActors},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, a *ateapi.Atespace) string {
				return Age(c.Now, a.GetMetadata().GetCreateTime().AsTime())
			}},
		},
		Health: func(_ Ctx, a *ateapi.Atespace) Health {
			if a.GetMetadata().GetDeleteTime() != nil {
				return Progressing
			}
			return OK
		},
		Drill: ScopeDrill[*ateapi.Atespace](ActorsRef),
		List: func(ctx context.Context, c *cluster.Clients) ([]*ateapi.Atespace, error) {
			return listPages(func(o *ateapi.ListOptions) ([]*ateapi.Atespace, string, error) {
				r, err := c.Control.ListAtespaces(ctx, &ateapi.ListAtespacesRequest{Options: o})
				return r.GetAtespaces(), r.GetNextPageToken(), err
			})
		},
	}
}

func atespaceActors(c Ctx, a *ateapi.Atespace) string {
	var running, total int
	for actor := range RowsOf(c.Lookup, ActorsRef) {
		if actor.GetMetadata().GetAtespace() != a.GetMetadata().GetName() {
			continue
		}
		total++
		if actor.GetStatus().GetState() == ateapi.ActorState_ACTOR_STATE_RUNNING {
			running++
		}
	}
	return fmt.Sprintf("%d running / %d", running, total)
}
