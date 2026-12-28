package backoff_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/internal/backoff"
)

func TestRawDelayZeroAndBoundaries(t *testing.T) {
	if got := backoff.RawDelay(backoff.Policy{}, 1); got != 0 {
		t.Fatalf("zero policy raw delay = %v, want 0", got)
	}
	if got := backoff.RawDelay(backoff.Policy{Initial: time.Second}, 0); got != 0 {
		t.Fatalf("failed attempt 0 raw delay = %v, want 0", got)
	}
	if got := backoff.RawDelay(backoff.Policy{Initial: time.Second, Multiplier: 2}, 1); got != time.Second {
		t.Fatalf("first attempt raw delay = %v, want 1s", got)
	}
}

func TestRawDelayExponentialWithCap(t *testing.T) {
	p := backoff.Policy{
		Initial:    100 * time.Millisecond,
		Multiplier: 2,
		Max:        500 * time.Millisecond,
	}
	want := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		500 * time.Millisecond,
		500 * time.Millisecond,
	}
	for i, expected := range want {
		if got := backoff.RawDelay(p, i+1); got != expected {
			t.Fatalf("RawDelay(%d) = %v, want %v", i+1, got, expected)
		}
	}
}

func TestRawDelayZeroMultiplierKeepsInitial(t *testing.T) {
	p := backoff.Policy{Initial: 50 * time.Millisecond, Multiplier: 0}
	for attempt := 1; attempt <= 4; attempt++ {
		if got := backoff.RawDelay(p, attempt); got != 50*time.Millisecond {
			t.Fatalf("RawDelay(%d) = %v, want 50ms", attempt, got)
		}
	}
}

func TestRawDelayTruncatesAndSaturates(t *testing.T) {
	p := backoff.Policy{Initial: 10 * time.Nanosecond, Multiplier: 1.5}
	want := []time.Duration{10, 15, 22, 33}
	for i, expected := range want {
		if got := backoff.RawDelay(p, i+1); got != expected {
			t.Fatalf("RawDelay(%d) = %v, want %v", i+1, got, expected)
		}
	}

	maxDuration := time.Duration(math.MaxInt64)
	saturating := backoff.Policy{Initial: maxDuration / 2, Multiplier: 10}
	if got := backoff.RawDelay(saturating, 2); got != maxDuration {
		t.Fatalf("saturating RawDelay = %v, want %v", got, maxDuration)
	}
}

func TestJitteredWaitBoundsAndClamping(t *testing.T) {
	p := backoff.Policy{Jitter: 0.5}
	if got := backoff.JitteredWait(p, time.Second, 0.5); got != 750*time.Millisecond {
		t.Fatalf("JitteredWait = %v, want 750ms", got)
	}
	if got := backoff.JitteredWait(p, time.Second, -0.5); got != time.Second {
		t.Fatalf("JitteredWait with negative sample = %v, want 1s", got)
	}
	if got := backoff.JitteredWait(p, time.Second, 1.5); got != 500*time.Millisecond {
		t.Fatalf("JitteredWait with sample above one = %v, want 500ms", got)
	}
	if got := backoff.JitteredWait(backoff.Policy{Jitter: 1}, time.Second, 1); got != 0 {
		t.Fatalf("JitteredWait with full jitter and sample one = %v, want 0", got)
	}
	if got := backoff.JitteredWait(backoff.Policy{}, 0, 0.5); got != 0 {
		t.Fatalf("JitteredWait on zero raw = %v, want 0", got)
	}
}

func TestWaitNonPositiveReturnsImmediately(t *testing.T) {
	if err := backoff.Wait(context.Background(), 0); err != nil {
		t.Fatalf("Wait(0) = %v, want nil", err)
	}
	if err := backoff.Wait(context.Background(), -time.Second); err != nil {
		t.Fatalf("Wait(-1s) = %v, want nil", err)
	}
}

func TestWaitSleepsThenReturns(t *testing.T) {
	start := time.Now()
	if err := backoff.Wait(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("Wait = %v, want nil", err)
	}
	if elapsed := time.Since(start); elapsed < time.Millisecond {
		t.Fatalf("Wait returned after %v, want at least 1ms", elapsed)
	}
}

func TestWaitReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := backoff.Wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
}
