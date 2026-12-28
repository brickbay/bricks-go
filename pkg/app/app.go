// Package app provides process lifecycle primitives for Go programs: signal
// driven cancellation, a run group for concurrent tasks, and a supervisor
// that runs startup hooks, components, and a bounded graceful shutdown.
//
// It uses only the standard library and deliberately does not import the cli
// brick. Wiring cli.Execute together with a Supervisor stays at the app level
// so exactly one owner of SIGINT and SIGTERM remains. The accepted behavior is
// specified in ascii/app/lifecycle.ascii.
package app

import (
	"context"
	"fmt"
	"time"
)

// ErrorKind classifies an AppError.
type ErrorKind int

const (
	// ErrWiring reports an invalid supervisor request or a forbidden call
	// such as a second Start or a Go after Wait.
	ErrWiring ErrorKind = iota
	// ErrComponent reports a failed hook, start phase, run phase, or stop
	// phase, or a task error observed by a run group.
	ErrComponent
	// ErrShutdownTimeout reports that the drain phase exceeded the request
	// timeout before every task or stop phase had finished.
	ErrShutdownTimeout
)

func (k ErrorKind) String() string {
	switch k {
	case ErrWiring:
		return "wiring"
	case ErrComponent:
		return "component"
	case ErrShutdownTimeout:
		return "shutdown timeout"
	}
	return fmt.Sprintf("ErrorKind(%d)", int(k))
}

// AppError is the error type produced by this package. Task is empty when no
// single task, component, or hook position applies.
type AppError struct {
	Kind    ErrorKind
	Task    string
	Message string
}

func (e *AppError) Error() string {
	if e.Task != "" {
		return fmt.Sprintf("%s: %s: %s", e.Kind, e.Task, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

// State reports where a Supervisor is in its lifecycle.
type State int

const (
	// Idle is the state before the first Start call.
	Idle State = iota
	// Starting is the state while hooks run and components start.
	Starting
	// Running is the state after every component has completed its start
	// phase.
	Running
	// Draining is the state while tasks stop and stop phases run.
	Draining
	// Done is the state after Start has returned, or after a start hook
	// failed.
	Done
)

func (s State) String() string {
	switch s {
	case Idle:
		return "idle"
	case Starting:
		return "starting"
	case Running:
		return "running"
	case Draining:
		return "draining"
	case Done:
		return "done"
	}
	return fmt.Sprintf("State(%d)", int(s))
}

// Hook runs once during the start phase, in definition order, before any
// component is spawned.
type Hook func(ctx context.Context) error

// Component is one supervised part of a program. Name must be non-empty and
// unique within a request, Run is required, and Start and Stop are optional.
type Component struct {
	Name  string
	Start func(ctx context.Context) error
	Run   func(ctx context.Context) error
	Stop  func(ctx context.Context) error
}

// Task is one goroutine managed by a Group.
type Task struct {
	Name string
	Run  func(ctx context.Context) error
}

// Request configures one Supervisor.Start call. Timeout must be positive and
// Clock must be non-nil.
type Request struct {
	Hooks      []Hook
	Components []Component
	Timeout    time.Duration
	Clock      Clock
}

// Timer is a one-shot deadline handle. Done becomes ready once the duration
// elapses; Stop releases the handle without firing.
type Timer interface {
	Done() <-chan struct{}
	Stop()
}

// Clock supplies timers for the shutdown deadline. SystemClock is the
// production implementation; tests may supply a controlled one.
type Clock interface {
	NewTimer(d time.Duration) Timer
}

// SystemClock is the real-time Clock backed by the standard library timer.
type SystemClock struct{}

// NewTimer implements Clock.
func (SystemClock) NewTimer(d time.Duration) Timer {
	rt := &systemTimer{done: make(chan struct{})}
	rt.timer = time.AfterFunc(d, func() { close(rt.done) })
	return rt
}

type systemTimer struct {
	done  chan struct{}
	timer *time.Timer
}

func (t *systemTimer) Done() <-chan struct{} { return t.done }

func (t *systemTimer) Stop() { t.timer.Stop() }
