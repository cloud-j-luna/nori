// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/cloud-j-luna/nori/internal/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const resumeKey = "ctrl+r"

func actorActions() []Action[*ateapi.Actor] {
	return []Action[*ateapi.Actor]{
		{
			Key:     resumeKey,
			Title:   "resume",
			Doing:   "Resuming…",
			Done:    "resumed",
			Enabled: inState(ateapi.ActorState_ACTOR_STATE_SUSPENDED, "resume needs Suspended"),
			Preview: resumePreview,
			Run:     resumeActor,
		},
		{
			Key:     "ctrl+s",
			Title:   "suspend",
			Doing:   "Suspending…",
			Done:    "suspended",
			Enabled: inState(ateapi.ActorState_ACTOR_STATE_RUNNING, "suspend needs Running"),
			Run:     suspendActor,
		},
		{
			Key:     "ctrl+v",
			Title:   "revert",
			Doing:   "Reverting…",
			Done:    "reverted",
			Enabled: revertable,
			Preview: revertPreview,
			Run:     revertActor,
		},
		{
			Key:     "ctrl+d",
			Title:   "delete",
			Doing:   "Deleting…",
			Done:    "deleted",
			Enabled: func(*ateapi.Actor) (bool, string) { return true, "" },
			Input: &Input[*ateapi.Actor]{
				Label:   "name",
				Initial: func(*ateapi.Actor) string { return "" },
				Check: func(a *ateapi.Actor, text string) string {
					if text != a.GetMetadata().GetName() {
						return "type " + a.GetMetadata().GetName() + " to delete it"
					}
					return ""
				},
			},
			Preview: deletePreview,
			Run:     deleteActor,
		},
	}
}

// deletePreview names what a delete removes, stops, and keeps. A tag holds
// its own copy of the snapshot it was taken from, so it outlives the actor.
func deletePreview(c Ctx, a *ateapi.Actor, _ string) Preview {
	p := Preview{Rows: [][]string{{"deletes", "the actor and its snapshots"}}, Words: true}
	if pod := a.GetStatus().GetWorkerAssignment().GetWorkerPod(); pod != "" {
		p.Rows = append(p.Rows, []string{"stops", "its sandbox on " + pod})
	}
	tags := 0
	for t := range RowsOf(c.Lookup, TagsRef) {
		src := t.GetSourceActor()
		if src.GetName() == a.GetMetadata().GetName() && cmp.Or(src.GetAtespace(), t.GetMetadata().GetAtespace()) == a.GetMetadata().GetAtespace() {
			tags++
		}
	}
	switch {
	case tags == 1:
		p.Rows = append(p.Rows, []string{"keeps", "1 tag taken from it"})
	case tags > 1:
		p.Rows = append(p.Rows, []string{"keeps", fmt.Sprintf("%d tags taken from it", tags)})
	}
	p.Verdict, p.Reason = VerdictWarn, "This cannot be undone"
	return p
}

// deleteActor sends the row's uid and version as ateapi's own delete
// preconditions, so a changed or recreated actor answers Aborted.
func deleteActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor, _ string) (*ateapi.Actor, string, error) {
	md := a.GetMetadata()
	deleted, err := c.Control.DeleteActor(ctx, &ateapi.DeleteActorRequest{
		Actor:   actorRef(a),
		Options: &ateapi.DeleteOptions{Uid: md.GetUid(), Version: md.GetVersion()},
	})
	if err != nil {
		return nil, "", err
	}
	return deleted, "", nil
}

// revertable mirrors ateapi's precondition for RevertActor: a RUNNING or
// CRASHED actor, or a SUSPENDED one whose latest snapshot is still on a node.
func revertable(a *ateapi.Actor) (bool, string) {
	state := a.GetStatus().GetState()
	switch {
	case state == ateapi.ActorState_ACTOR_STATE_RUNNING, state == ateapi.ActorState_ACTOR_STATE_CRASHED:
		return true, ""
	case state == ateapi.ActorState_ACTOR_STATE_SUSPENDED && latestLocal(a) != nil:
		return true, ""
	case state == ateapi.ActorState_ACTOR_STATE_SUSPENDED:
		return false, "nothing to revert: already at its uploaded snapshot"
	}
	return false, "revert needs Running, Crashed, or Suspended with a node-local snapshot"
}

