// Package backoff provides shared delay scheduling and waiting seams used by
// bricks that compute exponential backoff with proportional jitter.
package backoff

import (
	"context"
	"math"
	"time"
)

// Policy describes exponential delay growth and proportional jitter.
//
// A zero Policy means no wait: zero Initial yields a zero delay, zero Max is
// uncapped, zero Multiplier means no growth, and zero Jitter means no jitter.
type Policy struct {
	// Initial is the delay after the first failed attempt. Zero means no
	// wait.
	Initial time.Duration

	// Max caps the computed delay before jitter when positive. Zero means
	// the delay grows uncapped.
	Max time.Duration

	// Multiplier scales the delay once per earlier failed attempt. Zero
	// means no growth.
	Multiplier float64

	// Jitter shrinks each delay by a random fraction of itself. Zero means
	// no jitter.
	Jitter float64
}

// maxDuration is the largest representable duration, where uncapped growth
// saturates instead of wrapping.
const maxDuration = time.Duration(math.MaxInt64)

// RawDelay computes the delay after failedAttempt failed attempts: Initial
// multiplied once per earlier failure, truncated to whole nanoseconds, then
// capped at Max or saturated at the largest duration.
//
// Precondition: the policy fields passed validation.
func RawDelay(p Policy, failedAttempt int) time.Duration {
	if failedAttempt < 1 || p.Initial <= 0 {
		return 0
	}
	delay := p.Initial
	if p.Max > 0 && delay > p.Max {
		delay = p.Max
	}
	m := p.Multiplier
	if m == 0 {
		m = 1
	}
	for n := 1; n < failedAttempt; n++ {
		if m == 1 || delay == maxDuration || (p.Max > 0 && delay == p.Max) {
			break
		}
		next := scale(delay, m)
		if p.Max > 0 {
			if next >= p.Max {
				delay = p.Max
				break
			}
			delay = next
			continue
		}
		if next <= delay {
			break
		}
		delay = next
	}
	return delay
}

// scale multiplies a duration by a positive factor, truncating to whole
// nanoseconds and saturating at the largest representable duration.
func scale(d time.Duration, m float64) time.Duration {
	f := float64(d) * m
	if f >= float64(maxDuration) {
		return maxDuration
	}
	return time.Duration(f)
}

// JitteredWait shrinks raw by Jitter times one sample, clamped to 0..1, so
// the wait stays in [raw*(1-Jitter), raw] and never goes negative.
//
// Precondition: the policy fields passed validation.
func JitteredWait(p Policy, raw time.Duration, sample float64) time.Duration {
	if raw <= 0 || p.Jitter == 0 || sample <= 0 {
		return raw
	}
	j := p.Jitter
	if j > 1 {
		j = 1
	}
	if sample > 1 {
		sample = 1
	}
	reduction := float64(raw) * j * sample
	if reduction <= 0 {
		return raw
	}
	if reduction >= float64(raw) {
		return 0
	}
	return raw - time.Duration(reduction)
}

// Wait blocks for delay on a timer and returns as soon as ctx is canceled,
// leaving no timer running when it returns.
func Wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
