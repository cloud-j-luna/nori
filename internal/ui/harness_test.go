// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files under testdata")

// requireGolden fails t unless out matches testdata/<test name>.golden, or
// rewrites that file when -update is set.
func requireGolden(t *testing.T, out string) {
	t.Helper()
	path := filepath.Join("testdata", t.Name()+".golden")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if out == string(golden) {
		return
	}
	want, got := strings.Split(string(golden), "\n"), strings.Split(out, "\n")
	for i := range max(len(want), len(got)) {
		w, g := lineAt(want, i), lineAt(got, i)
		if w != g {
			t.Errorf("%s line %d:\nwant %q\ngot  %q", path, i+1, w, g)
		}
	}
	t.FailNow()
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// program runs a model as the terminal would, with input disabled and the
// screen captured, so a test can send it keys, wait for text to render, and
// collect its final model.
type program struct {
	*tea.Program
	screen *screen
	done   chan result
}

type result struct {
	model tea.Model
	err   error
}

func newProgram(t *testing.T, m tea.Model, width, height int) *program {
	t.Helper()
	p := &program{screen: &screen{}, done: make(chan result, 1)}
	p.Program = tea.NewProgram(m,
		tea.WithInput(nil),
		tea.WithOutput(p.screen),
		tea.WithoutSignals(),
		tea.WithWindowSize(width, height),
	)
	go func() {
		m, err := p.Run()
		p.done <- result{m, err}
	}()
	t.Cleanup(p.Kill)
	return p
}

func (p *program) Type(s string) {
	for _, c := range s {
		p.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
	}
}

// waitFor fails t unless text renders within five seconds. It consumes the
// screen, so each wait sees only what rendered since the previous one.
func (p *program) waitFor(t *testing.T, text string) {
	t.Helper()
	var seen []byte
	deadline := time.Now().Add(5 * time.Second)
	for {
		seen = append(seen, p.screen.drain()...)
		if bytes.Contains(seen, []byte(text)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%q never rendered, saw:\n%s", text, seen)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *program) finish(t *testing.T) tea.Model {
	t.Helper()
	p.Quit()
	select {
	case r := <-p.done:
		if r.err != nil {
			t.Fatalf("run the program: %v", r.err)
		}
		return r.model
	case <-time.After(5 * time.Second):
		t.Fatal("the program did not quit")
		return nil
	}
}

type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *screen) drain() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := bytes.Clone(s.buf.Bytes())
	s.buf.Reset()
	return b
}
