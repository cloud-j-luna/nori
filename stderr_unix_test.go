// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedirectStderrCapturesChildren(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nori")
	restore, err := redirectStderr(dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "echo plugin says hi >&2")
	cmd.Stderr = os.Stderr
	runErr := cmd.Run()
	path := restore()
	if runErr != nil {
		t.Fatal(runErr)
	}
	if path == "" {
		t.Fatal("restore reported an empty log after a child wrote to stderr")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "plugin says hi") || filepath.Dir(path) != dir {
		t.Fatalf("log %s holds %q", path, b)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("log directory mode %v, %v; want 0700", fi.Mode().Perm(), err)
	}
}

func TestRedirectStderrRemovesAnEmptyLog(t *testing.T) {
	dir := t.TempDir()
	restore, err := redirectStderr(dir)
	if err != nil {
		t.Fatal(err)
	}
	if path := restore(); path != "" {
		t.Fatalf("restore returned %q for an empty log", path)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the empty log was left behind: %v", entries)
	}
}
