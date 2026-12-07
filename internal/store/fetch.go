// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

// fetchTimeout bounds every list call, so a half-open tunnel shows up as a
// failure instead of a fetch that never returns.
const fetchTimeout = 5 * time.Second

type Loaded struct {
	Kind kinds.KindID
	Gen  uint64
	Rows []kinds.Row
	Err  error
	At   time.Time
}

// Tick starts a fetch for every kind that has none in flight.
func (s *Store) Tick() []tea.Cmd {
	var cmds []tea.Cmd
	for _, k := range s.registry.Kinds() {
		e := s.Entry(k.ID)
		if e.inFlight != 0 {
			continue
		}
		cmds = append(cmds, s.start(k))
	}
	return cmds
}

// start fetches k under a new generation, superseding any fetch of k already
// in flight.
func (s *Store) start(k kinds.Kind) tea.Cmd {
	e := s.Entry(k.ID)
	e.gen++
	e.inFlight = e.gen
	gen, timeout := e.gen, s.timeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		rows, err := k.List(ctx, s.clients)
		return Loaded{Kind: k.ID, Gen: gen, Rows: rows, Err: err, At: s.now()}
	}
}
