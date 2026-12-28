// Package health provides a small, explicit probe registry for Go apps.
//
// A Registry stores named checks and runs them on demand, one at a time in
// registration order, and reports an aggregate status with one result per
// check. An optional per-check timeout bounds each check through an
// injectable clock timer, and an optional report cache serves repeated
// probes without rerunning checks. The clock is injected, so timeouts and
// cache lifetimes are deterministic in tests.
//
// It uses only the standard library, imports no other brick, and never reads
// the process environment, files, or flags. The accepted behavior is
// specified in ascii/health/health.ascii.
package health

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/brickbay/bricks-go/internal/clock"
)

// Timer is a one-shot deadline handle. Done becomes ready once the duration
// elapses; Stop releases the handle without firing.
type Timer = clock.Timer

// Clock supplies the current time and one-shot timers. SystemClock is the
// production implementation; tests can inject a controlled clock so timeouts
// fire and cache lifetimes advance without sleeping.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// SystemClock is the real-time Clock backed by time.Now and the standard
// library timer.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// NewTimer implements Clock.
func (SystemClock) NewTimer(d time.Duration) Timer {
	return clock.SystemTimerClock{}.NewTimer(d)
}

// Status reports whether a check or a whole report is healthy.
type Status string

const (
	// StatusHealthy means the check returned no error, or every check in a
	// report did.
	StatusHealthy Status = "healthy"
	// StatusUnhealthy means the check returned an error, timed out, was
	// skipped by a done context, or panicked, or that any result in a
	// report did.
	StatusUnhealthy Status = "unhealthy"
)

// String returns the status name.
func (s Status) String() string { return string(s) }

// Checker is one named health check. Check reports nil when the dependency
// is healthy and a non-nil error otherwise; the error is carried unchanged in
// the check result. Check should honor ctx cancellation.
type Checker interface {
	Check(ctx context.Context) error
}

// CheckFunc adapts a function to Checker.
type CheckFunc func(ctx context.Context) error

// Check implements Checker.
func (f CheckFunc) Check(ctx context.Context) error { return f(ctx) }

// Policy describes how long each check may run and how long a report stays
// cached.
//
// A zero Policy is valid: zero Timeout means no per-check timeout, zero TTL
// means reports are never cached, and a nil Clock uses SystemClock.
type Policy struct {
	// Timeout bounds each check. Zero means no timeout. Negative values
	// are rejected by New.
	Timeout time.Duration

	// TTL is how long a report stays cached between Check calls. Zero
	// means reports are never cached. Negative values are rejected by
	// New.
	TTL time.Duration

	// Clock supplies the current time and timers. A nil Clock uses
	// SystemClock.
	Clock Clock
}

var (
	// ErrInvalidPolicy is wrapped by every policy validation error
	// returned by New. Use errors.Is to tell an invalid policy apart from
	// a probe result.
	ErrInvalidPolicy = errors.New("health: invalid policy")

	// ErrInvalidCheck is wrapped by every registration error returned by
	// Register. Use errors.Is to tell an invalid check apart from a probe
	// result.
	ErrInvalidCheck = errors.New("health: invalid check")

	// ErrTimeout is wrapped by the error of a check result whose checker
	// did not return before the policy timeout fired.
	ErrTimeout = errors.New("health: check timed out")

	// ErrPanic is wrapped by the error of a check result whose checker
	// panicked. The panic value is carried in the error message.
	ErrPanic = errors.New("health: check panicked")
)

// CheckResult is the outcome of one named check.
type CheckResult struct {
	// Name is the name the check was registered under.
	Name string

	// Status is StatusHealthy when Err is nil and StatusUnhealthy
	// otherwise.
	Status Status

	// Err is the checker error, a timeout error wrapping ErrTimeout, the
	// context error of a skipped check, or a panic error wrapping
	// ErrPanic. It is nil only for StatusHealthy.
	Err error
}

// Report is the aggregate outcome of one Check call.
type Report struct {
	// Status is StatusHealthy when every result is Healthy, including an
	// empty registry, and StatusUnhealthy otherwise.
	Status Status

	// Checks holds one result per registered check in registration
	// order. The slice shares no backing array with any cached report.
	Checks []CheckResult
}

// Registry is a concurrency-safe collection of named checks with its own
// clock, timeout, cache lifetime, and optional cached report. Create one
// with New.
type Registry struct {
	mu sync.Mutex

	timeout time.Duration
	ttl     time.Duration
	clock   Clock

	checks     []registeredCheck
	generation int
	cached     *cachedReport
}

type registeredCheck struct {
	name  string
	check Checker
}

type cachedReport struct {
	report    Report
	expiresAt time.Time
}

// New validates policy and returns an empty registry. An invalid policy
// returns nil and an error wrapping ErrInvalidPolicy that names the
// offending field and rule. New does not call the clock, and registries
// constructed from one Policy value share no state.
func New(policy Policy) (*Registry, error) {
	if err := validate(policy); err != nil {
		return nil, err
	}
	clockSource := policy.Clock
	if clockSource == nil {
		clockSource = SystemClock{}
	}
	return &Registry{
		timeout: policy.Timeout,
		ttl:     policy.TTL,
		clock:   clockSource,
	}, nil
}

// invalid returns a policy error naming the field and the rejected rule.
func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidPolicy, field, rule)
}

