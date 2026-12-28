package app

import (
	"context"
	"fmt"
	"sync"
)

// Status is a snapshot of a Supervisor's lifecycle.
type Status struct {
	State  State
	Done   bool
	Result *AppError
}

// Supervisor runs startup hooks, spawns components, waits for them or for a
// shutdown request, and then drains within the request timeout. Its zero
// value is ready to use; the same Supervisor must not be started twice.
type Supervisor struct {
	mu      sync.Mutex
	started bool
	stopped bool
	closed  bool
	stopCh  chan struct{}

	state  State
	done   bool
	result *AppError
}

// NewSupervisor returns a Supervisor in the Idle state.
func NewSupervisor() *Supervisor {
	return &Supervisor{stopCh: make(chan struct{})}
}

// Stop requests a graceful shutdown from any goroutine. A Stop before Start
// is recorded and makes the first Start return immediately without running
// hooks or components.
func (s *Supervisor) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	if s.stopCh == nil {
		s.stopCh = make(chan struct{})
	}
	if !s.closed {
		s.closed = true
		close(s.stopCh)
	}
}

// Status reports the current state, whether Start has returned, and the
// result error when one applies. It is safe to call from any goroutine.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{State: s.state, Done: s.done}
	if s.result != nil {
		r := *s.result
		st.Result = &r
	}
	return st
}

// Start validates req, runs hooks and components, waits for a task error or a
// shutdown request (Stop or cancellation of ctx), drains, and returns nil or
// an *AppError. It blocks until the drain phase completes.
func (s *Supervisor) Start(ctx context.Context, req Request) error {
	if err := validate(req); err != nil {
		return err
	}

	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return &AppError{Kind: ErrWiring, Message: "Supervisor.Start called more than once"}
	}
	s.started = true
	if s.stopCh == nil {
		s.stopCh = make(chan struct{})
	}
	if s.stopped && !s.closed {
		s.closed = true
		close(s.stopCh)
	}
	stopCh := s.stopCh
	preStopped := s.stopped
	if !preStopped {
		s.state = Starting
	} else {
		s.state = Done
		s.done = true
	}
	s.mu.Unlock()
	if preStopped {
		return nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for i, hook := range req.Hooks {
		if err := hook(runCtx); err != nil {
			ae := &AppError{
				Kind:    ErrComponent,
				Task:    fmt.Sprintf("hook %d", i),
				Message: err.Error(),
			}
			s.finish(ae)
			return ae
		}
	}

	finished := make(chan struct{})
	defer close(finished)

	shutdown := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-stopCh:
		case <-finished:
			return
		}
		close(shutdown)
	}()

	var startWG sync.WaitGroup
	runGate := make(chan struct{})
	g := NewGroup(runCtx)
	for _, comp := range req.Components {
		comp := comp
		startWG.Add(1)
		g.Go(Task{
			Name: comp.Name,
			Run: func(taskCtx context.Context) error {
				if comp.Start != nil {
					err := comp.Start(taskCtx)
					startWG.Done()
					if err != nil {
						return err
					}
				} else {
					startWG.Done()
				}
				select {
				case <-runGate:
				case <-taskCtx.Done():
					return taskCtx.Err()
				}
				return comp.Run(taskCtx)
			},
		})
	}

	startDone := make(chan struct{})
	go func() {
		startWG.Wait()
		close(startDone)
	}()

	waitCh := make(chan error, 1)
	go func() { waitCh <- g.Wait() }()

	var (
		groupDone bool
		groupErr  error
	)
	startCh := startDone
loop:
	for {
		select {
		case <-startCh:
			s.setState(Running)
			close(runGate)
			startCh = nil
		case <-shutdown:
			break loop
		case err := <-waitCh:
			groupDone = true
			groupErr = err
			break loop
		}
	}

	cancel()
	timer := req.Clock.NewTimer(req.Timeout)
	defer timer.Stop()

	s.setState(Draining)

	var timeoutErr *AppError
	if !groupDone {
		select {
		case err := <-waitCh:
			groupDone = true
			groupErr = err
		case <-timer.Done():
			names := g.remaining()
			timeoutErr = &AppError{
				Kind:    ErrShutdownTimeout,
				Message: "tasks still running: " + joinTasks(names),
			}
		}
	}

	budgetExpired := timeoutErr != nil
	var stopErr *AppError
	for i := len(req.Components) - 1; i >= 0; i-- {
		comp := req.Components[i]
		if comp.Stop == nil {
			continue
		}
		err, timedOut := runStop(comp, timer, budgetExpired)
		if timedOut {
			if timeoutErr == nil {
				timeoutErr = &AppError{
					Kind:    ErrShutdownTimeout,
					Task:    fmt.Sprintf("stop phase %d", i),
					Message: fmt.Sprintf("component %q did not stop in time", comp.Name),
				}
			}
			budgetExpired = true
			continue
		}
		if err != nil && stopErr == nil {
			stopErr = &AppError{Kind: ErrComponent, Task: comp.Name, Message: err.Error()}
		}
	}

	var result *AppError
	switch {
	case groupErr != nil:
		result = asAppError(groupErr)
	case timeoutErr != nil:
		result = timeoutErr
	case stopErr != nil:
		result = stopErr
	}
	s.finish(result)
	if result == nil {
		return nil
	}
	e := *result
	return &e
}

func runStop(comp Component, timer Timer, noBudget bool) (error, bool) {
	stopCtx, cancelStop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- comp.Stop(stopCtx)
	}()
	if noBudget {
		err := <-done
		cancelStop()
		return err, false
	}
	select {
	case err := <-done:
		cancelStop()
		return err, false
	case <-timer.Done():
		cancelStop()
		return nil, true
	}
}

func asAppError(err error) *AppError {
	if ae, ok := err.(*AppError); ok {
		return ae
	}
	return &AppError{Kind: ErrComponent, Message: err.Error()}
}

func (s *Supervisor) setState(state State) {
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
}

func (s *Supervisor) finish(result *AppError) {
	s.mu.Lock()
	s.state = Done
	s.done = true
	s.result = result
	s.mu.Unlock()
}

func validate(req Request) *AppError {
	if req.Timeout <= 0 {
		return &AppError{Kind: ErrWiring, Message: "timeout must be positive"}
	}
	if req.Clock == nil {
		return &AppError{Kind: ErrWiring, Message: "clock is required"}
	}
	seen := make(map[string]bool, len(req.Components))
	for i, comp := range req.Components {
		if comp.Name == "" {
			return &AppError{Kind: ErrWiring, Message: fmt.Sprintf("component %d has an empty name", i)}
		}
		if seen[comp.Name] {
			return &AppError{Kind: ErrWiring, Message: fmt.Sprintf("duplicate component name %q", comp.Name)}
		}
		seen[comp.Name] = true
		if comp.Run == nil {
			return &AppError{Kind: ErrWiring, Message: fmt.Sprintf("component %q has no run phase", comp.Name)}
		}
	}
	return nil
}
