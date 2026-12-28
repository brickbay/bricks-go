# bricks-go

[![CI](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml)

Reusable Go bricks for building apps.

Each brick is a small, dependency-light Go package behind one seam, with a manifest and its own tests. Bricks compose by wiring at the app level; they do not import each other.

## Bricks

| Brick | Import | What it does |
| --- | --- | --- |
| [`cli`](pkg/cli/README.md) | `github.com/brickbay/bricks-go/pkg/cli` | Typed flags from struct inputs or code, subcommands, chainable rule builders, built-in validated field types, CLI-only set/unset tracking, deterministic help, standard exit codes (0 ok, 1 runtime or wiring, 2 usage), and injectable output. Zero dependencies. |

Each brick keeps its documentation and metadata next to its code: `pkg/cli/README.md` and `pkg/cli/brick.json`. Behavior contracts live under `ascii/`; `ascii/cli/subcommands.ascii` is the contract for subcommand support.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/cli
```

## Layout

```text
bricks-go/
  .github/
    workflows/ci.yml CI matrix and race tests
  go.mod            module github.com/brickbay/bricks-go
  Makefile          build, test, vet, fmt, check
  ascii/
    cli/
      subcommands.ascii subcommand behavior contract
  pkg/
    cli/            brick source, tests, README, manifest
  examples/
    hello/          smoke-test binary for pkg/cli
    subcommands/    command-tree example for pkg/cli
```

Go does not require `pkg/`; this repo follows the hangarbay project layout. Binaries live under `cmd/<name>/main.go`; examples under `examples/<name>/`.

## Adding a brick

Add `pkg/<name>/` with the package, tests, `README.md`, and `brick.json`, then list it in the table above. A brick may depend on the standard library and shared port modules; it must not import another brick or an app.

## Development

```text
make check    # gofmt check, go vet, go test -race
make test
make build    # builds examples to bin/hello and bin/subcommands
make fmt
make clean
```
