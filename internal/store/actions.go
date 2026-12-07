// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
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

// settle tracks a successful action until every kind has been fetched since
// it answered. behind holds, for each kind not yet caught up, its generation
// when the action answered; a fetch under a later generation started after
// the answer, so it shows the action's effect.
type settle struct {
	action string
	behind map[kinds.KindID]uint64
}

// Settling reports the action that last succeeded on k while the rows of
// kind in were fetched before it answered.
func (s *Store) Settling(k kinds.Key, in kinds.KindID) (string, bool) {
	st, ok := s.settling[k]
	if !ok {
		return "", false
	}
	if _, behind := st.behind[in]; !behind {
		return "", false
	}
	return st.action, true
}

// catchUp records that kind id applied the rows of a fetch started at gen.
func (s *Store) catchUp(id kinds.KindID, gen uint64) {
	for k, st := range s.settling {
		if since, ok := st.behind[id]; ok && gen > since {
			delete(st.behind, id)
		}
		if len(st.behind) == 0 {
			delete(s.settling, k)
		}
	}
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
// action with the text the operator typed, or "" for an action that takes
// none. pinned is the row as the operator confirmed it. The action and the
// text are checked against the latest row but run with pinned's uid and
// version, so a change since then aborts instead of acting on an unconfirmed
// object.
func (s *Store) StartAction(pinned kinds.Row, action, input string) (tea.Cmd, error) {
	k := pinned.Key
	r, err := s.CheckAction(k, action)
	if err != nil {
		return nil, err
	}
	if r.UID != pinned.UID {
		return nil, ErrReplaced
	}
	kind := s.registry.Kind(k.Kind)
	if reason := kind.CheckInput(action, r, input); reason != "" {
		return nil, errors.New(reason)
	}
	s.setActionState(k, kinds.InFlight{Action: action})
	delete(s.settling, k)
	timeout := s.actionTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		row, note, err := kind.RunAction(ctx, s.clients, action, pinned, input)
		if d, _ := ctx.Deadline(); err != nil && !time.Now().Before(d) {
			// The server enforces its copy of the deadline and can reset the
			// stream before the client's timer fires.
			err = context.DeadlineExceeded
		}
		return ActionDone{Key: k, Action: action, Row: row, Note: note, Err: err}
	}, nil
}

// ApplyAction records an action's result. A response replaces the row at
// once and returns a refetch of every kind, since an action can change
// objects of other kinds, such as the worker a resume books; until each kind
// is fetched again, Settling reports the action. A conflict clears the state
// and returns a refetch of the kind. Any other error leaves the row
// ActionFailed until the object changes.
func (s *Store) ApplyAction(m ActionDone) tea.Cmd {
	switch {
	case m.Err == nil:
		s.setActionState(m.Key, kinds.NoAction{})
		s.put(m.Row)
		st := settle{action: m.Action, behind: map[kinds.KindID]uint64{}}
		cmds := make([]tea.Cmd, 0, len(s.registry.Kinds()))
		for _, k := range s.registry.Kinds() {
			st.behind[k.ID] = s.Entry(k.ID).gen
			cmds = append(cmds, s.start(k))
		}
		s.settling[m.Key] = st
		return tea.Batch(cmds...)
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
