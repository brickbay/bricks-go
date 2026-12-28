// Package clock provides the shared time seams used by bricks: a current-time
// Clock and a one-shot TimerClock, each with a system-backed default.
package clock

import "time"

// Clock supplies the current time.
type Clock interface {
	Now() time.Time
}

// SystemClock is the real-time Clock backed by time.Now.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// Timer is a one-shot deadline handle. Done becomes ready once the duration
// elapses; Stop releases the handle without firing.
type Timer interface {
	Done() <-chan struct{}
	Stop()
}

// TimerClock supplies one-shot timers.
type TimerClock interface {
	NewTimer(d time.Duration) Timer
}

// SystemTimerClock is the real-time TimerClock backed by the standard library
// timer.
type SystemTimerClock struct{}

// NewTimer implements TimerClock.
func (SystemTimerClock) NewTimer(d time.Duration) Timer {
	rt := &systemTimer{done: make(chan struct{})}
	rt.timer = time.AfterFunc(d, func() { close(rt.done) })
	return rt
}

type systemTimer struct {
	done  chan struct{}
	timer *time.Timer
}

func (t *systemTimer) Done() <-chan struct{} { return t.done }

func (t *systemTimer) Stop() { t.timer.Stop() }