// latestLocal returns the snapshot of the actor's latest generation when its
// files are still on a node, as ateapi decides whether a SUSPENDED actor can
// be reverted, or nil.
func latestLocal(a *ateapi.Actor) *ateapi.Snapshot {
	for _, s := range a.GetStatus().GetSnapshots() {
		if s.GetGeneration() == a.GetStatus().GetLastAssignedGeneration() && s.GetLocality() != "" {
			return s
		}
	}
	return nil
}

// latestUploaded returns the highest generation snapshot whose upload
// completed, which a revert returns the actor to, or nil.
func latestUploaded(a *ateapi.Actor) *ateapi.Snapshot {
	var latest *ateapi.Snapshot
	for _, s := range a.GetStatus().GetSnapshots() {
		if s.GetDurableSnapshot().GetState() == ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_COMPLETED &&
			(latest == nil || s.GetGeneration() >= latest.GetGeneration()) {
			latest = s
		}
	}
	return latest
}

// revertPreview names what a revert throws away and the uploaded snapshot it
// returns the actor to, and says whether work is lost.
func revertPreview(_ Ctx, a *ateapi.Actor, _ string) Preview {
	local := latestLocal(a)
	state := a.GetStatus().GetState()
	discards := "the running sandbox"
	if pod := a.GetStatus().GetWorkerAssignment().GetWorkerPod(); pod != "" {
		discards += " on " + pod
	}
	if state == ateapi.ActorState_ACTOR_STATE_CRASHED {
		discards = "the crashed sandbox"
	}
	if state == ateapi.ActorState_ACTOR_STATE_SUSPENDED {
		discards = fmt.Sprintf("snapshot %d on node %s", local.GetGeneration(), local.GetLocality())
		if local.GetDurableSnapshot().GetState() == ateapi.SnapshotStorageState_SNAPSHOT_STORAGE_STATE_COMPLETED {
			discards = "the node copy of " + discards
		}
	}
	p := Preview{Rows: [][]string{{"discards", discards}}, Words: true}
	to := latestUploaded(a)
	if to == nil {
		p.Rows = append(p.Rows, []string{"returns to", "no uploaded snapshot"})
		p.Verdict, p.Reason = VerdictUnknown, "No uploaded snapshot is listed to return to"
		return p
	}
	fidelity := strings.ToLower(enumText(to.GetFidelity(), "SNAPSHOT_FIDELITY_", "FIDELITY"))
	p.Rows = append(p.Rows, []string{"returns to", fmt.Sprintf("snapshot %d, %s", to.GetGeneration(), fidelity)})
	switch {
	case state == ateapi.ActorState_ACTOR_STATE_CRASHED:
		p.Verdict, p.Reason = VerdictProceed, fmt.Sprintf("Work since snapshot %d was lost in the crash", to.GetGeneration())
	case state == ateapi.ActorState_ACTOR_STATE_SUSPENDED && local.GetGeneration() == to.GetGeneration():
		p.Verdict, p.Reason = VerdictProceed, fmt.Sprintf("Snapshot %d is uploaded, so no work is lost", to.GetGeneration())
	case state == ateapi.ActorState_ACTOR_STATE_SUSPENDED:
		p.Verdict, p.Reason = VerdictWarn, fmt.Sprintf("Snapshot %d is not uploaded yet and is lost", local.GetGeneration())
	default:
		p.Verdict, p.Reason = VerdictWarn, fmt.Sprintf("Work since snapshot %d is lost", to.GetGeneration())
	}
	return p
}

func inState(want ateapi.ActorState, reason string) func(*ateapi.Actor) (bool, string) {
	return func(a *ateapi.Actor) (bool, string) {
		if a.GetStatus().GetState() != want {
			return false, reason
		}
		return true, ""
	}
}

