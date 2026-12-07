// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WorkerPoolKind returns a new definition of worker pools, so a caller can
// change it without affecting the built-ins.
func WorkerPoolKind() Def[*atev1.WorkerPool] {
	return Def[*atev1.WorkerPool]{
		ID:       WorkerPools,
		Singular: "workerpool",
		Title:    "WorkerPools",
		Aliases:  []string{"pools", "wp"},
		Backend:  cluster.Kube,
		Key: func(p *atev1.WorkerPool) Key {
			return Key{Scope: p.Namespace, Name: p.Name}
		},
		UID:     func(p *atev1.WorkerPool) string { return string(p.UID) },
		Version: func(p *atev1.WorkerPool) string { return p.ResourceVersion },
		Columns: []Column[*atev1.WorkerPool]{
			{ID: "name", Title: "NAME", Priority: 6, Role: RoleName, Cell: func(_ Ctx, p *atev1.WorkerPool) string { return p.Name }},
			{ID: "ready", Title: "READY", Priority: 5, Role: RoleHealth, Cell: func(_ Ctx, p *atev1.WorkerPool) string {
				return fmt.Sprintf("%d/%d", p.Status.ReadyReplicas, p.Spec.Replicas)
			}},
			{ID: "resolved", Title: "RESOLVED", Priority: 4, Cell: func(_ Ctx, p *atev1.WorkerPool) string { return string(poolResolved(p)) }},
			{ID: "classes", Title: "CLASSES", Priority: 3, Cell: func(_ Ctx, p *atev1.WorkerPool) string {
				names := make([]string, len(p.Spec.SandboxClasses))
				for i, c := range p.Spec.SandboxClasses {
					names[i] = string(c.Name)
				}
				return strings.Join(names, ",")
			}},
			{ID: "namespace", Title: "NAMESPACE", Priority: 2, Cell: func(_ Ctx, p *atev1.WorkerPool) string { return p.Namespace }},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, p *atev1.WorkerPool) string {
				return Age(c.Now, p.CreationTimestamp.Time)
			}},
		},
		Health:  poolHealth,
		Actions: workerPoolActions(),
		Drill: DrillTo(WorkersRef, "pool",
			func(p *atev1.WorkerPool) string { return "pool " + p.Name },
			func(p *atev1.WorkerPool, w *ateapi.Worker) bool {
				return w.GetWorkerPool() == p.Name && w.GetWorkerNamespace() == p.Namespace
			}),
		List: func(ctx context.Context, c *cluster.Clients) ([]*atev1.WorkerPool, error) {
			return collectPages(func(tok string) ([]*atev1.WorkerPool, string, error) {
				list, err := c.Ate.AteV1().WorkerPools(metav1.NamespaceAll).List(ctx, metav1.ListOptions{Limit: listPageSize, Continue: tok})
				if err != nil {
					return nil, "", err
				}
				out := make([]*atev1.WorkerPool, len(list.Items))
				for i := range list.Items {
					out[i] = &list.Items[i]
				}
				return out, list.Continue, nil
			})
		},
	}
}

// poolResolved folds the Resolved condition of every sandbox class into one
// status: False if any class is False, True only if every class is True.
func poolResolved(p *atev1.WorkerPool) metav1.ConditionStatus {
	if len(p.Status.SandboxClasses) == 0 {
		return metav1.ConditionUnknown
	}
	out := metav1.ConditionTrue
	for _, c := range p.Status.SandboxClasses {
		cond := meta.FindStatusCondition(c.Conditions, atev1.WorkerPoolSandboxClassConditionResolved)
		switch {
		case cond != nil && cond.Status == metav1.ConditionFalse:
			return metav1.ConditionFalse
		case cond == nil || cond.Status != metav1.ConditionTrue:
			out = metav1.ConditionUnknown
		}
	}
	return out
}

func poolHealth(_ Ctx, p *atev1.WorkerPool) Health {
	switch {
	case p.DeletionTimestamp != nil:
		return Progressing
	case poolResolved(p) == metav1.ConditionFalse:
		return Failed
	case p.Status.ReadyReplicas < p.Spec.Replicas:
		return Progressing
	case p.Spec.Replicas == 0:
		return Idle
	}
	return OK
}
