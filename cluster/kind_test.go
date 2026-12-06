//go:build kind

package cluster

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"golang.org/x/sys/unix"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/cloud-j-luna/nori/cluster/upstream/portforward"
)

func dialKind(t *testing.T) *Clients {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Dial(ctx, Config{Kubeconfig: filepath.Join(home, ".kube", "config"), Context: "kind-kind"})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return c
}

func actorNames(ctx context.Context, t *testing.T, control ateapi.ControlClient) []string {
	t.Helper()
	var names []string
	req := &ateapi.ListActorsRequest{Options: &ateapi.ListOptions{}}
	for {
		resp, err := control.ListActors(ctx, req)
		if err != nil {
			t.Fatalf("ListActors: %v", err)
		}
		for _, a := range resp.GetActors() {
			names = append(names, a.GetMetadata().GetName())
		}
		if resp.GetNextPageToken() == "" {
			return names
		}
		req.Options.PageToken = resp.GetNextPageToken()
	}
}

func TestKindDial(t *testing.T) {
	c := dialKind(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if got, want := c.Identity.String(), "ate-client (shared SA)"; got != want {
		t.Errorf("Identity = %q, want %q", got, want)
	}

	names := actorNames(ctx, t, c.Control)
	for _, want := range []string{"luna", "mars", "orion", "atlas"} {
		if !slices.Contains(names, want) {
			t.Errorf("actors %v missing %q", names, want)
		}
	}

	pools, err := c.Ate.AteV1().WorkerPools("").List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list WorkerPools: %v", err)
	}
	var poolNames []string
	for _, p := range pools.Items {
		poolNames = append(poolNames, p.Name)
	}
	if !slices.Contains(poolNames, "opencode-workers") {
		t.Errorf("WorkerPools %v missing opencode-workers", poolNames)
	}
}

// captureStderr redirects file descriptor 2, so writes through any logger
// that captured os.Stderr at init are caught too.
func captureStderr(t *testing.T) func() string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := unix.Dup(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Dup2(int(f.Fd()), 2); err != nil {
		t.Fatal(err)
	}
	restore := sync.OnceFunc(func() {
		_ = unix.Dup2(saved, 2)
		_ = unix.Close(saved)
	})
	t.Cleanup(restore)
	return func() string {
		restore()
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestKindRecoversFromDeadPortForward(t *testing.T) {
	stderr := captureStderr(t)
	c := dialKind(t)
	list := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := c.Control.ListActors(ctx, &ateapi.ListActorsRequest{})
		c.Monitor.Observe(ATEAPI, "actors", err, time.Now())
		return err
	}
	if err := list(); err != nil {
		t.Fatalf("ListActors before: %v", err)
	}

	c.fwd.mu.Lock()
	dead := c.fwd.port
	c.fwd.stop()
	c.fwd.mu.Unlock()

	deadline := time.Now().Add(30 * time.Second)
	for {
		err := list()
		if _, ok := c.Monitor.State(ATEAPI).(Live); ok && err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not Live 30s after the port-forward died: %#v", c.Monitor.State(ATEAPI))
		}
		time.Sleep(200 * time.Millisecond)
	}
	c.fwd.mu.Lock()
	port := c.fwd.port
	c.fwd.mu.Unlock()
	if port == dead {
		t.Fatalf("still on dead local port %d", dead)
	}
	if got := stderr(); got != "" {
		t.Fatalf("client libraries wrote to the terminal:\n%s", got)
	}
}

func TestKindForwardErrorsStayOffTerminal(t *testing.T) {
	stderr := captureStderr(t)
	dialKind(t)
	home, _ := os.UserHomeDir()
	restCfg, _, err := loadKubeconfig(filepath.Join(home, ".kube", "config"), "kind-kind")
	if err != nil {
		t.Fatal(err)
	}
	kube, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	port, stop, err := portforward.ServicePodPortForward(ctx, restCfg, kube, systemNamespace, apiServiceName, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	conn, err := dialLocal(ctx, port)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("x"))
	_, _ = conn.Read(make([]byte, 1))
	_ = conn.Close()
	deadline := time.Now().Add(10 * time.Second)
	for {
		probe, err := dialLocal(ctx, port)
		if err != nil {
			break
		}
		_ = probe.Close()
		if time.Now().After(deadline) {
			t.Fatal("forward to a closed pod port never died")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := stderr(); got != "" {
		t.Fatalf("client libraries wrote to the terminal:\n%s", got)
	}
}
