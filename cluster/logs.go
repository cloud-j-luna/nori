package cluster

import (
	"io"
	"sync"

	"github.com/go-logr/logr"
	"google.golang.org/grpc/grpclog"
	"k8s.io/klog/v2"
)

var quietOnce sync.Once

// quietClientLibraries stops client-go and gRPC from writing to stderr, where
// a dying port-forward's errors would print over the TUI. Failures reach the
// operator through Monitor instead. client-go's unhandled-error handlers log
// through klog, so discarding klog covers them.
func quietClientLibraries() {
	quietOnce.Do(func() {
		klog.SetLogger(logr.Discard())
		grpclog.SetLoggerV2(grpclog.NewLoggerV2(io.Discard, io.Discard, io.Discard))
	})
}
