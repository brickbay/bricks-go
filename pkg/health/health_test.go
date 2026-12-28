package health_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/health"
)

type fakeTimer struct {
	mu      sync.Mutex
	done    chan struct{}
	fired   bool
	stopped bool
}

func (t *fakeTimer) Done() <-chan struct{} { return t.done }

func (t *fakeTimer) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
}

func (t *fakeTimer) Fire() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.fired && !t.stopped {
		t.fired = true
		close(t.done)
	}
}

func (t *fakeTimer) Stopped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stopped
}

func (t *fakeTimer) Fired() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fired
}

type fakeClock struct {
	mu         sync.Mutex
	now        time.Time
	nowCalls   int
	timers     []*fakeTimer
	durations  []time.Duration
	panicNow   bool
	panicTimer bool
	notify     chan struct{}
}

func newFakeClock() *fakeClock {
	return &fakeClock{
		now:    time.Unix(0, 0),
		notify: make(chan struct{}, 64),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nowCalls++
	if c.panicNow {
		panic("clock boom")
	}
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) health.Timer {
	c.mu.Lock()
	if c.panicTimer {
		c.mu.Unlock()
		panic("timer boom")
	}
	timer := &fakeTimer{done: make(chan struct{})}
	c.timers = append(c.timers, timer)
	c.durations = append(c.durations, d)
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
	return timer
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) NowCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nowCalls
}

func (c *fakeClock) SetPanicNow(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.panicNow = v
}

func (c *fakeClock) SetPanicTimer(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.panicTimer = v
}

func (c *fakeClock) TimerCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

func (c *fakeClock) Durations() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.durations...)
}

func (c *fakeClock) WaitForTimers(t *testing.T, n int) []*fakeTimer {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		c.mu.Lock()
		if len(c.timers) >= n {
			timers := append([]*fakeTimer(nil), c.timers...)
			c.mu.Unlock()
			return timers
		}
		c.mu.Unlock()
		select {
		case <-c.notify:
		case <-deadline:
			t.Fatalf("timed out waiting for %d timers; have %d", n, c.TimerCount())
		}
	}
}

func mustNew(t *testing.T, policy health.Policy) *health.Registry {
	t.Helper()
	r, err := health.New(policy)
	if err != nil {
		t.Fatalf("New returned %v, want nil", err)
	}
	return r
}

func mustRegister(t *testing.T, r *health.Registry, name string, check health.Checker) {
	t.Helper()
	if err := r.Register(name, check); err != nil {
		t.Fatalf("Register(%q) returned %v, want nil", name, err)
	}
}

func okFunc() health.CheckFunc {
	return func(context.Context) error { return nil }
}

func TestZeroPolicyValid(t *testing.T) {
	r, err := health.New(health.Policy{})
	if err != nil {
		t.Fatalf("New(zero) returned %v, want nil", err)
	}
	report := r.Check(context.Background())
	if report.Status != health.StatusHealthy {
		t.Fatalf("empty report status = %v, want healthy", report.Status)
	}
	if len(report.Checks) != 0 {
		t.Fatalf("empty report checks = %d, want 0", len(report.Checks))
	}
}

func TestZeroPolicyDisablesClockAndTimers(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Clock: clock})
	calls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		calls++
		return nil
	}))
	report := r.Check(context.Background())
	if report.Status != health.StatusHealthy {
		t.Fatalf("status = %v, want healthy", report.Status)
	}
	if calls != 1 {
		t.Fatalf("checker calls = %d, want 1", calls)
	}
	if got := clock.NowCalls(); got != 0 {
		t.Fatalf("clock Now calls = %d, want 0", got)
	}
	if got := clock.TimerCount(); got != 0 {
		t.Fatalf("clock timers = %d, want 0", got)
	}
}

func TestNewInvalidPolicy(t *testing.T) {
	tests := []struct {
		name  string
		field string
		build func(*health.Policy)
	}{
		{"negative timeout", "timeout", func(p *health.Policy) { p.Timeout = -time.Nanosecond }},
		{"negative ttl", "ttl", func(p *health.Policy) { p.TTL = -time.Nanosecond }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newFakeClock()
			var policy health.Policy
			test.build(&policy)
			policy.Clock = clock
			r, err := health.New(policy)
			if r != nil {
				t.Fatalf("New returned registry %v, want nil", r)
			}
			if !errors.Is(err, health.ErrInvalidPolicy) {
				t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("New error %q does not name field %q", err.Error(), test.field)
			}
			if clock.NowCalls() != 0 || clock.TimerCount() != 0 {
				t.Fatalf("clock was consulted: now=%d timers=%d", clock.NowCalls(), clock.TimerCount())
			}
		})
	}
}

