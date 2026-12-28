# cache

An in-memory key/value cache brick for Go apps: one `Cache` seam that stores string values under string keys with an optional fixed TTL and capacity, lazy expiry from an injectable clock, least-recently-used eviction, and concurrency-safe state.

It has no dependencies beyond the standard library. It owns no global state and imports no other brick: an app builds a `Policy`, calls `cache.New`, and calls `Get`, `Set`, `Delete`, or `Len` on the cache. The accepted behavior contract is `ascii/cache/cache.ascii`.

Rendered docs: [Using the cache brick](https://brickbay.github.io/bricks-go/docs/cache/).

Use `cache` when you want:

- **One seam** — `New(policy)` returns a concurrency-safe cache; `Get`, `Set`, `Delete`, and `Len` cover the whole surface.
- **Deterministic expiry** — a fixed TTL checked lazily against an injectable `Clock`, so tests advance time instead of sleeping.
- **Bounded memory** — a positive `Capacity` evicts the least recently used entry when a new key needs room; zero means unbounded.
- **Expired entries do not displace live ones** — inserting at capacity removes expired entries before evicting a live LRU entry.
- **Zero-value defaults** — a zero `Policy` is a valid unbounded cache whose entries never expire; negative fields are rejected before the cache exists.
- **Honest concurrency** — all mutable state is guarded by one lock, and a clock panic leaves the cache usable after release.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/cache
```

## Quick start

```go
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cache"
)

