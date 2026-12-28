package ratelimit_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/ratelimit"
)

var errWait = errors.New("wait failed")

type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	calls int
	panic bool
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(0, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.panic {
		panic("clock boom")
	}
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

func mustNew(t *testing.T, policy ratelimit.Policy) *ratelimit.Limiter {
	t.Helper()
	l, err := ratelimit.New(policy)
	if err != nil {
		t.Fatalf("New returned %v, want nil", err)
	}
	return l
}

func TestZeroPolicyAdmitsOnce(t *testing.T) {
	clock := newFakeClock()
	l := mustNew(t, ratelimit.Policy{Clock: clock})
	if clock.Calls() != 0 {
		t.Fatalf("clock calls after New = %d, want 0", clock.Calls())
	}
	if !l.Allow() {
		t.Fatalf("first Allow = false, want true")
	}
	if l.Allow() {
		t.Fatalf("second Allow = true, want false")
	}
	if got := clock.Calls(); got != 2 {
		t.Fatalf("clock calls after two Allows = %d, want 2", got)
	}
	clock.Advance(time.Second)
	if !l.Allow() {
		t.Fatalf("Allow after one interval = false, want true")
	}
}

func TestNewInvalidPolicy(t *testing.T) {
	tests := []struct {
		name  string
		field string
		build func(*ratelimit.Policy)
	}{
		{"negative limit", "limit", func(p *ratelimit.Policy) { p.Limit = -1 }},
		{"negative interval", "interval", func(p *ratelimit.Policy) { p.Interval = -time.Nanosecond }},
		{"negative burst", "burst", func(p *ratelimit.Policy) { p.Burst = -1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newFakeClock()
			waitCalls := 0
			var policy ratelimit.Policy
			test.build(&policy)
			policy.Clock = clock
			policy.Wait = func(context.Context, time.Duration) error {
				waitCalls++
				return nil
			}
			l, err := ratelimit.New(policy)
			if l != nil {
				t.Fatalf("New returned limiter %v, want nil", l)
			}
			if !errors.Is(err, ratelimit.ErrInvalidPolicy) {
				t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("New error %q does not name field %q", err.Error(), test.field)
			}
			if clock.Calls() != 0 || waitCalls != 0 {
				t.Fatalf("calls = clock %d, wait %d, want 0", clock.Calls(), waitCalls)
			}
		})
	}
}

func TestValidationChecksFieldsInOrder(t *testing.T) {
	_, err := ratelimit.New(ratelimit.Policy{
		Limit:    -1,
		Interval: -time.Second,
		Burst:    -1,
	})
	if !errors.Is(err, ratelimit.ErrInvalidPolicy) {
		t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Fatalf("New error %q does not report limit first", err.Error())
	}
	if strings.Contains(err.Error(), "interval") || strings.Contains(err.Error(), "burst") {
		t.Fatalf("New error %q reports more than the first rejected field", err.Error())
	}
}

func TestLimitersShareNoState(t *testing.T) {
	clock := newFakeClock()
	policy := ratelimit.Policy{Clock: clock}
	first := mustNew(t, policy)
	second := mustNew(t, policy)
	if !first.Allow() {
		t.Fatalf("first Allow on first limiter = false, want true")
	}
	if first.Allow() {
		t.Fatalf("second Allow on first limiter = true, want false")
	}
	if !second.Allow() {
		t.Fatalf("first Allow on second limiter = false, want true")
	}
}

func TestZeroBurstUsesLimit(t *testing.T) {
	clock := newFakeClock()
	l := mustNew(t, ratelimit.Policy{Limit: 3, Interval: time.Second, Clock: clock})
	for n := 0; n < 3; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t0 = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 4 at t0 = true, want false")
	}
	clock.Advance(time.Second)
	for n := 0; n < 3; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t1 = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 4 at t1 = true, want false")
	}
}

func TestBurstRefillBatches(t *testing.T) {
	clock := newFakeClock()
	var waits []time.Duration
	waitFn := func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		clock.Advance(delay)
		return nil
	}
	l := mustNew(t, ratelimit.Policy{
		Limit:    2,
		Interval: time.Second,
		Burst:    3,
		Clock:    clock,
		Wait:     waitFn,
	})
	for n := 0; n < 3; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t0 = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 4 at t0 = true, want false")
	}
	clock.Advance(500 * time.Millisecond)
	if l.Allow() {
		t.Fatalf("Allow at t0+0.5s = true, want false")
	}
	callsBefore := clock.Calls()
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
	if len(waits) != 1 || waits[0] != 500*time.Millisecond {
		t.Fatalf("waits = %v, want [500ms]", waits)
	}
	if got := clock.Calls() - callsBefore; got != 2 {
		t.Fatalf("clock calls during Wait = %d, want 2 (one rejected check, one admitted check)", got)
	}
	if !l.Allow() {
		t.Fatalf("Allow after refill = false, want true (one token remains)")
	}
	if l.Allow() {
		t.Fatalf("Allow after refill = true, want false")
	}
}