func TestValidationChecksFieldsInOrder(t *testing.T) {
	_, err := health.New(health.Policy{
		Timeout: -time.Second,
		TTL:     -time.Second,
	})
	if !errors.Is(err, health.ErrInvalidPolicy) {
		t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("New error %q does not name timeout first", err.Error())
	}
	if strings.Contains(err.Error(), "ttl") {
		t.Fatalf("New error %q reports ttl before timeout", err.Error())
	}
}

func TestNewDoesNotCallClockAndSharesNoState(t *testing.T) {
	clock := newFakeClock()
	policy := health.Policy{Timeout: time.Second, TTL: time.Minute, Clock: clock}
	first := mustNew(t, policy)
	second := mustNew(t, policy)
	if got := clock.NowCalls(); got != 0 {
		t.Fatalf("clock Now calls after New = %d, want 0", got)
	}
	if got := clock.TimerCount(); got != 0 {
		t.Fatalf("clock timers after New = %d, want 0", got)
	}

	firstCalls := 0
	mustRegister(t, first, "alpha", health.CheckFunc(func(context.Context) error {
		firstCalls++
		return nil
	}))

	report := second.Check(context.Background())
	if len(report.Checks) != 0 {
		t.Fatalf("second registry checks = %d, want 0", len(report.Checks))
	}
	if firstCalls != 0 {
		t.Fatalf("first registry checker calls = %d, want 0", firstCalls)
	}

	report = first.Check(context.Background())
	if len(report.Checks) != 1 || report.Checks[0].Name != "alpha" {
		t.Fatalf("first registry checks = %+v, want alpha", report.Checks)
	}
	if firstCalls != 1 {
		t.Fatalf("first registry checker calls = %d, want 1", firstCalls)
	}
}

func TestRegisterValidation(t *testing.T) {
	nilCheck := health.CheckFunc(nil)
	tests := []struct {
		name  string
		setup func(*health.Registry)
		reg   string
		check health.Checker
		field string
		rule  string
	}{
		{
			name:  "empty name",
			reg:   "",
			check: okFunc(),
			field: "name",
			rule:  "must not be empty",
		},
		{
			name:  "nil check",
			reg:   "alpha",
			check: nil,
			field: "check",
			rule:  "must not be nil",
		},
		{
			name: "duplicate name",
			setup: func(r *health.Registry) {
				mustRegister(t, r, "alpha", okFunc())
			},
			reg:   "alpha",
			check: okFunc(),
			field: "name",
			rule:  "must be unique",
		},
		{
			name:  "empty name before nil check",
			reg:   "",
			check: nil,
			field: "name",
			rule:  "must not be empty",
		},
		{
			name: "nil check before duplicate",
			setup: func(r *health.Registry) {
				mustRegister(t, r, "alpha", okFunc())
			},
			reg:   "alpha",
			check: nil,
			field: "check",
			rule:  "must not be nil",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := mustNew(t, health.Policy{})
			if test.setup != nil {
				test.setup(r)
			}
			err := r.Register(test.reg, test.check)
			if !errors.Is(err, health.ErrInvalidCheck) {
				t.Fatalf("Register error = %v, want wrapping ErrInvalidCheck", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("Register error %q does not name field %q", err.Error(), test.field)
			}
			if !strings.Contains(err.Error(), test.rule) {
				t.Fatalf("Register error %q does not name rule %q", err.Error(), test.rule)
			}
		})
	}
	// A typed nil CheckFunc is not an absent interface; registering it is
	// accepted and its panic is reported on Check.
	r := mustNew(t, health.Policy{})
	if err := r.Register("typed-nil", nilCheck); err != nil {
		t.Fatalf("Register typed nil func returned %v, want nil", err)
	}
}

func TestRejectedRegisterChangesNothing(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: time.Minute, Clock: clock})
	calls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		calls++
		return nil
	}))
	first := r.Check(context.Background())
	if len(first.Checks) != 1 {
		t.Fatalf("first report checks = %d, want 1", len(first.Checks))
	}
	clock.Advance(10 * time.Second)

	if err := r.Register("alpha", okFunc()); err == nil {
		t.Fatalf("duplicate Register returned nil, want error")
	}
	report := r.Check(context.Background())
	if len(report.Checks) != 1 || calls != 1 {
		t.Fatalf("after rejected register: checks=%d calls=%d, want 1 and 1", len(report.Checks), calls)
	}
}

