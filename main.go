package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/cloud-j-luna/nori/cluster"
	"github.com/cloud-j-luna/nori/kinds"
	"github.com/cloud-j-luna/nori/store"
	"github.com/cloud-j-luna/nori/ui"
)

// dialTimeout bounds connecting before the first screen: the trust bundle,
// the token mint, and the port-forward.
const dialTimeout = 30 * time.Second

type Flags struct {
	Kubeconfig string
	Context    string
	Refresh    time.Duration
	TokenFile  string
	Endpoint   string
	Version    bool
}

func parseFlags(args []string) (Flags, error) {
	var f Flags
	fs := flag.NewFlagSet("nori", flag.ContinueOnError)
	fs.StringVar(&f.Kubeconfig, "kubeconfig", "", "path to the kubeconfig file (default: $KUBECONFIG or ~/.kube/config)")
	fs.StringVar(&f.Context, "context", "", "kubeconfig context to use (required)")
	fs.DurationVar(&f.Refresh, "refresh", 2*time.Second, "refresh interval")
	fs.StringVar(&f.TokenFile, "token-file", "", "bearer token file for ateapi, re-read on every call (default: mint a token for the ate-client ServiceAccount)")
	fs.StringVar(&f.Endpoint, "endpoint", "", "dial ateapi at this address instead of port-forwarding")
	fs.BoolVar(&f.Version, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return Flags{}, err
	}
	if f.Version {
		return f, nil
	}
	if f.Context == "" {
		return Flags{}, errors.New("--context is required; nori never falls back to the kubeconfig's current context")
	}
	if f.Refresh <= 0 {
		return Flags{}, errors.New("--refresh must be positive")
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
		fmt.Fprintln(os.Stderr, "nori:", err)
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

func run(f Flags) error {
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	c, err := cluster.Dial(ctx, cluster.Config{
		Kubeconfig: f.Kubeconfig,
		Context:    f.Context,
		TokenFile:  f.TokenFile,
		Endpoint:   f.Endpoint,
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
	_, err = tea.NewProgram(m).Run()
	return err
}
