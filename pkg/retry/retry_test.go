package retry_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/retry"
)

var errBoom = errors.New("boom")

// recWait builds a Wait callback that records each delay and returns err.
func recWait(delays *[]time.Duration, err error) func(context.Context, time.Duration) error {
	return func(_ context.Context, d time.Duration) error {
		*delays = append(*delays, d)
		return err
	}
}

func TestZeroPolicySuccess(t *testing.T) {
	calls := 0
	err := retry.Do(context.Background(), retry.Policy{}, func(context.Context) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("Do returned %v, want nil", err)
	}
	if calls != 1 {
		t.Fatalf("attempt calls = %d, want 1", calls)
	}
}

func TestZeroPolicyFailureIsWrapped(t *testing.T) {
	var waits []time.Duration
	randCalls := 0
	policy := retry.Policy{
		Wait: recWait(&waits, nil),
		Rand: func() float64 {
			randCalls++
			return 0.5
		},
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error %v does not wrap %v", err, errBoom)
	}
	if !strings.Contains(err.Error(), "retry: 1 attempts:") {
		t.Fatalf("Do error %q does not name the attempt count", err.Error())
	}
	if len(waits) != 0 {
		t.Fatalf("waits = %v, want none", waits)
	}
	if randCalls != 0 {
		t.Fatalf("rand calls = %d, want 0", randCalls)
	}
}

func TestInvalidPolicy(t *testing.T) {
	tests := []struct {
		name  string
		field string
		build func(*retry.Policy)
	}{
		{"negative max attempts", "max_attempts", func(p *retry.Policy) { p.MaxAttempts = -1 }},
		{"negative initial", "initial", func(p *retry.Policy) { p.Initial = -time.Nanosecond }},
		{"negative max", "max", func(p *retry.Policy) { p.Max = -time.Nanosecond }},
		{"multiplier below one", "multiplier", func(p *retry.Policy) { p.Multiplier = 0.5 }},
		{"multiplier negative", "multiplier", func(p *retry.Policy) { p.Multiplier = -1 }},
		{"multiplier NaN", "multiplier", func(p *retry.Policy) { p.Multiplier = math.NaN() }},
		{"multiplier infinite", "multiplier", func(p *retry.Policy) { p.Multiplier = math.Inf(1) }},
		{"jitter negative", "jitter", func(p *retry.Policy) { p.Jitter = -0.1 }},
		{"jitter above one", "jitter", func(p *retry.Policy) { p.Jitter = 1.1 }},
		{"jitter NaN", "jitter", func(p *retry.Policy) { p.Jitter = math.NaN() }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var policy retry.Policy
			test.build(&policy)
			attemptCalls := 0
			waitCalls := 0
			randCalls := 0
			policy.Wait = func(context.Context, time.Duration) error {
				waitCalls++
				return nil
			}
			policy.Rand = func() float64 {
				randCalls++
				return 0.5
			}
			err := retry.Do(context.Background(), policy, func(context.Context) error {
				attemptCalls++
				return nil
			})
			if !errors.Is(err, retry.ErrInvalidPolicy) {
				t.Fatalf("Do error = %v, want wrapping ErrInvalidPolicy", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("Do error %q does not name field %q", err.Error(), test.field)
			}
			if attemptCalls != 0 || waitCalls != 0 || randCalls != 0 {
				t.Fatalf("calls = attempt %d, wait %d, rand %d, want all 0", attemptCalls, waitCalls, randCalls)
			}
		})
	}
}

func TestValidationChecksFieldsInOrder(t *testing.T) {
	policy := retry.Policy{
		MaxAttempts: -1,
		Initial:     -time.Second,
		Max:         -time.Second,
		Multiplier:  0.5,
		Jitter:      2,
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error { return nil })
	if !errors.Is(err, retry.ErrInvalidPolicy) {
		t.Fatalf("Do error = %v, want wrapping ErrInvalidPolicy", err)
	}
	if !strings.Contains(err.Error(), "max_attempts") {
		t.Fatalf("Do error %q does not name the first rejected field", err.Error())
	}
	for _, later := range []string{" initial:", " max:", " multiplier:", " jitter:"} {
		if strings.Contains(err.Error(), later) {
			t.Fatalf("Do error %q names later field %q", err.Error(), later)
		}
	}
}