func TestRegisterClearsCachedReport(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: 30 * time.Second, Clock: clock})
	alphaCalls := 0
	betaCalls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		alphaCalls++
		return nil
	}))
	first := r.Check(context.Background())
	if len(first.Checks) != 1 {
		t.Fatalf("first report checks = %d, want 1", len(first.Checks))
	}
	if alphaCalls != 1 {
		t.Fatalf("alpha calls = %d, want 1", alphaCalls)
	}

	clock.Advance(time.Second)
	mustRegister(t, r, "beta", health.CheckFunc(func(context.Context) error {
		betaCalls++
		return nil
	}))
	second := r.Check(context.Background())
	if len(second.Checks) != 2 {
		t.Fatalf("second report checks = %d, want 2", len(second.Checks))
	}
	if alphaCalls != 2 || betaCalls != 1 {
		t.Fatalf("after register: alpha=%d beta=%d, want 2 and 1", alphaCalls, betaCalls)
	}

	// The new cached report expires one second after its start, not at the
	// old report's expiry.
	clock.Advance(29 * time.Second)
	cached := r.Check(context.Background())
	if len(cached.Checks) != 2 || alphaCalls != 2 || betaCalls != 1 {
		t.Fatalf("cached report ran checks: alpha=%d beta=%d", alphaCalls, betaCalls)
	}
	clock.Advance(time.Second)
	expired := r.Check(context.Background())
	if len(expired.Checks) != 2 || alphaCalls != 3 || betaCalls != 2 {
		t.Fatalf("expired report: alpha=%d beta=%d, want 3 and 2", alphaCalls, betaCalls)
	}
}

func TestCheckRunsInRegistrationOrder(t *testing.T) {
	r := mustNew(t, health.Policy{})
	var order []string
	for _, name := range []string{"zeta", "alpha", "beta"} {
		name := name
		mustRegister(t, r, name, health.CheckFunc(func(context.Context) error {
			order = append(order, name)
			return nil
		}))
	}
	report := r.Check(context.Background())
	if len(report.Checks) != 3 {
		t.Fatalf("report checks = %d, want 3", len(report.Checks))
	}
	for i, want := range []string{"zeta", "alpha", "beta"} {
		if report.Checks[i].Name != want {
			t.Fatalf("result %d name = %q, want %q", i, report.Checks[i].Name, want)
		}
	}
	if strings.Join(order, ",") != "zeta,alpha,beta" {
		t.Fatalf("check invocation order = %v, want zeta,alpha,beta", order)
	}
}

func TestStatusAggregation(t *testing.T) {
	boom := errors.New("database down")
	r := mustNew(t, health.Policy{})
	mustRegister(t, r, "ok", okFunc())
	mustRegister(t, r, "broken", health.CheckFunc(func(context.Context) error {
		return boom
	}))
	report := r.Check(context.Background())
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("report status = %v, want unhealthy", report.Status)
	}
	if report.Checks[0].Status != health.StatusHealthy || report.Checks[0].Err != nil {
		t.Fatalf("ok result = %+v, want healthy with nil error", report.Checks[0])
	}
	if report.Checks[1].Status != health.StatusUnhealthy {
		t.Fatalf("broken result status = %v, want unhealthy", report.Checks[1].Status)
	}
	if report.Checks[1].Err != boom {
		t.Fatalf("broken result error = %v, want original boom error", report.Checks[1].Err)
	}
}

func TestStatusString(t *testing.T) {
	if got := health.StatusHealthy.String(); got != "healthy" {
		t.Fatalf("StatusHealthy.String() = %q", got)
	}
	if got := health.StatusUnhealthy.String(); got != "unhealthy" {
		t.Fatalf("StatusUnhealthy.String() = %q", got)
	}
}

func TestCheckNilContextPanics(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, TTL: time.Minute, Clock: clock})
	called := false
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		called = true
		return nil
	}))
	defer func() {
		v := recover()
		if v == nil {
			t.Fatalf("Check(nil) did not panic")
		}
		if text, ok := v.(string); !ok || !strings.Contains(text, "context") {
			t.Fatalf("Check(nil) panic = %v, want naming context", v)
		}
		if called {
			t.Fatalf("checker ran before nil context panic")
		}
		if clock.NowCalls() != 0 || clock.TimerCount() != 0 {
			t.Fatalf("clock consulted: now=%d timers=%d", clock.NowCalls(), clock.TimerCount())
		}
	}()
	//lint:ignore SA1012 deliberate nil context test
	r.Check(nil)
}