// resumePreview sets the limits of the actor's template beside the free
// capacity of the roomiest ACTIVE worker, both read from the store, and says
// whether the actor fits. Other resumes the worker rows do not show yet are
// booked first, so confirming several resumes in a row judges each against
// what the earlier ones take. Worker capacity counts as unknown unless the
// last Workers fetch succeeded.
func resumePreview(c Ctx, a *ateapi.Actor, _ string) Preview {
	need, unknown := templateNeed(c, a)
	name := refText(a.GetActorTemplate(), a.GetMetadata().GetAtespace())
	var free []Free
	var others resumesAhead
	if c.Lookup.Fresh(Workers) {
		free, others = freeAfterResumes(c, actorKey(a))
		unknown = cmp.Or(unknown, others.unknown)
	} else {
		unknown = cmp.Or(unknown, "worker capacity unknown")
	}

	var p Preview
	if need != nil {
		p.Rows = append(p.Rows, []string{"template " + name, cpu(need.CPUMillicores), memory(need.MemoryBytes)})
	}
	if others.count > 0 {
		label := "1 resume in flight"
		if others.count > 1 {
			label = fmt.Sprintf("%d resumes in flight", others.count)
		}
		p.Rows = append(p.Rows, []string{label, cpu(others.total.CPUMillicores), memory(others.total.MemoryBytes)})
	}
	if c.Lookup.Fresh(Workers) {
		largest := largestOf(slices.Values(free))
		label := "largest free worker"
		if others.count > 0 {
			label = "largest free after them"
		}
		p.Rows = append(p.Rows, []string{label, cpu(largest.CPUMillicores), memory(largest.MemoryBytes)})
	}
	switch {
	case unknown != "":
		p.Verdict, p.Reason = VerdictUnknown, "Fit unknown: "+unknown
	case fitsOn(slices.Values(free), *need):
		p.Verdict, p.Reason = VerdictProceed, "Fits on a worker"
	default:
		p.Verdict, p.Reason = VerdictWarn, fmt.Sprintf("Will not fit: no worker has %s and %s free",
			cpu(need.CPUMillicores), memory(need.MemoryBytes))
	}
	return p
}

// templateNeed returns the limits of a's template, or why they are unknown.
func templateNeed(c Ctx, a *ateapi.Actor) (*Free, string) {
	ref := a.GetActorTemplate()
	space := cmp.Or(ref.GetAtespace(), a.GetMetadata().GetAtespace())
	name := refText(ref, a.GetMetadata().GetAtespace())
	for t := range RowsOf(c.Lookup, TemplatesRef) {
		if t.GetMetadata().GetAtespace() != space || t.GetMetadata().GetName() != ref.GetName() {
			continue
		}
		limits := t.GetResources().GetLimits()
		if limits == nil {
			return nil, "template " + name + " sets no limits"
		}
		return &Free{CPUMillicores: limits.GetCpuMillicores(), MemoryBytes: limits.GetMemoryBytes()}, ""
	}
	return nil, "template " + name + " is not listed"
}

// resumesAhead sums the resumes freeAfterResumes booked, and names the first
// one whose template limits are unknown.
type resumesAhead struct {
	count   int
	total   Free
	unknown string
}

