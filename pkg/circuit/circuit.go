// Package circuit provides a small, explicit circuit breaker for Go apps.
//
// A Breaker admits calls while closed, rejects them with ErrOpen while open,
// and lets one probe through after a cooldown to decide whether to close or
// reopen. It runs in one of three states: Closed, Open, and HalfOpen. The
// clock is injected, so cooldowns are deterministic in tests.
//
// It uses only the standard library, imports no other brick, and never reads
// the process environment, files, or flags. The accepted behavior is
// specified in ascii/circuit/circuit.ascii.
package circuit

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// State reports where a Breaker is in its lifecycle.
type State int

const (
	// StateClosed admits calls without a limit and counts consecutive
	// failures.
	StateClosed State = iota
	// StateOpen rejects calls until the cooldown elapses.
	StateOpen
	// StateHalfOpen admits one probe at a time to decide the next state.
	StateHalfOpen
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	}
	return fmt.Sprintf("State(%d)", int(s))
}

// Clock supplies the current time for cooldown checks and opening timestamps.
// SystemClock is the production implementation; tests can inject a fixed
// clock so cooldowns advance without sleeping.
type Clock interface {
	Now() time.Time
}

// SystemClock is the real-time Clock backed by time.Now.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// Policy describes when a Breaker opens, when it closes, and how long it
// stays open.
//
// A zero Policy is valid: zero FailureThreshold means 1 failure opens the
// breaker, zero SuccessThreshold means 1 probe success closes it, zero
// OpenTimeout means no cooldown so the next call probes immediately, and a nil
// Clock uses SystemClock.
type Policy struct {
	// FailureThreshold is the number of consecutive failures while closed
	// that opens the breaker. Zero means 1. Negative values are rejected by
	// New.
	FailureThreshold int

	// SuccessThreshold is the number of consecutive probe successes while
	// half-open that closes the breaker. Zero means 1. Negative values are
	// rejected by New.
	SuccessThreshold int

	// OpenTimeout is how long the breaker stays open before a call is
	// admitted as a probe. Zero means no cooldown. Negative values are
	// rejected by New.
	OpenTimeout time.Duration

	// Clock supplies the current time. A nil Clock uses SystemClock.
	Clock Clock
}

// ErrInvalidPolicy is wrapped by every policy validation error returned by
// New. Use errors.Is to tell an invalid policy apart from an open breaker or
// an operation failure.
var ErrInvalidPolicy = errors.New("circuit: invalid policy")

// ErrOpen is returned by Do when the breaker rejects a call because it is
// open and the cooldown has not elapsed, or because a half-open probe is
// already in flight. Use errors.Is to tell rejection apart from an operation
// failure.
var ErrOpen = errors.New("circuit: open")

// Breaker is a concurrency-safe circuit breaker with its own clock, state,
// and counters. Create one with New and call Do to run operations through it.
type Breaker struct {
	mu sync.Mutex

	failureThreshold int
	successThreshold int
	openTimeout      time.Duration
	clock            Clock

	state     State
	failures  int
	successes int
	openedAt  time.Time
	probing   bool
}

// New validates policy and returns a breaker in StateClosed. An invalid policy
// returns nil and an error wrapping ErrInvalidPolicy that names the offending
// field and rule. New does not call the clock or any operation, and breakers
// constructed from one Policy value share no state.
func New(policy Policy) (*Breaker, error) {
	if err := validate(policy); err != nil {
		return nil, err
	}
	failureThreshold := policy.FailureThreshold
	if failureThreshold == 0 {
		failureThreshold = 1
	}
	successThreshold := policy.SuccessThreshold
	if successThreshold == 0 {
		successThreshold = 1
	}
	clock := policy.Clock
	if clock == nil {
		clock = SystemClock{}
	}
	return &Breaker{
		failureThreshold: failureThreshold,
		successThreshold: successThreshold,
		openTimeout:      policy.OpenTimeout,
		clock:            clock,
		state:            StateClosed,
	}, nil
}

// invalid returns a policy error naming the field and the rejected rule.
func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidPolicy, field, rule)
}

// validate rejects an invalid policy field by field, in declaration order.
// Zero fields are valid defaults; the clock is never inspected.
func validate(p Policy) error {
	if p.FailureThreshold < 0 {
		return invalid("failure_threshold", "must not be negative")
	}
	if p.SuccessThreshold < 0 {
		return invalid("success_threshold", "must not be negative")
	}
	if p.OpenTimeout < 0 {
		return invalid("open_timeout", "must not be negative")
	}
	return nil
}

// State returns the stored state without calling the clock or operation. It
// does not advance a cooldown: a breaker whose cooldown has elapsed still
// reports StateOpen until a call is admitted as the probe.
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Do runs operation through the breaker.
//
// A nil operation panics naming operation before any lock, clock, state
// change, or operation call. When the breaker is open and the cooldown has
// not elapsed, or when a half-open probe is already in flight, Do returns
// ErrOpen without calling operation. Otherwise Do calls operation exactly
// once without holding the breaker lock and returns its error unchanged.
//
// Panics raised by operation or the clock propagate unrecovered; a panicking
// half-open probe releases its probe slot and leaves the state unchanged.
func (b *Breaker) Do(operation func() error) error {
	if operation == nil {
		panic("circuit: operation is nil")
	}
	probe, admitted := b.admit()
	if !admitted {
		return ErrOpen
	}
	var err error
	completed := false
	func() {
		defer func() {
			if !completed && probe {
				b.mu.Lock()
				b.probing = false
				b.mu.Unlock()
			}
		}()
		err = operation()
		completed = true
	}()
	b.record(probe, err)
	return err
}

// admit decides whether a call runs and claims the probe slot when needed.
// It consults the clock only while open, to test the cooldown.
func (b *Breaker) admit() (probe, admitted bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case StateClosed:
		return false, true
	case StateOpen:
		if b.clock.Now().Before(b.openedAt.Add(b.openTimeout)) {
			return false, false
		}
		b.state = StateHalfOpen
		b.successes = 0
		b.probing = true
		return true, true
	case StateHalfOpen:
		if b.probing {
			return false, false
		}
		b.probing = true
		return true, true
	}
	return false, false
}

// record applies an admitted call's outcome. It consults the clock only when
// a failure opens the breaker.
func (b *Breaker) record(probe bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if probe {
		b.probing = false
		if b.state != StateHalfOpen {
			return
		}
		if err == nil {
			b.successes++
			if b.successes >= b.successThreshold {
				b.state = StateClosed
				b.failures = 0
				b.successes = 0
			}
			return
		}
		b.state = StateOpen
		b.openedAt = b.clock.Now()
		b.failures = 0
		b.successes = 0
		return
	}
	if b.state != StateClosed {
		return
	}
	if err == nil {
		b.failures = 0
		return
	}
	b.failures++
	if b.failures >= b.failureThreshold {
		b.state = StateOpen
		b.openedAt = b.clock.Now()
		b.failures = 0
		b.successes = 0
	}
}