func TestZeroFieldsAreAccepted(t *testing.T) {
	var waits []time.Duration
	calls := 0
	err := retry.Do(context.Background(), retry.Policy{
		MaxAttempts: 2,
		Multiplier:  0,
		Wait:        recWait(&waits, nil),
	}, func(context.Context) error {
		calls++
		if calls == 1 {
			return errBoom
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Do returned %v, want nil", err)
	}
	if calls != 2 {
		t.Fatalf("attempt calls = %d, want 2", calls)
	}
	if len(waits) != 0 {
		t.Fatalf("waits = %v, want none with zero initial delay", waits)
	}
}

func TestExponentialScheduleAndCap(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 5,
		Initial:     100 * time.Millisecond,
		Multiplier:  2,
		Max:         500 * time.Millisecond,
		Wait:        recWait(&waits, nil),
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		return errBoom
	})
	if calls != 5 {
		t.Fatalf("attempt calls = %d, want 5", calls)
	}
	want := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 500 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error %v does not wrap %v", err, errBoom)
	}
	if !strings.Contains(err.Error(), "retry: 5 attempts:") {
		t.Fatalf("Do error %q does not name the attempt count", err.Error())
	}
	if errors.Is(err, retry.ErrInvalidPolicy) {
		t.Fatalf("exhausted error must not look like an invalid policy")
	}
}