func TestTimeoutFiresWithoutWaitingForChecker(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: 10 * time.Second, Clock: clock})
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	mustRegister(t, r, "slow", health.CheckFunc(func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(canceled)
		<-release
		return errors.New("late return")
	}))
	defer close(release)

	done := make(chan health.Report, 1)
	go func() { done <- r.Check(context.Background()) }()
	<-started
	timers := clock.WaitForTimers(t, 1)
	if got := clock.Durations(); len(got) != 1 || got[0] != 10*time.Second {
		t.Fatalf("timer durations = %v, want [10s]", got)
	}
	timers[0].Fire()
	report := <-done
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("report status = %v, want unhealthy", report.Status)
	}
	if len(report.Checks) != 1 || report.Checks[0].Status != health.StatusUnhealthy {
		t.Fatalf("report checks = %+v, want one unhealthy", report.Checks)
	}
	if !errors.Is(report.Checks[0].Err, health.ErrTimeout) {
		t.Fatalf("timeout error = %v, want wrapping ErrTimeout", report.Checks[0].Err)
	}
	if !strings.Contains(report.Checks[0].Err.Error(), "10s") {
		t.Fatalf("timeout error %q does not name 10s", report.Checks[0].Err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatalf("timed-out checker context was not canceled")
	}
	if timers[0].Stopped() {
		t.Fatalf("fired timer was stopped")
	}
}

func TestTimeoutStopsTimerOnResult(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, Clock: clock})
	boom := errors.New("broken")
	mustRegister(t, r, "ok", okFunc())
	mustRegister(t, r, "bad", health.CheckFunc(func(context.Context) error { return boom }))
	report := r.Check(context.Background())
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("report status = %v, want unhealthy", report.Status)
	}
	if report.Checks[0].Status != health.StatusHealthy {
		t.Fatalf("ok result = %+v, want healthy", report.Checks[0])
	}
	if report.Checks[1].Status != health.StatusUnhealthy || report.Checks[1].Err != boom {
		t.Fatalf("bad result = %+v, want unchanged boom error", report.Checks[1])
	}
	timers := clock.WaitForTimers(t, 2)
	if got := clock.TimerCount(); got != 2 {
		t.Fatalf("timers created = %d, want 2", got)
	}
	for i, timer := range timers {
		if !timer.Stopped() {
			t.Fatalf("timer %d was not stopped", i)
		}
		if timer.Fired() {
			t.Fatalf("timer %d fired unexpectedly", i)
		}
	}
}

func TestParentCanceledBeforeCheck(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, Clock: clock})
	calls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		calls++
		return nil
	}))
	mustRegister(t, r, "beta", health.CheckFunc(func(context.Context) error {
		calls++
		return nil
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := r.Check(ctx)
	if calls != 0 {
		t.Fatalf("checker calls = %d, want 0", calls)
	}
	if clock.TimerCount() != 0 {
		t.Fatalf("timers created = %d, want 0", clock.TimerCount())
	}
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("report status = %v, want unhealthy", report.Status)
	}
	for i, result := range report.Checks {
		if result.Status != health.StatusUnhealthy {
			t.Fatalf("result %d status = %v, want unhealthy", i, result.Status)
		}
		if !errors.Is(result.Err, context.Canceled) {
			t.Fatalf("result %d error = %v, want context.Canceled", i, result.Err)
		}
	}
}

func TestParentCanceledDuringCheck(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, Clock: clock})
	started := make(chan struct{})
	mustRegister(t, r, "slow", health.CheckFunc(func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan health.Report, 1)
	go func() { done <- r.Check(ctx) }()
	<-started
	timers := clock.WaitForTimers(t, 1)
	cancel()
	report := <-done
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("report status = %v, want unhealthy", report.Status)
	}
	if !errors.Is(report.Checks[0].Err, context.Canceled) {
		t.Fatalf("result error = %v, want context.Canceled", report.Checks[0].Err)
	}
	if !timers[0].Stopped() {
		t.Fatalf("timer was not stopped after parent cancellation")
	}
}