// freeAfterResumes returns the free capacity of every ACTIVE worker once the
// resumes the worker rows do not show yet are booked, leaving out the actor
// at self. A resume that answered is booked on the worker it landed on. One
// still in flight is booked, largest first, on the worker with the most free
// CPU that holds it, since ateapi's scheduler prefers the less loaded of the
// workers it samples; one that fits nowhere is left out, because ateapi will
// refuse it.
func freeAfterResumes(c Ctx, self Key) ([]Free, resumesAhead) {
	var names []string
	var free []Free
	for w := range RowsOf(c.Lookup, WorkersRef) {
		if f, ok := freeOn(w); ok {
			names = append(names, w.GetMetadata().GetName())
			free = append(free, f)
		}
	}
	var ahead resumesAhead
	var queue []Free
	for a := range RowsOf(c.Lookup, ActorsRef) {
		k := actorKey(a)
		if k == self {
			continue
		}
		k.Kind = Actors
		f, inFlight := c.Lookup.ActionState(k).(InFlight)
		flying := inFlight && f.Action == resumeKey
		act, settling := c.Lookup.Settling(k, Workers)
		landed := settling && act == resumeKey && a.GetStatus().GetState() == ateapi.ActorState_ACTOR_STATE_RUNNING
		if !flying && !landed {
			continue
		}
		need, why := templateNeed(c, a)
		if need == nil {
			ahead.unknown = cmp.Or(ahead.unknown, why)
			continue
		}
		ahead.count++
		ahead.total.CPUMillicores += need.CPUMillicores
		ahead.total.MemoryBytes += need.MemoryBytes
		i := slices.Index(names, a.GetStatus().GetWorkerAssignment().GetWorker().GetName())
		if landed && i >= 0 {
			free[i] = free[i].minus(*need)
			continue
		}
		queue = append(queue, *need)
	}
	slices.SortFunc(queue, func(a, b Free) int {
		return cmp.Or(cmp.Compare(b.CPUMillicores, a.CPUMillicores), cmp.Compare(b.MemoryBytes, a.MemoryBytes))
	})
	for _, need := range queue {
		best := -1
		for i, f := range free {
			if f.holds(need) && (best < 0 || f.roomier(free[best])) {
				best = i
			}
		}
		if best >= 0 {
			free[best] = free[best].minus(need)
		}
	}
	return free, ahead
}

func actorRef(a *ateapi.Actor) *ateapi.ObjectRef {
	return &ateapi.ObjectRef{Atespace: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName()}
}

// unchanged enforces the row's uid and version as preconditions. Suspend,
// Resume, and Revert requests in ateapi v1.0.1 carry only the actor's name,
// so without this a stale row could act on a recreated actor of the same
// name. It answers Aborted, the code ateapi uses for its own version
// conflicts.
func unchanged(ctx context.Context, c *cluster.Clients, a *ateapi.Actor) error {
	cur, err := c.Control.GetActor(ctx, &ateapi.GetActorRequest{Actor: actorRef(a)})
	if err != nil {
		return err
	}
	if cur.GetMetadata().GetUid() != a.GetMetadata().GetUid() || cur.GetMetadata().GetVersion() != a.GetMetadata().GetVersion() {
		return status.Errorf(codes.Aborted, "actor changed since the last refresh (version %d, now %d)",
			a.GetMetadata().GetVersion(), cur.GetMetadata().GetVersion())
	}
	return nil
}

func resumeActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor, _ string) (*ateapi.Actor, string, error) {
	if err := unchanged(ctx, c, a); err != nil {
		return nil, "", err
	}
	resp, err := c.Control.ResumeActor(ctx, &ateapi.ResumeActorRequest{Actor: actorRef(a)})
	if err != nil {
		return nil, "", err
	}
	if !resp.GetResumed() {
		return resp.GetActor(), "already running", nil
	}
	return resp.GetActor(), "", nil
}

func revertActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor, _ string) (*ateapi.Actor, string, error) {
	if err := unchanged(ctx, c, a); err != nil {
		return nil, "", err
	}
	resp, err := c.Control.RevertActor(ctx, &ateapi.RevertActorRequest{Actor: actorRef(a)})
	if err != nil {
		return nil, "", err
	}
	return resp.GetActor(), "", nil
}

// suspendActor sends no options, so ateapi uses its default durability: it
// returns once the snapshot is captured on the node.
func suspendActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor, _ string) (*ateapi.Actor, string, error) {
	if err := unchanged(ctx, c, a); err != nil {
		return nil, "", err
	}
	resp, err := c.Control.SuspendActor(ctx, &ateapi.SuspendActorRequest{Actor: actorRef(a)})
	if err != nil {
		return nil, "", err
	}
	return resp.GetActor(), "", nil
}