func TestMultiplierZeroKeepsInitialDelay(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 4,
		Initial:     50 * time.Millisecond,
		Multiplier:  0,
		Wait:        recWait(&waits, nil),
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	want := []time.Duration{50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestInitialAboveMaxIsCapped(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     2 * time.Second,
		Max:         300 * time.Millisecond,
		Multiplier:  2,
		Wait:        recWait(&waits, nil),
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	want := []time.Duration{300 * time.Millisecond, 300 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestUncappedDelaySaturates(t *testing.T) {
	maxDuration := time.Duration(math.MaxInt64)
	initial := maxDuration / 2
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     initial,
		Multiplier:  10,
		Wait:        recWait(&waits, nil),
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	want := []time.Duration{initial, maxDuration}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestDelayTruncatesToWholeNanoseconds(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 5,
		Initial:     10 * time.Nanosecond,
		Multiplier:  1.5,
		Wait:        recWait(&waits, nil),
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	want := []time.Duration{10, 15, 22, 33}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestJitterFormula(t *testing.T) {
	samples := []float64{0, 0.5, 1}
	sampleIndex := 0
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 4,
		Initial:     time.Second,
		Jitter:      0.5,
		Wait:        recWait(&waits, nil),
		Rand: func() float64 {
			s := samples[sampleIndex]
			sampleIndex++
			return s
		},
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	if sampleIndex != 3 {
		t.Fatalf("rand calls = %d, want 3", sampleIndex)
	}
	want := []time.Duration{time.Second, 750 * time.Millisecond, 500 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestJitterSampleIsClamped(t *testing.T) {
	samples := []float64{-0.5, 1.5}
	sampleIndex := 0
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Second,
		Jitter:      0.5,
		Wait:        recWait(&waits, nil),
		Rand: func() float64 {
			s := samples[sampleIndex]
			sampleIndex++
			return s
		},
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	want := []time.Duration{time.Second, 500 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
}

func TestJitteredWaitCanReachZero(t *testing.T) {
	waitCalls := 0
	randCalls := 0
	policy := retry.Policy{
		MaxAttempts: 2,
		Initial:     time.Second,
		Jitter:      1,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
		Rand: func() float64 {
			randCalls++
			return 1
		},
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	if calls != 2 {
		t.Fatalf("attempt calls = %d, want 2", calls)
	}
	if randCalls != 1 {
		t.Fatalf("rand calls = %d, want 1", randCalls)
	}
	if waitCalls != 0 {
		t.Fatalf("wait calls = %d, want 0 when the jittered wait is zero", waitCalls)
	}
}

func TestNoRandWhenJitterIsZero(t *testing.T) {
	var waits []time.Duration
	randCalls := 0
	policy := retry.Policy{
		MaxAttempts: 2,
		Initial:     100 * time.Millisecond,
		Jitter:      0,
		Wait:        recWait(&waits, nil),
		Rand: func() float64 {
			randCalls++
			return 0.5
		},
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	if randCalls != 0 {
		t.Fatalf("rand calls = %d, want 0", randCalls)
	}
	if len(waits) != 1 || waits[0] != 100*time.Millisecond {
		t.Fatalf("waits = %v, want [100ms]", waits)
	}
}

func TestZeroDelaySkipsWaitAndRand(t *testing.T) {
	waitCalls := 0
	randCalls := 0
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     0,
		Jitter:      0.5,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
		Rand: func() float64 {
			randCalls++
			return 0.5
		},
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		if calls < 3 {
			return errBoom
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Do returned %v, want nil", err)
	}
	if calls != 3 {
		t.Fatalf("attempt calls = %d, want 3", calls)
	}
	if waitCalls != 0 || randCalls != 0 {
		t.Fatalf("calls = wait %d, rand %d, want both 0", waitCalls, randCalls)
	}
}

func TestSuccessAfterFailures(t *testing.T) {
	var waits []time.Duration
	attemptTimes := []time.Time{}
	waitAt := []time.Time{}
	policy := retry.Policy{
		MaxAttempts: 4,
		Initial:     10 * time.Millisecond,
		Multiplier:  2,
		Wait: func(_ context.Context, d time.Duration) error {
			waitAt = append(waitAt, time.Now())
			waits = append(waits, d)
			return nil
		},
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		attemptTimes = append(attemptTimes, time.Now())
		if calls < 3 {
			return errBoom
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Do returned %v, want nil", err)
	}
	if calls != 3 {
		t.Fatalf("attempt calls = %d, want 3", calls)
	}
	want := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits[%d] = %v, want %v", i, waits[i], want[i])
		}
	}
	if len(attemptTimes) != 3 || len(waitAt) != 2 {
		t.Fatalf("timeline = %d attempts, %d waits, want 3 and 2", len(attemptTimes), len(waitAt))
	}
	if waitAt[0].Before(attemptTimes[0]) || waitAt[1].Before(attemptTimes[1]) {
		t.Fatalf("wait observed before the failure that scheduled it")
	}
	if attemptTimes[2].Before(waitAt[1]) {
		t.Fatalf("third attempt observed before the second wait")
	}
}

func TestRetryableStopsImmediately(t *testing.T) {
	sentinel := errors.New("permanent")
	var waits []time.Duration
	randCalls := 0
	policy := retry.Policy{
		MaxAttempts: 5,
		Initial:     time.Second,
		Jitter:      0.5,
		Retryable:   func(error) bool { return false },
		Wait:        recWait(&waits, nil),
		Rand: func() float64 {
			randCalls++
			return 0.5
		},
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		return sentinel
	})
	if err != sentinel {
		t.Fatalf("Do error = %v, want the exact failure %v", err, sentinel)
	}
	if calls != 1 {
		t.Fatalf("attempt calls = %d, want 1", calls)
	}
	if len(waits) != 0 || randCalls != 0 {
		t.Fatalf("calls = wait %d, rand %d, want both 0", len(waits), randCalls)
	}
}

func TestRetryableFalseOnFinalAttemptIsUnwrapped(t *testing.T) {
	sentinel := errors.New("permanent")
	policy := retry.Policy{
		MaxAttempts: 1,
		Retryable:   func(error) bool { return false },
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return sentinel
	})
	if err != sentinel {
		t.Fatalf("Do error = %v, want the exact failure %v", err, sentinel)
	}
	if strings.Contains(err.Error(), "attempts:") {
		t.Fatalf("Do error %q should not be wrapped as exhausted", err.Error())
	}
}

func TestRetryableSelectsFailures(t *testing.T) {
	retryableFailure := errors.New("transient")
	permanentFailure := errors.New("permanent")
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 4,
		Initial:     5 * time.Millisecond,
		Retryable: func(err error) bool {
			return errors.Is(err, retryableFailure)
		},
		Wait: recWait(&waits, nil),
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		if calls == 1 {
			return retryableFailure
		}
		return permanentFailure
	})
	if err != permanentFailure {
		t.Fatalf("Do error = %v, want the exact permanent failure %v", err, permanentFailure)
	}
	if calls != 2 {
		t.Fatalf("attempt calls = %d, want 2", calls)
	}
	if len(waits) != 1 || waits[0] != 5*time.Millisecond {
		t.Fatalf("waits = %v, want [5ms]", waits)
	}
}

func TestCanceledBeforeFirstAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	waitCalls := 0
	randCalls := 0
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Second,
		Jitter:      0.5,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return nil
		},
		Rand: func() float64 {
			randCalls++
			return 0.5
		},
	}
	calls := 0
	err := retry.Do(ctx, policy, func(context.Context) error {
		calls++
		return errBoom
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Do error = %v, want context.Canceled", err)
	}
	if calls != 0 || waitCalls != 0 || randCalls != 0 {
		t.Fatalf("calls = attempt %d, wait %d, rand %d, want all 0", calls, waitCalls, randCalls)
	}
}

func TestCanceledDuringAttemptReturnsLastFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Second,
		Wait:        recWait(&waits, nil),
	}
	calls := 0
	err := retry.Do(ctx, policy, func(context.Context) error {
		calls++
		cancel()
		return errBoom
	})
	if err != errBoom {
		t.Fatalf("Do error = %v, want the last attempt failure %v", err, errBoom)
	}
	if calls != 1 {
		t.Fatalf("attempt calls = %d, want 1", calls)
	}
	if len(waits) != 0 {
		t.Fatalf("waits = %v, want none", waits)
	}
}

func TestCanceledDuringWaitReturnsLastFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Second,
		Wait: func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		},
	}
	calls := 0
	err := retry.Do(ctx, policy, func(context.Context) error {
		calls++
		return errBoom
	})
	if err != errBoom {
		t.Fatalf("Do error = %v, want the last attempt failure %v", err, errBoom)
	}
	if calls != 1 {
		t.Fatalf("attempt calls = %d, want 1", calls)
	}
}

