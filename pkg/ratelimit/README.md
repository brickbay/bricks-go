# ratelimit

A token bucket rate limiter brick for Go apps: one `Limiter` seam that admits a call when a token is available, rejects it otherwise, and waits through an injectable callback until a token is available, with a validated policy, zero-value defaults, and an injectable clock.

It has no dependencies beyond the standard library. The default wait uses `internal/backoff`, shared inside the module and not importable by consumers. It owns no global state and imports no other brick: an app builds a `Policy`, calls `ratelimit.New`, and calls `Allow` or `Wait` on the limiter. The accepted behavior contract is `ascii/ratelimit/ratelimit.ascii`.

Rendered docs: [Using the ratelimit brick](https://brickbay.github.io/bricks-go/docs/ratelimit/).

Use `ratelimit` when you want:

- **One seam** — `New(policy)` returns a limiter; `Allow` checks without blocking and `Wait` blocks until a token or cancellation.
- **Batched token refill** — the bucket starts full at `Burst` and adds `Limit` tokens every `Interval`, capped at `Burst`, with fractional progress carried across calls.
- **Deterministic refills** — an injectable `Clock` advances time in tests without sleeping.
- **Injectable waits** — `Wait(ctx, delay)` receives the context and delay; tests record delays and advance a fake clock instead of sleeping, while the default waits on a context-aware timer.
- **Zero-value defaults** — a zero `Policy` means 1 token per second with burst 1; negative fields are rejected before the limiter exists.
- **Honest cancellation** — a canceled context returns its error without consuming a token, and a context observed canceled after a wait leaves the refilled token for the next caller.
- **Honest concurrency** — one limiter is safe for concurrent `Allow` and `Wait` calls, and the lock is released while `Wait` runs.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/ratelimit
```

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/ratelimit"
)

func main() {
	limiter, err := ratelimit.New(ratelimit.Policy{
		Limit:    10,
		Interval: time.Second,
		Burst:    20,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !limiter.Allow() {
		fmt.Println("rate limited")
		return
	}
	if err := limiter.Wait(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

A zero `Policy` allows one burst of 1 and refills one token per second. Runnable copy: [`examples/ratelimit`](../../examples/ratelimit/).

## Policy

`Policy` is one value with no hidden state. Omitted fields have deliberate zero-value meanings:

| Field | Zero meaning | Notes |
| --- | --- | --- |
| `Limit` | 1 token per interval | Tokens added per refill batch. Negative is rejected. |
| `Interval` | 1 second | Span between refill batches. Negative is rejected. |
| `Burst` | Effective `Limit` | Maximum bucket size. Negative is rejected. |
| `Clock` | System clock | Supplies the current time for refill calculations. |
| `Wait` | Context-aware timer sleep | Called only while no token is available; a non-nil result stops `Wait`. |

Validation runs before any clock call or state change and checks fields in order: `Limit`, `Interval`, `Burst`. An invalid policy returns `nil` and an error wrapping `ErrInvalidPolicy` and naming the field:

```go
limiter, err := ratelimit.New(ratelimit.Policy{Limit: -1})
if errors.Is(err, ratelimit.ErrInvalidPolicy) {
	// wiring error: ratelimit: invalid policy: limit: must not be negative
}
```

`Clock` and `Wait` are never inspected for validity, so absent callbacks are always accepted. Limiters created from one `Policy` value share no state.

## Token bucket

A new limiter starts with a full bucket of `Burst` tokens and no refill anchor; the first admission check anchors the refill clock at that moment. New never consults the clock.

Refill works in whole batches:

1. Elapsed time since the anchor is split into whole intervals and a remainder.
2. The remainder is added to accumulated progress; reaching one interval carries a whole interval, so progress stays in `[0, interval)`.
3. Each whole interval adds `Limit` tokens, capped at `Burst`.
4. When the bucket is full, elapsed time is discarded and progress resets to 0. When a refill reaches `Burst`, extra tokens are discarded and progress resets to 0.

A backward clock is treated as zero elapsed time and does not move the anchor backward. With `Limit: 2`, `Interval: 1s`, `Burst: 3` and a clock at `t0`:

| Time | Event | Tokens after |
| --- | --- | --- |
| `t0` | three `Allow` calls | 0 |
| `t0` | fourth `Allow` returns false | 0 |
| `t0 + 0.5s` | `Allow` returns false; wait delay is 500ms | 0 |
| `t0 + 1s` | refill adds 2 tokens | 2 |
| `t0 + 1s` | two `Allow` calls, then false | 0 |

If `Burst` is smaller than `Limit`, each batch is still capped at `Burst`: with `Limit: 5`, `Interval: 1s`, `Burst: 2`, at most two tokens are ever available at once.

## Allow and Wait

`Allow` consults the clock once, refills, and either consumes one token and returns `true` or consumes nothing and returns `false`. It never calls `Wait`.

`Wait(ctx)` loops around the same admission check:

- A nil context panics naming `ctx` before any clock or wait call.
- An already canceled context returns the context error without consulting the clock, consuming a token, or calling `Wait`.
- When a token is available, `Wait` consumes it and returns `nil` without calling the wait callback.
- When no token is available, `Wait` computes the delay to the next refill batch as `Interval - progress`, which is positive and at most one `Interval`, and calls the wait callback with `ctx` and that delay.
- A non-nil wait result is returned unchanged and consumes no token.
- When the wait callback returns `nil`, `Wait` re-checks the context and then the bucket. If the context is observed canceled, it returns the context error and consumes no token; otherwise the loop repeats.

Because the lock is released while the wait callback runs, the callback may call `Allow` or `Wait` on the same limiter. Panics from the clock or wait callback propagate unrecovered.

## Testability and concurrency

Inject a `Clock` and a `Wait` callback to make refills and waits deterministic without sleeping:

```go
type manualClock struct{ now time.Time }

func (c *manualClock) Now() time.Time          { return c.now }
func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

clock := &manualClock{now: time.Unix(0, 0)}
limiter, _ := ratelimit.New(ratelimit.Policy{
	Limit:    1,
	Interval: 10 * time.Second,
	Burst:    1,
	Clock:    clock,
	Wait: func(_ context.Context, d time.Duration) error {
		clock.Advance(d)
		return nil
	},
})
```

The default `Wait` blocks on a context-aware timer and leaves no timer running when it returns. All mutable state is guarded by one lock held only around refill, token consumption, and progress reads. `Allow` and `Wait` are safe for concurrent calls when the clock and wait callbacks are safe; concurrent `Wait` calls may invoke the wait callback concurrently.

## When to use it

Use `ratelimit` when calls to a dependency should be capped to a predictable rate with an allowed burst, when tests must advance refills without sleeping, or when waiting callers must observe cancellation without losing a token. It owns local admission only; it does not retry, break circuits, share limits across processes, support weighted or per-key costs, prioritize queues, emit metrics or logs, persist state, or import another brick.

## How it compares

`ratelimit` is deliberately narrow: one limiter value, one policy value, no global state, and no framework.

| Capability | ratelimit | golang.org/x/time/rate | uber-go/ratelimit |
| --- | --- | --- | --- |
| Policy validated before side effects | ✓ `ErrInvalidPolicy` | ✗ | ✗ |
| Zero-value policy valid | ✓ | ◐ zero limiter allows nothing | ◐ |
| Injectable clock | ✓ `Clock` | ✗ real time | ✓ `WithClock` |
| Injectable wait for tests | ✓ `Wait` | ◐ external clock only | ◐ sleeps or takes |
| Context-aware waiting | ✓ `Wait(ctx)` | ✓ | ◐ varies by API |
| Batched token refill with burst cap | ✓ | ✓ smooth token refill | ◐ leaky bucket |
| No process-global state | ✓ | ✓ | ✓ |
| Runtime dependencies | ✓ none | ✗ module | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in

- **golang.org/x/time/rate:** a token bucket with smooth refill, `Allow`, `Reserve`, and `Wait`; time comes from the real clock, configuration is a pair of rate and burst values, and it lives in a separate module.
- **uber-go/ratelimit:** a leaky bucket with `Take` and optional clock injection through options, configured by per-interval and burst/slack options rather than a validated policy, and it lives in a separate module.

## Composing with cfg and cli

Bricks do not import each other. Parse limiter settings at the app level and pass a `Policy` in:

```go
limit, err := conf.Int("ratelimit.limit")
if err != nil {
	return err
}
interval, err := conf.Duration("ratelimit.interval")
if err != nil {
	return err
}
burst, err := conf.Int("ratelimit.burst")
if err != nil {
	return err
}
limiter, err := ratelimit.New(ratelimit.Policy{
	Limit:    limit,
	Interval: interval,
	Burst:    burst,
})
if err != nil {
	return err
}
if err := limiter.Wait(ctx); err != nil {
	return err
}
```

## Behavior contract

`ascii/ratelimit/ratelimit.ascii` specifies policy validation and field order, zero-value defaults, construction, bucket refill and saturation, `Allow` behavior, `Wait` cancellation and looping rules, delay computation, default wait behavior, panic propagation, and concurrency assumptions. Each normative requirement maps to a test in `pkg/ratelimit`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `ratelimit`
- **Manifest:** `pkg/ratelimit/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (mutable state guarded by one lock; waits run outside the lock)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/ratelimit`
- **Dependencies:** none