func TestBurstSmallerThanLimit(t *testing.T) {
	clock := newFakeClock()
	l := mustNew(t, ratelimit.Policy{
		Limit:    5,
		Interval: time.Second,
		Burst:    2,
		Clock:    clock,
	})
	for n := 0; n < 2; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t0 = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 3 at t0 = true, want false")
	}
	clock.Advance(time.Second)
	for n := 0; n < 2; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t1 = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 3 at t1 = true, want false (batch capped at burst)")
	}
}

func TestSaturationDiscardsProgress(t *testing.T) {
	clock := newFakeClock()
	var waits []time.Duration
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: time.Second,
		Burst:    2,
		Clock:    clock,
		Wait: func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			clock.Advance(delay)
			return nil
		},
	})
	for n := 0; n < 2; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t0 = false, want true", n)
		}
	}
	clock.Advance(10 * time.Second)
	for n := 0; n < 2; n++ {
		if !l.Allow() {
			t.Fatalf("Allow %d at t0+10s = false, want true", n)
		}
	}
	if l.Allow() {
		t.Fatalf("Allow 3 at t0+10s = true, want false")
	}
	clock.Advance(500 * time.Millisecond)
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
	if len(waits) != 1 || waits[0] != 500*time.Millisecond {
		t.Fatalf("waits = %v, want [500ms] (progress reset by saturation)", waits)
	}
}

func TestWaitConsumesAvailableTokenWithoutWait(t *testing.T) {
	clock := newFakeClock()
	waitCalls := 0
	l := mustNew(t, ratelimit.Policy{
		Clock: clock,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
	})
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
	if waitCalls != 0 {
		t.Fatalf("wait calls = %d, want 0", waitCalls)
	}
	if got := clock.Calls(); got != 1 {
		t.Fatalf("clock calls = %d, want 1", got)
	}
	if l.Allow() {
		t.Fatalf("Allow after Wait = true, want false (Wait consumed the token)")
	}
}

func TestWaitPreCanceled(t *testing.T) {
	clock := newFakeClock()
	waitCalls := 0
	l := mustNew(t, ratelimit.Policy{
		Clock: clock,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
	if clock.Calls() != 0 || waitCalls != 0 {
		t.Fatalf("calls = clock %d, wait %d, want 0", clock.Calls(), waitCalls)
	}
	if !l.Allow() {
		t.Fatalf("Allow after canceled Wait = false, want true (token preserved)")
	}
}

func TestWaitReturnsCallbackFaultUnchanged(t *testing.T) {
	clock := newFakeClock()
	waitCalls := 0
	var delay time.Duration
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: 10 * time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(_ context.Context, d time.Duration) error {
			waitCalls++
			delay = d
			return errWait
		},
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := l.Wait(context.Background()); !errors.Is(err, errWait) {
		t.Fatalf("Wait error = %v, want %v", err, errWait)
	}
	if waitCalls != 1 || delay != 10*time.Second {
		t.Fatalf("wait calls = %d, delay = %v, want 1 and 10s", waitCalls, delay)
	}
	if l.Allow() {
		t.Fatalf("Allow before refill = true, want false")
	}
	clock.Advance(10 * time.Second)
	if !l.Allow() {
		t.Fatalf("Allow after refill = false, want true (failed Wait consumed no token)")
	}
}

func TestWaitCanceledDuringWait(t *testing.T) {
	clock := newFakeClock()
	ctx, cancel := context.WithCancel(context.Background())
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: 10 * time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		},
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
	if l.Allow() {
		t.Fatalf("Allow without refill = true, want false")
	}
	clock.Advance(10 * time.Second)
	if !l.Allow() {
		t.Fatalf("Allow after refill = false, want true")
	}
}

func TestWaitCanceledAfterWait(t *testing.T) {
	clock := newFakeClock()
	ctx, cancel := context.WithCancel(context.Background())
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: 10 * time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(_ context.Context, d time.Duration) error {
			clock.Advance(d)
			cancel()
			return nil
		},
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
	if !l.Allow() {
		t.Fatalf("Allow after canceled Wait = false, want true (refilled token not consumed)")
	}
}

func TestWaitLoopsUntilToken(t *testing.T) {
	clock := newFakeClock()
	var waits []time.Duration
	calls := 0
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: 10 * time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			calls++
			if calls == 2 {
				clock.Advance(d)
			}
			return nil
		},
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
	if len(waits) != 2 || waits[0] != 10*time.Second || waits[1] != 10*time.Second {
		t.Fatalf("waits = %v, want [10s 10s]", waits)
	}
	if got := clock.Calls(); got != 4 {
		t.Fatalf("clock calls = %d, want 4 (Allow plus three admission checks)", got)
	}
}

