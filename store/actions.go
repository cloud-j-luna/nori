package store

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/kinds"
)

// actionTimeout bounds one action. Suspend and resume block on the server,
// so this is far longer than fetchTimeout.
const actionTimeout = 2 * time.Minute

var (
	errActionInFlight = errors.New("an action is already running on this row")
	errRowGone        = errors.New("the row is no longer listed")
	// ErrReplaced means the row was replaced by an object with another UID
	// since the operator saw it.
	ErrReplaced = errors.New("the row was replaced")
)

// ActionDone is the result of a command returned by StartAction. Hand it to
// ApplyAction.
type ActionDone struct {
	Key    kinds.Key
	Action string
	// Row is the object from the response; it is zero when Err is set.
	Row  kinds.Row
	Note string
	// Err reads as the backend's plain message, and matches
	// cluster.ErrConflict when the object changed after it was last fetched,
	// so the action did not run.
	Err error
}

// failure tracks when an ActionFailed state goes stale. gen is the kind's
// generation when the failure was applied; only fetches started after it
// describe the object since the failure. The first such fetch records the
// baseline uid and version, and any later change clears the failure.
//
// The baseline is not the row the action ran against, because a failed call
// can still mutate the object, such as a resume that detaches a snapshot
// from a full node before answering ResourceExhausted.
type failure struct {
	gen       uint64
	baselined bool
	uid       string
	version   string
}

// CheckAction returns the latest row for k, or why action cannot start on
// it now.
func (s *Store) CheckAction(k kinds.Key, action string) (kinds.Row, error) {
	if _, busy := s.ActionState(k).(kinds.InFlight); busy {
		return kinds.Row{}, errActionInFlight
	}
	r, ok := s.Row(k)
	if !ok {
		return kinds.Row{}, errRowGone
	}
	if ok, reason := s.registry.Kind(k.Kind).ActionEnabled(action, r); !ok {
		return kinds.Row{}, errors.New(reason)
	}
	return r, nil
}

// StartAction marks the row InFlight and returns the command that runs the
// action. pinned is the row as the operator confirmed it. The action is
// checked against the latest row but runs with pinned's uid and version, so a
// change since then aborts instead of acting on an unconfirmed object.
func (s *Store) StartAction(pinned kinds.Row, action string) (tea.Cmd, error) {
	k := pinned.Key
	r, err := s.CheckAction(k, action)
	if err != nil {
		return nil, err
	}
	if r.UID != pinned.UID {
		return nil, ErrReplaced
	}
	kind := s.registry.Kind(k.Kind)
	s.setActionState(k, kinds.InFlight{Action: action})
	timeout := s.actionTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		row, note, err := kind.RunAction(ctx, s.clients, action, pinned)
		return ActionDone{Key: k, Action: action, Row: row, Note: note, Err: err}
	}, nil
}

// ApplyAction records an action's result. A response replaces the row at
// once. A conflict clears the state and returns a refetch of the kind. Any
// other error leaves the row ActionFailed until the object changes.
func (s *Store) ApplyAction(m ActionDone) tea.Cmd {
	switch {
	case m.Err == nil:
		s.setActionState(m.Key, kinds.NoAction{})
		s.put(m.Row)
		return nil
	case errors.Is(m.Err, cluster.ErrConflict):
		s.setActionState(m.Key, kinds.NoAction{})
		return s.start(s.registry.Kind(m.Key.Kind))
	default:
		s.setActionState(m.Key, kinds.ActionFailed{Action: m.Action, Err: m.Err})
		s.failures[m.Key] = failure{gen: s.Entry(m.Key.Kind).gen}
		return nil
	}
}

func (s *Store) setActionState(k kinds.Key, a kinds.ActionState) {
	if _, failed := a.(kinds.ActionFailed); !failed {
		delete(s.failures, k)
	}
	if _, ok := a.(kinds.NoAction); ok {
		delete(s.actions, k)
		return
	}
	s.actions[k] = a
}

// settleFailures clears the failures of kind id whose object changed or
// disappeared, given the rows of a fetch started at gen.
func (s *Store) settleFailures(id kinds.KindID, gen uint64) {
	for k, f := range s.failures {
		if k.Kind != id || gen <= f.gen {
			continue
		}
		r, ok := s.Row(k)
		switch {
		case !ok:
			s.setActionState(k, kinds.NoAction{})
		case !f.baselined:
			s.failures[k] = failure{gen: f.gen, baselined: true, uid: r.UID, version: r.Version}
		case r.UID != f.uid || r.Version != f.version:
			s.setActionState(k, kinds.NoAction{})
		}
	}
}

// Row returns the latest row for k.
func (s *Store) Row(k kinds.Key) (kinds.Row, bool) {
	for _, r := range s.Entry(k.Kind).Rows {
		if r.Key == k {
			return r, true
		}
	}
	return kinds.Row{}, false
}
