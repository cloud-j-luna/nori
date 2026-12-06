package kinds

import (
	"cmp"
	"context"
	"fmt"

	"github.com/cloud-j-luna/nori/cluster"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var actorActions = []Action[*ateapi.Actor]{
	{
		Key:     "ctrl+r",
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
// whether the actor fits. Worker capacity counts as unknown unless the last
// Workers fetch succeeded.
func resumePreview(c Ctx, a *ateapi.Actor) Preview {
	ref := a.GetActorTemplate()
	space := cmp.Or(ref.GetAtespace(), a.GetMetadata().GetAtespace())
	name := refText(ref, a.GetMetadata().GetAtespace())
	workers := RowsOf(c.Lookup, WorkersRef)
	var need, largest *Free
	var unknown string
	if c.Lookup.Fresh(Workers) {
		l := LargestFree(workers)
		largest = &l
	}
	var tpl *ateapi.ActorTemplate
	for t := range RowsOf(c.Lookup, TemplatesRef) {
		if t.GetMetadata().GetAtespace() == space && t.GetMetadata().GetName() == ref.GetName() {
			tpl = t
			break
		}
	}
	switch {
	case tpl == nil:
		unknown = "template " + name + " is not listed"
	case tpl.GetResources().GetLimits() == nil:
		unknown = "template " + name + " sets no limits"
	default:
		limits := tpl.GetResources().GetLimits()
		need = &Free{CPUMillicores: limits.GetCpuMillicores(), MemoryBytes: limits.GetMemoryBytes()}
	}
	if largest == nil {
		unknown = cmp.Or(unknown, "worker capacity unknown")
	}

	var p Preview
	if need != nil {
		p.Rows = append(p.Rows, []string{"template " + name, cpu(need.CPUMillicores), memory(need.MemoryBytes)})
	}
	if largest != nil {
		p.Rows = append(p.Rows, []string{"largest free worker", cpu(largest.CPUMillicores), memory(largest.MemoryBytes)})
	}
	switch {
	case unknown != "":
		p.Verdict, p.Reason = VerdictUnknown, "Fit unknown: "+unknown
	case fits(workers, *need):
		p.Verdict, p.Reason = VerdictProceed, "Fits on a worker"
	default:
		p.Verdict, p.Reason = VerdictWarn, fmt.Sprintf("Will not fit: no worker has %s and %s free",
			cpu(need.CPUMillicores), memory(need.MemoryBytes))
	}
	return p
}

func actorRef(a *ateapi.Actor) *ateapi.ObjectRef {
	return &ateapi.ObjectRef{Atespace: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName()}
}

// unchanged enforces the row's uid and version as preconditions. Suspend and
// Resume requests in ateapi v1.0.1 carry only the actor's name, so without
// this a stale row could act on a recreated actor of the same name. It
// answers Aborted, the code ateapi uses for its own version conflicts.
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

func resumeActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor) (*ateapi.Actor, string, error) {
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

// suspendActor sends no options, so ateapi uses its default durability: it
// returns once the snapshot is captured on the node.
func suspendActor(ctx context.Context, c *cluster.Clients, a *ateapi.Actor) (*ateapi.Actor, string, error) {
	if err := unchanged(ctx, c, a); err != nil {
		return nil, "", err
	}
	resp, err := c.Control.SuspendActor(ctx, &ateapi.SuspendActorRequest{Actor: actorRef(a)})
	if err != nil {
		return nil, "", err
	}
	return resp.GetActor(), "", nil
}
