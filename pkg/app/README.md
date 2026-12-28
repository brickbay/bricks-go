# app

A process lifecycle brick for Go apps: signal-driven context cancellation, a run group for concurrent tasks, and a supervisor that runs startup hooks, components, and a bounded graceful shutdown.

It has no dependencies beyond the standard library. It does not import the `cli` brick: `cli.Main` and `app.SignalContext` both want to own `SIGINT` and `SIGTERM`, so wiring them together stays at the app level (see [Composition with cli](#composition-with-cli)). The accepted behavior contract is `ascii/app/lifecycle.ascii`.

Rendered docs: [Using the app brick](https://brickbay.github.io/bricks-go/docs/app/) · [Recipes](https://brickbay.github.io/bricks-go/docs/recipes/) · [Concepts](https://brickbay.github.io/bricks-go/docs/concepts/).

Use `app` when you want:

- **Signal-driven shutdown** — one context canceled on `SIGINT` or `SIGTERM`, with no special handling for a second signal.
- **A run group** — concurrent tasks under one context; a task error cancels the others and is reported first, and cancellation from outside is never reported as an error.
- **Supervised components** — start/run/stop phases, hooks in definition order, stop phases in reverse, and a drain phase that completes inside the request timeout.
- **A status surface** — observable state (`Idle`, `Starting`, `Running`, `Draining`, `Done`) safe to read from any goroutine.
- **No supervision framework** — no worker restarts, no process parenting, no health checks; the components you define are the only components that exist.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/app
```

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/app"
)

func main() {
	ctx, stop := app.SignalContext(context.Background())
	defer stop.Stop()

	sup := app.NewSupervisor()
	err := sup.Start(ctx, app.Request{
		Timeout: 10 * time.Second,
		Clock:   app.SystemClock{},
		Components: []app.Component{{
			Name: "worker",
			Run: func(ctx context.Context) error {
				<-ctx.Done()
				return nil
			},
			Stop: func(ctx context.Context) error {
				fmt.Println("draining worker")
				return nil
			},
		}},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

`Start` blocks until the program finishes draining. `SIGINT` or `SIGTERM` (via `SignalContext`), `sup.Stop()` from any goroutine, or cancellation of the context passed to `Start` all trigger the same graceful path and report no error.

## Signal context

```go
ctx, stop := app.SignalContext(context.Background())
defer stop.Stop()
```

The returned context is canceled on the first `SIGINT` or `SIGTERM`. `stop` cancels the child context and removes the signal registration; it is safe to call more than once. Values from the parent are propagated unchanged.

## Run group

```go
g := app.NewGroup(ctx)
for _, t := range tasks {
	g.Go(app.Task{Name: t.Name, Run: t.Run})
}
err := g.Wait()
```

- `Go` spawns the task on its own goroutine with a child of the group context.
- A task error cancels the group context, and `Wait` returns the first error that arrived, not the first by task order.
- Cancellation of the parent context is expected, not a failure: `Wait` waits for every task to return and reports no error, even when tasks return `ctx.Err()` afterward.
- `Go` after `Wait` has been called is an app wiring error and panics naming the task.
- `Wait` blocks until every spawned task has returned; a task that ignores its context keeps `Wait` blocked. Bounding that wait is the supervisor's job.

## Supervisor

```go
sup := app.NewSupervisor()
err := sup.Start(ctx, app.Request{
	Hooks:      []app.Hook{openConnections},
	Components: []app.Component{server, poller},
	Timeout:    10 * time.Second,
	Clock:      app.SystemClock{},
})
```

One `Start` call per supervisor value. The lifecycle:

1. **Validate** — empty or duplicate component names, a missing `Run` phase, a non-positive `Timeout`, or a nil `Clock` return an `*app.AppError` with kind `ErrWiring` before anything runs.
2. **Starting** — hooks run in definition order with a child of the run context; the first hook error aborts the start phase and is returned with kind `ErrComponent` and task `hook <position>`, and no stop phases run because no component started.
3. **Running** — each component's `Start` phase and then `Run` phase run on its own goroutine; the state becomes `Running` before any component's `Run` phase begins.
4. **Draining** — a task error, `Stop()`, or cancellation of the run context cancels the group context, waits for every task, and then runs stop phases in reverse component order, each with a fresh child of `context.Background()`.
5. **Done** — `Start` returns nil or an `*app.AppError` and `Status()` reports `Done`.

The drain completes within `Timeout` as measured on `Clock`. When the budget expires waiting for tasks, the error names the tasks still running and the remaining stop phases still run. When it expires during a stop phase, the error names the phase and the component position, later stop phases still run, and the interrupted stop keeps its own context. A task error always wins over a stop-phase error; the drain budget loss wins over stop-phase errors.

`Stop()` before `Start` is recorded: the first `Start` returns immediately without running hooks or components. `sup.Status()` reports `{State, Done, Result}` and is safe to call from any goroutine at any time.

### Component phases

| Phase | Runs | Optional | Context |
| --- | --- | --- | --- |
| `Start` | once, on the component's goroutine, in spawn order | yes | child of the run context |
| `Run` | until cancellation, error, or the drain | no | child of the run context, canceled at drain |
| `Stop` | once, in reverse component order | yes | fresh child of `context.Background()` |

`Stop` receives a live context precisely so the canceled run context cannot block shutdown work.

### Injectable clock

`Request.Clock` supplies the drain timer. `app.SystemClock{}` is the production value; tests can pass a controlled one so the shutdown budget is deterministic.

## Composition with cli

Exactly one owner of `SIGINT` and `SIGTERM` must exist in a process. `cli.Main` installs its own signal context, so when both bricks are wired the app should call `cli.Execute` with the supervisor instead of `cli.Main`:

```go
sup := app.NewSupervisor()
ctx, stop := app.SignalContext(context.Background())
defer stop.Stop()

cliApp := cli.App{
	Name: "serve",
	Run: func(ctx context.Context, a cli.Args) error {
		err := sup.Start(ctx, request)
		sup.Stop() // in case the handler returned first
		return err
	},
}
os.Exit(cliApp.Execute(ctx, os.Args[1:]))
```

Runnable copy: [`examples/app`](../../examples/app/).

## When to use it

Use `app` when a program needs signal-driven cancellation, concurrent tasks that stop together on the first failure, components with ordered start and stop phases, or a graceful drain bounded by a timeout. It owns lifecycle orchestration only; it does not restart components, supervise child processes, serve health checks, or log, and it deliberately does not import `cli`.

## How it compares

`app` is deliberately narrow: one seam for signal cancellation, task grouping, component phases, and a bounded drain, with an injectable clock and observable state. The libraries below are solid and solve adjacent problems; the matrix shows where the seams differ.

### Feature matrix

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in · `✗*` not built in by design (separate concern)

| Capability | app | x/sync/errgroup | oklog/run | tomb.v2 | uber/fx |
| --- | --- | --- | --- | --- | --- |
| Signal cancellation on first SIGINT/SIGTERM | ✓ `SignalContext` | ✗ | ◐ caller sends interrupt | ✗ | ◐ via `App.Run` |
| Task group cancels siblings on first error | ✓ arrival order | ✓ first stored error | ✓ first exiting actor | ◐ `Kill` | ✗ |
| Outside cancellation is not an error | ✓ | ◐ `Wait` returns `ctx.Err` | ✓ when interrupt returns nil | ◐ | ✓ |
| Start and run phases per component | ✓ | ✗ | ◐ actor body only | ◐ goroutine body only | ✓ `OnStart` hooks |
| Stop phases in reverse definition order | ✓ | ✗ | ✗ interrupt funcs in definition order | ✗ | ✓ `OnStop` in reverse |
| Startup hooks with fail-fast | ✓ | ✗ | ✗ | ✗ | ◐ start hooks |
| Stop phases get a live context at drain | ✓ | ✗* | ✗ | ✗ | ✓ |
| Drain budget with hung-task names | ✓ | ✗ | ✗ | ✗ | ◐ `StopTimeout`, no names |
| Injectable clock for deterministic tests | ✓ `Clock` | ✗ | ✗ | ✗ | ✗ |
| Observable state, concurrent `Status` | ✓ | ✗ | ✗ | ✗ | ✗ |
| Panics on `Go` after `Wait` | ✓ | ✗ | ✗ | ✗ | ✗ |
| Zero runtime dependencies | ✓ | ✗ x/sync module | ✗ module | ✗ module | ✗ many |
| Restarts, health checks, child processes | ✗* | ✗* | ✗* | ✗* | ◐ health only |

Notes on the qualifiers:

- **app:** one seam for process lifecycle. `SignalContext` wraps `signal.NotifyContext` so a second signal is not special-cased; `Group` reports the first error by arrival and ignores outside cancellation; `Supervisor` runs hooks, start/run/stop phases, stop phases in reverse with fresh contexts, and a drain budget on an injectable `Clock`. Restarts, health checks, child processes, and logging stay out of scope.
- **errgroup:** group goroutines with context cancellation and one stored error; no phases, ordering, timeout, state, or signal handling.
- **oklog/run:** actors run until any actor returns or the caller's interrupt fires; `Run` returns the first exiting actor's error, interrupt functions run sequentially in definition order rather than reverse, and there is no timeout, state, or signal registration.
- **tomb.v2:** tracks goroutines and lets one kill the rest; no phases, ordering, timeout, or state.
- **uber/fx:** dependency-injection framework whose `OnStart` hooks run in order and `OnStop` hooks in reverse with a configurable stop timeout via `App.Run`; the lifecycle comes with the container, and there is no task group, hung-task names, injectable clock, or status surface.

### When to reach for the others

- **errgroup:** you only need a group of goroutines with cancel-on-first-error and already have lifecycle handled.
- **oklog/run:** you want a minimal actor group triggered by an interrupt channel and can accept no error return or ordered stop.
- **tomb.v2:** you need goroutine tracking with kill semantics in an older codebase that already uses it.
- **uber/fx:** you want a full dependency-injection container with lifecycle hooks and can carry its dependency tree.

Also considered: `sync.WaitGroup` with `context.WithCancel` by hand (what most apps start with) and `github.com/sourcegraph/conc` (structured concurrency pools).

## Behavior contract

`ascii/app/lifecycle.ascii` specifies signal cancellation, run-group semantics, supervisor phases, the drain budget, and the composition rule with the cli brick. Each normative requirement maps to a test in `pkg/app`.

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `app`
- **Manifest:** `pkg/app/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe (`Status` and `Stop` are concurrent-safe; one `Start` per supervisor value)
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/app`
- **Dependencies:** none
