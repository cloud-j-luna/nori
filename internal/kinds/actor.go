// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"strings"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/logs"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

// ActorKind returns a new definition of actors, so a caller can change it
// without affecting the built-ins.
func ActorKind() Def[*ateapi.Actor] {
	return Def[*ateapi.Actor]{
		ID:       Actors,
		Singular: "actor",
		Title:    "Actors",
		Aliases:  []string{"ac"},
		Scoped:   true,
		Backend:  cluster.ATEAPI,
		Key:      actorKey,
		UID:      ateUID[*ateapi.Actor],
		Version:  ateVersion[*ateapi.Actor],
		Columns: []Column[*ateapi.Actor]{
			{ID: "name", Title: "NAME", Priority: 8, Role: RoleName, Cell: func(_ Ctx, a *ateapi.Actor) string { return a.GetMetadata().GetName() }},
			{ID: "state", Title: "STATE", Priority: 7, Role: RoleHealth, Cell: func(_ Ctx, a *ateapi.Actor) string { return actorState(a) }},
			{ID: "message", Title: "MESSAGE", Priority: 6, Cell: actorMessage},
			{ID: "template", Title: "TEMPLATE", Priority: 5, Cell: func(_ Ctx, a *ateapi.Actor) string { return actorTemplate(a) }},
			{ID: "worker", Title: "WORKER", Priority: 4, Cell: func(_ Ctx, a *ateapi.Actor) string {
				return a.GetStatus().GetWorkerAssignment().GetWorkerPod()
			}},
			{ID: "atespace", Title: "ATESPACE", Priority: 3, Role: RoleAtespace, Cell: func(_ Ctx, a *ateapi.Actor) string { return a.GetMetadata().GetAtespace() }},
			{ID: "snapshot", Title: "SNAPSHOT", Priority: 2, Cell: func(_ Ctx, a *ateapi.Actor) string { return actorSnapshot(a) }},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, a *ateapi.Actor) string {
				return Age(c.Now, a.GetMetadata().GetCreateTime().AsTime())
			}},
		},
		Health:  actorHealth,
		Actions: actorActions(),
		Logs: func(a *ateapi.Actor) logs.Target {
			return logs.Target{Atespace: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName(), UID: a.GetMetadata().GetUid()}
		},
		Summary: func(c Ctx, actors []*ateapi.Actor) []Segment {
			return stateSummary(c, Actors, actors, actorKey, actorState)
		},
		Nav: []Nav[*ateapi.Actor]{{
			Key:    "w",
			Title:  "worker",
			Target: Workers,
			Go: func(a *ateapi.Actor) (Key, string) {
				w := a.GetStatus().GetWorkerAssignment().GetWorker().GetName()
				if w == "" {
					return Key{}, a.GetMetadata().GetName() + " has no worker"
				}
				return Key{Name: w}, ""
			},
		}},
		List: func(ctx context.Context, c *cluster.Clients) ([]*ateapi.Actor, error) {
			return listPages(func(o *ateapi.ListOptions) ([]*ateapi.Actor, string, error) {
				r, err := c.Control.ListActors(ctx, &ateapi.ListActorsRequest{Options: o})
				return r.GetActors(), r.GetNextPageToken(), err
			})
		},
	}
}

func actorKey(a *ateapi.Actor) Key {
	return Key{Scope: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName()}
}

func actorState(a *ateapi.Actor) string {
	return enumText(a.GetStatus().GetState(), "ACTOR_STATE_", "STATE")
}

// actionState returns the state of the action on the object of kind id at k.
func actionState(c Ctx, id KindID, k Key) ActionState {
	k.Kind = id
	return c.Lookup.ActionState(k)
}

func actorMessage(c Ctx, a *ateapi.Actor) string {
	if m := a.GetStatus().GetCrash().GetMessage(); m != "" {
		return m
	}
	if f, ok := actionState(c, Actors, actorKey(a)).(ActionFailed); ok && f.Err != nil {
		return f.Err.Error()
	}
	return ""
}

func actorTemplate(a *ateapi.Actor) string {
	return refText(a.GetActorTemplate(), a.GetMetadata().GetAtespace())
}

func actorSnapshot(a *ateapi.Actor) string {
	var latest *ateapi.Snapshot
	for _, s := range a.GetStatus().GetSnapshots() {
		if latest == nil || s.GetGeneration() > latest.GetGeneration() {
			latest = s
		}
	}
	if latest == nil {
		return ""
	}
	out := strings.ToLower(enumText(latest.GetFidelity(), "SNAPSHOT_FIDELITY_", "FIDELITY"))
	if latest.GetDurableSnapshot().GetState() == ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_PENDING {
		out += " ↑"
	}
	return out
}

func actorHealth(c Ctx, a *ateapi.Actor) Health {
	if a.GetMetadata().GetDeleteTime() != nil {
		return Progressing
	}
	state := a.GetStatus().GetState()
	if state == ateapi.ActorState_ACTOR_STATE_CRASHED {
		return Failed
	}
	switch actionState(c, Actors, actorKey(a)).(type) {
	case ActionFailed:
		return Warning
	case InFlight:
		return Progressing
	}
	switch state {
	case ateapi.ActorState_ACTOR_STATE_RESUMING,
		ateapi.ActorState_ACTOR_STATE_SUSPENDING,
		ateapi.ActorState_ACTOR_STATE_REVERTING,
		ateapi.ActorState_ACTOR_STATE_DELETING:
		return Progressing
	case ateapi.ActorState_ACTOR_STATE_RUNNING:
		return OK
	case ateapi.ActorState_ACTOR_STATE_SUSPENDED:
		return Idle
	case ateapi.ActorState_ACTOR_STATE_UNSPECIFIED, ateapi.ActorState_ACTOR_STATE_CRASHED:
		return Unknown
	}
	return Unknown
}
