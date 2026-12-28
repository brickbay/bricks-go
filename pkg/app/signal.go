package app

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// Stoppable is a handle that releases a registration or requests a shutdown.
type Stoppable interface {
	Stop()
}

// SignalContext returns a child of parent that is canceled on the first
// SIGINT or SIGTERM. Other signals, including a second SIGINT or SIGTERM, are
// left without special handling. Stop removes the signal registration and is
// safe to call more than once.
func SignalContext(parent context.Context) (context.Context, Stoppable) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	return ctx, stopFunc(stop)
}

type stopFunc func()

func (f stopFunc) Stop() { f() }
