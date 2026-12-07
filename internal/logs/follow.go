// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package logs follows the lines one actor writes. Substrate has no logs
// API: an actor's containers write to the log of the worker pod that hosts
// it, which every actor on that worker shares, so the lines are read from
// the Kubernetes pod log and kept when their labels name the actor. This is
// what kubectl ate logs actor --follow does, and a Follower reconnects the
// same way when the actor moves to another worker.
package logs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Event is Lines, Attached, Waiting, Retrying, or Ended.
type Event interface{ isEvent() }

// Lines are new lines, oldest first.
type Lines []Line

// Attached means the actor runs on Pod, and its lines are read from there.
type Attached struct {
	Namespace string
	Pod       string
}

// Waiting means the actor is not on a worker, so it writes nothing. State
// is its state as the table shows it, such as "Suspended".
type Waiting struct{ State string }

// Retrying means a call failed and is tried again after a pause. Err reads
// as the backend's plain message.
type Retrying struct{ Err error }

// Ended means the actor is gone, so no line will come again. Reason reads
// after the actor's name, such as "was deleted".
type Ended struct{ Reason string }

func (Lines) isEvent()    {}
func (Attached) isEvent() {}
func (Waiting) isEvent()  {}
func (Retrying) isEvent() {}
func (Ended) isEvent()    {}

type Options struct {
	// Poll is how often the actor is read, to wait for it to run and to
	// notice when it leaves its worker.
	Poll time.Duration
	// Reconnect is the pause before the pod log is opened again after its
	// stream ends.
	Reconnect time.Duration
	// Batch is the longest a read line waits to be sent with others.
	Batch time.Duration
}

// DefaultOptions are kubectl ate's intervals, and a batch short enough to
// read as live.
var DefaultOptions = Options{Poll: 2 * time.Second, Reconnect: time.Second, Batch: 50 * time.Millisecond}

const (
	// callTimeout bounds each GetActor, so a half-open tunnel shows as a
	// retry rather than a follower that never answers.
	callTimeout = 5 * time.Second
	// maxLine is the longest line kept. The rest of a longer line is
	// dropped, so one runaway line cannot stall the stream.
	maxLine = 1 << 20
	// maxBatch caps the lines sent in one event.
	maxBatch = 256
)

// Follower reads an actor's lines on its own goroutine until Stop.
type Follower struct {
	clients *cluster.Clients
	target  Target
	opts    Options
	open    openLog
	events  chan Event
	cancel  context.CancelFunc
	done    chan struct{}
}

// openLog opens a pod's log.
type openLog func(ctx context.Context, ns, pod string, opts *corev1.PodLogOptions) (io.ReadCloser, error)

// Follow starts following t. The events channel closes after Ended or
// Stop.
func Follow(c *cluster.Clients, t Target, o Options) *Follower {
	return start(c, t, o, func(ctx context.Context, ns, pod string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
		return c.Kube.CoreV1().Pods(ns).GetLogs(pod, opts).Stream(ctx)
	})
}

func start(c *cluster.Clients, t Target, o Options, open openLog) *Follower {
	ctx, cancel := context.WithCancel(context.Background())
	f := &Follower{clients: c, target: t, opts: o, open: open, events: make(chan Event, 16), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		defer close(f.events)
		f.run(ctx)
	}()
	return f
}

func (f *Follower) Events() <-chan Event { return f.events }

// Stop ends the follower and waits for its goroutine to return.
func (f *Follower) Stop() {
	f.cancel()
	<-f.done
}

