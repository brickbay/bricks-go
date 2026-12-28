// Package ratelimit provides a small, explicit token bucket rate limiter for
// Go apps.
//
// A Limiter admits a call when a token is available and rejects it otherwise.
// Tokens refill in whole batches of Limit tokens per Interval, capped at
// Burst, and the bucket starts full. Allow checks without blocking; Wait
// blocks through an injectable wait callback until a token is consumed or the
// context is canceled. The clock and wait callbacks are injected, so refills
// and waits are deterministic in tests.
//
// It uses only the standard library, imports no other brick, and never reads
// the process environment, files, or flags. The accepted behavior is
// specified in ascii/ratelimit/ratelimit.ascii.
package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/brickbay/bricks-go/internal/clock"
)

// Clock supplies the current time for refill calculations. SystemClock is the
// production implementation; tests can inject a fixed clock so refills
// advance without sleeping.
type Clock = clock.Clock

// SystemClock is the real-time Clock backed by time.Now.
type SystemClock = clock.SystemClock

// Policy describes how many tokens refill, how often, and how many callers
// may burst.
//
// A zero Policy is valid: zero Limit means 1 token per Interval, zero
// Interval means 1 second, zero Burst means the effective Limit, a nil Clock
// uses SystemClock, and a nil Wait uses a context-aware timer.
type Policy struct {
	// Limit is the number of tokens added per Interval. Zero means 1.
	// Negative values are rejected by New.
	Limit int

	// Interval is the span between refill batches. Zero means 1 second.
	// Negative values are rejected by New.
	Interval time.Duration

	// Burst is the maximum number of tokens the bucket holds. Zero means
	// the effective Limit. Negative values are rejected by New.
	Burst int

	// Clock supplies the current time. A nil Clock uses SystemClock.
	Clock Clock

	// Wait blocks for one delay or until the context is done. A nil Wait
	// uses a context-aware timer. A non-nil result stops the waiting call
	// and is returned unchanged.
	Wait func(ctx context.Context, delay time.Duration) error
}

// ErrInvalidPolicy is wrapped by every policy validation error returned by
// New. Use errors.Is to tell an invalid policy apart from a wait failure.
var ErrInvalidPolicy = errors.New("ratelimit: invalid policy")

// Limiter is a concurrency-safe token bucket rate limiter with its own
// clock, refill state, and counters. Create one with New.
type Limiter struct {
	mu sync.Mutex

	limit    int
	interval time.Duration
	burst    int
	clock    Clock
	wait     func(ctx context.Context, delay time.Duration) error

	tokens   int
	frac     time.Duration
	anchored bool
	last     time.Time
}

// New validates policy and returns a limiter whose bucket starts full at the
// effective burst. An invalid policy returns nil and an error wrapping
// ErrInvalidPolicy that names the offending field and rule. New does not call
// the clock or wait callback, and limiters constructed from one Policy value
// share no state.
func New(policy Policy) (*Limiter, error) {
	if err := validate(policy); err != nil {
		return nil, err
	}
	limit := policy.Limit
	if limit == 0 {
		limit = 1
	}
	interval := policy.Interval
	if interval == 0 {
		interval = time.Second
	}
	burst := policy.Burst
	if burst == 0 {
		burst = limit
	}
	clockSource := policy.Clock
	if clockSource == nil {
		clockSource = SystemClock{}
	}
	wait := policy.Wait
	if wait == nil {
		wait = defaultWait
	}
	return &Limiter{
		limit:    limit,
		interval: interval,
		burst:    burst,
		clock:    clockSource,
		wait:     wait,
		tokens:   burst,
	}, nil
}

// invalid returns a policy error naming the field and the rejected rule.
func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidPolicy, field, rule)
}

// validate rejects an invalid policy field by field, in declaration order.
// Zero fields are valid defaults; callbacks are never inspected.
func validate(p Policy) error {
	if p.Limit < 0 {
		return invalid("limit", "must not be negative")
	}
	if p.Interval < 0 {
		return invalid("interval", "must not be negative")
	}
	if p.Burst < 0 {
		return invalid("burst", "must not be negative")
	}
	return nil
}

// Allow consults the clock, refills the bucket, and consumes one token when
// one is available. It returns true when the token was consumed and false
// otherwise. Allow never calls the wait callback.
func (l *Limiter) Allow() bool {
	_, ok := l.reserve()
	return ok
}

// Wait blocks until a token is consumed or ctx is canceled.
//
// A nil ctx panics naming ctx before any clock or wait call. An already
// canceled ctx returns the context error without consulting the clock,
// consuming a token, or calling wait. When no token is available, Wait calls
// the policy's Wait callback with the delay to the next refill batch and
// repeats admission checks until a token is consumed, the context is observed
// canceled, or wait returns a non-nil error; that error is returned unchanged
// and no token is consumed.
//
// Panics raised by the clock or wait callback propagate unrecovered. Wait
// does not hold the limiter lock while the wait callback runs, so the
// callback may call Allow or Wait on the same limiter.
func (l *Limiter) Wait(ctx context.Context) error {
	if ctx == nil {
		panic("ratelimit: ctx is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		delay, ok := l.reserve()
		if ok {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := l.wait(ctx, delay); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

// reserve refills the bucket from the clock and consumes one token when
// available. When no token is consumed, it returns the positive delay to the
// next refill batch.
func (l *Limiter) reserve() (delay time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refillLocked(l.clock.Now())
	if l.tokens > 0 {
		l.tokens--
		return 0, true
	}
	return l.interval - l.frac, false
}

// refillLocked advances the bucket by the elapsed time since the anchor.
// It consults neither the clock nor the wait callback.
func (l *Limiter) refillLocked(now time.Time) {
	if !l.anchored {
		l.anchored = true
		l.last = now
		return
	}
	elapsed := now.Sub(l.last)
	if elapsed <= 0 {
		return
	}
	l.last = now
	if l.tokens >= l.burst {
		l.frac = 0
		return
	}
	whole := int64(elapsed / l.interval)
	partial := elapsed % l.interval
	if partial >= l.interval-l.frac {
		whole++
		l.frac = l.frac - (l.interval - partial)
	} else {
		l.frac += partial
	}
	if whole == 0 {
		return
	}
	needed := l.burst - l.tokens
	limit := int64(l.limit)
	need := int64(needed)
	minWhole := need / limit
	if need%limit != 0 {
		minWhole++
	}
	if whole >= minWhole {
		l.tokens = l.burst
		l.frac = 0
		return
	}
	l.tokens += int(whole * limit)
}

// defaultWait blocks for delay or until ctx is canceled, leaving no timer
// running when it returns.
func defaultWait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
