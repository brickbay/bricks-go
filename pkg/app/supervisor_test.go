package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{done: make(chan struct{})}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

func (c *fakeClock) fireAll() {
	c.mu.Lock()
	ts := append([]*fakeTimer(nil), c.timers...)
	c.mu.Unlock()
	for _, t := range ts {
		t.fire()
	}
}

type fakeTimer struct {
	once sync.Once
	done chan struct{}
}

func (t *fakeTimer) fire() { t.once.Do(func() { close(t.done) }) }

func (t *fakeTimer) Done() <-chan struct{} { return t.done }

func (t *fakeTimer) Stop() {}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func baseRequest(components ...Component) Request {
	return Request{Components: components, Timeout: time.Second, Clock: SystemClock{}}
}

func requireAppError(t *testing.T, err error) *AppError {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	var ae *AppError
	if !errors.As(err, &ae) {
		t.Fatalf("error %v is not an *AppError", err)
	}
	return ae
}

func TestSupervisorValidation(t *testing.T) {
	cases := []struct {
		name string
		req  Request
	}{
		{"zero timeout", Request{Timeout: 0, Clock: SystemClock{}}},
		{"negative timeout", Request{Timeout: -time.Second, Clock: SystemClock{}}},
		{"nil clock", Request{Timeout: time.Second}},
		{"empty name", Request{
			Components: []Component{{Name: "", Run: func(context.Context) error { return nil }}},
			Timeout:    time.Second, Clock: SystemClock{},
		}},
		{"duplicate name", Request{
			Components: []Component{
				{Name: "a", Run: func(context.Context) error { return nil }},
				{Name: "a", Run: func(context.Context) error { return nil }},
			},
			Timeout: time.Second, Clock: SystemClock{},
		}},
		{"nil run", Request{
			Components: []Component{{Name: "a"}},
			Timeout:    time.Second, Clock: SystemClock{},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hookRan := false
			tc.req.Hooks = []Hook{func(context.Context) error { hookRan = true; return nil }}
			sup := NewSupervisor()
			ae := requireAppError(t, sup.Start(context.Background(), tc.req))
			if ae.Kind != ErrWiring {
				t.Fatalf("Kind = %v, want ErrWiring", ae.Kind)
			}
			if hookRan {
				t.Fatal("validation failure must run no side effects")
			}
			st := sup.Status()
			if st.State != Idle || st.Done {
				t.Fatalf("Status = %+v, want Idle and not done", st)
			}
		})
	}
}

func TestSupervisorSecondStartRejected(t *testing.T) {
	sup := NewSupervisor()
	req := baseRequest()
	if err := sup.Start(context.Background(), req); err != nil {
		t.Fatalf("first Start = %v", err)
	}
	ae := requireAppError(t, sup.Start(context.Background(), req))
	if ae.Kind != ErrWiring {
		t.Fatalf("Kind = %v, want ErrWiring", ae.Kind)
	}
}

func TestSupervisorStopBeforeStart(t *testing.T) {
	sup := NewSupervisor()
	sup.Stop()

	hookRan := false
	compRan := false
	req := baseRequest(Component{Name: "a", Run: func(context.Context) error { compRan = true; return nil }})
	req.Hooks = []Hook{func(context.Context) error { hookRan = true; return nil }}

	if err := sup.Start(context.Background(), req); err != nil {
		t.Fatalf("Start = %v, want nil", err)
	}
	if hookRan || compRan {
		t.Fatal("pre-stopped Start must not run hooks or components")
	}
	st := sup.Status()
	if st.State != Done || !st.Done || st.Result != nil {
		t.Fatalf("Status = %+v, want Done without result", st)
	}
}

