// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func workerPoolActions() []Action[*atev1.WorkerPool] {
	return []Action[*atev1.WorkerPool]{{
		Key:   "s",
		Title: "scale",
		Doing: "Scaling…",
		Done:  "scaled",
		Enabled: func(p *atev1.WorkerPool) (bool, string) {
			if p.DeletionTimestamp != nil {
				return false, "the pool is being deleted"
			}
			return true, ""
		},
		Input: &Input[*atev1.WorkerPool]{
			Label:   "scale to",
			Initial: func(p *atev1.WorkerPool) string { return strconv.Itoa(int(p.Spec.Replicas)) },
			Check: func(p *atev1.WorkerPool, text string) string {
				_, problem := parseReplicas(p, text)
				return problem
			},
		},
		Preview: scalePreview,
		Run:     scalePool,
	}}
}

// parseReplicas reads the replicas typed for p, or says why they cannot be
// set.
func parseReplicas(p *atev1.WorkerPool, text string) (int32, string) {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	switch {
	case strings.TrimSpace(text) == "":
		return 0, "type the number of workers"
	case err != nil || n < 0:
		return 0, "replicas must be a whole number from 0"
	case int32(n) == p.Spec.Replicas:
		return 0, fmt.Sprintf("the pool already has %d replicas", n)
	}
	return int32(n), ""
}

func workers(n int32) string {
	if n == 1 {
		return "1 worker"
	}
	return fmt.Sprintf("%d workers", n)
}

// scalePreview says what a scale adds or removes. Kubernetes picks the pods
// a scale down removes, with no regard for the actors on them, and Substrate
// does not suspend those actors: each has 30 minutes to be suspended or it
// crashes. So a scale down warns while any actor runs on the pool.
func scalePreview(c Ctx, p *atev1.WorkerPool, text string) Preview {
	n, problem := parseReplicas(p, text)
	if problem != "" {
		return Preview{}
	}
	pr := Preview{Rows: [][]string{{"replicas", fmt.Sprintf("%d → %d", p.Spec.Replicas, n)}}, Words: true}
	if n > p.Spec.Replicas {
		pr.Verdict, pr.Reason = VerdictProceed, "Adds "+workers(n-p.Spec.Replicas)
		return pr
	}
	removed := workers(p.Spec.Replicas - n)
	if !c.Lookup.Fresh(Workers) || !c.Lookup.Fresh(Actors) {
		pr.Verdict, pr.Reason = VerdictUnknown, "Removes "+removed+"; the actors on them are unknown"
		return pr
	}
	inPool := map[string]bool{}
	for w := range RowsOf(c.Lookup, WorkersRef) {
		if w.GetWorkerPool() == p.Name && w.GetWorkerNamespace() == p.Namespace {
			inPool[w.GetMetadata().GetName()] = true
		}
	}
	running, busy := 0, map[string]bool{}
	for a := range RowsOf(c.Lookup, ActorsRef) {
		w := a.GetStatus().GetWorkerAssignment().GetWorker().GetName()
		if inPool[w] && a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED {
			running++
			busy[w] = true
		}
	}
	if running == 0 {
		pr.Verdict, pr.Reason = VerdictProceed, "Removes "+removed+"; no actor runs on the pool"
		return pr
	}
	actors := "1 actor"
	if running > 1 {
		actors = fmt.Sprintf("%d actors", running)
	}
	pr.Rows = append(pr.Rows,
		[]string{"running", fmt.Sprintf("%s on %d of %s", actors, len(busy), workers(int32(len(inPool))))},
		[]string{"removed", removed + ", picked by Kubernetes"},
	)
	pr.Verdict, pr.Reason = VerdictWarn, "Actors on a removed worker crash unless suspended within 30 minutes"
	return pr
}

// scalePool sets the pool's replicas with a merge patch that carries the
// row's resourceVersion, so a pool changed since the row was read answers
// a conflict. It refuses a pool that a HorizontalPodAutoscaler scales,
// which would undo the change. When the autoscalers cannot be listed, it
// scales anyway and says so in its note.
func scalePool(ctx context.Context, c *cluster.Clients, p *atev1.WorkerPool, text string) (*atev1.WorkerPool, string, error) {
	n, problem := parseReplicas(p, text)
	if problem != "" {
		return nil, "", fmt.Errorf("%s", problem)
	}
	var note string
	hpas, err := c.Kube.AutoscalingV2().HorizontalPodAutoscalers(p.Namespace).List(ctx, metav1.ListOptions{})
	switch {
	case apierrors.IsForbidden(err):
		note = fmt.Sprintf("to %d; autoscalers not checked: %v", n, cluster.Translate(cluster.Kube, err))
	case err != nil:
		return nil, "", fmt.Errorf("list the autoscalers of %s: %w", p.Namespace, err)
	}
	for _, h := range hpas.Items {
		ref := h.Spec.ScaleTargetRef
		if ref.Kind == "WorkerPool" && ref.Name == p.Name && strings.HasPrefix(ref.APIVersion, atev1.GroupVersion.Group+"/") {
			return nil, "", fmt.Errorf("HorizontalPodAutoscaler %s scales this pool; change its bounds instead", h.Name)
		}
	}
	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]any{"resourceVersion": p.ResourceVersion},
		"spec":     map[string]any{"replicas": n},
	})
	if err != nil {
		return nil, "", err
	}
	scaled, err := c.Ate.AteV1().WorkerPools(p.Namespace).Patch(ctx, p.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, "", err
	}
	return scaled, note, nil
}
