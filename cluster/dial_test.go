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
		{"unknown context", Config{Kubeconfig: path, Context: "missing"}, `no context "missing"`},
		{"stdin token", Config{Kubeconfig: path, Context: "ambient", TokenFile: "-"}, "owns stdin"},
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