func TestWaitErrorStopsRetry(t *testing.T) {
	interrupted := errors.New("interrupted")
	waitCalls := 0
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Second,
		Wait: func(context.Context, time.Duration) error {
			waitCalls++
			return interrupted
		},
	}
	calls := 0
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		return errBoom
	})
	if err != errBoom {
		t.Fatalf("Do error = %v, want the last attempt failure %v", err, errBoom)
	}
	if calls != 1 || waitCalls != 1 {
		t.Fatalf("calls = attempt %d, wait %d, want 1 and 1", calls, waitCalls)
	}
}

func TestWaitGetsContext(t *testing.T) {
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "value")
	var got context.Context
	policy := retry.Policy{
		MaxAttempts: 2,
		Initial:     time.Nanosecond,
		Wait: func(ctx context.Context, _ time.Duration) error {
			got = ctx
			return nil
		},
	}
	err := retry.Do(ctx, policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	if got != ctx {
		t.Fatalf("wait received %v, want the caller context", got)
	}
}

func TestNilAttemptPanicsNamingAttempt(t *testing.T) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatalf("Do did not panic for a nil attempt")
		}
		text, ok := recovered.(string)
		if !ok || !strings.Contains(text, "attempt") {
			t.Fatalf("panic = %v, want a message naming attempt", recovered)
		}
	}()
	_ = retry.Do(context.Background(), retry.Policy{}, nil)
}

