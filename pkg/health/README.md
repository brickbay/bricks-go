# health

A probe registry brick for Go apps: one `Registry` seam that stores named checks, runs them on demand with an aggregate status, an optional per-check timeout bounded by an injectable clock, and an optional cached report from an injectable clock.

It has no dependencies beyond the standard library. It owns no global state and imports no other brick: an app builds a `Policy`, calls `health.New`, registers `Checker` values, and calls `Check` to get a `Report`. The accepted behavior contract is `ascii/health/health.ascii`.

Rendered docs: [Using the health brick](https://brickbay.github.io/bricks-go/docs/health/).

Use `health` when you want:

- **One seam** — `New(policy)` returns a concurrency-safe registry; `Register` and `Check` cover the whole surface.
- **Aggregate status** — `Check` returns one result per registered check in registration order and a report status that is healthy only when every result is.
- **Bounded checks** — a positive `Timeout` runs each check with a derived cancelable context and a clock-driven timer; a timed-out checker is not waited for.
- **Deterministic probes** — timeout timers and cache lifetimes go through an injectable `Clock`, so tests fire timers and advance time instead of sleeping.
- **Cached reports** — a positive `TTL` serves repeated probes without rerunning checks; `Register` clears the cache so a new check is probed immediately.
- **Honest failure modes** — a timed-out result wraps `ErrTimeout`, a panicked checker is recovered into a result wrapping `ErrPanic`, and checker errors are carried unchanged.
- **Zero-value defaults** — a zero `Policy` is a valid uncached, untimeout registry; negative fields are rejected before the registry exists.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/health
```

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/health"
)

func main() {
	r, err := health.New(health.Policy{Timeout: 500 * time.Millisecond})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	r.Register("storage", health.CheckFunc(func(ctx context.Context) error {
		return nil
	}))
	r.Register("upstream", health.CheckFunc(func(ctx context.Context) error {
		return fmt.Errorf("connection refused")
	}))
	report := r.Check(context.Background())
	fmt.Println(report.Status)
	for _, result := range report.Checks {
		fmt.Println(result.Name, result.Status, result.Err)
	}
}
```

A zero `Policy` runs every check synchronously with no timeout and never caches reports. Runnable copy: [`examples/health`](../../examples/health/).

## Policy

`Policy` is one value with no hidden state. Omitted fields have deliberate zero-value meanings:

| Field | Zero meaning | Notes |
| --- | --- | --- |
| `Timeout` | No per-check timeout | Bounds each check with a clock-driven timer. Negative is rejected. |
| `TTL` | No report caching | How long a report is reused between `Check` calls. Negative is rejected. |
| `Clock` | System clock | Supplies the current time and timers. |

Validation runs before any clock call and checks fields in order: `Timeout`, `TTL`. An invalid policy returns `nil` and an error wrapping `ErrInvalidPolicy` and naming the field:

```go
r, err := health.New(health.Policy{Timeout: -time.Second})
if errors.Is(err, health.ErrInvalidPolicy) {
	// wiring error: health: invalid policy: timeout: must not be negative
}
```

`Clock` is never inspected for validity, so an absent clock is always accepted. Registries created from one `Policy` value share no state.

## Checks and reports

Checks are values implementing `Checker` (a single `Check(ctx) error` method); `CheckFunc` adapts an ordinary function. `Register` rejects an empty name, a nil check, and a duplicate name with an error wrapping `ErrInvalidCheck`, in that order, and changes nothing on rejection.

`Check(ctx)` runs every registered check one at a time in registration order and returns a `Report` with one `CheckResult` per check:

1. A nil `ctx` panics naming ctx before any clock call.
2. A check whose context is already done is not invoked; its result is unhealthy with the context error.
3. A checker error is carried unchanged in `result.Err`, so `errors.Is` and sentinel comparisons work.
4. The report status is healthy only when every result is healthy, including an empty registry.

## Timeouts

With a positive `Timeout`, each started check gets exactly one clock timer and runs in its own goroutine with a cancelable context derived from the caller's:

- The checker returning first stops the timer and records its outcome.
- The timer firing first cancels the derived context and records an unhealthy result wrapping `ErrTimeout` that names the timeout; the registry does not wait for the checker to return.
- The parent context being done first stops the timer and records the context error.

A checker panic is recovered in both paths and reported as an unhealthy result wrapping `ErrPanic` that names the check and panic value; it never crashes the process.

## Cached reports

With a positive `TTL`, `Check` observes the clock once at the start: a cached report whose expiry is after that observation is returned as a copy without running checks; otherwise checks run and a copy of the result is stored with expiry equal to the observed start time plus `TTL`, regardless of status. Reports are copies, so mutating a returned report never affects later calls.

With `TTL: 30s` and a cache written at `t0`:

| Call | Checker runs? | Report |
| --- | --- | --- |
| `Check` at `t0` | yes | fresh result, cached until `t0+30s` |
| `Check` at `t0+29s` | no | cached copy of the `t0` result |
| `Check` at `t0+30s` | yes | fresh result, cached until `t0+60s` |
| `Register("beta")` then `Check` | yes | new result over both checks, cached from the new start time |

## Clock calls and concurrency

The clock is consulted at most once per operation:

| Operation | Clock calls |
| --- | --- |
| `Check` | one `Now` when `TTL` is positive; none when `TTL` is 0; one `NewTimer` per started check when `Timeout` is positive; none when `TTL` is 0 and no check starts |
| `Register` | never |
| `New` | never |

A panic from the clock propagates unrecovered and leaves checks and any cached report unchanged. All methods are safe for concurrent use: checks, a generation counter, and the cached report are guarded by one lock, and checkers run without that lock, so concurrent uncached probes may run checkers concurrently. A probe stores its result only when no successful `Register` happened since it snapshotted the checks.

## Testability

Inject a `Clock` that implements `Now` and `NewTimer` so timeouts fire and cache lifetimes advance without sleeping:

```go
type manualClock struct{ now time.Time }

func (c *manualClock) Now() time.Time { return c.now }

func (c *manualClock) NewTimer(d time.Duration) health.Timer {
	timer := &manualTimer{done: make(chan struct{})}
	time.AfterFunc(d, func() { close(timer.done) })
	return timer
}

clock := &manualClock{now: time.Unix(0, 0)}
r, _ := health.New(health.Policy{TTL: time.Minute, Clock: clock})
r.Register("db", health.CheckFunc(func(ctx context.Context) error { return nil }))
first := r.Check(context.Background())
clock.now = clock.now.Add(time.Second)
second := r.Check(context.Background()) // cached; the db check did not run
```

## When to use it

Use `health` when an app exposes readiness or liveness over named dependency checks with one aggregate answer, needs bounded probes in tests or production, or wants repeated probes served from a cached report without a framework. It owns no HTTP handler, response format, background prober, parallel check execution, per-check timeouts different from the policy timeout, retries, metrics, degradation severities beyond healthy and unhealthy, or persistent state, and it does not import another brick.

## How it compares

`health` is deliberately narrow: one registry value, one policy value, no global state, no HTTP handler, and no framework.

| Capability | health | net/http handlers | heptiolabs/healthcheck | alexliesenfeld/health |
| --- | --- | --- | --- | --- |
| Named checks with one aggregate status | ✓ | ◐ hand-rolled | ✓ | ✓ |
| Policy validated before side effects | ✓ `ErrInvalidPolicy` | ✗ | ✗ | ◐ options |
| Zero-value policy valid | ✓ | n/a | ✗ | ✗ |
| Per-check timeout | ✓ clock-driven | ◐ context only | ✓ real timer | ✓ configurable |
| Injectable clock and timers | ✓ `Clock` | ◐ request context only | ✗ real timers | ✗ uses real time |
| Cached report with TTL | ✓ `TTL` | ✗ | ◐ fixed cache | ✓ configurable |
| Register clears stale cache | ✓ | ✗ | ✗ | ◐ cache reset |
| Panicking checker recovered into a result | ✓ `ErrPanic` | ✗ | ✗ | ✗ |
| HTTP handler and response format included | ✗ by design | ✓ | ✓ | ✓ |
| No process-global state | ✓ | ✓ | ✓ | ✓ |
| Runtime dependencies | ✓ none | ✓ stdlib | ✗ module | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in

- **net/http handlers:** hand-rolled probes have no shared policy, validation, timeout, or report caching unless the app builds them; they do give full control over the HTTP response.
- **heptiolabs/healthcheck:** an HTTP handler library for liveness and readiness endpoints with named checks and timeouts, using real timers and a fixed cache rather than an injectable clock; it lives in a separate module.
- **alexliesenfeld/health:** a configurable health checker with named checks, timeouts, caching, and an HTTP handler; configuration is wired through options against real time, and it lives in a separate module.

## Composing with cfg and cli

Bricks do not import each other. Parse health settings at the app level and pass a `Policy` in:

```go
timeout, err := conf.Duration("health.timeout")
if err != nil {
	return err
}
ttl, err := conf.Duration("health.ttl")
if err != nil {
	return err
}
r, err := health.New(health.Policy{Timeout: timeout, TTL: ttl})
if err != nil {
	return err
}
report := r.Check(ctx)
```

## Behavior contract

`ascii/health/health.ascii` specifies policy validation and field order, zero-value defaults, construction, registration rules and cache invalidation, check ordering and aggregate status, timeout and cancellation outcomes, panic recovery, cached report lifetimes and copy isolation, clock call boundaries, and concurrency assumptions. Each normative requirement maps to a test in `pkg/health`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `health`
- **Manifest:** `pkg/health/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (checks, generation, and cached report guarded by one lock)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/health`
- **Dependencies:** none
