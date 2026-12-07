// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package main

// redirectStderr leaves stderr alone where fd 2 cannot be redirected.
func redirectStderr(string) (func() string, error) { return func() string { return "" }, nil }

func stderrLogDir() (string, error) { return "", nil }
