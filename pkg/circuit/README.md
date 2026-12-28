# circuit

A circuit breaker brick for Go apps: one `Breaker` seam that admits calls while closed, rejects them with `ErrOpen` while open, and lets one probe through after a cooldown to decide whether to close or reopen, with a validated policy, zero-value defaults, and an injectable clock.

It has no dependencies beyond the standard library. It owns no global state and imports no other brick: an app constructs a `Policy`, calls `circuit.New`, and runs operations through `Breaker.Do`. The accepted behavior contract is `ascii/circuit/circuit.ascii`.

Rendered docs: [Using the circuit brick](https://brickbay.github.io/bricks-go/docs/circuit/).

Use `circuit` when you want:

- **One seam** — `New(policy)` returns a breaker and `Do(operation)` wraps only admission, execution, and outcome recording; the operation is an ordinary function returning an error.
- **Three honest states** — `Closed` admits calls and counts consecutive failures, `Open` rejects calls until the cooldown elapses, and `HalfOpen` admits one probe at a time.
- **Deterministic cooldowns** — an injectable `Clock` advances time in tests without sleeping; the default uses the system clock.
- **Zero-value defaults** — a zero `Policy` is valid: one failure opens, one probe success closes, no cooldown, system clock; negative fields are rejected before the breaker exists.
- **Distinct open errors** — rejected calls return `ErrOpen`, never the operation's error, and invalid wiring returns an error wrapping `ErrInvalidPolicy`.
- **Honest concurrency** — one breaker is safe for concurrent `Do` and `State` calls, operations run without holding the lock, and a half-open probe is the only call admitted at a time.
- **Visible failures** — panics from operations propagate unrecovered, and a panicking probe releases its slot.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/circuit
```

## Quick start

```go
package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/circuit"
)