func TestSupervisorHooksRunInOrderBeforeComponents(t *testing.T) {
	sup := NewSupervisor()
	var order []string
	var mu sync.Mutex
	record := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}

	req := baseRequest(Component{Name: "a", Run: func(ctx context.Context) error {
		record("run")
		sup.Stop()
		return nil
	}})
	req.Hooks = []Hook{
		func(context.Context) error { record("hook0"); return nil },
		func(context.Context) error { record("hook1"); return nil },
	}

	if err := sup.Start(context.Background(), req); err != nil {
		t.Fatalf("Start = %v", err)
	}
	want := []string{"hook0", "hook1", "run"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestSupervisorHookErrorStopsBeforeComponents(t *testing.T) {
	sup := NewSupervisor()
	stopRan := false
	req := baseRequest(Component{Name: "a", Run: func(context.Context) error { return nil }, Stop: func(context.Context) error {
		stopRan = true
		return nil
	}})
	req.Hooks = []Hook{
		func(context.Context) error { return nil },
		func(context.Context) error { return errors.New("bad config") },
	}

	ae := requireAppError(t, sup.Start(context.Background(), req))
	if ae.Kind != ErrComponent {
		t.Fatalf("Kind = %v, want ErrComponent", ae.Kind)
	}
	if ae.Task != "hook 1" {
		t.Fatalf("Task = %q, want hook 1", ae.Task)
	}
	if stopRan {
		t.Fatal("no stop phases may run after a hook error")
	}
	st := sup.Status()
	if st.State != Done || !st.Done || st.Result == nil {
		t.Fatalf("Status = %+v, want Done with result", st)
	}
}

func TestSupervisorStartPhaseError(t *testing.T) {
	sup := NewSupervisor()
	runRan := false
	stopRan := false
	req := baseRequest(Component{
		Name:  "a",
		Start: func(context.Context) error { return errors.New("cannot bind") },
		Run:   func(context.Context) error { runRan = true; return nil },
		Stop:  func(context.Context) error { stopRan = true; return nil },
	})

	ae := requireAppError(t, sup.Start(context.Background(), req))
	if ae.Kind != ErrComponent || ae.Task != "a" {
		t.Fatalf("error = %+v, want component a", ae)
	}
	if runRan {
		t.Fatal("run phase must not run after a start phase failure")
	}
	if !stopRan {
		t.Fatal("stop phase must run after a start phase failure")
	}
}

func TestSupervisorStatesAndReverseStopOrder(t *testing.T) {
	sup := NewSupervisor()
	var stops []string
	var mu sync.Mutex
	hookState := State(-1)
	runState := State(-1)
	stopState := State(-1)

	newComp := func(name string) Component {
		return Component{
			Name: name,
			Run: func(ctx context.Context) error {
				mu.Lock()
				runState = sup.Status().State
				mu.Unlock()
				<-ctx.Done()
				return nil
			},
			Stop: func(ctx context.Context) error {
				if ctx.Err() != nil {
					t.Errorf("stop phase %s received a canceled context", name)
				}
				mu.Lock()
				stops = append(stops, name)
				stopState = sup.Status().State
				mu.Unlock()
				return nil
			},
		}
	}

	running := make(chan struct{})
	req := baseRequest(
		Component{Name: "a", Run: func(ctx context.Context) error { <-running; <-ctx.Done(); return nil },
			Stop: newComp("a").Stop},
		newComp("b"),
		Component{Name: "c", Run: func(ctx context.Context) error { <-ctx.Done(); return nil },
			Stop: func(ctx context.Context) error {
				mu.Lock()
				stops = append(stops, "c")
				mu.Unlock()
				return nil
			}},
	)
	req.Hooks = []Hook{func(context.Context) error { hookState = sup.Status().State; return nil }}

	done := make(chan error, 1)
	stopRequested := make(chan struct{})
	go func() {
		<-stopRequested
		sup.Stop()
	}()
	go func() { done <- sup.Start(context.Background(), req) }()

	waitFor(t, "running state", func() bool { return sup.Status().State == Running })
	close(running)
	close(stopRequested)

	if err := <-done; err != nil {
		t.Fatalf("Start = %v, want nil", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if hookState != Starting {
		t.Fatalf("hook state = %v, want Starting", hookState)
	}
	if runState != Running {
		t.Fatalf("run state = %v, want Running", runState)
	}
	if stopState != Draining {
		t.Fatalf("stop state = %v, want Draining", stopState)
	}
	if got := strings.Join(stops, ","); got != "c,b,a" {
		t.Fatalf("stop order = %s, want c,b,a", got)
	}
	st := sup.Status()
	if st.State != Done || !st.Done || st.Result != nil {
		t.Fatalf("Status = %+v, want Done without result", st)
	}
}

func TestSupervisorContextCancelIsGraceful(t *testing.T) {
	sup := NewSupervisor()
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	stopRan := false

	req := baseRequest(Component{
		Name: "worker",
		Run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
		Stop: func(context.Context) error { stopRan = true; return nil },
	})

	done := make(chan error, 1)
	go func() { done <- sup.Start(ctx, req) }()
	<-started
	cancel()

	if err := <-done; err != nil {
		t.Fatalf("Start = %v, want nil", err)
	}
	if !stopRan {
		t.Fatal("stop phase did not run on context cancellation")
	}
}

func TestSupervisorTaskErrorReturnsComponentError(t *testing.T) {
	sup := NewSupervisor()
	stopRan := false
	req := baseRequest(Component{
		Name: "worker",
		Run:  func(context.Context) error { return errors.New("worker died") },
		Stop: func(context.Context) error { stopRan = true; return nil },
	})

	ae := requireAppError(t, sup.Start(context.Background(), req))
	if ae.Kind != ErrComponent {
		t.Fatalf("Kind = %v, want ErrComponent", ae.Kind)
	}
	if ae.Task != "worker" {
		t.Fatalf("Task = %q, want worker", ae.Task)
	}
	if ae.Message != "worker died" {
		t.Fatalf("Message = %q, want worker died", ae.Message)
	}
	if !stopRan {
		t.Fatal("stop phase did not run after task error")
	}
	st := sup.Status()
	if st.State != Done || !st.Done || st.Result == nil || st.Result.Kind != ErrComponent {
		t.Fatalf("Status = %+v, want Done with component result", st)
	}
}

func TestSupervisorShutdownTimeoutOnHungTask(t *testing.T) {
	sup := NewSupervisor()
	started := make(chan struct{})
	stops := 0
	var mu sync.Mutex

	req := baseRequest(
		Component{
			Name: "ok",
			Run:  func(ctx context.Context) error { <-ctx.Done(); return nil },
			Stop: func(context.Context) error {
				mu.Lock()
				stops++
				mu.Unlock()
				return nil
			},
		},
		Component{
			Name: "hung",
			Run: func(ctx context.Context) error {
				close(started)
				<-make(chan struct{})
				return nil
			},
			Stop: func(context.Context) error {
				mu.Lock()
				stops++
				mu.Unlock()
				return nil
			},
		},
	)
	req.Timeout = 50 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- sup.Start(context.Background(), req) }()
	<-started
	sup.Stop()

	ae := requireAppError(t, <-done)
	if ae.Kind != ErrShutdownTimeout {
		t.Fatalf("Kind = %v, want ErrShutdownTimeout", ae.Kind)
	}
	if !strings.Contains(ae.Message, "hung") {
		t.Fatalf("Message = %q, want it to name hung", ae.Message)
	}
	mu.Lock()
	got := stops
	mu.Unlock()
	if got != 2 {
		t.Fatalf("stop phases run = %d, want 2", got)
	}
}

func TestSupervisorShutdownTimeoutOnStopPhase(t *testing.T) {
	sup := NewSupervisor()
	clock := &fakeClock{}
	stopCalls := make(chan string, 2)
	release := make(chan struct{})
	defer close(release)

	req := Request{
		Timeout: time.Second,
		Clock:   clock,
		Components: []Component{
			{
				Name: "first",
				Run:  func(ctx context.Context) error { <-ctx.Done(); return nil },
				Stop: func(context.Context) error {
					stopCalls <- "first"
					return nil
				},
			},
			{
				Name: "second",
				Run:  func(ctx context.Context) error { <-ctx.Done(); return nil },
				Stop: func(ctx context.Context) error {
					stopCalls <- "second"
					<-release
					return nil
				},
			},
		},
	}

	done := make(chan error, 1)
	go func() { done <- sup.Start(context.Background(), req) }()
	waitFor(t, "running state", func() bool { return sup.Status().State == Running })
	sup.Stop()

	if got := <-stopCalls; got != "second" {
		t.Fatalf("first stop = %q, want second", got)
	}
	waitFor(t, "drain timer", func() bool { return clock.count() == 1 })
	clock.fireAll()

	ae := requireAppError(t, <-done)
	if ae.Kind != ErrShutdownTimeout {
		t.Fatalf("Kind = %v, want ErrShutdownTimeout", ae.Kind)
	}
	if ae.Task != "stop phase 1" {
		t.Fatalf("Task = %q, want stop phase 1", ae.Task)
	}
	if !strings.Contains(ae.Message, "second") {
		t.Fatalf("Message = %q, want it to name second", ae.Message)
	}
	select {
	case got := <-stopCalls:
		if got != "first" {
			t.Fatalf("later stop = %q, want first", got)
		}
	case <-time.After(time.Second):
		t.Fatal("earlier stop phase did not run after the budget expired")
	}
}

func TestSupervisorStopPhaseErrorIsComponentError(t *testing.T) {
	sup := NewSupervisor()
	req := baseRequest(Component{
		Name: "worker",
		Run:  func(ctx context.Context) error { <-ctx.Done(); return nil },
		Stop: func(context.Context) error { return errors.New("flush failed") },
	})

	done := make(chan error, 1)
	go func() { done <- sup.Start(context.Background(), req) }()
	waitFor(t, "running state", func() bool { return sup.Status().State == Running })
	sup.Stop()

	ae := requireAppError(t, <-done)
	if ae.Kind != ErrComponent || ae.Task != "worker" {
		t.Fatalf("error = %+v, want component worker", ae)
	}
	if !strings.Contains(ae.Message, "flush failed") {
		t.Fatalf("Message = %q, want flush failed", ae.Message)
	}
}

func TestSupervisorTaskErrorWinsOverStopError(t *testing.T) {
	sup := NewSupervisor()
	req := baseRequest(Component{
		Name: "worker",
		Run:  func(context.Context) error { return errors.New("boom") },
		Stop: func(context.Context) error { return errors.New("flush failed") },
	})

	ae := requireAppError(t, sup.Start(context.Background(), req))
	if ae.Kind != ErrComponent || ae.Task != "worker" || ae.Message != "boom" {
		t.Fatalf("error = %+v, want the task error", ae)
	}
}

func TestSupervisorStatusConcurrent(t *testing.T) {
	sup := NewSupervisor()
	req := baseRequest(Component{
		Name: "worker",
		Run:  func(ctx context.Context) error { <-ctx.Done(); return nil },
	})

	done := make(chan error, 1)
	go func() { done <- sup.Start(context.Background(), req) }()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = sup.Status()
			}
		}()
	}
	wg.Wait()
	waitFor(t, "running state", func() bool { return sup.Status().State == Running })
	sup.Stop()
	if err := <-done; err != nil {
		t.Fatalf("Start = %v", err)
	}
}
