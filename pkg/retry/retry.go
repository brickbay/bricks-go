// Package retry provides a small, explicit retry seam for Go apps.
//
// Do runs an attempt function until it succeeds, the caller's Retryable
// predicate declines to retry, the attempt ceiling in a Policy is reached, or
// the context is canceled. Backoff between attempts follows the policy:
// exponential growth from an initial delay with an optional cap, plus
// proportional jitter drawn from an injectable sample source. The wait and
// sample callbacks are injected, so schedules and waits are deterministic in
// tests.
//
// It uses only the standard library, owns no global state, imports no other
// brick, and never reads the process environment, files, or flags. The
// accepted behavior is specified in ascii/retry/retry.ascii.
package retry

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/brickbay/bricks-go/internal/backoff"
)

// Policy describes how Do schedules attempts and decides whether a failure
// is worth retrying.
//
// A zero Policy is valid and performs one attempt with no backoff: zero
// MaxAttempts means 1 attempt, zero Initial means no wait between attempts,
// zero Max means the delay is uncapped, zero Multiplier means no growth, and
// zero Jitter means no jitter. Absent callbacks select defaults: a nil
// Retryable retries every failure, a nil Wait sleeps on a context-aware
// timer, and a nil Rand uses a concurrency-safe system sample source.
type Policy struct {
	// MaxAttempts is the total number of attempts, including the first.
	// Zero means 1. Negative values are rejected by Do.
	MaxAttempts int

	// Initial is the delay after the first failed attempt. Zero means no
	// wait. Negative values are rejected by Do.
	Initial time.Duration

	// Max caps the computed delay before jitter when positive. Zero means
	// the delay grows uncapped. Negative values are rejected by Do.
	Max time.Duration

	// Multiplier scales the delay once per earlier failed attempt. Zero
	// means no growth. Values below 1 other than 0, and non-finite values,
	// are rejected by Do.
	Multiplier float64

	// Jitter shrinks each delay by a random fraction of itself. The wait
	// stays in [delay*(1-Jitter), delay]. Zero means no jitter. Values
	// outside 0..1 and non-finite values are rejected by Do.
	Jitter float64

	// Retryable reports whether a failure is worth retrying. A nil
	// Retryable retries every failure. A false return ends the run and
	// returns that failure unchanged, even on the final attempt.
	Retryable func(error) bool

	// Wait blocks for one delay or until the context is done. A nil Wait
	// uses a context-aware timer. A non-nil result stops the run and
	// returns the last attempt failure.
	Wait func(ctx context.Context, delay time.Duration) error

	// Rand returns one sample in [0, 1) per jittered wait. A nil Rand uses
	// a concurrency-safe system source. It is called only when the delay is
	// positive and Jitter is positive.
	Rand func() float64
}

// ErrInvalidPolicy is wrapped by every policy validation error returned by
// Do. Use errors.Is to tell an invalid policy apart from an attempt failure
// or an exhausted run.
var ErrInvalidPolicy = errors.New("retry: invalid policy")

// Do runs attempt until it succeeds, the policy says to stop, the attempt
// ceiling is reached, or ctx is canceled.
//
// An invalid policy is rejected with an error wrapping ErrInvalidPolicy that
// names the offending field and rule, before attempt, Wait, or Rand runs. A
// nil attempt panics naming attempt.
//
// Attempt outcomes follow the policy: a failure whose Retryable predicate
// returns false is returned unchanged; a failure on the final permitted
// attempt is returned wrapped as "retry: <max_attempts> attempts: <failure>"
// so identity checks such as errors.Is still find it; cancellation of ctx
// stops the run and returns the last observed attempt failure, never the
// context error. The context error is returned only when ctx is already
// canceled before the first attempt.
//
// Do holds no state between calls and never mutates policy, so one Policy
// value is safe for concurrent Do calls when its callbacks are safe.
func Do(ctx context.Context, policy Policy, attempt func(context.Context) error) error {
	if attempt == nil {
		panic("retry: attempt is nil")
	}
	if err := validate(policy); err != nil {
		return err
	}
	maxAttempts := policy.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 1
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	wait := policy.Wait
	if wait == nil {
		wait = backoff.Wait
	}
	randFn := policy.Rand
	if randFn == nil {
		randFn = rand.Float64
	}
	schedule := backoff.Policy{
		Initial:    policy.Initial,
		Max:        policy.Max,
		Multiplier: policy.Multiplier,
		Jitter:     policy.Jitter,
	}
	var last error
	for n := 1; n <= maxAttempts; n++ {
		if err := ctx.Err(); err != nil {
			if last != nil {
				return last
			}
			return err
		}
		last = attempt(ctx)
		if last == nil {
			return nil
		}
		if policy.Retryable != nil && !policy.Retryable(last) {
			return last
		}
		if ctx.Err() != nil {
			return last
		}
		if n == maxAttempts {
			break
		}
		delay := backoff.RawDelay(schedule, n)
		if delay > 0 && policy.Jitter > 0 {
			delay = backoff.JitteredWait(schedule, delay, randFn())
		}
		if delay > 0 {
			if err := wait(ctx, delay); err != nil {
				return last
			}
		}
		if ctx.Err() != nil {
			return last
		}
	}
	return fmt.Errorf("retry: %d attempts: %w", maxAttempts, last)
}

// invalid returns a policy error naming the field and the rejected rule.
func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidPolicy, field, rule)
}

// validate rejects an invalid policy field by field, in declaration order.
// Zero fields are valid defaults; callback fields are never inspected.
func validate(p Policy) error {
	if p.MaxAttempts < 0 {
		return invalid("max_attempts", "must not be negative")
	}
	if p.Initial < 0 {
		return invalid("initial", "must not be negative")
	}
	if p.Max < 0 {
		return invalid("max", "must not be negative")
	}
	if m := p.Multiplier; m != 0 && (math.IsNaN(m) || math.IsInf(m, 0) || m < 1) {
		return invalid("multiplier", "must be at least 1, or 0 for no growth")
	}
	if j := p.Jitter; math.IsNaN(j) || j < 0 || j > 1 {
		return invalid("jitter", "must be between 0 and 1")
	}
	return nil
}