func TestCallbackPanicsPropagate(t *testing.T) {
	tests := []struct {
		name  string
		build func() retry.Policy
	}{
		{
			name: "attempt",
			build: func() retry.Policy {
				return retry.Policy{MaxAttempts: 2}
			},
		},
		{
			name: "retryable",
			build: func() retry.Policy {
				return retry.Policy{MaxAttempts: 2, Retryable: func(error) bool { panic("boom") }}
			},
		},
		{
			name: "wait",
			build: func() retry.Policy {
				return retry.Policy{
					MaxAttempts: 2,
					Initial:     time.Nanosecond,
					Wait:        func(context.Context, time.Duration) error { panic("boom") },
				}
			},
		},
		{
			name: "rand",
			build: func() retry.Policy {
				return retry.Policy{
					MaxAttempts: 2,
					Initial:     time.Nanosecond,
					Jitter:      1,
					Rand:        func() float64 { panic("boom") },
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				recovered := recover()
				if recovered != "boom" {
					t.Fatalf("recovered %v, want boom", recovered)
				}
			}()
			attempt := func(context.Context) error {
				if test.name == "attempt" {
					panic("boom")
				}
				return errBoom
			}
			_ = retry.Do(context.Background(), test.build(), attempt)
		})
	}
}

func TestDefaultWaitSleepsThenReturns(t *testing.T) {
	calls := 0
	policy := retry.Policy{MaxAttempts: 2, Initial: time.Millisecond}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		calls++
		if calls == 1 {
			return errBoom
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Do returned %v, want nil", err)
	}
	if calls != 2 {
		t.Fatalf("attempt calls = %d, want 2", calls)
	}
}

func TestDefaultWaitStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	policy := retry.Policy{MaxAttempts: 2, Initial: time.Hour}
	started := make(chan struct{})
	go func() {
		<-started
		cancel()
	}()
	calls := 0
	err := retry.Do(ctx, policy, func(context.Context) error {
		calls++
		close(started)
		return errBoom
	})
	if err != errBoom {
		t.Fatalf("Do error = %v, want the last attempt failure %v", err, errBoom)
	}
	if calls != 1 {
		t.Fatalf("attempt calls = %d, want 1", calls)
	}
}

func TestDefaultRandStaysInJitterBounds(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 2,
		Initial:     100 * time.Millisecond,
		Jitter:      0.5,
		Wait:        recWait(&waits, nil),
	}
	err := retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("Do error = %v, want wrapping errBoom", err)
	}
	if len(waits) != 1 {
		t.Fatalf("waits = %v, want one wait", waits)
	}
	if waits[0] < 50*time.Millisecond || waits[0] > 100*time.Millisecond {
		t.Fatalf("wait = %v, want within [50ms, 100ms]", waits[0])
	}
}

func TestPolicyIsNotMutated(t *testing.T) {
	var waits []time.Duration
	policy := retry.Policy{
		MaxAttempts: 3,
		Initial:     time.Millisecond,
		Max:         time.Second,
		Multiplier:  2,
		Jitter:      0.25,
		Wait:        recWait(&waits, nil),
		Rand:        func() float64 { return 0.5 },
	}
	before := policy
	_ = retry.Do(context.Background(), policy, func(context.Context) error {
		return errBoom
	})
	if policy.MaxAttempts != before.MaxAttempts ||
		policy.Initial != before.Initial ||
		policy.Max != before.Max ||
		policy.Multiplier != before.Multiplier ||
		policy.Jitter != before.Jitter {
		t.Fatalf("policy changed from %+v to %+v", before, policy)
	}
}

func TestConcurrentDoCalls(t *testing.T) {
	shared := retry.Policy{
		MaxAttempts: 2,
		Initial:     time.Nanosecond,
		Jitter:      0.5,
		Wait:        func(context.Context, time.Duration) error { return nil },
		Rand:        func() float64 { return 0.5 },
	}
	const workers = 16
	var wg sync.WaitGroup
	var failures atomic.Int32
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var calls atomic.Int32
			err := retry.Do(context.Background(), shared, func(context.Context) error {
				if calls.Add(1) == 1 {
					return errBoom
				}
				return nil
			})
			if err != nil {
				failures.Add(1)
			}
		}()
	}
	wg.Wait()
	if failures.Load() != 0 {
		t.Fatalf("%d concurrent Do calls failed", failures.Load())
	}
}
