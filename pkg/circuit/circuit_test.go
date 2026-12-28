package circuit_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/circuit"
)

var errBoom = errors.New("boom")

type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	calls int
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(0, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) Calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func mustNew(t *testing.T, policy circuit.Policy) *circuit.Breaker {
	t.Helper()
	b, err := circuit.New(policy)
	if err != nil {
		t.Fatalf("New returned %v, want nil", err)
	}
	return b
}

func TestZeroPolicyTripAndProbe(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{Clock: clock})
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("initial state = %v, want closed", got)
	}
	if err := b.Do(func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("first Do error = %v, want %v", err, errBoom)
	}
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after one failure = %v, want open", got)
	}
	var ran bool
	if err := b.Do(func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("second Do error = %v, want nil", err)
	}
	if !ran {
		t.Fatalf("second Do did not call operation")
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after probe success = %v, want closed", got)
	}
}

func TestNewInvalidPolicy(t *testing.T) {
	tests := []struct {
		name  string
		field string
		build func(*circuit.Policy)
	}{
		{"negative failure threshold", "failure_threshold", func(p *circuit.Policy) { p.FailureThreshold = -1 }},
		{"negative success threshold", "success_threshold", func(p *circuit.Policy) { p.SuccessThreshold = -1 }},
		{"negative open timeout", "open_timeout", func(p *circuit.Policy) { p.OpenTimeout = -time.Nanosecond }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newFakeClock()
			var policy circuit.Policy
			test.build(&policy)
			policy.Clock = clock
			b, err := circuit.New(policy)
			if b != nil {
				t.Fatalf("New returned breaker %v, want nil", b)
			}
			if !errors.Is(err, circuit.ErrInvalidPolicy) {
				t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
			}
			if errors.Is(err, circuit.ErrOpen) {
				t.Fatalf("New error %v must not be ErrOpen", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("New error %q does not name field %q", err.Error(), test.field)
			}
			if clock.Calls() != 0 {
				t.Fatalf("clock calls = %d, want 0", clock.Calls())
			}
		})
	}
}

func TestValidationChecksFieldsInOrder(t *testing.T) {
	_, err := circuit.New(circuit.Policy{
		FailureThreshold: -1,
		SuccessThreshold: -1,
		OpenTimeout:      -time.Second,
	})
	if !errors.Is(err, circuit.ErrInvalidPolicy) {
		t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
	}
	if !strings.Contains(err.Error(), "failure_threshold") {
		t.Fatalf("New error %q does not report failure_threshold first", err.Error())
	}
	if strings.Contains(err.Error(), "success_threshold") || strings.Contains(err.Error(), "open_timeout") {
		t.Fatalf("New error %q reports more than the first rejected field", err.Error())
	}
}

func TestBreakersShareNoState(t *testing.T) {
	clock := newFakeClock()
	policy := circuit.Policy{FailureThreshold: 1, Clock: clock}
	first := mustNew(t, policy)
	second := mustNew(t, policy)
	if err := first.Do(func() error { return errBoom }); err == nil {
		t.Fatalf("first Do error = nil, want failure")
	}
	if got := first.State(); got != circuit.StateOpen {
		t.Fatalf("first state = %v, want open", got)
	}
	if got := second.State(); got != circuit.StateClosed {
		t.Fatalf("second state = %v, want closed", got)
	}
	if err := second.Do(func() error { return nil }); err != nil {
		t.Fatalf("second Do error = %v, want nil", err)
	}
}

func TestClosedSuccessResetsFailureCount(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 2, Clock: clock})
	steps := []error{errBoom, nil, errBoom}
	for n, want := range steps {
		err := b.Do(func() error { return want })
		if !errors.Is(err, want) {
			t.Fatalf("step %d error = %v, want %v", n, err, want)
		}
		if got := b.State(); got != circuit.StateClosed {
			t.Fatalf("step %d state = %v, want closed", n, got)
		}
	}
	if err := b.Do(func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("final Do error = %v, want %v", err, errBoom)
	}
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after second consecutive failure = %v, want open", got)
	}
}

func TestClockIsConsultedOnlyWhenNeeded(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 2, OpenTimeout: 10 * time.Second, Clock: clock})
	if clock.Calls() != 0 {
		t.Fatalf("clock calls after New = %d, want 0", clock.Calls())
	}
	_ = b.Do(func() error { return nil })
	_ = b.Do(func() error { return errBoom })
	if clock.Calls() != 0 {
		t.Fatalf("clock calls after closed success and below-threshold failure = %d, want 0", clock.Calls())
	}
	_ = b.Do(func() error { return errBoom })
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state = %v, want open", got)
	}
	if clock.Calls() != 1 {
		t.Fatalf("clock calls after opening = %d, want 1", clock.Calls())
	}
}

