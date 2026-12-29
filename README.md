# bricks-go

[![CI](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml)
[![Docs](https://img.shields.io/badge/docs-brickbay.github.io-blue)](https://brickbay.github.io/bricks-go/)

Reusable Go bricks for building apps. Each brick is a small, dependency-light Go package behind one seam, with a manifest and its own tests. Bricks compose by wiring at the app level; they do not import each other.

```bash
# Typed flags from a struct, with defaults and validation
go run ./examples/hello --name Ada   # → Hello, Ada!

# Deterministic help built from the same definitions
go run ./examples/hello --help       # → usage, flags, defaults

# Usage errors print the error and synopsis, exit 2
go run ./examples/hello --bogus      # → error: unknown flag --bogus
```

Full docs live at **[brickbay.github.io/bricks-go](https://brickbay.github.io/bricks-go/)**:

- [Quickstart](https://brickbay.github.io/bricks-go/docs/quickstart/) — install the brick and run your first typed command
- [Why bricks-go?](https://brickbay.github.io/bricks-go/docs/why/) — where it fits and what it doesn't try to be
- [Concepts](https://brickbay.github.io/bricks-go/docs/concepts/) — bricks, seams, contracts, and the CLI pipeline
- [Using the cli brick](https://brickbay.github.io/bricks-go/docs/cli/) — struct inputs, validation, subcommands, config layering
- [Using the cfg brick](https://brickbay.github.io/bricks-go/docs/cfg/) — layers, precedence, provenance, env and file sources
- [Using the app brick](https://brickbay.github.io/bricks-go/docs/app/) — signals, run groups, supervised components, bounded shutdown
- [Recipes](https://brickbay.github.io/bricks-go/docs/recipes/) — copy-paste starters for common workflows
- [Troubleshooting](https://brickbay.github.io/bricks-go/docs/troubleshooting/) — common failure modes and fixes
- [CLI reference](https://brickbay.github.io/bricks-go/docs/reference/cli/) — parsing rules, help, exit codes, lifecycle
- [Struct inputs](https://brickbay.github.io/bricks-go/docs/reference/struct-inputs/) — tags, field kinds, built-in types, rule builders
- [Subcommand contract](https://brickbay.github.io/bricks-go/docs/contracts/) — accepted behavior for command trees
- [Contributing](https://brickbay.github.io/bricks-go/docs/contributing/) — project structure, testing, and local development

## Bricks

| Brick | Import | What it does |
| --- | --- | --- |
| [`cli`](pkg/cli/README.md) | `github.com/brickbay/bricks-go/pkg/cli` | Typed flags from struct inputs or code, subcommands, chainable rule builders, built-in validated field types, CLI-only set/unset tracking, deterministic help, standard exit codes (0 ok, 1 runtime or wiring, 2 usage), opt-in shell completion for Bash/Zsh/Fish, and injectable output. Zero dependencies. |
| [`cfg`](pkg/cfg/README.md) | `github.com/brickbay/bricks-go/pkg/cfg` | Layered flat config with deterministic precedence (later layers win), per-key provenance, struct binding with defaults and `Validate`, nested trees flattened to dotted keys, env/JSON/YAML-subset/dotenv parsing, and command-path key scoping. Zero dependencies. |
| [`app`](pkg/app/README.md) | `github.com/brickbay/bricks-go/pkg/app` | Process lifecycle: signal-driven context cancellation, a run group with first-error reporting, supervised components with start/run/stop phases, startup hooks, a drain phase bounded by an injectable clock, and observable lifecycle state. Zero dependencies. |
| [`log`](pkg/log/README.md) | `github.com/brickbay/bricks-go/pkg/log` | Structured logging: ordered `Debug`/`Info`/`Warn`/`Error` levels, typed fields in the order given, text and JSON lines, child loggers with bound fields sharing one output lock, an injectable clock and writer, and a sticky first write failure. Zero dependencies. |
| [`retry`](pkg/retry/README.md) | `github.com/brickbay/bricks-go/pkg/retry` | Bounded retries: validated backoff policy with exponential growth and an optional cap, proportional jitter from an injectable sample source, a context-aware wait callback, a retryable-failure predicate, and cancellation that keeps the last attempt failure visible. Zero dependencies. |
| [`circuit`](pkg/circuit/README.md) | `github.com/brickbay/bricks-go/pkg/circuit` | Circuit breaker: validated policy with zero-value defaults, closed, open, and half-open states, one probe at a time after an injectable-clock cooldown, an open error distinct from operation failures, and concurrency-safe state. Zero dependencies. |
| [`ratelimit`](pkg/ratelimit/README.md) | `github.com/brickbay/bricks-go/pkg/ratelimit` | Token bucket rate limiter: validated policy with zero-value defaults, full starting burst, batched refills capped at burst, a non-blocking `Allow`, a context-aware `Wait` with an injectable wait callback, and an injectable clock. Zero dependencies. |
| [`cache`](pkg/cache/README.md) | `github.com/brickbay/bricks-go/pkg/cache` | In-memory key/value cache: validated policy with zero-value defaults, optional fixed TTL and capacity, lazy expiry from an injectable clock, least-recently-used eviction, expired-entry cleanup before eviction, and concurrency-safe state. Zero dependencies. |
| [`health`](pkg/health/README.md) | `github.com/brickbay/bricks-go/pkg/health` | Probe registry: validated policy with zero-value defaults, named checks run in registration order with an aggregate status, optional per-check timeout via injectable clock timers, optional cached reports, registration that clears stale reports, panic recovery, and concurrency-safe state. Zero dependencies. |
| [`metric`](pkg/metric/README.md) | `github.com/brickbay/bricks-go/pkg/metric` | In-memory metric registry: no configuration, metric attributes on each recording call, named counters and gauges with a fixed label schema, overflow rejection, deterministic sorted snapshots, copy isolation, and concurrency-safe state. Zero dependencies. |

Each brick keeps its documentation and metadata next to its code: `pkg/cli/README.md`, `pkg/cli/brick.json`, `pkg/cfg/README.md`, `pkg/cfg/brick.json`, `pkg/app/README.md`, `pkg/app/brick.json`, `pkg/log/README.md`, `pkg/log/brick.json`, `pkg/retry/README.md`, `pkg/retry/brick.json`, `pkg/circuit/README.md`, `pkg/circuit/brick.json`, `pkg/ratelimit/README.md`, `pkg/ratelimit/brick.json`, `pkg/cache/README.md`, `pkg/cache/brick.json`, `pkg/health/README.md`, `pkg/health/brick.json`, `pkg/metric/README.md`, and `pkg/metric/brick.json`. Behavior contracts live under `ascii/`; `ascii/cli/subcommands.ascii` covers subcommand support, `ascii/cli/completion.ascii` covers optional shell completion, `ascii/cfg/layers.ascii` covers config precedence and sources, `ascii/app/lifecycle.ascii` covers shutdown and supervision, `ascii/log/logging.ascii` covers levels, fields, encoders, and output failures, `ascii/retry/retry.ascii` covers backoff scheduling and attempt outcomes, `ascii/circuit/circuit.ascii` covers breaker states, cooldowns, and probes, `ascii/ratelimit/ratelimit.ascii` covers token bucket refills, admission, and waits, `ascii/cache/cache.ascii` covers expiry, eviction, and clock boundaries, `ascii/health/health.ascii` covers checks, timeouts, caching, and panic recovery, and `ascii/metric/metric.ascii` covers counters, gauges, labels, and snapshots.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/cli
go get github.com/brickbay/bricks-go/pkg/cfg
go get github.com/brickbay/bricks-go/pkg/app
go get github.com/brickbay/bricks-go/pkg/log
go get github.com/brickbay/bricks-go/pkg/retry
go get github.com/brickbay/bricks-go/pkg/circuit
go get github.com/brickbay/bricks-go/pkg/ratelimit
go get github.com/brickbay/bricks-go/pkg/cache
go get github.com/brickbay/bricks-go/pkg/health
go get github.com/brickbay/bricks-go/pkg/metric
```

The module requires Go 1.24 or newer. Bricks are imported per package and have no dependencies beyond the standard library.

## Quick start

```go
type inputs struct {
	Name   cli.Name `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Config string   `cli:"config" kind:"path" usage:"config file"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:     "hello",
		Summary:  "greet someone",
		Version:  "1.0.0",
		Operands: "NAME",
		Inputs:   &in,
		Run: func(ctx context.Context, a cli.Args) error {
			name := string(in.Name)
			if operands := a.Positional(); len(operands) > 0 {
				name = operands[0]
			}
			fmt.Printf("Hello, %s!\n", name)
			return nil
		},
	}))
}
```

Runnable copies live in [`examples/hello`](examples/hello) (single command), [`examples/subcommands`](examples/subcommands) (command tree), [`examples/cfg`](examples/cfg) (layered config wired to cli flags), [`examples/app`](examples/app) (supervised component wired to cli and signals), [`examples/log`](examples/log) (structured logging wired to cli flags), [`examples/retry`](examples/retry) (backoff retries wired to cli flags), [`examples/circuit`](examples/circuit) (a circuit breaker wired to cli flags), [`examples/ratelimit`](examples/ratelimit) (a token bucket limiter wired to cli flags), [`examples/cache`](examples/cache) (an in-memory cache wired to cli flags), [`examples/health`](examples/health) (a health probe registry wired to cli flags), and [`examples/metric`](examples/metric) (a metric registry taking attributes per call wired to cli flags, with integration tests against the other bricks).

## Features

- **Typed flags, no dependencies** — define flags with struct tags or the code-first `Flags` API; `cli` uses only the standard library.
- **Built-in validation** — chainable rule builders, validated field types (`Name`, `Port`, `Timeout`, `Slug`, `Host`, and more), optional `validate` tags, and cross-field `Validate()`.
- **Subcommands in the same brick** — nested command trees with per-command inputs, help, validation, and exit-code scoping.
- **CLI-only set/unset tracking** — `Args.Provided` and `Args.Set()` report only what the user typed so the [`cfg`](pkg/cfg/README.md) brick can layer flags > env > file > defaults.
- **Standard exit codes** — 0 ok, 1 runtime or wiring error, 2 usage with the synopsis; overridable per app.
- **Opt-in shell completion** — enable the built-in hidden `__complete` command and generate Bash, Zsh, or Fish scripts with `CompletionScript`; apps that never opt in are unchanged.
- **Testable end to end** — `Execute(ctx, argv)` returns the exit code with injectable stdout and stderr and never calls `os.Exit`.
- **Documented failure modes** — `brick.json` declares capabilities, concurrency, when to use the brick, and how it fails.
- **Supervised process lifecycle** — the [`app`](pkg/app/README.md) brick handles signals, concurrent tasks, start/run/stop phases, and a bounded drain without owning signals twice when wired with `cli`.
- **Structured logging, no globals** — the [`log`](pkg/log/README.md) brick emits deterministic text or JSON records with ordered fields, bound-field child loggers, an injectable clock and writer, and a sticky first write failure.
- **Bounded retries with honest cancellation** — the [`retry`](pkg/retry/README.md) brick runs attempts with exponential backoff, capped delays, proportional jitter from an injectable source, validated policies, and cancellation that returns the last real failure.
- **Circuit breaking without globals** — the [`circuit`](pkg/circuit/README.md) brick opens after consecutive failures, rejects calls during a clock-driven cooldown, admits one half-open probe, and distinguishes `ErrOpen` from operation failures.
- **Rate limiting with testable waits** — the [`ratelimit`](pkg/ratelimit/README.md) brick runs a validated token bucket with batched refills, a non-blocking `Allow`, cancellation-aware `Wait`, and injectable clock and wait callbacks.
- **Bounded caching with deterministic expiry** — the [`cache`](pkg/cache/README.md) brick stores string entries with an optional TTL and capacity, removes expired entries before LRU eviction, and reads time through an injectable clock.
- **Probes with bounded checks and cached reports** — the [`health`](pkg/health/README.md) brick runs named checks with an aggregate status, per-check timeouts from injectable timers, an optional cached report cleared on registration, and panic recovery.
- **Deterministic in-memory metrics** — the [`metric`](pkg/metric/README.md) brick records labeled counters and gauges behind one registry with attributes supplied per call, enforces a fixed label schema, rejects counter overflow, and returns sorted snapshots with copy isolation under a single lock.

## Development

```bash
make check       # gofmt check, go vet, go test -race
make test
make build       # builds examples to bin/hello, bin/subcommands, bin/cfg, bin/app, bin/log, bin/retry, bin/circuit, bin/ratelimit, bin/cache, bin/health, and bin/metric
make fmt
make clean

make site-build  # assemble the static site into _site/
make site-serve  # assemble and serve _site/ locally on port 8080 (PORT=8081 to override)
```

## Layout

```text
bricks-go/
  .github/
    workflows/ci.yml     CI matrix and race tests
    workflows/pages.yml  GitHub Pages static site test and deploy
  go.mod            module github.com/brickbay/bricks-go
  Makefile          build, test, vet, fmt, check, site
  site/             static GitHub Pages site (HTML, CSS, JS)
  ascii/
    cli/
      subcommands.ascii subcommand behavior contract
    cfg/
      layers.ascii      config precedence and sources contract
    app/
      lifecycle.ascii   shutdown and supervision contract
    log/
      logging.ascii     levels, fields, encoders, and logger seam
    retry/
      retry.ascii       backoff schedule and attempt loop contract
    circuit/
      circuit.ascii     breaker states, cooldowns, and probes contract
    ratelimit/
      ratelimit.ascii   token bucket refills, admission, and waits contract
    cache/
      cache.ascii       TTL, LRU eviction, and clock boundaries contract
    health/
      health.ascii      checks, timeouts, caching, and panic recovery contract
    metric/
      metric.ascii      counters, gauges, labels, and snapshots contract
  internal/
    backoff/        shared backoff schedule and context-aware wait for bricks
    clock/          shared time and timer seams for bricks
    yaml/           YAML subset parser shared by pkg/cfg
  pkg/
    cli/            brick source, tests, README, manifest
    cfg/            brick source, tests, README, manifest
    app/            brick source, tests, README, manifest
    log/            brick source, tests, README, manifest
    retry/          brick source, tests, README, manifest
    circuit/        brick source, tests, README, manifest
    ratelimit/      brick source, tests, README, manifest
    cache/          brick source, tests, README, manifest
    health/         brick source, tests, README, manifest
    metric/         brick source, tests, README, manifest
  examples/
    hello/          smoke-test binary for pkg/cli
    subcommands/    command-tree example for pkg/cli
    cfg/            layered config example for pkg/cfg
    app/            supervised lifecycle example for pkg/app
    log/            structured logging example for pkg/log
    retry/          backoff retry example
    circuit/        circuit breaker example
    ratelimit/      token bucket limiter example
    cache/          in-memory cache example
    health/         health probe example
    metric/         metric registry and brick integration example
```

Go does not require `pkg/`; this repo follows the hangarbay project layout. Binaries live under `cmd/<name>/main.go`; examples under `examples/<name>/`.

## Adding a brick

Add `pkg/<name>/` with the package, tests, `README.md`, and `brick.json`, then list it in the table above. A brick may depend on the standard library and shared port modules; it must not import another brick or an app.
