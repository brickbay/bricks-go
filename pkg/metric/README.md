# metric

An in-memory metric registry brick for Go apps: one `Registry` seam that stores named counters and gauges, optionally labeled, and returns deterministic sorted snapshots. Metric attributes are supplied with each recording call; the registry takes no configuration.

It has no dependencies beyond the standard library. It owns no global state and imports no other brick: an app calls `metric.New`, records with `Add` or `Set`, and calls `Snapshot` to get an immutable view. The accepted behavior contract is `ascii/metric/metric.ascii`.

Rendered docs: [Using the metric brick](https://brickbay.github.io/bricks-go/docs/metric/).

Use `metric` when you want:

- **One seam** — `New()` returns a concurrency-safe registry; `Add`, `Set`, and `Snapshot` cover the whole surface.
- **Attributes per recording** — `Add` and `Set` take the metric name, labels, and delta or value on each call; nothing is configured up front.
- **Counters and gauges** — counters only grow through positive `Add` deltas within the signed 64-bit range; gauges hold any signed 64-bit value through `Set`.
- **Deterministic snapshots** — `Snapshot` returns samples sorted by metric name and, within a name, by label values in label-name order, with labels sorted by name, so output is stable in tests.
- **Labels with a fixed schema** — the first recording of a name fixes its kind and sorted label-name set; labels may be passed in any order.
- **Honest failures** — rejected calls wrap `ErrInvalidMetric`, naming the field and rule, and change no state; counter overflow is rejected instead of wrapping.
- **No configuration** — `New()` takes no policy, clock, callback, or external dependency.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/metric
```

## Quick start

```go
package main

import (
	"fmt"
	"os"

	"github.com/brickbay/bricks-go/pkg/metric"
)

func main() {
	r := metric.New()
	if err := r.Add("requests_total", 3, metric.Label{Name: "route", Value: "/orders"}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := r.Set("queue_depth", 7, metric.Label{Name: "worker", Value: "w1"}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	snapshot := r.Snapshot()
	for _, sample := range snapshot.Samples {
		fmt.Println(sample.Kind, sample.Name, sample.Labels, sample.Value)
	}
}
```

Runnable copy: [`examples/metric`](../../examples/metric/).

## Construction

`metric.New()` returns an empty registry. It takes no configuration, clock, callback, or external dependency, and registries created by separate calls share no state. A publisher attaches its own timestamp if it needs one; the registry owns no clock.

## Counters, gauges, and labels

`Add(name, delta, labels...)` records a Counter delta; `delta` must be positive. `Set(name, value, labels...)` stores a Gauge value; any signed 64-bit value is accepted. Rejected calls return an error wrapping `ErrInvalidMetric` that names the field and rule, in this input order:

| Operation | Input check order | Rejections |
| --- | --- | --- |
| `Add` | name, labels, delta | empty name; empty label name; duplicate label names; delta at or below 0 |
| `Set` | name, labels | empty name; empty label name; duplicate label names |

The first successful recording under a name fixes two things:

- **Kind** — `Add` creates a Counter and rejects a Gauge name with field `kind`, rule `must be counter`; `Set` creates a Gauge and rejects a Counter name with field `kind`, rule `must be gauge`.
- **Label schema** — the sorted label names must match on every later call; a mismatch returns field `labels`, rule `must match the metric label names`.

Kind is checked before labels. Labels may be passed in any order and are stored sorted ascending by label name. A rejected call changes no metric, schema, series, or value.

```go
r.Add("hits", 1, metric.Label{Name: "zone", Value: "a"}, metric.Label{Name: "path", Value: "/x"})
r.Add("hits", 1, metric.Label{Name: "path", Value: "/x"}, metric.Label{Name: "zone", Value: "a"})
// one series, labels [path=/x, zone=a], value 2
```

## Overflow and gauges

A counter addition whose result would exceed the signed 64-bit maximum returns field `delta`, rule `would overflow` and leaves the value unchanged. Gauges accept any signed 64-bit value. There is no built-in series cap; bounding label cardinality is an application or publisher concern.

## Snapshots

`Snapshot()` does not mutate state and returns every recorded series sorted ascending by metric name and, within a name, by label values in the metric's sorted label-name order. Each sample carries its kind, labels sorted by name, and value. An empty registry returns zero samples. Returned slices are fresh, so mutating a snapshot never affects the registry or later snapshots.

## Publishing

`Snapshot()` is the publication seam. The brick does not encode, timestamp, or send metrics; the app decides push or pull and owns any delta or timestamp state.

- **Prometheus:** publish on scrape. Call `Snapshot()` in an HTTP `/metrics` handler and bridge samples to a Prometheus collector or text exposition: counters map to `CounterValue`, gauges to `GaugeValue`, and labels to Prometheus labels. Validate or sanitize names and label names in the adapter. Prometheus is pull-based and expects cumulative counters, so no delta bookkeeping is needed.
- **CloudWatch:** publish periodically. Call `Snapshot()` from one publisher loop or component; publish counters as `current - previous` from a publisher-owned previous-value map seeded from an initial snapshot, and gauges as their current values. Map labels to CloudWatch dimensions, set a namespace, stamp samples with `time.Now()`, batch large snapshots, and bound dimension cardinality.
- **Multiple instances or processes:** each registry is in-memory per process. Prometheus scrapes each instance independently; CloudWatch publishers should add an instance or pod dimension or send to a shared aggregator. If publishing runs in multiple goroutines, serialize it because CloudWatch delta bookkeeping is stateful.

## Concurrency

All mutable metric definitions, series, and values are guarded by one lock. `Add`, `Set`, and `Snapshot` are safe for concurrent use:

- **Counter additions are not lost** — each `Add` holds the lock for its read-modify-write, so concurrent increments of the same series serialize and sum exactly.
- **Gauge sets have one winner** — concurrent `Set` calls serialize; the last one to acquire the lock wins.
- **First recording wins kind and schema** — if concurrent calls race on a new name with conflicting kinds or label schemas, one call establishes its kind and sorted label schema; the others return `ErrInvalidMetric` naming `kind` or `labels` and change nothing.
- **Snapshots are consistent** — `Snapshot` holds the same lock while copying and sorting state, so it sees no torn updates and returns fresh slices independent of later writes. Concurrent writes block briefly during the copy.
- **No caller code runs under the lock** — the registry invokes no callbacks, so the lock cannot be held across user code.

The tradeoff is one mutex serializing all recording calls; that is deliberate for a small in-process registry.

## When to use it

Use `metric` when an app needs a small in-process registry of labeled counters and gauges with deterministic, typed snapshots. It owns no histograms, summaries, timers, rate calculations, series limits or cardinality caps, exporters, HTTP handlers, flush or drain operations, timestamps, serialization formats, persistence, deletion or reset operations, background aggregation, or schema evolution, and it does not import another brick.

## How it compares

`metric` is deliberately narrow: one registry value, no configuration, no global state, and no exporter. The matrix shows where the seams differ.

| Capability | metric | Prometheus client_golang | expvar | OpenTelemetry Go metrics | rcrowley/go-metrics |
| --- | --- | --- | --- | --- | --- |
| Counters and gauges | ✓ | ✓ | ◐ `Int`/`Float` have `Add` and `Set`, no kind | ✓ | ✓ |
| Labels or dimensions | ✓ fixed schema per name | ✓ declared labels | ✗ | ✓ attributes | ✗ names only |
| Series cardinality cap | ✗* caller-managed | ✗ application-managed | ✗ | ◐ cardinality limit setting | ✗ |
| Deterministic sorted snapshot | ✓ typed `Snapshot` | ◐ `Gather` output | ◐ JSON map only | ◐ reader/export pipeline | ◐ per-metric snapshots |
| Histograms, summaries, timers | ✗* | ✓ | ✗ | ✓ | ✓ |
| HTTP handler or exporter pipeline | ✗* | ✓ `promhttp` | ✓ `/debug/vars` | ✓ exporters | ◐ reporters |
| No process-global state | ✓ | ◐ `DefaultRegisterer` | ◐ global registry | ◐ global provider | ◐ `DefaultRegistry` |
| Runtime dependencies | ✓ none | ✗ module | ✓ stdlib | ✗ modules | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in · `✗*` not built in by design (separate concern)

- **Prometheus client_golang:** a full metrics toolkit with counters, gauges, histograms, summaries, labels, a registry, and HTTP exposition. It does not capture deterministic snapshots in this shape and hoists cardinality and timestamp concerns to the application or its registry options.
- **expvar:** a standard-library variable publisher with `Int`, `Float`, and `Map` exposed as JSON at `/debug/vars`. It has no metric kinds, labels, series limit, or typed snapshot.
- **OpenTelemetry Go metrics:** an instrument and export pipeline with attributes, views, cardinality limits, and multiple exporters. It requires several modules, uses SDK time, and produces snapshots through a reader/export pipeline rather than a direct typed value.
- **rcrowley/go-metrics:** an established metrics library with counters, gauges, histograms, timers, and reporters. Names are flat without labels, there is no typed deterministic snapshot, and it lives in a separate module.

## Integrating with other bricks

`metric` imports no other brick and no other brick imports it; integration happens at the app level by wrapping operations or interfaces. Every existing brick can be observed this way, with one partial case:

| Brick | Integrates? | Mechanism | Limit |
| --- | --- | --- | --- |
| `cli` | ✓ | Parse recorded names or label values and pass them to `Add` or `Set`. | `metric` never reads flags. |
| `cfg` | ✓ | Read settings such as a metric name, label value, or gauge value and pass them in. | `metric` never reads config. |
| `app` | ✓ | Construct the registry in app wiring; optional components or handlers call `Snapshot`. | `metric` owns no goroutine or handler. |
| `log` | ✓ | Emit selected snapshot values as ordered log fields from app code. | No direct logger hook in `metric`. |
| `retry` | ✓ | Wrap the attempt or `Retryable` predicate to record attempts and failures. | `retry` exposes no observer callback. |
| `circuit` | ✓ | Wrap `Do` outcomes to count calls, failures, and `ErrOpen`; `Set` a gauge from `State`. | `circuit` exposes no hook inside `Do`. |
| `ratelimit` | ✓ | Record `Allow` decisions and `Wait` outcomes around calls. | `ratelimit` exposes no observer callback. |
| `health` | ✓ | Implement `health.Checker` as a wrapper that records runs and failures around `Check`. | `health` excludes metric hooks by contract. |
| `cache` | ◐ | Wrap `Get`, `Set`, `Delete`, and `Len` to count operations, hits, and misses. | Internal expiry and eviction are not observable; `cache` has no hooks. |
| `metric` | n/a | Imports no other brick. | App imports both sides. |

Example wrapper around a health check:

```go
type measuredChecker struct {
	name    string
	next    health.Checker
	metrics *metric.Registry
}

func (c measuredChecker) Check(ctx context.Context) error {
	err := c.next.Check(ctx)
	label := metric.Label{Name: "check", Value: c.name}
	_ = c.metrics.Add("health_checks_total", 1, label)
	if err != nil {
		_ = c.metrics.Add("health_check_failures_total", 1, label)
	}
	return err
}
```

The integration patterns are exercised by tests in [`examples/metric/integration_test.go`](../../examples/metric/integration_test.go): cli and cfg values, log snapshot fields, app task wiring, health checkers, retry attempts, circuit calls and rejections, rate limiter decisions, and cache hits and misses are covered without any brick importing another.

## Composing with cfg and cli

Bricks do not import each other. Parse metric settings at the app level and pass them in:

```go
route, err := conf.String("metric.route")
if err != nil {
	return err
}
r := metric.New()
if err := r.Add("requests_total", 1, metric.Label{Name: "route", Value: route}); err != nil {
	return err
}
```

## Behavior contract

`ascii/metric/metric.ascii` specifies construction, counter and gauge recording, label normalization and schema checks, overflow rejection, deterministic snapshot ordering and copy isolation, and concurrency guarantees. Each normative requirement maps to a test in `pkg/metric`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `metric`
- **Manifest:** `pkg/metric/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (all mutable state guarded by one lock)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/metric`
- **Dependencies:** none
