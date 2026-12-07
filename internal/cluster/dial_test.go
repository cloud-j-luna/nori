// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package cluster

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKubeconfig = `apiVersion: v1
kind: Config
current-context: ambient
clusters:
- name: c
  cluster:
    server: https://127.0.0.1:1
contexts:
- name: ambient
  context: {cluster: c, user: u}
users:
- name: u
  user: {token: t}
`

func TestDialRejectsBadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(testKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"empty context never uses current-context", Config{Kubeconfig: path}, "context is required"},
		{"unknown context", Config{Kubeconfig: path, KubeContext: "missing"}, `no context "missing"`},
		{"stdin token", Config{Kubeconfig: path, KubeContext: "ambient", TokenFile: "-"}, "owns stdin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Dial(context.Background(), tt.cfg)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Dial error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestLoadKubeconfigKeepsExecPluginsOffStdin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	exec := strings.Replace(testKubeconfig, "user: {token: t}", `user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      command: get-token
      interactiveMode: IfAvailable`, 1)
	if err := os.WriteFile(path, []byte(exec), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := loadKubeconfig(path, "ambient")
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.ExecProvider; p == nil || !p.StdinUnavailable || !strings.Contains(p.StdinUnavailableMessage, "nori owns") {
		t.Fatalf("exec provider %+v can read the TUI's stdin", p)
	}
}

func TestLoadKubeconfigReportsUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(testKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, user, err := loadKubeconfig(path, "ambient")
	if err != nil {
		t.Fatal(err)
	}
	if user != "u" || cfg.Host != "https://127.0.0.1:1" {
		t.Fatalf("user %q host %q", user, cfg.Host)
	}
}