func TestCheckerPanicRecovered(t *testing.T) {
	for _, timeout := range []time.Duration{0, time.Second} {
		name := "no timeout"
		if timeout > 0 {
			name = "with timeout"
		}
		t.Run(name, func(t *testing.T) {
			clock := newFakeClock()
			r := mustNew(t, health.Policy{Timeout: timeout, Clock: clock})
			mustRegister(t, r, "boom", health.CheckFunc(func(context.Context) error {
				panic("kaput")
			}))
			report := r.Check(context.Background())
			if report.Status != health.StatusUnhealthy {
				t.Fatalf("report status = %v, want unhealthy", report.Status)
			}
			if len(report.Checks) != 1 {
				t.Fatalf("report checks = %d, want 1", len(report.Checks))
			}
			result := report.Checks[0]
			if !errors.Is(result.Err, health.ErrPanic) {
				t.Fatalf("result error = %v, want wrapping ErrPanic", result.Err)
			}
			if !strings.Contains(result.Err.Error(), "boom") || !strings.Contains(result.Err.Error(), "kaput") {
				t.Fatalf("result error %q should name check and panic value", result.Err)
			}
			if timeout > 0 {
				timers := clock.WaitForTimers(t, 1)
				if !timers[0].Stopped() {
					t.Fatalf("timer was not stopped after checker panic")
				}
			}
		})
	}
}

func TestCachedReportTTL(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: 30 * time.Second, Clock: clock})
	calls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		calls++
		return nil
	}))

	first := r.Check(context.Background())
	if calls != 1 || clock.NowCalls() != 1 {
		t.Fatalf("first check calls=%d now=%d, want 1 and 1", calls, clock.NowCalls())
	}

	clock.Advance(29 * time.Second)
	second := r.Check(context.Background())
	if calls != 1 || clock.NowCalls() != 2 {
		t.Fatalf("cached check calls=%d now=%d, want 1 and 2", calls, clock.NowCalls())
	}
	if second.Status != first.Status || len(second.Checks) != 1 || second.Checks[0].Name != "alpha" {
		t.Fatalf("cached report = %+v, want copy of first", second)
	}

	clock.Advance(time.Second)
	third := r.Check(context.Background())
	if calls != 2 || clock.NowCalls() != 3 {
		t.Fatalf("expired check calls=%d now=%d, want 2 and 3", calls, clock.NowCalls())
	}
	if len(third.Checks) != 1 {
		t.Fatalf("expired report checks = %d, want 1", len(third.Checks))
	}
}

func TestUnhealthyReportIsCached(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: time.Minute, Clock: clock})
	calls := 0
	mustRegister(t, r, "broken", health.CheckFunc(func(context.Context) error {
		calls++
		return errors.New("down")
	}))
	first := r.Check(context.Background())
	clock.Advance(time.Second)
	second := r.Check(context.Background())
	if calls != 1 {
		t.Fatalf("checker calls = %d, want 1", calls)
	}
	if first.Status != health.StatusUnhealthy || second.Status != health.StatusUnhealthy {
		t.Fatalf("statuses = %v and %v, want both unhealthy", first.Status, second.Status)
	}
}

func TestCacheExpiryUsesObservedStartTime(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: 10 * time.Second, Clock: clock})
	calls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		calls++
		clock.Advance(5 * time.Second)
		return nil
	}))
	r.Check(context.Background()) // observed t0, checker moves clock to t0+5s
	clock.Advance(4 * time.Second)
	r.Check(context.Background()) // observed t0+9s, cached
	if calls != 1 {
		t.Fatalf("checker calls at t0+9s = %d, want 1", calls)
	}
	clock.Advance(time.Second)
	r.Check(context.Background()) // observed t0+10s, expired
	if calls != 2 {
		t.Fatalf("checker calls at t0+10s = %d, want 2", calls)
	}
}

func TestCachedReportCopyIsolation(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: time.Minute, Clock: clock})
	mustRegister(t, r, "alpha", okFunc())

	first := r.Check(context.Background())
	first.Checks[0].Name = "mutated"
	first.Checks = append(first.Checks, health.CheckResult{Name: "extra"})

	second := r.Check(context.Background())
	if len(second.Checks) != 1 || second.Checks[0].Name != "alpha" {
		t.Fatalf("second report = %+v, want pristine alpha", second.Checks)
	}
	second.Checks[0].Name = "mutated-again"

	third := r.Check(context.Background())
	if len(third.Checks) != 1 || third.Checks[0].Name != "alpha" {
		t.Fatalf("third report = %+v, want pristine alpha", third.Checks)
	}
}

