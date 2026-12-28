//go:build unix

package app

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestSignalContextCancelsOnSignal(t *testing.T) {
	ctx, stop := SignalContext(context.Background())
	defer stop.Stop()

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("kill: %v", err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("context was not canceled by SIGINT")
	}
	if stop != nil {
		stop.Stop()
	}
}