// validate rejects an invalid policy field by field, in declaration order.
// Zero fields are valid defaults; the clock is never inspected.
func validate(p Policy) error {
	if p.Timeout < 0 {
		return invalid("timeout", "must not be negative")
	}
	if p.TTL < 0 {
		return invalid("ttl", "must not be negative")
	}
	return nil
}

func invalidCheck(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidCheck, field, rule)
}

// Register adds check under name. An empty name, a nil check, or a
// duplicate name returns an error wrapping ErrInvalidCheck that names the
// offending input and rule, and changes nothing. Registering a check clears
// any cached report so the next Check runs checks again.
func (r *Registry) Register(name string, check Checker) error {
	if name == "" {
		return invalidCheck("name", "must not be empty")
	}
	if check == nil {
		return invalidCheck("check", "must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, registered := range r.checks {
		if registered.name == name {
			return invalidCheck("name", "must be unique")
		}
	}
	r.checks = append(r.checks, registeredCheck{name: name, check: check})
	r.generation++
	r.cached = nil
	return nil
}

// Check runs every registered check in registration order and returns an
// aggregate report.
//
// A nil ctx panics naming ctx before any clock call. When TTL is positive,
// Check observes the clock once at the start: a cached report whose expiry
// time is after that observation is returned as a copy without running
// checks; otherwise checks run and a copy of the result is cached with
// expiry equal to the observed start time plus TTL, regardless of status.
// Register clears the cache, so a fresh check is always probed after
// registration.
//
// Checks run one at a time in registration order without holding the
// registry lock. Before each check, an already-done ctx skips the checker
// and records its context error. With zero Timeout the checker runs
// synchronously with ctx. With a positive Timeout the checker runs in its
// own goroutine with a derived cancelable context, and the first of the
// checker result, the timeout timer, or the parent context being done wins;
// a timed-out checker is not waited for. A checker panic is recovered and
// reported as an unhealthy result.
func (r *Registry) Check(ctx context.Context) Report {
	if ctx == nil {
		panic("health: nil context")
	}
	r.mu.Lock()
	checks := append([]registeredCheck(nil), r.checks...)
	timeout := r.timeout
	ttl := r.ttl
	clockSource := r.clock
	generation := r.generation
	var cached *cachedReport
	if r.cached != nil {
		cached = &cachedReport{report: copyReport(r.cached.report), expiresAt: r.cached.expiresAt}
	}
	r.mu.Unlock()

	var now time.Time
	if ttl > 0 {
		now = clockSource.Now()
		if cached != nil && now.Before(cached.expiresAt) {
			return cached.report
		}
	}

	report := runChecks(ctx, checks, timeout, clockSource)

	if ttl > 0 {
		r.mu.Lock()
		if r.generation == generation {
			r.cached = &cachedReport{report: copyReport(report), expiresAt: now.Add(ttl)}
		}
		r.mu.Unlock()
	}
	return report
}

// runChecks probes each check in order and aggregates the report.
func runChecks(ctx context.Context, checks []registeredCheck, timeout time.Duration, clockSource Clock) Report {
	results := make([]CheckResult, 0, len(checks))
	status := StatusHealthy
	for _, entry := range checks {
		result := runCheck(ctx, entry, timeout, clockSource)
		if result.Status == StatusUnhealthy {
			status = StatusUnhealthy
		}
		results = append(results, result)
	}
	return Report{Status: status, Checks: results}
}

// runCheck probes one check under the policy timeout.
func runCheck(parent context.Context, entry registeredCheck, timeout time.Duration, clockSource Clock) CheckResult {
	if err := parent.Err(); err != nil {
		return CheckResult{Name: entry.name, Status: StatusUnhealthy, Err: err}
	}
	if timeout <= 0 {
		return resultFromError(entry.name, callChecker(parent, entry))
	}
	probeCtx, cancel := context.WithCancel(parent)
	defer cancel()
	timer := clockSource.NewTimer(timeout)
	done := make(chan error, 1)
	go func() {
		done <- callChecker(probeCtx, entry)
	}()
	select {
	case err := <-done:
		timer.Stop()
		return resultFromError(entry.name, err)
	case <-timer.Done():
		cancel()
		return CheckResult{
			Name:   entry.name,
			Status: StatusUnhealthy,
			Err:    fmt.Errorf("%w after %s", ErrTimeout, timeout),
		}
	case <-parent.Done():
		timer.Stop()
		cancel()
		return CheckResult{Name: entry.name, Status: StatusUnhealthy, Err: parent.Err()}
	}
}

// callChecker invokes one checker, recovering a panic into an ErrPanic
// error.
func callChecker(ctx context.Context, entry registeredCheck) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%w: %s: %v", ErrPanic, entry.name, v)
		}
	}()
	return entry.check.Check(ctx)
}

// resultFromError maps a checker outcome to a check result.
func resultFromError(name string, err error) CheckResult {
	if err != nil {
		return CheckResult{Name: name, Status: StatusUnhealthy, Err: err}
	}
	return CheckResult{Name: name, Status: StatusHealthy}
}

// copyReport deep-copies the checks slice so cached and returned reports
// share no mutable backing array.
func copyReport(report Report) Report {
	checks := make([]CheckResult, len(report.Checks))
	copy(checks, report.Checks)
	return Report{Status: report.Status, Checks: checks}
}