func TestClockNowPanicPropagates(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: time.Minute, Clock: clock})
	mustRegister(t, r, "alpha", okFunc())
	cached := r.Check(context.Background())
	clock.Advance(time.Second)
	clock.SetPanicNow(true)
	func() {
		defer func() {
			if v := recover(); v == nil {
				t.Fatalf("Check did not propagate clock panic")
			}
		}()
		r.Check(context.Background())
	}()
	clock.SetPanicNow(false)
	report := r.Check(context.Background())
	if report.Status != cached.Status || len(report.Checks) != 1 || report.Checks[0].Name != "alpha" {
		t.Fatalf("report after clock panic = %+v, want unchanged cached report", report)
	}
}

func TestClockTimerPanicPropagates(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, Clock: clock})
	mustRegister(t, r, "alpha", okFunc())
	clock.SetPanicTimer(true)
	func() {
		defer func() {
			if v := recover(); v == nil {
				t.Fatalf("Check did not propagate clock timer panic")
			}
		}()
		r.Check(context.Background())
	}()
	clock.SetPanicTimer(false)
	report := r.Check(context.Background())
	if report.Status != health.StatusHealthy {
		t.Fatalf("report after timer panic = %+v, want healthy", report)
	}
	// The registry must still be usable: its lock was not left held.
	if err := r.Register("beta", okFunc()); err != nil {
		t.Fatalf("Register after timer panic returned %v, want nil", err)
	}
}

func TestNoCacheDoesNotCallClockNow(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, Clock: clock})
	mustRegister(t, r, "alpha", okFunc())
	r.Check(context.Background())
	if got := clock.NowCalls(); got != 0 {
		t.Fatalf("clock Now calls = %d, want 0", got)
	}
	if got := clock.TimerCount(); got != 1 {
		t.Fatalf("clock timers = %d, want 1", got)
	}
}

func TestCachedHitCreatesNoTimers(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, TTL: time.Minute, Clock: clock})
	mustRegister(t, r, "alpha", okFunc())
	r.Check(context.Background())
	if got := clock.TimerCount(); got != 1 {
		t.Fatalf("timers after first check = %d, want 1", got)
	}
	r.Check(context.Background())
	if got := clock.TimerCount(); got != 1 {
		t.Fatalf("timers after cached check = %d, want 1", got)
	}
}

func TestRegisterDuringProbeSkipsCacheStore(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{TTL: time.Minute, Clock: clock})
	started := make(chan struct{})
	release := make(chan struct{})
	alphaCalls := 0
	betaCalls := 0
	mustRegister(t, r, "alpha", health.CheckFunc(func(context.Context) error {
		alphaCalls++
		close(started)
		<-release
		return nil
	}))
	done := make(chan health.Report, 1)
	go func() { done <- r.Check(context.Background()) }()
	<-started
	mustRegister(t, r, "beta", health.CheckFunc(func(context.Context) error {
		betaCalls++
		return nil
	}))
	close(release)
	first := <-done
	if len(first.Checks) != 1 || first.Checks[0].Name != "alpha" {
		t.Fatalf("in-flight report = %+v, want only alpha", first.Checks)
	}

	second := r.Check(context.Background())
	if len(second.Checks) != 2 {
		t.Fatalf("second report checks = %d, want 2", len(second.Checks))
	}
	if alphaCalls != 2 || betaCalls != 1 {
		t.Fatalf("after register during probe: alpha=%d beta=%d, want 2 and 1", alphaCalls, betaCalls)
	}
}

func TestConcurrentRegisterAndCheck(t *testing.T) {
	clock := newFakeClock()
	r := mustNew(t, health.Policy{Timeout: time.Second, TTL: time.Millisecond, Clock: clock})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		i := i
		wg.Add(2)
		go func() {
			defer wg.Done()
			name := "check-" + string(rune('a'+i))
			if err := r.Register(name, okFunc()); err != nil {
				t.Errorf("Register(%q) = %v", name, err)
			}
		}()
		go func() {
			defer wg.Done()
			report := r.Check(context.Background())
			if report.Status != health.StatusHealthy {
				t.Errorf("report status = %v, want healthy", report.Status)
			}
		}()
	}
	wg.Wait()
	report := r.Check(context.Background())
	if len(report.Checks) != 20 {
		t.Fatalf("final report checks = %d, want 20", len(report.Checks))
	}
}
