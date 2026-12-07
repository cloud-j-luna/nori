// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Command nori is a terminal UI for Agent Substrate. It connects to one
// cluster through an explicit kubeconfig context and keeps its actors,
// workers, templates, tags, worker pools, and atespaces live on one screen.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/kinds"
	"github.com/cloud-j-luna/nori/internal/store"
	"github.com/cloud-j-luna/nori/internal/termtext"
	"github.com/cloud-j-luna/nori/internal/ui"
)

// dialTimeout bounds connecting before the first screen: the trust bundle,
// the token mint, and the port-forward.
const dialTimeout = 30 * time.Second

type flags struct {
	Kubeconfig string
	Context    string
	Refresh    time.Duration
	TokenFile  string
	Endpoint   string
	Version    bool
}

func parseFlags(args []string) (flags, error) {
	var f flags
	fs := flag.NewFlagSet("nori", flag.ContinueOnError)
	fs.StringVar(&f.Kubeconfig, "kubeconfig", "", "path to the kubeconfig file (default: $KUBECONFIG or ~/.kube/config)")
	fs.StringVar(&f.Context, "context", "", "kubeconfig context to use (required)")
	fs.DurationVar(&f.Refresh, "refresh", 2*time.Second, "refresh interval")
	fs.StringVar(&f.TokenFile, "token-file", "", "bearer token file for ateapi, re-read on every call (default: mint a token for the ate-client ServiceAccount)")
	fs.StringVar(&f.Endpoint, "endpoint", "", "dial ateapi at this address instead of port-forwarding")
	fs.BoolVar(&f.Version, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return flags{}, err
	}
	if f.Version {
		return f, nil
	}
	if f.Context == "" {
		return flags{}, errors.New("--context is required; nori never falls back to the kubeconfig's current context")
	}
	if f.Refresh <= 0 {
		return flags{}, errors.New("--refresh must be positive")
	}
	return f, nil
}

func main() {
	f, err := parseFlags(os.Args[1:])
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "nori:", err)
		}
		os.Exit(2)
	}
	if f.Version {
		bi, _ := debug.ReadBuildInfo()
		fmt.Println(versionLine(bi))
		return
	}
	if err := run(f); err != nil {
		fmt.Fprintln(os.Stderr, "nori:", termtext.Sanitize(err.Error()))
		os.Exit(1)
	}
}

func versionLine(bi *debug.BuildInfo) string {
	if bi == nil {
		return "nori (no build info)"
	}
	vcs := map[string]string{}
	for _, s := range bi.Settings {
		vcs[s.Key] = s.Value
	}
	var details []string
	for _, key := range []string{"vcs.revision", "vcs.time"} {
		if v := vcs[key]; v != "" {
			details = append(details, v)
		}
	}
	if vcs["vcs.modified"] == "true" {
		details = append(details, "dirty")
	}
	line := "nori " + bi.Main.Version
	if len(details) > 0 {
		line += " (" + strings.Join(details, ", ") + ")"
	}
	return line
}

// tokenFileWarning is why the token file at path is exposed to other local
// users, or empty. Dial reports a missing or unreadable file.
func tokenFileWarning(path string) string {
	if path == "" || runtime.GOOS == "windows" {
		return ""
	}
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if perm := fi.Mode().Perm(); perm&0o066 != 0 {
		return fmt.Sprintf("token file %s is readable or writable by group or others (mode %04o); run chmod 600 on it", termtext.Sanitize(path), perm)
	}
	return ""
}

func run(f flags) error {
	if w := tokenFileWarning(f.TokenFile); w != "" {
		fmt.Fprintln(os.Stderr, "nori: warning:", w)
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	c, err := cluster.Dial(ctx, cluster.Config{
		Kubeconfig:  f.Kubeconfig,
		KubeContext: f.Context,
		TokenFile:   f.TokenFile,
		Endpoint:    f.Endpoint,
	})
	cancel()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	r := kinds.Default()
	m, err := ui.New(c, store.New(c, r, time.Now), r, f.Refresh)
	if err != nil {
		return err
	}
	return runTUI(m)
}

// runTUI runs the program with stderr redirected to a log file, and names
// the log on exit when something wrote to it.
func runTUI(m tea.Model) error {
	dir, err := stderrLogDir()
	if err != nil {
		return fmt.Errorf("find the cache directory for the stderr log: %w", err)
	}
	restore, err := redirectStderr(dir)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m).Run()
	if path := restore(); path != "" {
		fmt.Fprintln(os.Stderr, "nori: output written to stderr while the TUI ran is in", termtext.Sanitize(path))
	}
	return err
}