func main() {
	breaker, err := circuit.New(circuit.Policy{
		FailureThreshold: 3,
		SuccessThreshold: 1,
		OpenTimeout:      30 * time.Second,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	err = breaker.Do(func() error {
		return fetch()
	})
	if errors.Is(err, circuit.ErrOpen) {
		fmt.Println("upstream skipped: breaker is open")
	} else if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
```

A zero `Policy` opens after one failure, has no cooldown, and closes after one probe success. Runnable copy: [`examples/circuit`](../../examples/circuit/).

## Policy

`Policy` is one value with no hidden state. Omitted fields have deliberate zero-value meanings:

| Field | Zero meaning | Notes |
| --- | --- | --- |
| `FailureThreshold` | 1 consecutive failure opens | Counted while closed. Negative is rejected. |
| `SuccessThreshold` | 1 probe success closes | Counted across half-open probes. Negative is rejected. |
| `OpenTimeout` | No cooldown (immediate probe) | How long the breaker stays open. Negative is rejected. |
| `Clock` | System clock | Supplies the current time for cooldown checks and opening timestamps. |

Validation runs before any clock call or state change and checks fields in order: `FailureThreshold`, `SuccessThreshold`, `OpenTimeout`. An invalid policy returns `nil` and an error wrapping `ErrInvalidPolicy` and naming the field:

```go
breaker, err := circuit.New(circuit.Policy{FailureThreshold: -1})
if errors.Is(err, circuit.ErrInvalidPolicy) {
	// wiring error: circuit: invalid policy: failure_threshold: must not be negative
}
```

`Clock` is never inspected for validity, so a nil clock is always accepted. Breakers created from one `Policy` value share no state.

## States and transitions

```text
Closed --failure threshold reached--> Open
Open   --cooldown elapsed-----------> HalfOpen (one probe)
HalfOpen --probe success threshold--> Closed
HalfOpen --probe failure------------> Open (new timestamp)
```

- **Closed** admits calls without a limit. A success resets the consecutive failure count. A failure increments it, and reaching `FailureThreshold` opens the breaker with the current time as the opening timestamp and resets both counters.
- **Open** rejects calls with `ErrOpen` while the current time is before `openedAt + OpenTimeout`. The first call at or after that threshold moves the breaker to half-open, resets the probe success count, and is admitted as the probe.
- **HalfOpen** admits one probe at a time. Other calls return `ErrOpen` without running. A probe success increments the consecutive probe success count: below `SuccessThreshold` the breaker stays half-open and releases the slot; reaching the threshold closes it and resets both counters. A probe failure reopens it with a new opening timestamp and resets the probe count and slot.

`State()` reports the stored state and never advances a cooldown: a breaker whose cooldown has elapsed still reports `StateOpen` until a call is admitted as the probe.

A call admitted while closed whose outcome is recorded after the state has left `Closed` is ignored, so slow in-flight calls cannot reset counters or move the opening timestamp.

## Calls and failures

`Do` returns in one of three ways:

- **Admitted success** — the operation returned `nil`; the breaker returns `nil` and updates its counters.
- **Admitted failure** — the operation's error is returned unchanged, so `errors.Is` still finds it, and the breaker records the failure or probe failure.
- **Rejected** — the breaker is open before the cooldown elapses, or half-open with a probe in flight; `Do` returns `ErrOpen` and never calls the operation.

`ErrOpen` is distinct from `ErrInvalidPolicy` and from operation failures so callers can tell rejection, wiring, and upstream errors apart.

A `nil` operation panics naming `operation` before any lock, clock call, or state change. Panics from the operation or the clock propagate unrecovered. A panicking half-open probe releases its probe slot and leaves the state unchanged, so the next call is admitted as a probe.

## Testability and concurrency

Inject a `Clock` to advance cooldowns without sleeping:

```go
type manualClock struct{ now time.Time }

func (c *manualClock) Now() time.Time            { return c.now }
func (c *manualClock) Advance(d time.Duration)   { c.now = c.now.Add(d) }

clock := &manualClock{now: time.Unix(0, 0)}
breaker, _ := circuit.New(circuit.Policy{
	FailureThreshold: 2,
	OpenTimeout:      10 * time.Second,
	Clock:            clock,
})
```

The breaker consults the clock only when it needs the current time: once while open to test the cooldown, and once when a failed admitted call opens it to timestamp the opening. Closed successes, below-threshold failures, probe successes, and rejected half-open calls with a probe in flight do not consult the clock, and `State` never does.

All mutable state is guarded by one lock held only around admission and outcome recording, so operations run without holding it and may call `State` or `Do` on the same breaker. `State` and `Do` are safe for concurrent calls when the clock is safe.

## When to use it

Use `circuit` when a failing dependency should stop receiving calls for a cooldown, when tests must control time, or when rejected calls must be distinguishable from upstream failures. It owns admission and state transitions only; it does not retry, back off, wait, time out operations, classify failures, return fallbacks, emit metrics or logs, persist state across processes, or import another brick.

## How it compares

`circuit` is deliberately narrow: one breaker value, one policy value, no global state, and no framework.

| Capability | circuit | sony/gobreaker | afex/hystrix-go |
| --- | --- | --- | --- |
| Validated policy before side effects | ✓ `ErrInvalidPolicy` | ✗ panics or defaults | ✗ global settings |
| Injectable clock | ✓ `Clock` | ✓ `IsSuccessful`/custom | ◐ sleeps on real clock |
| Zero-value policy | ✓ | ◐ defaults baked in | ✗ |
| Distinct open error | ✓ `ErrOpen` | ◐ error type | ✓ `ErrCircuitOpen` |
| Concurrent closed calls | ✓ lock-free operations | ✓ | ✓ |
| No process-global state | ✓ | ✓ | ✗ package-level helpers |
| Runtime dependencies | ✓ none | ✓ none | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in

- **sony/gobreaker:** a widely used breaker with counts-based and consecutive-failure settings and a `readyToTrip` callback; time is mostly the real clock and counts are stored in settings.
- **afex/hystrix-go:** a command-oriented breaker with metrics and fallback handlers, configured through package-level settings and goroutine-backed execution.

## Composing with cfg and cli

Bricks do not import each other. Parse settings at the app level and pass a `Policy` in:

```go
failures, err := conf.Int("circuit.failures")
if err != nil {
	return err
}
successes, err := conf.Int("circuit.successes")
if err != nil {
	return err
}
timeout, err := conf.Duration("circuit.timeout")
if err != nil {
	return err
}
breaker, err := circuit.New(circuit.Policy{
	FailureThreshold: failures,
	SuccessThreshold: successes,
	OpenTimeout:      timeout,
})
err = breaker.Do(func() error { return fetch(ctx) })
```

## Behavior contract

`ascii/circuit/circuit.ascii` specifies policy validation and field order, zero-value defaults, breaker construction, the three states and their transitions, cooldown boundaries, single-probe half-open behavior, open-error identity, clock usage, closed-outcome ignoring, panic propagation, and concurrency assumptions. Each normative requirement maps to a test in `pkg/circuit`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `circuit`
- **Manifest:** `pkg/circuit/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (mutable state guarded by one lock; operations run without the lock)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/circuit`
- **Dependencies:** none
