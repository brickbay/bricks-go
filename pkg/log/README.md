# log

A structured logging brick for Go apps: leveled records, ordered typed fields, text and JSON output, child loggers with bound fields, an injectable clock and writer, and a sticky record of the first output failure.

It has no dependencies beyond the standard library. It owns no global logger and imports no other brick: an app constructs a `Logger` with `log.New`, hands it to the code that logs, and parses level and format names from `cfg` or `cli` values itself. The accepted behavior contract is `ascii/log/logging.ascii`.

Rendered docs: [Using the log brick](https://brickbay.github.io/bricks-go/docs/log/).

Use `log` when you want:

- **Level filtering** — ordered `Debug`, `Info`, `Warn`, and `Error` levels with a threshold check (`Enabled`) so dropped records cost no clock call and no write.
- **Ordered typed fields** — bound fields first, then call fields, never sorted or deduplicated, with constructors for text, numbers, booleans, durations, times, errors, and opaque values.
- **Deterministic output** — text `key=value` lines or one flat JSON object per record, with quoting and escaping rules precise enough to match byte for byte in tests.
- **Child loggers** — `With` returns a fresh logger with extra bound fields that shares the parent's sink, clock, and output lock, so siblings never interleave.
- **Injectable clock and writer** — timestamps and bytes are controlled by the caller, so a test can freeze time and capture output without a handler.
- **Visible write failures** — `Err` reports the first failed or short write; logging keeps going and never panics on ordinary data.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/log
```

## Quick start

```go
package main

import (
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/log"
)

func main() {
	logger := log.New(log.Options{
		Level:  log.Info,
		Format: log.JSON,
		Output: os.Stdout,
	})
	logger.Info("server started",
		log.String("addr", ":8080"),
		log.Duration("startup", 120*time.Millisecond),
	)
	child := logger.With(log.String("component", "worker"))
	child.Warn("queue is slow", log.Int("depth", 42))
	if err := logger.Err(); err != nil {
		os.Exit(1)
	}
}
```

A zero `Options` logs at `Info` as text on the process standard error stream with the system clock. Runnable copy: [`examples/log`](../../examples/log/).

## Levels

`Debug < Info < Warn < Error`, and the zero level is `Info`, so an unspecified threshold means "log at info".

```go
level, err := log.ParseLevel("warn") // case-insensitive: debug, info, warn, error
logger := log.New(log.Options{Level: level})
if logger.Enabled(log.Debug) {
	// skip expensive field construction
}
```

`ParseLevel` and `ParseFormat` accept exactly the declared names, matched case-insensitively with no surrounding whitespace, and return an error naming the input otherwise. They are the seam for configuration: an app reads `log.level` from `cfg`, parses it, and passes the result into `Options.Level`; the brick never reads the environment, files, or flags itself.

A value outside `Debug..Error` is rejected by `New` with a panic naming the option, because options are app wiring. A value outside the range passed to `Log` later is filtered numerically and rendered as `Level(<n>)` instead of panicking in the logging path.

## Fields

```go
logger.Info("request done",
	log.String("method", "GET"),
	log.Int("status", 200),
	log.Bool("cached", false),
	log.Float64("ratio", 0.5),
	log.Duration("elapsed", 1500*time.Millisecond),
	log.Time("at", time.Now()),
	log.Err(err),                 // key "error"
	log.Any("headers", headers),  // runtime kind
)
```

Field keys are never reserved: `time`, `level`, and `msg` can be repeated, and a repeated key is rendered again in call order rather than overwritten. A field with an empty key is omitted, and the record is still emitted.

How each Go value is rendered:

| Value | Text | JSON |
| --- | --- | --- |
| `nil` | `null` | `null` |
| `string`, `[]byte` | the text | JSON string |
| `bool` | `true` / `false` | `true` / `false` |
| signed and unsigned integers | base-10 digits | number |
| `float32`, `float64` | shortest decimal | number; `null` for `NaN` and infinities |
| `time.Duration` | decimal seconds with `s`, trailing zeros removed (`1.5s`, `-0.25s`, `0s`) | same, quoted |
| `time.Time` | UTC, 3 fractional digits, `Z` suffix | same, quoted |
| `error` | the error message | JSON string |
| any other value | `fmt.Sprint` | `json.Marshal` markup, or the printed text quoted when there is no JSON form |

## Output formats

Text writes `time=<instant> level=<name> msg=<message>` followed by ` <key>=<value>` pairs. A key or value is quoted with escapes only when leaving it bare would be ambiguous: empty, or containing a space, tab, `=`, `"`, `\`, or a control character below 0x20 or 0x7f.

```text
time=2026-01-02T03:04:05.123Z level=info msg="hello world" user=ada note="has space"
```

JSON writes one flat object with `"time"`, `"level"`, and `"msg"` first, then the fields in order. Strings escape `"`, `\`, and control characters below 0x20, and an ill-formed Unicode byte becomes U+FFFD. Every record ends with exactly one LF and contains no other LF, so a multiline error message stays on one line.

```json
{"time":"2026-01-02T03:04:05.123Z","level":"warn","msg":"rate","ratio":null}
```

Timestamps come from `Options.Clock` (`SystemClock` by default), are read once per emitted record, and are rendered in UTC as `2006-01-02T15:04:05.000Z07:00`.

## Child loggers and concurrency

```go
child := logger.With(log.String("request_id", id))
child.Info("accepted", log.Int("attempt", 1))
```

`With` never mutates the receiver. The child inherits the threshold, format, clock, and output, and shares one output lock with its parent and siblings, so concurrent records from one logger tree never interleave. Each logger value keeps its own failure record, so a failed write on a child is visible through that child's `Err` only.

Logging from any number of goroutines is safe. Output is unbuffered and each record is one `Write` call under the shared lock. Unrelated loggers built by separate `New` calls do not coordinate with each other, even on the same writer.

## Write failures

Logging methods return nothing and never panic on ordinary data. When the writer returns an error, or reports fewer bytes than the line holds with no error (`io.ErrShortWrite`), the logger records the first failure once:

```go
logger.Info("first")
logger.Info("second")
if err := logger.Err(); err != nil {
	// the first failure, after both writes were attempted once each
}
```

Failed writes are not retried and later records are still attempted. Later failures do not replace the first one.

## When to use it

Use `log` when a program needs deterministic structured output, an explicit logger value passed through the call graph, an injectable clock for tests, or a way to surface output failures. It owns formatting and level filtering only; it does not rotate files, capture caller locations, sample, redact secrets, or deliver asynchronously.

## How it compares

`log` is deliberately narrow: one concrete logger, no handler interface, no global state. The matrix shows where the seams differ.

| Capability | log | log/slog | zap | zerolog | logrus |
| --- | --- | --- | --- | --- | --- |
| Levels debug through error | ✓ | ✓ | ✓ | ✓ | ✓ |
| Ordered typed fields kept as given | ✓ | ◐ handler-defined | ✓ | ✓ | ✓ |
| Bound-field child loggers | ✓ `With` | ✓ `With` | ✓ `With` | ✓ `With` | ✓ `WithFields` |
| Text and JSON output | ✓ | ✓ | ✓ | ✓ | ✓ |
| Per-logger injectable clock | ✓ `Clock` | ✗ uses `time.Now` | ✓ `WithClock` | ◐ global `TimestampFunc` | ✗ |
| First output failure observable | ✓ `Err` | ✗ | ◐ `ErrorOutput` | ✗ | ✗ |
| No process-global logger | ✓ | ◐ `slog.Default` | ◐ globals exist | ✓ | ◐ `logrus.StandardLogger` |
| Source location capture | ✗* | ✓ `AddSource` | ✓ | ✓ | ✓ |
| Rotation, sampling, redaction | ✗* | ✗* | ◐ sampling | ◐ sampling | ◐ hooks |
| Runtime dependencies | ✓ none | ✓ stdlib | ✗ modules | ✗ module | ✗ module |

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in · `✗*` not built in by design (separate concern)

Notes on the qualifiers:

- **log:** one struct behind one seam. `New` validates wiring and defaults the sink and clock; `Log` filters, stamps once, encodes, and writes once under a shared lock; `With` binds fields; `Err` reports the first output failure. Source capture, rotation, sampling, and config reading stay out of scope.
- **log/slog:** stdlib structured logging with a `Handler` interface, `AddSource`, groups, and ecosystem handlers. It always reads `time.Now`, so deterministic timestamps need a custom handler.
- **zap:** high-performance structured logger with encoders, `WithClock`, and error output. The logger and core are wired through options and its dependency tree.
- **zerolog:** JSON-first logger with a global timestamp function and a builder-style API; safe concurrent file writes usually pair with `diode` or a writer that locks.
- **logrus:** structured logger with formatters, hooks, and a standard global logger; it is in maintenance mode and has no injectable clock.

### When to reach for the others

- **log/slog:** you want the standard library handler ecosystem, groups, or `AddSource` and accept `time.Now`.
- **zap:** throughput is the primary concern and you already use its encoder and core model.
- **zerolog:** you want a JSON-first zero-allocation builder and control timestamping globally.
- **logrus:** you maintain an existing codebase already built on it.

## Composing with cfg and cli

Bricks do not import each other. Parse the names at the app level and pass values in:

```go
conf := cfg.New(
	cfg.Defaults(map[string]string{"log.level": "info", "log.format": "text"}),
	cfg.Env(os.Environ(), cfg.EnvPrefix("APP_")),
	cfg.Flags(a.Set()),
)
levelText, err := conf.String("log.level")
if err != nil {
	return err
}
formatText, err := conf.String("log.format")
if err != nil {
	return err
}
level, err := log.ParseLevel(levelText)
if err != nil {
	return cli.Usagef("%v", err)
}
format, err := log.ParseFormat(formatText)
if err != nil {
	return cli.Usagef("%v", err)
}
logger := log.New(log.Options{Level: level, Format: format, Output: os.Stderr})
```

## Behavior contract

`ascii/log/logging.ascii` specifies level filtering and parsing, field classification and rendering forms, logger construction, emission, child loggers, sticky output failures, and the text and JSON encoders. Each normative requirement maps to a test in `pkg/log`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `log`
- **Manifest:** `pkg/log/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (one logger tree shares one output lock; `Err` is concurrent-safe)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/log`
- **Dependencies:** none
