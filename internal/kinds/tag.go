// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"strings"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

// TagKind returns a new definition of tags, so a caller can change it
// without affecting the built-ins.
func TagKind() Def[*ateapi.Tag] {
	return Def[*ateapi.Tag]{
		ID:       Tags,
		Singular: "tag",
		Title:    "Tags",
		Scoped:   true,
		Backend:  cluster.ATEAPI,
		Key: func(t *ateapi.Tag) Key {
			return Key{Scope: t.GetMetadata().GetAtespace(), Name: t.GetMetadata().GetName()}
		},
		UID:     ateUID[*ateapi.Tag],
		Version: ateVersion[*ateapi.Tag],
		Columns: []Column[*ateapi.Tag]{
			{ID: "name", Title: "NAME", Priority: 7, Role: RoleName, Cell: func(_ Ctx, t *ateapi.Tag) string { return t.GetMetadata().GetName() }},
			{ID: "state", Title: "STATE", Priority: 6, Role: RoleHealth, Cell: func(_ Ctx, t *ateapi.Tag) string {
				if tagReady(t) {
					return "Ready"
				}
				return "Pending"
			}},
			{ID: "scope", Title: "SCOPE", Priority: 5, Cell: func(_ Ctx, t *ateapi.Tag) string {
				return enumText(t.GetScope(), "TAG_SCOPE_", "SCOPE")
			}},
			{ID: "fidelity", Title: "FIDELITY", Priority: 4, Cell: func(_ Ctx, t *ateapi.Tag) string {
				if !tagReady(t) {
					return ""
				}
				return strings.ToLower(enumText(t.GetStatus().GetSnapshot().GetFidelity(), "SNAPSHOT_FIDELITY_", "FIDELITY"))
			}},
			{ID: "source-actor", Title: "SOURCE ACTOR", Priority: 3, Cell: func(_ Ctx, t *ateapi.Tag) string {
				return refText(t.GetSourceActor(), t.GetMetadata().GetAtespace())
			}},
			{ID: "atespace", Title: "ATESPACE", Priority: 2, Role: RoleAtespace, Cell: func(_ Ctx, t *ateapi.Tag) string { return t.GetMetadata().GetAtespace() }},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, t *ateapi.Tag) string {
				return Age(c.Now, t.GetMetadata().GetCreateTime().AsTime())
			}},
		},
		Health: tagHealth,
		List: func(ctx context.Context, c *cluster.Clients) ([]*ateapi.Tag, error) {
			return listPages(func(o *ateapi.ListOptions) ([]*ateapi.Tag, string, error) {
				r, err := c.Control.ListTags(ctx, &ateapi.ListTagsRequest{Options: o})
				return r.GetTags(), r.GetNextPageToken(), err
			})
		},
	}
}

// tagReady is the kubectl ate printer's rule: a tag names nothing an actor
// can be created from until the copy of its snapshot has landed.
func tagReady(t *ateapi.Tag) bool {
	st := t.GetStatus().GetSnapshot().GetDurableSnapshot()
	return st.GetState() == ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_COMPLETED &&
		st.GetObject().GetSnapshotUri() != ""
}

func tagHealth(_ Ctx, t *ateapi.Tag) Health {
	if t.GetMetadata().GetDeleteTime() != nil {
		return Progressing
	}
	if tagReady(t) {
		return OK
	}
	return Progressing
}
