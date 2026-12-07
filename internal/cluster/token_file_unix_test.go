// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package cluster

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestTokenFileMustBeRegular(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "token")
	if err := os.WriteFile(regular, []byte("t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(dir, "dirlink")
	if err := os.Symlink(dir, dirLink); err != nil {
		t.Fatal(err)
	}
	for path, ok := range map[string]bool{regular: true, link: true, fifo: false, dir: false, dirLink: false, "/dev/null": false} {
		_, err := fileTokenCreds(path).GetRequestMetadata(t.Context())
		switch {
		case ok && err != nil:
			t.Errorf("%s: %v", path, err)
		case !ok && (err == nil || !strings.Contains(err.Error(), "is not a regular file")):
			t.Errorf("%s: err = %v, want not a regular file", path, err)
		}
	}
}
