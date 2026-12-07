// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"fmt"
	"iter"
	"slices"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

// WorkerKind returns a new definition of workers, so a caller can change it
// without affecting the built-ins.
func WorkerKind() Def[*ateapi.Worker] {
	return Def[*ateapi.Worker]{
		ID:       Workers,
		Singular: "worker",
		Title:    "Workers",
		Aliases:  []string{"wk"},
		Backend:  cluster.ATEAPI,
		Key:      workerKey,
		UID:      ateUID[*ateapi.Worker],
		Version:  ateVersion[*ateapi.Worker],
		Columns: []Column[*ateapi.Worker]{
			{ID: "pod", Title: "POD", Priority: 7, Role: RoleName, Cell: func(_ Ctx, w *ateapi.Worker) string { return workerPod(w) }},
			{ID: "state", Title: "STATE", Priority: 6, Role: RoleHealth, Cell: func(_ Ctx, w *ateapi.Worker) string { return workerState(w) }},
			{ID: "actors", Title: "ACTORS", Priority: 5, Cell: func(_ Ctx, w *ateapi.Worker) string {
				return occupancy(w, func(used, total *ateapi.WorkerResources) string {
					return fmt.Sprintf("%d/%d", used.GetActors(), total.GetActors())
				})
			}},
			{ID: "cpu", Title: "CPU", Priority: 4, Cell: func(_ Ctx, w *ateapi.Worker) string {
				return occupancy(w, func(used, total *ateapi.WorkerResources) string {
					return fmt.Sprintf("%d/%s", used.GetCpuMillicores(), cpu(total.GetCpuMillicores()))
				})
			}},
			{ID: "memory", Title: "MEMORY", Priority: 3, Cell: func(_ Ctx, w *ateapi.Worker) string {
				return occupancy(w, func(used, total *ateapi.WorkerResources) string {
					return memoryRatio(used.GetMemoryBytes(), total.GetMemoryBytes())
				})
			}},
			{ID: "pool", Title: "POOL", Priority: 2, Cell: func(_ Ctx, w *ateapi.Worker) string { return w.GetWorkerPool() }},
			{ID: "age", Title: "AGE", Priority: 1, Cell: func(c Ctx, w *ateapi.Worker) string {
				return Age(c.Now, w.GetMetadata().GetCreateTime().AsTime())
			}},
		},
		Health: workerHealth,
		Summary: func(c Ctx, workers []*ateapi.Worker) []Segment {
			free := LargestFree(slices.Values(workers))
			return append(stateSummary(c, Workers, workers, workerKey, workerState),
				Segment{Label: "largest free", Value: cpu(free.CPUMillicores) + " " + memory(free.MemoryBytes)})
		},
		Drill: DrillTo(ActorsRef, "worker",
			func(w *ateapi.Worker) string { return "worker " + workerPod(w) },
			func(w *ateapi.Worker, a *ateapi.Actor) bool {
				return a.GetStatus().GetWorkerAssignment().GetWorker().GetName() == w.GetMetadata().GetName()
			}),
		Nav: []Nav[*ateapi.Worker]{{
			Key:    "p",
			Title:  "pool",
			Target: WorkerPools,
			Go: func(w *ateapi.Worker) (Key, string) {
				if w.GetWorkerPool() == "" {
					return Key{}, workerPod(w) + " has no pool"
				}
				return Key{Scope: w.GetWorkerNamespace(), Name: w.GetWorkerPool()}, ""
			},
		}},
		List: func(ctx context.Context, c *cluster.Clients) ([]*ateapi.Worker, error) {
			return listPages(func(o *ateapi.ListOptions) ([]*ateapi.Worker, string, error) {
				r, err := c.Control.ListWorkers(ctx, &ateapi.ListWorkersRequest{Options: o})
				return r.GetWorkers(), r.GetNextPageToken(), err
			})
		},
	}
}

func workerKey(w *ateapi.Worker) Key { return Key{Name: w.GetMetadata().GetName()} }

func workerState(w *ateapi.Worker) string {
	return enumText(w.GetStatus().GetState(), "WORKER_STATE_", "STATE")
}

func workerPod(w *ateapi.Worker) string {
	if w.GetWorkerPod() != "" {
		return w.GetWorkerPod()
	}
	return w.GetMetadata().GetName()
}

// occupancy renders allocated against capacity, or "-" for a worker that has
// not reported capacity yet.
func occupancy(w *ateapi.Worker, f func(used, total *ateapi.WorkerResources) string) string {
	if w.GetStatus().GetCapacity() == nil {
		return "-"
	}
	return f(w.GetStatus().GetAllocated(), w.GetStatus().GetCapacity())
}

func workerHealth(_ Ctx, w *ateapi.Worker) Health {
	if w.GetMetadata().GetDeleteTime() != nil {
		return Progressing
	}
	switch w.GetStatus().GetState() {
	case ateapi.WorkerState_WORKER_STATE_UNAVAILABLE:
		return Progressing
	case ateapi.WorkerState_WORKER_STATE_DRAINING:
		return Idle
	case ateapi.WorkerState_WORKER_STATE_ACTIVE:
		return OK
	case ateapi.WorkerState_WORKER_STATE_UNSPECIFIED:
		return Unknown
	}
	return Unknown
}

// Free is unallocated capacity on one worker.
type Free struct {
	CPUMillicores int64
	MemoryBytes   int64
}

func (f Free) holds(need Free) bool {
	return f.CPUMillicores >= need.CPUMillicores && f.MemoryBytes >= need.MemoryBytes
}

func (f Free) minus(need Free) Free {
	return Free{CPUMillicores: f.CPUMillicores - need.CPUMillicores, MemoryBytes: f.MemoryBytes - need.MemoryBytes}
}

// roomier reports whether f has more free CPU than g, ties broken by memory.
func (f Free) roomier(g Free) bool {
	return f.CPUMillicores > g.CPUMillicores || (f.CPUMillicores == g.CPUMillicores && f.MemoryBytes > g.MemoryBytes)
}

// freeOn returns the free capacity of w, and false unless w is ACTIVE.
func freeOn(w *ateapi.Worker) (Free, bool) {
	st := w.GetStatus()
	if st.GetState() != ateapi.WorkerState_WORKER_STATE_ACTIVE {
		return Free{}, false
	}
	return Free{
		CPUMillicores: max(st.GetCapacity().GetCpuMillicores()-st.GetAllocated().GetCpuMillicores(), 0),
		MemoryBytes:   max(st.GetCapacity().GetMemoryBytes()-st.GetAllocated().GetMemoryBytes(), 0),
	}, true
}

// activeFree yields the free capacity of every ACTIVE worker.
func activeFree(workers iter.Seq[*ateapi.Worker]) iter.Seq[Free] {
	return func(yield func(Free) bool) {
		for w := range workers {
			if f, ok := freeOn(w); ok && !yield(f) {
				return
			}
		}
	}
}

// LargestFree returns the free capacity of the ACTIVE worker with the most
// free CPU, ties broken by memory. Both numbers describe the same worker,
// because a resume needs all of its request on one worker.
func LargestFree(workers iter.Seq[*ateapi.Worker]) Free { return largestOf(activeFree(workers)) }

// largestOf returns the roomiest of free, or zero when it yields nothing.
func largestOf(free iter.Seq[Free]) Free {
	var best Free
	for f := range free {
		if f.roomier(best) {
			best = f
		}
	}
	return best
}

// fitsOn reports whether some capacity in free holds need.
func fitsOn(free iter.Seq[Free], need Free) bool {
	for f := range free {
		if f.holds(need) {
			return true
		}
	}
	return false
}
