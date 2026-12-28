# retry

A retry brick for Go apps: one `Do` seam that runs an attempt until it succeeds, the caller declines to retry, the attempt ceiling is reached, or the context is canceled, with validated exponential backoff, an optional delay cap, proportional jitter from an injectable sample source, and a context-aware wait callback.

It has no dependencies beyond the standard library. The backoff schedule and default wait use `internal/backoff`, shared inside the module and not importable by consumers. It owns no global state and imports no other brick: an app builds a `Policy`, passes it to `retry.Do`, and reads retry settings from `cfg` or `cli` values itself. The accepted behavior contract is `ascii/retry/retry.ascii`.

Rendered docs: [Using the retry brick](https://brickbay.github.io/bricks-go/docs/retry/).

Use `retry` when you want:

- **One seam** — `Do(ctx, policy, attempt)` wraps only the attempt loop; the operation itself is an ordinary function returning an error.
- **Deterministic backoff** — initial delay, multiplier, optional cap, and truncation to whole nanoseconds, so schedules match in tests.
- **Bounded jitter** — each wait shrinks by a random fraction of itself, and the sample source is injectable for reproducible output.
- **Final failures on demand** — a `Retryable` predicate marks failures that must not be retried and returns them unchanged.
- **Injectable waits** — `Wait` receives the context and delay; tests record waits instead of sleeping, while the default sleeps on a context-aware timer.
- **Honest cancellation** — cancellation stops retrying without discarding the last attempt failure; the context error is returned only when the context was already canceled before the first attempt.
- **Visible wiring errors** — an invalid policy is rejected before any attempt, wait, or sample with an error wrapping `ErrInvalidPolicy`.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/retry
```

## Quick start

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/retry"
)

func main() {
	policy := retry.Policy{
		MaxAttempts: 4,
		Initial:     100 * time.Millisecond,
		Max:         time.Second,
		Multiplier:  2,
		Jitter:      0.25,
		Retryable: func(err error) bool {
			return !errors.Is(err, context.Canceled)
		},
	}
	attempts := 0
	err := retry.Do(context.Background(), policy, func(ctx context.Context) error {
		attempts++
		if attempts < 3 {
			return errors.New("temporary upstream error")
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("succeeded after %d attempts\n", attempts)
}
```

A zero `Policy` performs one attempt with no wait, no jitter, and no growth. Runnable copy: [`examples/retry`](../../examples/retry/).

## Policy

`Policy` is one value with no hidden state. Omitted fields have deliberate zero-value meanings:

| Field | Zero meaning | Notes |
| --- | --- | --- |
| `MaxAttempts` | 1 total attempt | Includes the first try. Negative is rejected. |
| `Initial` | No wait between attempts | Delay after the first failure. Negative is rejected. |
| `Max` | Uncapped delay | Caps the computed delay before jitter. Negative is rejected. |
| `Multiplier` | No growth (same as 1) | Values below 1 other than 0, and non-finite values, are rejected. |
| `Jitter` | No jitter | Fraction in `0..1`; outside or non-finite is rejected. |
| `Retryable` | Retry every failure | `false` returns that failure unchanged, even on the final attempt. |
| `Wait` | Context-aware timer sleep | Called only for a positive wait; a non-nil result stops retrying. |
| `Rand` | Concurrency-safe system source | Called only when the raw delay and jitter are positive. |

Validation runs before any side effect and checks fields in order: `MaxAttempts`, `Initial`, `Max`, `Multiplier`, `Jitter`. An invalid policy returns an error wrapping `ErrInvalidPolicy` and naming the field:

```go
err := retry.Do(ctx, retry.Policy{Multiplier: 0.5}, attempt)
if errors.Is(err, retry.ErrInvalidPolicy) {
	// wiring error: retry: invalid policy: multiplier: must be at least 1, or 0 for no growth
}
```

`Retryable`, `Wait`, and `Rand` are never inspected for validity, so an absent callback is always accepted.

## Backoff and jitter

For failed attempt number `k` (1-based, so the first failure uses the first step), the raw delay starts at `Initial` and is multiplied once per earlier failure, truncating to whole nanoseconds after each step. `Max`, when positive, caps the result; otherwise growth saturates at the largest representable duration instead of overflowing.

With jitter `j` and sample `u` clamped to `0..1`, the wait is:

```text
wait = raw - floor(raw * j * u)
```

so the wait stays in `[raw*(1-j), raw]` and never goes negative. With `Initial: 100ms`, `Multiplier: 2`, `Max: 500ms`, `Jitter: 0`:

| Failed attempt | Raw | Wait |
| --- | --- | --- |
| 1 | 100ms | 100ms |
| 2 | 200ms | 200ms |
| 3 | 400ms | 400ms |
| 4 | 500ms (capped) | 500ms |

One sample is drawn per positive raw delay when jitter is positive. A raw delay of 0 or jitter of 0 skips both the sample and the wait; a jittered wait that reaches 0 skips calling `Wait` but still uses that one sample.

## Stopping and failures

`Do` returns in one of four ways:

- **Success** — `attempt` returned `nil`; `Wait` and `Rand` are not called.
- **Final failure** — `Retryable` returned `false`; the exact attempt failure is returned unchanged, even on the final permitted attempt.
- **Exhausted** — the final permitted attempt failed; the result wraps the last failure as `retry: <n> attempts: <failure>`, so `errors.Is` still finds the cause, and it is not an `ErrInvalidPolicy`.
- **Canceled** — the context was already canceled before the first attempt, so the context error is returned and nothing else runs.

Once an attempt failure has been observed, cancellation or a non-nil `Wait` result stops retrying but returns that last failure unchanged. The context error is never substituted for it.

A `nil` attempt function panics naming `attempt`. Panics from `attempt`, `Retryable`, `Wait`, or `Rand` propagate unrecovered.

```go
policy := retry.Policy{
	MaxAttempts: 3,
	Initial:     50 * time.Millisecond,
	Retryable:   func(err error) bool { return !errors.Is(err, errPermanent) },
}
err := retry.Do(ctx, policy, func(ctx context.Context) error { return fetch(ctx) })
```

## Testability and concurrency

Inject `Wait` and `Rand` to make a run fully deterministic without sleeping:

```go
var waits []time.Duration
samples := []float64{0.5}
policy := retry.Policy{
	MaxAttempts: 3,
	Initial:     time.Second,
	Jitter:      0.5,
	Wait: func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	},
	Rand: func() float64 {
		s := samples[0]
		samples = samples[1:]
		return s
	},
}
```

The default `Wait` sleeps on a timer and returns as soon as the context is canceled, leaving no timer running. The default `Rand` uses a concurrency-safe system source. `Do` holds no state between calls and never mutates the policy, so one `Policy` value is safe for concurrent `Do` calls when its callbacks are safe. Callbacks are invoked sequentially within one `Do` call.

## When to use it

Use `retry` when a call should be tried a bounded number of times with predictable backoff, when tests must not sleep, or when cancellation must not hide the last real failure. It owns attempt scheduling only; it does not open circuit breakers, rate limit, hedge requests, share retry budgets across calls, extend deadlines, add per-attempt timeouts, log or emit metrics, or persist state.

## How it compares

`retry` is deliberately narrow: one loop, one policy value, no global state, and no framework.

| Capability | retry | cenkalti/backoff | avast/retry-go |
| --- | --- | --- | --- |
| Backoff with cap and multiplier | ✓ | ✓ | ✓ |
| Jitter with injectable source | ✓ `Rand` | ✓ | ✓ random delay types |
| Injectable wait for tests | ✓ `Wait` | ✓ clock | ✓ delay types |
| Permanent-error predicate | ✓ `Retryable` | ✓ `Permanent` | ✓ `RetryIf` |
| Policy validated before side effects | ✓ `ErrInvalidPolicy` | ◐ errors at run time | ✗ |
| Cancellation keeps last failure | ✓ | ◐ varies | ◐ varies |
| No process-global state | ✓ | ✗ package-level helpers | ✗ package-level helpers |
| Runtime dependencies | ✓ none | ✗ module | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in

- **cenkalti/backoff:** backoff policies, clocks, and permanent errors, exposed through a package-level retry helper and backoff types; behavior on cancellation depends on the policy wrapper you call.
- **avast/retry-go:** package-level `Retry` with delay types and configurable on-retry hooks; global defaults and package functions rather than an injected seam.

## Composing with cfg and cli

Bricks do not import each other. Parse settings at the app level and pass a `Policy` in:

```go
attempts, err := conf.Int("retry.attempts")
if err != nil {
	return err
}
initial, err := conf.Duration("retry.initial")
if err != nil {
	return err
}
policy := retry.Policy{
	MaxAttempts: attempts,
	Initial:     initial,
	Max:         maxDelay,
	Multiplier:  multiplier,
	Jitter:      jitter,
}
err = retry.Do(ctx, policy, func(ctx context.Context) error { return fetch(ctx) })
```

## Behavior contract

`ascii/retry/retry.ascii` specifies policy validation and field order, raw delay growth and saturation, jitter clamping and bounds, attempt loop stopping rules, cancellation and wait interruption, invalid-policy errors, attempted wrapping, panic propagation, and concurrency assumptions. Each normative requirement maps to a test in `pkg/retry`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `retry`
- **Manifest:** `pkg/retry/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (one policy value is immutable and reusable; callbacks are invoked sequentially per call)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/retry`
- **Dependencies:** none
