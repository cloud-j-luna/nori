// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package logs

import (
	"context"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/fakeate"
)

var fast = Options{Poll: 20 * time.Millisecond, Reconnect: 10 * time.Millisecond, Batch: 5 * time.Millisecond}

func lunaOn(state ateapi.ActorState, ns, pod string) *ateapi.Actor {
	a := &ateapi.Actor{
		Metadata: &ateapi.ResourceMetadata{Atespace: "opencode-agents", Name: "luna", Uid: "528471f3"},
		Status:   &ateapi.ActorStatus{State: state},
	}
	if pod != "" {
		a.Status.WorkerAssignment = &ateapi.WorkerAssignment{WorkerNamespace: ns, WorkerPod: pod}
	}
	return a
}

// podLogs serves a fixed log per namespace and records every request. The
// fake clientset does not pass the pod name to reactors, so each test pod
// lives in its own namespace.
type podLogs struct {
	mu    sync.Mutex
	logs  map[string]string
	fail  map[string]error
	calls []*corev1.PodLogOptions
}

func (p *podLogs) react(a k8stesting.Action) (bool, runtime.Object, error) {
	ga, ok := a.(k8stesting.GenericAction)
	if !ok || ga.GetSubresource() != "log" {
		return false, nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, ga.GetValue().(*corev1.PodLogOptions))
	if err := p.fail[a.GetNamespace()]; err != nil {
		return true, nil, err
	}
	return true, &runtime.Unknown{Raw: []byte(p.logs[a.GetNamespace()])}, nil
}

func (p *podLogs) requests() []*corev1.PodLogOptions {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*corev1.PodLogOptions(nil), p.calls...)
}

func follow(t *testing.T, a *ateapi.Actor, p *podLogs) (*Follower, *fakeate.Server) {
	t.Helper()
	srv, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: []*ateapi.Actor{a}})
	kube := fake.NewClientset()
	kube.PrependReactor("get", "pods", p.react)
	f := Follow(&cluster.Clients{Control: ctl, Kube: kube}, luna, fast)
	t.Cleanup(f.Stop)
	return f, srv
}

func next(t *testing.T, f *Follower) Event {
	t.Helper()
	select {
	case e, ok := <-f.Events():
		if !ok {
			t.Fatal("events closed")
		}
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5s")
		return nil
	}
}

func messages(ls Lines) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Message)
	}
	return out
}

func logLine(at, raw string) string { return at + " " + raw + "\n" }

