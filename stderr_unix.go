// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// redirectStderr points fd 2 at a new log file under dir, so nothing but the
// renderer writes to the terminal while the TUI runs: not an exec credential
// plugin, which inherits fd 2, and not a library that writes to os.Stderr.
// restore points fd 2 back at the terminal and returns the log's path, or
// removes the log and returns "" when nothing was written.
func redirectStderr(dir string) (restore func() string, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the stderr log directory: %w", err)
	}
	log, err := os.CreateTemp(dir, "stderr-*.log")
	if err != nil {
		return nil, fmt.Errorf("create the stderr log: %w", err)
	}
	saved, err := unix.Dup(2)
	if err != nil {
		_ = log.Close()
		_ = os.Remove(log.Name())
		return nil, fmt.Errorf("save stderr: %w", err)
	}
	if err := unix.Dup2(int(log.Fd()), 2); err != nil {
		_ = unix.Close(saved)
		_ = log.Close()
		_ = os.Remove(log.Name())
		return nil, fmt.Errorf("redirect stderr: %w", err)
	}
	return func() string {
		_ = unix.Dup2(saved, 2)
		_ = unix.Close(saved)
		defer func() { _ = log.Close() }()
		if fi, err := log.Stat(); err == nil && fi.Size() > 0 {
			return log.Name()
		}
		_ = os.Remove(log.Name())
		return ""
	}, nil
}

func stderrLogDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "nori"), nil
}
