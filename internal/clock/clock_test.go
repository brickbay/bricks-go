package clock_test

import (
	"testing"
	"time"

	"github.com/brickbay/bricks-go/internal/clock"
)

func TestSystemClockNow(t *testing.T) {
	before := time.Now()
	got := clock.SystemClock{}.Now()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Fatalf("SystemClock.Now() = %v, want within [%v, %v]", got, before, after)
	}
}

func TestSystemTimerClockFires(t *testing.T) {
	timer := clock.SystemTimerClock{}.NewTimer(time.Millisecond)
	select {
	case <-timer.Done():
	case <-time.After(time.Second):
		t.Fatalf("timer did not fire within 1s")
	}
	timer.Stop()
}

func TestSystemTimerClockStopBeforeFire(t *testing.T) {
	timer := clock.SystemTimerClock{}.NewTimer(time.Hour)
	timer.Stop()
	select {
	case <-timer.Done():
		t.Fatalf("stopped timer fired")
	default:
	}
}