func (f *Follower) send(ctx context.Context, e Event) bool {
	select {
	case f.events <- e:
		return true
	case <-ctx.Done():
		return false
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// where is where the actor is, as one GetActor answered.
type where struct {
	running bool
	state   string
	ns, pod string
}

// locate reads the actor. It returns an Ended event when the actor is gone
// or replaced, and an error, already translated, when the call failed.
func (f *Follower) locate(ctx context.Context) (where, *Ended, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	a, err := f.clients.Control.GetActor(ctx, &ateapi.GetActorRequest{Actor: &ateapi.ObjectRef{Atespace: f.target.Atespace, Name: f.target.Name}})
	switch {
	case status.Code(err) == codes.NotFound:
		return where{}, &Ended{Reason: "was deleted"}, nil
	case err != nil:
		return where{}, nil, cluster.Translate(cluster.ATEAPI, err)
	case f.target.UID != "" && a.GetMetadata().GetUid() != f.target.UID:
		return where{}, &Ended{Reason: "was replaced by another actor of the same name"}, nil
	}
	st := a.GetStatus()
	w := where{state: stateText(st.GetState()), ns: st.GetWorkerAssignment().GetWorkerNamespace(), pod: st.GetWorkerAssignment().GetWorkerPod()}
	w.running = st.GetState() == ateapi.ActorState_ACTOR_STATE_RUNNING && w.ns != "" && w.pod != ""
	return w, nil, nil
}

func (f *Follower) run(ctx context.Context) {
	var ns, pod string
	var cursor time.Time
	attached, waiting := false, ""
	for ctx.Err() == nil {
		w, end, err := f.locate(ctx)
		switch {
		case end != nil:
			f.send(ctx, *end)
			return
		case err != nil:
			if !f.send(ctx, Retrying{Err: err}) || !sleep(ctx, f.opts.Poll) {
				return
			}
			continue
		case !w.running:
			attached = false
			if w.state != waiting {
				waiting = w.state
				if !f.send(ctx, Waiting{State: w.state}) {
					return
				}
			}
			if !sleep(ctx, f.opts.Poll) {
				return
			}
			continue
		}
		waiting = ""
		if w.ns != ns || w.pod != pod {
			ns, pod, cursor, attached = w.ns, w.pod, time.Time{}, false
		}
		if !attached {
			attached = true
			if !f.send(ctx, Attached{Namespace: ns, Pod: pod}) {
				return
			}
		}
		var ok bool
		if cursor, ok = f.stream(ctx, ns, pod, cursor); !ok {
			attached = false
		}
		if !sleep(ctx, f.opts.Reconnect) {
			return
		}
	}
}

// stream reads the pod log from cursor, or from its start when cursor is
// zero, until the stream ends or the actor leaves the pod. It returns the
// timestamp of the last line read, and false once the actor left the pod.
func (f *Follower) stream(ctx context.Context, ns, pod string, since time.Time) (time.Time, bool) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	opts := &corev1.PodLogOptions{Follow: true, Timestamps: true}
	if !since.IsZero() {
		opts.SinceTime = &metav1.Time{Time: since}
	}
	rc, err := f.open(sctx, ns, pod, opts)
	if err != nil {
		f.send(ctx, Retrying{Err: fmt.Errorf("read the log of pod %s/%s: %w", ns, pod, cluster.Translate(cluster.Kube, err))})
		return since, true
	}
	defer func() { _ = rc.Close() }()

	raw := make(chan string, maxBatch)
	readErr := make(chan error, 1)
	go func() {
		defer close(raw)
		readErr <- readLines(rc, func(s string) bool {
			select {
			case raw <- s:
				return true
			case <-sctx.Done():
				return false
			}
		})
	}()

	monitor := time.NewTicker(f.opts.Poll)
	defer monitor.Stop()
	flush := time.NewTicker(f.opts.Batch)
	defer flush.Stop()
	cursor := since
	var batch Lines
	sendBatch := func() bool {
		if len(batch) == 0 {
			return true
		}
		ok := f.send(ctx, batch)
		batch = nil
		return ok
	}
	for {
		select {
		case <-ctx.Done():
			return cursor, true
		case s, open := <-raw:
			if !open {
				sendBatch()
				if err := <-readErr; err != nil && sctx.Err() == nil {
					f.send(ctx, Retrying{Err: fmt.Errorf("read the log of pod %s/%s: %w", ns, pod, err)})
				}
				return cursor, true
			}
			stamp, rest, ok := splitKubeletTimestamp(s)
			if ok {
				// SinceTime has second precision, so a reconnect reads the
				// cursor's second again; lines up to the cursor were read.
				if !since.IsZero() && !stamp.After(since) {
					continue
				}
				cursor = stamp
			}
			if l, mine := Parse(rest, f.target, stamp); mine {
				batch = append(batch, l)
				if len(batch) >= maxBatch && !sendBatch() {
					return cursor, true
				}
			}
		case <-flush.C:
			if !sendBatch() {
				return cursor, true
			}
		case <-monitor.C:
			w, end, err := f.locate(ctx)
			if end != nil || (err == nil && (!w.running || w.ns != ns || w.pod != pod)) {
				sendBatch()
				return cursor, false
			}
		}
	}
}

// readLines calls emit with each line of r, without its newline, until r
// ends or emit returns false. A line longer than maxLine is cut there.
func readLines(r io.Reader, emit func(string) bool) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	for {
		chunk, isPrefix, err := br.ReadLine()
		if len(line) < maxLine {
			line = append(line, chunk[:min(len(chunk), maxLine-len(line))]...)
		}
		if err != nil {
			if len(line) > 0 {
				emit(string(line))
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if isPrefix {
			continue
		}
		if !emit(string(line)) {
			return nil
		}
		line = line[:0]
	}
}

// stateText renders an actor state as the table does, such as Suspended.
func stateText(s ateapi.ActorState) string {
	rest, ok := strings.CutPrefix(s.String(), "ACTOR_STATE_")
	if !ok {
		return fmt.Sprintf("STATE(%d)", int32(s))
	}
	words := strings.Split(strings.ToLower(rest), "_")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