func TestOpenRejectsBeforeCooldown(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: 10 * time.Second, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state = %v, want open", got)
	}

	clock.Advance(9 * time.Second)
	callsBefore := clock.Calls()
	ran := false
	err := b.Do(func() error {
		ran = true
		return nil
	})
	if !errors.Is(err, circuit.ErrOpen) {
		t.Fatalf("Do before cooldown error = %v, want ErrOpen", err)
	}
	if errors.Is(err, circuit.ErrInvalidPolicy) {
		t.Fatalf("open error %v must not be ErrInvalidPolicy", err)
	}
	if ran {
		t.Fatalf("Do before cooldown called operation")
	}
	if got := clock.Calls() - callsBefore; got != 1 {
		t.Fatalf("clock calls for rejected open call = %d, want 1", got)
	}

	clock.Advance(time.Second)
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("Do at exact cooldown error = %v, want nil", err)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state = %v, want closed", got)
	}
}

func TestStateDoesNotAdvanceCooldown(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: 10 * time.Second, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	clock.Advance(time.Hour)
	callsBefore := clock.Calls()
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after elapsed cooldown = %v, want open", got)
	}
	if clock.Calls() != callsBefore {
		t.Fatalf("State consulted the clock")
	}
	var stateInProbe circuit.State
	if err := b.Do(func() error {
		stateInProbe = b.State()
		return nil
	}); err != nil {
		t.Fatalf("Do as probe error = %v, want nil", err)
	}
	if stateInProbe != circuit.StateHalfOpen {
		t.Fatalf("state during probe = %v, want half-open", stateInProbe)
	}
}

func TestProbeFailureReopens(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: 10 * time.Second, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	clock.Advance(10 * time.Second)
	callsBefore := clock.Calls()
	if err := b.Do(func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("probe error = %v, want %v", err, errBoom)
	}
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after failed probe = %v, want open", got)
	}
	if got := clock.Calls() - callsBefore; got != 2 {
		t.Fatalf("clock calls for failed probe = %d, want 2 (cooldown check and timestamp)", got)
	}

	clock.Advance(9 * time.Second)
	if err := b.Do(func() error { return nil }); !errors.Is(err, circuit.ErrOpen) {
		t.Fatalf("Do 9s after reopen error = %v, want ErrOpen", err)
	}
	clock.Advance(time.Second)
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("Do 10s after reopen error = %v, want nil", err)
	}
}

func TestHalfOpenSuccessThreshold(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{
		FailureThreshold: 2,
		SuccessThreshold: 2,
		OpenTimeout:      10 * time.Second,
		Clock:            clock,
	})
	_ = b.Do(func() error { return errBoom })
	_ = b.Do(func() error { return errBoom })
	clock.Advance(10 * time.Second)

	callsBefore := clock.Calls()
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("first probe error = %v, want nil", err)
	}
	if got := clock.Calls() - callsBefore; got != 1 {
		t.Fatalf("clock calls for probe success = %d, want 1 (the cooldown check only)", got)
	}
	if got := b.State(); got != circuit.StateHalfOpen {
		t.Fatalf("state after first probe success = %v, want half-open", got)
	}
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("second probe error = %v, want nil", err)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after second probe success = %v, want closed", got)
	}
	if err := b.Do(func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("failure error = %v, want %v", err, errBoom)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after one failure post-close = %v, want closed (counters reset)", got)
	}
}

func TestProbeInFlightRejectsConcurrentCall(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: time.Second, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	clock.Advance(time.Second)

	entered := make(chan struct{})
	release := make(chan struct{})
	probeDone := make(chan error, 1)
	go func() {
		probeDone <- b.Do(func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	for n := 0; n < 5; n++ {
		ran := false
		err := b.Do(func() error {
			ran = true
			return nil
		})
		if !errors.Is(err, circuit.ErrOpen) {
			t.Fatalf("concurrent call %d error = %v, want ErrOpen", n, err)
		}
		if ran {
			t.Fatalf("concurrent call %d called operation", n)
		}
	}
	close(release)
	if err := <-probeDone; err != nil {
		t.Fatalf("probe error = %v, want nil", err)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after probe success = %v, want closed", got)
	}
}

func TestProbeInFlightRejectsWithSuccessThreshold(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{
		FailureThreshold: 1,
		SuccessThreshold: 2,
		OpenTimeout:      time.Second,
		Clock:            clock,
	})
	_ = b.Do(func() error { return errBoom })
	clock.Advance(time.Second)

	entered := make(chan struct{})
	release := make(chan struct{})
	probeDone := make(chan error, 1)
	go func() {
		probeDone <- b.Do(func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	if err := b.Do(func() error { return nil }); !errors.Is(err, circuit.ErrOpen) {
		t.Fatalf("call during first probe error = %v, want ErrOpen", err)
	}
	close(release)
	if err := <-probeDone; err != nil {
		t.Fatalf("first probe error = %v, want nil", err)
	}
	if got := b.State(); got != circuit.StateHalfOpen {
		t.Fatalf("state after first probe success = %v, want half-open", got)
	}
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("second probe error = %v, want nil", err)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after second probe success = %v, want closed", got)
	}
}

func TestOperationMayReenterBreaker(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{Clock: clock})
	err := b.Do(func() error {
		if got := b.State(); got != circuit.StateClosed {
			return fmt.Errorf("state inside operation = %v, want closed", got)
		}
		return b.Do(func() error { return nil })
	})
	if err != nil {
		t.Fatalf("reentrant Do error = %v, want nil", err)
	}

	open := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: time.Second, Clock: clock})
	_ = open.Do(func() error { return errBoom })
	clock.Advance(time.Second)
	var inner error
	if err := open.Do(func() error {
		inner = open.Do(func() error { return nil })
		return nil
	}); err != nil {
		t.Fatalf("outer probe error = %v, want nil", err)
	}
	if !errors.Is(inner, circuit.ErrOpen) {
		t.Fatalf("inner Do during probe error = %v, want ErrOpen", inner)
	}
}