func TestWaitCallbackMayUseLimiter(t *testing.T) {
	clock := newFakeClock()
	var lRef *ratelimit.Limiter
	lRef = mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(_ context.Context, d time.Duration) error {
			if lRef.Allow() {
				return errors.New("callback unexpectedly got a token")
			}
			clock.Advance(d)
			return nil
		},
	})
	if !lRef.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := lRef.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
}

func TestWaitNilContextPanics(t *testing.T) {
	clock := newFakeClock()
	waitCalls := 0
	l := mustNew(t, ratelimit.Policy{
		Clock: clock,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
	})
	defer func() {
		got := recover()
		if got == nil {
			t.Fatalf("Wait(nil) did not panic")
		}
		if !strings.Contains(fmt.Sprint(got), "ctx") {
			t.Fatalf("panic value %v does not name ctx", got)
		}
		if clock.Calls() != 0 || waitCalls != 0 {
			t.Fatalf("calls = clock %d, wait %d, want 0", clock.Calls(), waitCalls)
		}
		if !l.Allow() {
			t.Fatalf("token was consumed by panicking Wait")
		}
	}()
	_ = l.Wait(nil)
}

func TestWaitCallbackPanicPropagates(t *testing.T) {
	clock := newFakeClock()
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: time.Second,
		Burst:    1,
		Clock:    clock,
		Wait: func(context.Context, time.Duration) error {
			panic("wait boom")
		},
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	defer func() {
		if got := recover(); got != "wait boom" {
			t.Fatalf("recovered %v, want wait boom", got)
		}
	}()
	_ = l.Wait(context.Background())
}

func TestClockPanicPropagates(t *testing.T) {
	clock := newFakeClock()
	clock.panic = true
	l := mustNew(t, ratelimit.Policy{Clock: clock})
	defer func() {
		if got := recover(); got != "clock boom" {
			t.Fatalf("recovered %v, want clock boom", got)
		}
	}()
	_ = l.Allow()
}

func TestDefaultWait(t *testing.T) {
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: 5 * time.Millisecond,
		Burst:    1,
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("Wait error = %v, want nil", err)
	}
}

func TestDefaultWaitCanceled(t *testing.T) {
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: time.Hour,
		Burst:    1,
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := l.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait error = %v, want context.DeadlineExceeded", err)
	}
}

func TestConcurrentAllow(t *testing.T) {
	clock := newFakeClock()
	l := mustNew(t, ratelimit.Policy{
		Limit:    100,
		Interval: time.Hour,
		Burst:    100,
		Clock:    clock,
	})
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for n := 0; n < 20; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				if l.Allow() {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 100 {
		t.Fatalf("allowed calls = %d, want 100", got)
	}
}

func TestConcurrentWait(t *testing.T) {
	l := mustNew(t, ratelimit.Policy{
		Limit:    20,
		Interval: 20 * time.Millisecond,
		Burst:    1,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for n := 0; n < 5; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.Wait(ctx)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Wait error = %v, want nil", err)
		}
	}
}

func TestBackwardClockIsIgnored(t *testing.T) {
	clock := newFakeClock()
	clock.Advance(10 * time.Second)
	l := mustNew(t, ratelimit.Policy{
		Limit:    1,
		Interval: time.Second,
		Burst:    1,
		Clock:    clock,
	})
	if !l.Allow() {
		t.Fatalf("Allow = false, want true")
	}
	clock.Advance(-5 * time.Second)
	if l.Allow() {
		t.Fatalf("Allow after backward clock = true, want false")
	}
	clock.Advance(5 * time.Second)
	if l.Allow() {
		t.Fatalf("Allow back at anchor time = true, want false")
	}
	clock.Advance(time.Second)
	if !l.Allow() {
		t.Fatalf("Allow one interval after anchor = false, want true")
	}
}