func main() {
	c, err := cache.New(cache.Policy{
		Capacity: 1000,
		TTL:      time.Minute,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	c.Set("user:42", "ada")
	if value, ok := c.Get("user:42"); ok {
		fmt.Println("hit:", value)
	}
	c.Delete("user:42")
	fmt.Println("len:", c.Len())
}
```

A zero `Policy` is an unbounded cache whose entries never expire. Runnable copy: [`examples/cache`](../../examples/cache/).

## Policy

`Policy` is one value with no hidden state. Omitted fields have deliberate zero-value meanings:

| Field | Zero meaning | Notes |
| --- | --- | --- |
| `Capacity` | Unbounded | Maximum number of entries. Negative is rejected. |
| `TTL` | No expiry | Lifetime of each entry from its last `Set`. Negative is rejected. |
| `Clock` | System clock | Supplies the current time for expiry checks. |

Validation runs before any clock call or state change and checks fields in order: `Capacity`, `TTL`. An invalid policy returns `nil` and an error wrapping `ErrInvalidPolicy` and naming the field:

```go
c, err := cache.New(cache.Policy{Capacity: -1})
if errors.Is(err, cache.ErrInvalidPolicy) {
	// wiring error: cache: invalid policy: capacity: must not be negative
}
```

`Clock` is never inspected for validity, so an absent clock is always accepted. Caches created from one `Policy` value share no state.

## Entries, expiry, and eviction

Entries are stored as text values under text keys in recency order:

1. `Set` inserts a new entry or replaces an existing one, marks it most recently used, and refreshes its expiry to `now + TTL` when `TTL` is positive.
2. `Get` returns a live value and marks the entry most recently used. An absent or expired key returns `("", false)`; an expired entry is removed.
3. `Delete` removes a live entry and returns `true`. It removes an expired entry and returns `false`, so a miss never returns true for stale data.
4. `Len` removes every expired entry and returns the count of live entries without changing recency order.

An entry is expired when the observed clock time is at or after its expiry time. Expiry is lazy: entries are removed by the operation that observes them, with no background cleanup goroutine.

When `Capacity` is positive and `Set` inserts a new key while the cache is full, expired entries are removed first using the observed time. If live entries still fill the cache, the least recently used entry is evicted. Updating an existing key never evicts. `Capacity: 0` never evicts.

With `Capacity: 2`, `TTL: 0`:

| Step | Cache state (most to least recent) |
| --- | --- |
| `Set("a", "1")` | `a` |
| `Set("b", "2")` | `b`, `a` |
| `Get("a")` returns `1`, `true` | `a`, `b` |
| `Set("c", "3")` evicts `b` | `c`, `a` |
| `Get("b")` returns `""`, `false` | `c`, `a` |

## Clock calls and concurrency

The clock is consulted at most once per operation:

| Operation | Clock calls |
| --- | --- |
| `Set` | once when `TTL` is positive; never when `TTL` is 0 |
| `Get` | once when the key is present and `TTL` is positive; never on a miss or when `TTL` is 0 |
| `Delete` | once when the key is present and `TTL` is positive; never on a miss or when `TTL` is 0 |
| `Len` | once when `TTL` is positive; never when `TTL` is 0 |

A panic from the clock propagates unrecovered. The lock is released and entries and recency stay unchanged, so the cache remains usable if the caller recovers. All methods are safe for concurrent use; one lock guards entries, expiry timestamps, and recency order, and the clock is called while that lock is held.

## Testability

Inject a `Clock` so expiry is deterministic without sleeping:

```go
type manualClock struct{ now time.Time }

func (c *manualClock) Now() time.Time          { return c.now }
func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

clock := &manualClock{now: time.Unix(0, 0)}
c, _ := cache.New(cache.Policy{Capacity: 100, TTL: time.Minute, Clock: clock})
c.Set("key", "value")
clock.Advance(time.Minute)
_, ok := c.Get("key") // false: expired at exactly TTL
```

## When to use it

Use `cache` when an app needs a small local string cache with a predictable TTL and capacity bound, deterministic expiry in tests, or LRU eviction without a dependency. It owns local volatile storage only; it does not persist, share entries across processes, run background cleanup, support per-entry TTLs or arbitrary value types, choose other eviction policies, emit metrics or logs, or import another brick.

## How it compares

`cache` is deliberately narrow: one cache value, one policy value, no global state, and no framework.

| Capability | cache | sync.Map | patrickmn/go-cache | hashicorp/golang-lru/v2 |
| --- | --- | --- | --- | --- |
| Policy validated before side effects | ✓ `ErrInvalidPolicy` | ✗ | ✗ | ✗ |
| Zero-value policy valid | ✓ unbounded, no expiry | ✓ | ✗ | ✗ |
| Injectable clock | ✓ `Clock` | ✗ | ✗ | ◐ expirable package |
| Fixed TTL with lazy expiry | ✓ | ✗ | ✓ janitor | ◐ expirable package |
| Capacity with LRU eviction | ✓ | ✗ | ✗ | ✓ |
| No process-global state | ✓ | ✓ | ✓ | ✓ |
| Runtime dependencies | ✓ none | ✓ stdlib | ✗ module | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in

- **`sync.Map`:** a concurrency-safe map in the standard library with no capacity bound, expiry, or policy validation.
- **`patrickmn/go-cache`:** an in-memory cache with expiration and periodic cleanup in a separate module, without an injectable clock or validated policy.
- **`hashicorp/golang-lru/v2`:** a generic LRU cache in a separate module, with expiration available through its expirable package.

## Composing with cfg and cli

Bricks do not import each other. Parse cache settings at the app level and pass a `Policy` in:

```go
capacity, err := conf.Int("cache.capacity")
if err != nil {
	return err
}
ttl, err := conf.Duration("cache.ttl")
if err != nil {
	return err
}
c, err := cache.New(cache.Policy{
	Capacity: capacity,
	TTL:      ttl,
})
if err != nil {
	return err
}
c.Set("user:42", "ada")
```

## Behavior contract

`ascii/cache/cache.ascii` specifies policy validation and field order, zero-value defaults, construction, lookup and expiry rules, LRU recency and eviction order, expired-entry cleanup before eviction, deletion semantics, length counting, clock call boundaries, panic propagation, and concurrency assumptions. Each normative requirement maps to a test in `pkg/cache`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `cache`
- **Manifest:** `pkg/cache/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (all mutable state guarded by one lock)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/cache`
- **Dependencies:** none
