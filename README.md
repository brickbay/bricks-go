# bricks-go

[![CI](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/brickbay/bricks-go/actions/workflows/ci.yml)

Reusable Go bricks for building apps.

Each brick is a small, dependency-light Go package behind one seam, with a manifest and its own tests. Bricks compose by wiring at the app level; they do not import each other.

## Bricks

| Brick | Import | What it does |
| --- | --- | --- |
| [`cli`](pkg/cli/README.md) | `github.com/brickbay/bricks-go/pkg/cli` | Typed flags from struct inputs or code, chainable rule builders, built-in validated field types, CLI-only set/unset tracking, deterministic help, standard exit codes (0 ok, 1 runtime or wiring, 2 usage), and injectable output. Zero dependencies. |

Each brick keeps its documentation and metadata next to its code: `pkg/cli/README.md` and `pkg/cli/manifest.json`.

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
  pkg/
    cli/            brick source, tests, README, manifest
  examples/
    hello/          smoke-test binary for pkg/cli
```

Go does not require `pkg/`; this repo follows the hangarbay project layout. Binaries live under `cmd/<name>/main.go`; examples under `examples/<name>/`.

## Adding a brick

Add `pkg/<name>/` with the package, tests, `README.md`, and `manifest.json`, then list it in the table above. A brick may depend on the standard library and shared port modules; it must not import another brick or an app.

## Development

```text
make check    # gofmt check, go vet, go test -race
make test
make build    # builds examples/hello to bin/hello
make fmt
make clean
```
