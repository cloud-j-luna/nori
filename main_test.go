// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// TestNoGodebugDisablesPostQuantumTLS asks the go command for the GODEBUG
// defaults it compiles into nori, which folds in go.mod godebug lines and
// //go:debug directives.
func TestNoGodebugDisablesPostQuantumTLS(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{.DefaultGODEBUG}}", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, setting := range []string{"tlsmlkem", "tlssecpmlkem"} {
		if strings.Contains(string(out), setting) {
			t.Fatalf("nori's default GODEBUG %q overrides %s", strings.TrimSpace(string(out)), setting)
		}
	}
}

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
		want    flags
	}{
		{name: "context required", args: nil, wantErr: "--context is required"},
		{name: "refresh positive", args: []string{"--context", "kind-kind", "--refresh", "0s"}, wantErr: "--refresh must be positive"},
		{name: "defaults", args: []string{"--context", "kind-kind"}, want: flags{Context: "kind-kind", Refresh: 2 * time.Second}},
		{name: "version needs no context", args: []string{"--version"}, want: flags{Refresh: 2 * time.Second, Version: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFlags(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTokenFileWarning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	for mode, warn := range map[os.FileMode]bool{0o600: false, 0o400: false, 0o700: false, 0o640: true, 0o604: true, 0o644: true, 0o620: true, 0o602: true, 0o610: false} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if got := tokenFileWarning(path); (got != "") != warn {
			t.Errorf("mode %04o: warning %q, want one: %t", mode, got, warn)
		}
	}
	if got := tokenFileWarning(""); got != "" {
		t.Errorf("no token file warned %q", got)
	}
	if got := tokenFileWarning(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Errorf("missing file warned %q", got)
	}
}

func TestVersionLine(t *testing.T) {
	const rev = "3f2a9c1d0e8b7a6f5e4d3c2b1a0f9e8d7c6b5a49"
	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "-trimpath", Value: "true"},
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: rev},
			{Key: "vcs.time", Value: "2026-12-06T10:00:00Z"},
			{Key: "vcs.modified", Value: modified},
		}
	}
	tests := []struct {
		name string
		bi   *debug.BuildInfo
		want string
	}{
		{name: "no build info", bi: nil, want: "nori (no build info)"},
		{
			name: "tagged release build",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}, Settings: vcs("false")},
			want: "nori v0.1.0 (" + rev + ", 2026-12-06T10:00:00Z)",
		},
		{
			name: "dirty checkout",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v0.1.1-0.20261206100000-3f2a9c1d0e8b+dirty"}, Settings: vcs("true")},
			want: "nori v0.1.1-0.20261206100000-3f2a9c1d0e8b+dirty (" + rev + ", 2026-12-06T10:00:00Z, dirty)",
		},
		{
			name: "go install from the module proxy",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}, Settings: []debug.BuildSetting{{Key: "-trimpath", Value: "false"}}},
			want: "nori v0.1.0",
		},
		{
			name: "build without vcs stamping",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: "nori (devel)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionLine(tt.bi); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