func TestFollowAcrossWorkers(t *testing.T) {
	p := &podLogs{logs: map[string]string{
		"pool-a": logLine("2026-12-07T18:00:01Z", envelope(lunaLabels, `,"message":"one"`)) +
			logLine("2026-12-07T18:00:02Z", envelope(strings.ReplaceAll(lunaLabels, `"luna"`, `"mars"`), `,"message":"not luna"`)) +
			logLine("2026-12-07T18:00:03Z", `{"message":"Actor restored","labels":{"ate.actor.name":"luna","ate.atespace":"opencode-agents"}}`) +
			logLine("2026-12-07T18:00:04Z", `worker started`),
		"pool-b": logLine("2026-12-07T19:00:00Z", envelope(lunaLabels, `,"message":"two"`)),
	}}
	f, srv := follow(t, lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-a", "w-1"), p)

	if e := next(t, f); e != (Attached{Namespace: "pool-a", Pod: "w-1"}) {
		t.Fatalf("first event %#v", e)
	}
	if e, ok := next(t, f).(Lines); !ok || !reflect.DeepEqual(messages(e), []string{"one", "Actor restored"}) {
		t.Fatalf("lines %#v", e)
	}

	// The log ends and is opened again from the last line's time, and the
	// lines up to it are not sent twice.
	deadline := time.Now().Add(5 * time.Second)
	for len(p.requests()) < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	reqs := p.requests()
	if len(reqs) < 3 || reqs[0].SinceTime != nil || reqs[1].SinceTime == nil ||
		!reqs[1].SinceTime.Time.Equal(time.Date(2026, 12, 7, 18, 0, 4, 0, time.UTC)) || !reqs[1].Follow || !reqs[1].Timestamps {
		t.Fatalf("requests %+v", reqs)
	}

	srv.SetActors([]*ateapi.Actor{lunaOn(ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", "")})
	if e := next(t, f); e != (Waiting{State: "Suspended"}) {
		t.Fatalf("after the suspend %#v, want Waiting without repeated lines", e)
	}

	srv.SetActors([]*ateapi.Actor{lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-b", "w-2")})
	if e := next(t, f); e != (Attached{Namespace: "pool-b", Pod: "w-2"}) {
		t.Fatalf("after the move %#v", e)
	}
	if e, ok := next(t, f).(Lines); !ok || !reflect.DeepEqual(messages(e), []string{"two"}) {
		t.Fatalf("lines on the new worker %#v", e)
	}

	replaced := lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-b", "w-2")
	replaced.Metadata.Uid = "new"
	srv.SetActors([]*ateapi.Actor{replaced})
	if e := next(t, f); e != (Ended{Reason: "was replaced by another actor of the same name"}) {
		t.Fatalf("after the replace %#v", e)
	}
	select {
	case _, ok := <-f.Events():
		if ok {
			t.Fatal("an event after Ended")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("events did not close after Ended")
	}
}

func TestFollowWaitsForASuspendedActor(t *testing.T) {
	p := &podLogs{logs: map[string]string{"pool-a": logLine("2026-12-07T18:00:01Z", envelope(lunaLabels, `,"message":"one"`))}}
	f, srv := follow(t, lunaOn(ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", ""), p)
	if e := next(t, f); e != (Waiting{State: "Suspended"}) {
		t.Fatalf("first event %#v", e)
	}
	time.Sleep(10 * fast.Poll)
	if n := len(p.requests()); n != 0 {
		t.Fatalf("read %d logs of a suspended actor", n)
	}
	srv.SetActors([]*ateapi.Actor{lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-a", "w-1")})
	if e := next(t, f); e != (Attached{Namespace: "pool-a", Pod: "w-1"}) {
		t.Fatalf("after the resume %#v, want Attached and no second Waiting", e)
	}
	srv.SetActors(nil)
	for {
		if e, ok := next(t, f).(Ended); ok {
			if e.Reason != "was deleted" {
				t.Fatalf("reason %q", e.Reason)
			}
			return
		}
	}
}

func TestFollowRetriesAFailedRead(t *testing.T) {
	p := &podLogs{fail: map[string]error{"pool-a": apierrors.NewForbidden(schema.GroupResource{Resource: "pods/log"}, "w-1", nil)}}
	f, _ := follow(t, lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-a", "w-1"), p)
	next(t, f)
	e, ok := next(t, f).(Retrying)
	if !ok || !strings.HasPrefix(e.Err.Error(), "read the log of pod pool-a/w-1: ") || !strings.Contains(e.Err.Error(), "forbidden") {
		t.Fatalf("event %#v", e)
	}
	if _, ok := next(t, f).(Retrying); !ok {
		t.Fatal("the read was not retried")
	}
}

func TestStopEndsAFollower(t *testing.T) {
	p := &podLogs{logs: map[string]string{}}
	f, _ := follow(t, lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-a", "w-1"), p)
	next(t, f)
	done := make(chan struct{})
	go func() {
		f.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return")
	}
}

func TestFollowLeavesAPodTheActorLeft(t *testing.T) {
	srv, ctl := fakeate.Start(t, fakeate.Fixtures{Actors: []*ateapi.Actor{lunaOn(ateapi.ActorState_ACTOR_STATE_RUNNING, "pool-a", "w-1")}})
	opened := make(chan *io.PipeWriter, 4)
	f := start(&cluster.Clients{Control: ctl}, luna, fast, func(ctx context.Context, _, _ string, _ *corev1.PodLogOptions) (io.ReadCloser, error) {
		r, w := io.Pipe()
		opened <- w
		go func() {
			<-ctx.Done()
			_ = w.CloseWithError(ctx.Err())
		}()
		return r, nil
	})
	t.Cleanup(f.Stop)
	next(t, f)
	w := <-opened
	if _, err := io.WriteString(w, logLine("2026-12-07T18:00:01Z", envelope(lunaLabels, `,"message":"live"`))); err != nil {
		t.Fatal(err)
	}
	if e, ok := next(t, f).(Lines); !ok || !reflect.DeepEqual(messages(e), []string{"live"}) {
		t.Fatalf("lines %#v", e)
	}
	srv.SetActors([]*ateapi.Actor{lunaOn(ateapi.ActorState_ACTOR_STATE_SUSPENDED, "", "")})
	if e := next(t, f); e != (Waiting{State: "Suspended"}) {
		t.Fatalf("after the suspend %#v", e)
	}
	if _, err := io.WriteString(w, "late\n"); err == nil {
		t.Fatal("the stream of the pod the actor left is still open")
	}
}