func TestNilOperationPanics(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{Clock: clock})
	defer func() {
		got := recover()
		if got == nil {
			t.Fatalf("Do(nil) did not panic")
		}
		if !strings.Contains(fmt.Sprint(got), "operation") {
			t.Fatalf("panic value %v does not name operation", got)
		}
		if b.State() != circuit.StateClosed {
			t.Fatalf("state = %v, want closed", b.State())
		}
		if clock.Calls() != 0 {
			t.Fatalf("clock calls = %d, want 0", clock.Calls())
		}
	}()
	_ = b.Do(nil)
}

func TestPanicPropagatesAndReleasesProbe(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: time.Second, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	clock.Advance(time.Second)

	func() {
		defer func() {
			if got := recover(); got != "kaboom" {
				t.Fatalf("recovered %v, want kaboom", got)
			}
		}()
		_ = b.Do(func() error { panic("kaboom") })
	}()
	if got := b.State(); got != circuit.StateHalfOpen {
		t.Fatalf("state after probe panic = %v, want half-open", got)
	}
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("Do after probe panic error = %v, want nil (probe slot released)", err)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after replacement probe success = %v, want closed", got)
	}
}

func TestClosedPanicDoesNotCountAsFailure(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 2, Clock: clock})
	_ = b.Do(func() error { return errBoom })
	func() {
		defer func() { _ = recover() }()
		_ = b.Do(func() error { panic("kaboom") })
	}()
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state after panic = %v, want closed", got)
	}
	if clock.Calls() != 0 {
		t.Fatalf("clock calls after closed panic = %d, want 0", clock.Calls())
	}
	_ = b.Do(func() error { return errBoom })
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after second real failure = %v, want open", got)
	}
}

func TestClosedOutcomeAfterTransitionIsIgnored(t *testing.T) {
	clock := newFakeClock()
	b := mustNew(t, circuit.Policy{FailureThreshold: 1, OpenTimeout: 10 * time.Second, Clock: clock})

	entered := make(chan struct{})
	release := make(chan struct{})
	lateDone := make(chan error, 1)
	go func() {
		lateDone <- b.Do(func() error {
			close(entered)
			<-release
			return errBoom
		})
	}()
	<-entered

	if err := b.Do(func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("trip error = %v, want %v", err, errBoom)
	}
	if got := b.State(); got != circuit.StateOpen {
		t.Fatalf("state after trip = %v, want open", got)
	}
	clock.Advance(5 * time.Second)
	close(release)
	if err := <-lateDone; !errors.Is(err, errBoom) {
		t.Fatalf("late call error = %v, want %v", err, errBoom)
	}

	clock.Advance(5 * time.Second)
	var ran bool
	if err := b.Do(func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("Do at original cooldown error = %v, want nil (late failure must not move timestamp)", err)
	}
	if !ran {
		t.Fatalf("Do at original cooldown did not call operation")
	}
}

func TestStateString(t *testing.T) {
	tests := []struct {
		state circuit.State
		want  string
	}{
		{circuit.StateClosed, "closed"},
		{circuit.StateOpen, "open"},
		{circuit.StateHalfOpen, "half-open"},
		{circuit.State(99), "State(99)"},
	}
	for _, test := range tests {
		if got := test.state.String(); got != test.want {
			t.Fatalf("State(%d).String() = %q, want %q", int(test.state), got, test.want)
		}
	}
}

func TestDefaultClockIsSafeForConcurrentCalls(t *testing.T) {
	b := mustNew(t, circuit.Policy{FailureThreshold: 100, OpenTimeout: time.Millisecond})
	var wg sync.WaitGroup
	var successes atomic.Int64
	for n := 0; n < 20; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := b.Do(func() error { return nil }); err == nil {
					successes.Add(1)
				}
				_ = b.State()
			}
		}()
	}
	wg.Wait()
	if got := successes.Load(); got != 1000 {
		t.Fatalf("successful calls = %d, want 1000", got)
	}
	if got := b.State(); got != circuit.StateClosed {
		t.Fatalf("state = %v, want closed", got)
	}
}
