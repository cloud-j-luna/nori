// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"slices"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func workerWith(state ateapi.WorkerState, allocCPU, capCPU, allocMem, capMem int64) *ateapi.Worker {
	return &ateapi.Worker{
		Metadata: &ateapi.ResourceMetadata{Name: "w", Uid: "u"},
		Status: &ateapi.WorkerStatus{
			State:     state,
			Capacity:  &ateapi.WorkerResources{CpuMillicores: capCPU, MemoryBytes: capMem, Actors: 1000},
			Allocated: &ateapi.WorkerResources{CpuMillicores: allocCPU, MemoryBytes: allocMem},
		},
	}
}

func TestWorkerHealth(t *testing.T) {
	deleting := workerWith(ateapi.WorkerState_WORKER_STATE_ACTIVE, 0, 1000, 0, 1<<30)
	deleting.Metadata.DeleteTime = timestamppb.New(testNow)
	tests := []struct {
		name   string
		worker *ateapi.Worker
		want   Health
	}{
		{"delete_time", deleting, Progressing},
		{"unavailable", workerWith(ateapi.WorkerState_WORKER_STATE_UNAVAILABLE, 0, 0, 0, 0), Progressing},
		{"draining", workerWith(ateapi.WorkerState_WORKER_STATE_DRAINING, 0, 1000, 0, 1<<30), Idle},
		{"active", workerWith(ateapi.WorkerState_WORKER_STATE_ACTIVE, 0, 1000, 0, 1<<30), OK},
		{"active and full", workerWith(ateapi.WorkerState_WORKER_STATE_ACTIVE, 1000, 1000, 1<<30, 1<<30), OK},
		{"unspecified", workerWith(ateapi.WorkerState_WORKER_STATE_UNSPECIFIED, 0, 0, 0, 0), Unknown},
		{"out of range", workerWith(ateapi.WorkerState(9), 0, 0, 0, 0), Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := workerHealth(testCtx, tt.worker); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLargestFree(t *testing.T) {
	active := ateapi.WorkerState_WORKER_STATE_ACTIVE
	tests := []struct {
		name    string
		workers []*ateapi.Worker
		want    Free
	}{
		{"none", nil, Free{}},
		{"one full one empty", []*ateapi.Worker{
			workerWith(active, 1000, 1000, 2<<30, 2<<30),
			workerWith(active, 0, 1000, 0, 2617245696),
		}, Free{1000, 2617245696}},
		{"only full", []*ateapi.Worker{workerWith(active, 1000, 1000, 1<<30, 1<<30)}, Free{}},
		{"draining and unavailable are ignored", []*ateapi.Worker{
			workerWith(ateapi.WorkerState_WORKER_STATE_DRAINING, 0, 1000, 0, 1<<30),
			workerWith(ateapi.WorkerState_WORKER_STATE_UNAVAILABLE, 0, 1000, 0, 1<<30),
		}, Free{}},
		{"over-allocated clamps to zero", []*ateapi.Worker{workerWith(active, 1500, 1000, 3<<30, 2<<30)}, Free{}},
		{"both numbers come from the worker with most free cpu", []*ateapi.Worker{
			workerWith(active, 0, 500, 1<<30, 2<<30),
			workerWith(active, 0, 2000, 2<<30, 2<<30),
		}, Free{2000, 0}},
		{"cpu tie broken by memory", []*ateapi.Worker{
			workerWith(active, 0, 1000, 1<<30, 2<<30),
			workerWith(active, 0, 1000, 0, 2<<30),
		}, Free{1000, 2 << 30}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LargestFree(slices.Values(tt.workers)); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFits(t *testing.T) {
	active := ateapi.WorkerState_WORKER_STATE_ACTIVE
	split := []*ateapi.Worker{
		workerWith(active, 0, 2000, 2<<30, 2<<30),
		workerWith(active, 1000, 1000, 0, 4<<30),
	}
	tests := []struct {
		name    string
		workers []*ateapi.Worker
		need    Free
		want    bool
	}{
		{"fits on one worker", split, Free{1000, 0}, true},
		{"cpu and memory free only on different workers", split, Free{1000, 1 << 30}, false},
		{"draining worker does not count", []*ateapi.Worker{
			workerWith(ateapi.WorkerState_WORKER_STATE_DRAINING, 0, 1000, 0, 1<<30),
		}, Free{1, 1}, false},
		{"exact fit", []*ateapi.Worker{workerWith(active, 0, 1000, 0, 2<<30)}, Free{1000, 2 << 30}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fitsOn(activeFree(slices.Values(tt.workers)), tt.need); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLargestFreeCapture(t *testing.T) {
	workers, err := fakeate.LoadWorkers("kind/worker.json")
	if err != nil {
		t.Fatal(err)
	}
	got := LargestFree(slices.Values(workers))
	const wantMem = 2496 << 20
	if got.CPUMillicores != 1000 || got.MemoryBytes != wantMem {
		t.Fatalf("got %+v, want 1000m and %d bytes (2496Mi)", got, wantMem)
	}
}

func TestWorkerCells(t *testing.T) {
	capture, err := fakeate.LoadWorkers("kind/worker.json")
	if err != nil {
		t.Fatal(err)
	}
	states, err := fakeate.LoadWorkers("states/workers.json")
	if err != nil {
		t.Fatal(err)
	}
	byPod := map[string]*ateapi.Worker{}
	for _, w := range append(capture, states...) {
		byPod[w.GetWorkerPod()] = w
	}
	cols := []string{"POD", "STATE", "ACTORS", "CPU", "MEMORY", "POOL"}
	tests := []struct {
		pod  string
		want []string
	}{
		{"opencode-workers-86d57d44bf-7kcvq", []string{"opencode-workers-86d57d44bf-7kcvq", "Active", "0/1000", "0/1000m", "0/2.4Gi", "opencode-workers"}},
		{"opencode-workers-86d57d44bf-x6cz7", []string{"opencode-workers-86d57d44bf-x6cz7", "Active", "1/1000", "1000/1000m", "2.0/2.4Gi", "opencode-workers"}},
		{"opencode-workers-86d57d44bf-unav", []string{"opencode-workers-86d57d44bf-unav", "Unavailable", "-", "-", "-", "opencode-workers"}},
		{"opencode-workers-86d57d44bf-futr", []string{"opencode-workers-86d57d44bf-futr", "STATE(9)", "-", "-", "-", "opencode-workers"}},
	}
	k := WorkerKind().erase()
	for _, tt := range tests {
		t.Run(tt.pod, func(t *testing.T) {
			cells := k.Cells(testCtx, Row{obj: byPod[tt.pod]})
			for i, col := range cols {
				if cells[i] != tt.want[i] {
					t.Errorf("%s = %q, want %q", col, cells[i], tt.want[i])
				}
			}
		})
	}
}

func TestWorkerList(t *testing.T) {
	workers, err := fakeate.LoadWorkers("kind/worker.json")
	if err != nil {
		t.Fatal(err)
	}
	_, ctl := fakeate.Start(t, fakeate.Fixtures{Workers: workers}, fakeate.WithPageSize(1), fakeate.WithEmptyPage())
	rows, err := WorkerKind().erase().List(t.Context(), &cluster.Clients{Control: ctl})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
}
