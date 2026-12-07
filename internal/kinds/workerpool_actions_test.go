// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	atev1 "go.ate.dev/substrate/api/infra/k8s/ate/v1"
	"go.ate.dev/substrate/pkg/client/clientset/versioned/fake"
	"google.golang.org/protobuf/proto"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func pool(t *testing.T) *atev1.WorkerPool {
	t.Helper()
	pools, err := fakeate.LoadWorkerPools("kind/workerpool.json")
	if err != nil {
		t.Fatal(err)
	}
	return pools[0]
}

func TestScaleInput(t *testing.T) {
	k := WorkerPoolKind().erase()
	r := WorkerPoolKind().Row(pool(t))
	if got := k.InputInitial("s", r); got != "2" {
		t.Fatalf("initial %q, want the current replicas", got)
	}
	for _, tt := range []struct{ text, want string }{
		{"", "type the number of workers"},
		{"  ", "type the number of workers"},
		{"two", "replicas must be a whole number from 0"},
		{"-1", "replicas must be a whole number from 0"},
		{"1.5", "replicas must be a whole number from 0"},
		{"2147483648", "replicas must be a whole number from 0"},
		{"2", "the pool already has 2 replicas"},
		{"0", ""},
		{" 3 ", ""},
	} {
		if got := k.CheckInput("s", r, tt.text); got != tt.want {
			t.Errorf("CheckInput(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
	deleting := pool(t)
	deleting.DeletionTimestamp = &metav1.Time{Time: testNow}
	if ok, reason := k.ActionEnabled("s", WorkerPoolKind().Row(deleting)); ok || reason != "the pool is being deleted" {
		t.Fatalf("scale of a deleting pool: %v %q", ok, reason)
	}
}

func TestScalePreview(t *testing.T) {
	actors, err := fakeate.LoadActors("kind/actor.json")
	if err != nil {
		t.Fatal(err)
	}
	var actorRows []Row
	for _, a := range actors {
		actorRows = append(actorRows, ActorKind().Row(a))
	}
	idle := make([]Row, 0, len(actorRows))
	for _, r := range actorRows {
		a := proto.CloneOf(object[*ateapi.Actor](r))
		a.Status.State, a.Status.WorkerAssignment = ateapi.ActorState_ACTOR_STATE_SUSPENDED, nil
		idle = append(idle, ActorKind().Row(a))
	}
	workers := workerRows(t, "kind/worker.json")
	tests := []struct {
		name   string
		text   string
		actors []Row
		stale  bool
		want   Preview
	}{
		{"invalid", "x", actorRows, false, Preview{}},
		{"unchanged", "2", actorRows, false, Preview{}},
		{"up", "5", actorRows, false, Preview{Words: true, Rows: [][]string{{"replicas", "2 → 5"}}, Verdict: VerdictProceed, Reason: "Adds 3 workers"}},
		{"down with a running actor", "1", actorRows, false, Preview{Words: true, Rows: [][]string{
			{"replicas", "2 → 1"}, {"running", "1 actor on 1 of 2 workers"}, {"removed", "1 worker, picked by Kubernetes"},
		}, Verdict: VerdictWarn, Reason: "Actors on a removed worker crash unless suspended within 30 minutes"}},
		{"down with every actor suspended", "0", idle, false, Preview{Words: true, Rows: [][]string{{"replicas", "2 → 0"}},
			Verdict: VerdictProceed, Reason: "Removes 2 workers; no actor runs on the pool"}},
		{"down while workers are stale", "1", actorRows, true, Preview{Words: true, Rows: [][]string{{"replicas", "2 → 1"}},
			Verdict: VerdictUnknown, Reason: "Removes 1 worker; the actors on them are unknown"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lk := fakeLookup{rows: map[KindID][]Row{Workers: workers, Actors: tt.actors}, stale: map[KindID]bool{Workers: tt.stale}}
			got, ok := WorkerPoolKind().erase().Preview(Ctx{Now: testNow, Lookup: lk}, "s", WorkerPoolKind().Row(pool(t)), tt.text)
			if empty := tt.want.Reason == ""; ok == empty || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("preview = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func hpa(name, apiVersion, kind, target string) *autoscalingv2.HorizontalPodAutoscaler {
	return &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "opencode-agents"},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{APIVersion: apiVersion, Kind: kind, Name: target},
		},
	}
}

func TestScaleRun(t *testing.T) {
	forbidden := func(kube *kubefake.Clientset) {
		kube.PrependReactor("list", "horizontalpodautoscalers", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "autoscaling", Resource: "horizontalpodautoscalers"}, "", errors.New("no grant"))
		})
	}
	conflict := func(ate *fake.Clientset) {
		ate.PrependReactor("patch", "workerpools", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Group: "ate.dev", Resource: "workerpools"}, "opencode-workers", errors.New("modified"))
		})
	}
	tests := []struct {
		name     string
		hpas     []runtime.Object
		kube     func(*kubefake.Clientset)
		ate      func(*fake.Clientset)
		wantErr  string
		wantNote string
		want     int32
	}{
		{"scaled", []runtime.Object{hpa("other", "apps/v1", "Deployment", "opencode-workers"), hpa("elsewhere", "ate.dev/v1", "WorkerPool", "another-pool")}, nil, nil, "", "", 3},
		{"an autoscaler owns the pool", []runtime.Object{hpa("workers-hpa", "ate.dev/v1", "WorkerPool", "opencode-workers")}, nil, nil,
			"HorizontalPodAutoscaler workers-hpa scales this pool; change its bounds instead", "", 2},
		{"autoscalers forbidden", nil, forbidden, nil, "", "to 3; autoscalers not checked: ", 3},
		{"conflict", nil, nil, conflict, "conflict", "", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := pool(t)
			ate := fake.NewSimpleClientset(p.DeepCopy())
			if tt.ate != nil {
				tt.ate(ate)
			}
			kube := kubefake.NewClientset(tt.hpas...)
			if tt.kube != nil {
				tt.kube(kube)
			}
			c := &cluster.Clients{Ate: ate, Kube: kube}
			row, note, err := WorkerPoolKind().erase().RunAction(context.Background(), c, "s", WorkerPoolKind().Row(p), "3")
			switch {
			case tt.wantErr == "conflict":
				if !errors.Is(err, cluster.ErrConflict) {
					t.Fatalf("err = %v, want ErrConflict", err)
				}
			case tt.wantErr != "":
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
			case err != nil:
				t.Fatal(err)
			default:
				if got := object[*atev1.WorkerPool](row).Spec.Replicas; got != 3 {
					t.Fatalf("row replicas %d", got)
				}
			}
			if !strings.HasPrefix(note, tt.wantNote) || (tt.wantNote == "") != (note == "") {
				t.Fatalf("note %q, want prefix %q", note, tt.wantNote)
			}
			got, err := ate.AteV1().WorkerPools(p.Namespace).Get(context.Background(), p.Name, metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got.Spec.Replicas != tt.want {
				t.Fatalf("server replicas %d, want %d", got.Spec.Replicas, tt.want)
			}
		})
	}
}

func TestScalePatchCarriesTheResourceVersion(t *testing.T) {
	p := pool(t)
	ate := fake.NewSimpleClientset(p.DeepCopy())
	var patch string
	ate.PrependReactor("patch", "workerpools", func(a k8stesting.Action) (bool, runtime.Object, error) {
		patch = string(a.(k8stesting.PatchAction).GetPatch())
		return false, nil, nil
	})
	c := &cluster.Clients{Ate: ate, Kube: kubefake.NewClientset()}
	if _, _, err := WorkerPoolKind().erase().RunAction(context.Background(), c, "s", WorkerPoolKind().Row(p), "0"); err != nil {
		t.Fatal(err)
	}
	if want := `{"metadata":{"resourceVersion":"2019"},"spec":{"replicas":0}}`; patch != want {
		t.Fatalf("patch %s, want %s", patch, want)
	}
}
