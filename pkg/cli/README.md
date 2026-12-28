# cli

A CLI brick for Go apps: typed flags with set/unset tracking, subcommands, deterministic usage and help text, standard exit codes, and a clean split between usage errors and runtime errors.

It has no dependencies beyond the standard library. It does not handle environment variables, config files, or precedence rules: pass `Args.Set()` (scoped by `Args.CommandPath()` when the app has subcommands) to the [`cfg`](../cfg/README.md) brick so flag precedence lives in one place.

Rendered docs: [Using the cli brick](https://brickbay.github.io/bricks-go/docs/cli/) · [CLI reference](https://brickbay.github.io/bricks-go/docs/reference/cli/) · [Struct inputs](https://brickbay.github.io/bricks-go/docs/reference/struct-inputs/) · [Recipes](https://brickbay.github.io/bricks-go/docs/recipes/) · [Troubleshooting](https://brickbay.github.io/bricks-go/docs/troubleshooting/) · [Subcommand contract](https://brickbay.github.io/bricks-go/docs/contracts/).

Use `cli` when you want:

- **Typed struct inputs** — flags, defaults, shortcuts, and usage text from a Go struct, with a code-first `Flags` API when tags are not enough.
- **Built-in validation** — chainable rule builders, validated field types, optional `validate` tags, and cross-field `Validate()`.
- **Nested subcommands** — per-command inputs, help, validation, and exit-code scoping under one testable entry point.
- **CLI-only set/unset tracking** — `Provided` and `Set()` report only what the user typed so config precedence lives in one merge layer.
- **Deterministic help and standard exit codes** — 0 ok, 1 runtime or wiring error, 2 usage with the synopsis; overridable per app.
- **Opt-in shell completion** — enable the built-in hidden `__complete` command and generate Bash, Zsh, or Fish scripts; apps that never opt in are unchanged.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/cli
```

## Quick start

```text
$ hello
Hello, world!
$ hello Ada
Hello, Ada!
$ hello --help
hello - greet someone

usage: hello [--name NAME] [--config FILE] [--] NAME

flags:
  -n, --name NAME    name to greet (default "world")
      --config FILE  config file
  -h, --help         show this help
      --version      print version
```

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Name   cli.Name   `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Config string     `cli:"config" kind:"path" usage:"config file"`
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

A runnable copy lives in `examples/hello`; `examples/subcommands` shows a command tree.

## Behavior contract

### Parsing

These rules apply to the current node's own argv segment. At a node with `Commands`, the first positional token selects a child instead (see [Subcommands](#subcommands)); there `--` ends that node's flag parsing and the next token still selects the child, and a lone `-` is an unknown command.

- Long flags accept `--name value` and `--name=value`.
- Short flags accept `-n value`, `-n=value`, and `-nvalue`.
- Boolean flags never consume the next token. Use `--verbose`, `--verbose=false`, or `-q=false`.
- Boolean short flags cluster, for example `-qv`; a trailing value flag takes the rest of the cluster (`-qvc2`).
- At a leaf node, `--` ends flag parsing and everything after it is positional; `-` is positional.
- At a leaf node, flags and operands may be interspersed.
- Values may start with `-`; the token after a value flag is always taken as its value.

### Struct inputs

Set `App.Inputs` to a pointer to a struct. Exported fields become flags and are populated before `Run`; `cli:"-"` skips a field. Field names default to kebab-case (`MaxRetries` becomes `--max-retries`). Each `Command` has its own `Inputs`, used the same way when that command is parsed.

Field types carry defaults and chainable validation:

```go
type Count int

func (Count) Default() string { return "1" }
func (Count) Rules(r *cli.IntRules) {
	r.Range(1, 10)
}

type TagList []string

func (TagList) Rules(r *cli.StringListRules) {
	r.MinItems(1).Each(cli.Alphanumeric()).Unique()
}

type Token string

func (Token) Rules(r *cli.StringRules) {
	r.Prefix("tok_").MinLen(8)
}

type Inputs struct {
	Name  cli.Name `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Count Count    `cli:"count" short:"c" usage:"repeat count"`
	Tags  TagList  `cli:"tag" usage:"tag to apply"`
	Token Token    `cli:"token" kind:"secret" usage:"api token"`
}
```

- Field types map to flags by underlying kind: `string` (use `kind:"path"` or `kind:"secret"`), `bool`, `int`, `time.Duration`, and `[]string`. Named types work; a named duration type is recognized when it implements `Rules(*cli.DurationRules)`.
- `Default() string` supplies the default when there is no `default` tag; the tag wins if both exist.
- `Rules(*cli.StringRules)`, `Rules(*cli.IntRules)`, `Rules(*cli.DurationRules)`, and `Rules(*cli.StringListRules)` add chainable validators. A `Rules` method for the wrong kind is an app wiring error.
- Rules compile to the same validators as the low-level API, so messages read `invalid value ... for --flag: ...`.

Tag metadata:

- `cli:"name"` sets the flag name; omit for kebab-case; `cli:"-"` skips the field.
- `short:"n"`, `kind:"path|secret"`, `default:"..."`, `usage:"..."` (or `help`), `placeholder:"FILE"`, `hidden:"true"`, `required:"true"`.

Rule builder methods:

| Builder | Methods |
| --- | --- |
| `*cli.StringRules` | `NonEmpty`, `NotBlank`, `Alphanumeric`, `Alpha`, `Numeric`, `NoWhitespace`, `MinLen`, `MaxLen`, `Len`, `Pattern`, `Match(re)`, `OneOf`, `Prefix`, `Suffix`, `Custom(fn)` |
| `*cli.IntRules` | `Min`, `Max`, `Range`, `Custom(fn)` |
| `*cli.DurationRules` | `Min`, `Max`, `Range`, `Custom(fn)` |
| `*cli.StringListRules` | `MinItems`, `MaxItems`, `Each(fn)`, `Unique`, `Custom(fn)` |

- Optional `validate:"..."` tag rules still work alongside type rules for plain fields (`required`, `nonempty`, `alphanumeric`, `minlen=N`, `maxlen=N`, `match=REGEX`, `oneof=A|B`, `prefix=...`, `min=N`, `max=N`, `range=A..B`, `minitems=N`, `maxitems=N`, `each=RULE`, `unique`).
- Tag, type, or builder problems (unknown rule, bad pattern, unsupported field, wrong `Rules` kind) are reported as `error: invalid app: ...` before parsing.
- If the struct has a `Validate() error` method, it runs after binding when that node is parsed and its error is a usage error (exit 2 with the synopsis). Use it for cross-field rules.
- `Inputs` replaces `Flags`; set one or the other, not both.

#### Built-in field types

These named types ship with the brick and can be dropped straight into an inputs struct:

| Type | Rule |
| --- | --- |
| `NonEmptyString` | at least one character |
| `NonBlankString` | not empty and not whitespace-only |
| `AlphanumericString` | letters and digits only |
| `AlphaString` | letters only |
| `NumericString` | digits only |
| `Slug` | lowercase letters/digits separated by single hyphens |
| `Identifier` | starts with letter or underscore, then letters, digits, `_`, `-` |
| `PositiveInt` | at least 1 |
| `NonNegativeInt` | at least 0 |
| `Port` | 1 to 65535 |
| `Percent` | 0 to 100 |
| `PositiveDuration` | at least 1ns |
| `NonBlankStringList` | at least one item, no blank items |
| `UniqueStrings` | no duplicate items |
| `Name` | non-blank, at most 64 characters |
| `Timeout` | duration, default `30s`, at least 1s |
| `Host` | non-blank, no whitespace, at most 253 characters |
| `Help` | boolean flag type for an app-defined toggle (`help` flag name and `-h`/`--help` stay reserved) |

```go
type Inputs struct {
	Name    cli.Name               `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Port    cli.Port               `cli:"port" default:"8080" usage:"listen port"`
	Timeout cli.Timeout            `cli:"timeout" usage:"request timeout"`
	Host    cli.Host               `cli:"host" default:"localhost" usage:"host to bind"`
	Tags    cli.NonBlankStringList `cli:"tag" usage:"tag to apply"`
	Count   cli.PositiveInt        `cli:"count" default:"1" usage:"repeat count"`
}
```

Built-ins compose with tags: defaults, shortcuts, and usage still come from the struct tags, while validation comes from the type.

### Types and options

`Flags` is the lower-level API for definitions built in code; set it when tags are not enough (and never together with `Inputs`).

| Constructor | Value |
| --- | --- |
| `Bool(name, usage)` | `bool` |
| `String(name, usage)` | `string` |
| `Path(name, usage)` | `string`, default placeholder `FILE` |
| `Secret(name, usage)` | `string`, never printed by usage or help |
| `Int(name, usage)` | `int` |
| `Duration(name, usage)` | `time.Duration` |
| `StringList(name, usage)` | `[]string`, repeatable; each occurrence appends one value |

Options: `Short("n")`, `Default(value)`, `Placeholder("TEXT")`, `Required()`, `Hidden()`.
String-list defaults are comma-separated. A default is replaced, not appended to, when the flag is passed.

### Set versus unset

- `a.Provided(name)` is true only when the flag appeared on the command line.
- An explicit empty value (`--name ""` or `--name=`) is provided; a defaulted flag is not.
- `a.Set()` returns a map of only the explicitly passed flags, formatted as strings (string lists joined with commas). This keeps explicit empty values visible and unset flags absent, which is the input a config merge layer needs. On a subcommand it contains only that command's flags; pair it with `a.CommandPath()` to scope the merge.
- Accessors panic on an unknown flag or a mismatched type; that is app wiring, not user input.

### Validation

With struct inputs, validation is expressed through chainable rule builders on field types:

```go
type Inputs struct {
	Name  cli.Name               `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Count cli.PositiveInt        `cli:"count" default:"1" usage:"repeat count"`
	Tags  cli.NonBlankStringList `cli:"tag" usage:"tag to apply"`
	Token string                 `cli:"token" kind:"secret" usage:"api token" validate:"prefix=tok_"`
}
```

Or on custom field types:

```go
type Slug string

func (Slug) Rules(r *cli.StringRules) {
	r.Pattern(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
}
```

- Rules stop at the first failure and use concise messages such as `must be alphanumeric`, `must be at least 3 characters`, and `item 2 ("bad!"): must be alphanumeric`.
- Defaults are validated when the app is wired; a bad default reports `error: invalid app: ...` and exits 1.
- Values passed on the command line are validated after parsing. Failures are usage errors with exit code 2 and the synopsis: `error: invalid value "Ada!" for --name: must be alphanumeric`.
- Secret values are never echoed: `error: invalid value for --token: must start with "tok_"`.
- Optional `validate:"..."` tag rules and `Custom(func(T) error)` cover one-off checks. Struct `Validate() error` covers cross-field rules and reports as a usage error.
- The low-level `Flags` API attaches rules with `cli.Validate`; the underlying rule functions (`NonEmpty`, `Alphanumeric`, `MinItems`, `Each`, `Unique`, and the rest) are exported for use inside custom `Rules` methods.

### Subcommands

Set `App.Commands` to make the app a command tree. Each `cli.Command` carries the same per-command fields as `App` (`Summary`, `Operands`, `Flags`, `Inputs`, `Run`) and may declare its own `Commands`, so nesting is unlimited.

```text
$ task --store /tmp/tasks.json add "buy milk" --tag home --due 1h
added "buy milk" to /tmp/tasks.json (tags [home], due in 1h0m0s)
$ task --store /tmp/tasks.json list --limit 5
listing at most 5 tasks from /tmp/tasks.json (all=false)
$ task remote add git@host:org/repo.git
remote git@host:org/repo.git added
$ task --help
task - track tasks

usage: task [--store FILE] COMMAND

commands:
  add     add a task
  list    list tasks
  remote  manage remotes

flags:
      --store FILE  task store (default "tasks.json")
  -h, --help        show this help
      --version     print version
$ task bogus
error: unknown command "bogus"
usage: task [--store FILE] COMMAND
```

```go
type rootInputs struct {
	Store string `cli:"store" kind:"path" default:"tasks.json" usage:"task store"`
}

type addInputs struct {
	Tags cli.UniqueStrings    `cli:"tag" usage:"tag to apply"`
	Due  cli.PositiveDuration `cli:"due" usage:"time until due"`
}

func main() {
	var root rootInputs
	var add addInputs
	os.Exit(cli.Main(cli.App{
		Name:     "task",
		Summary:  "track tasks",
		Version:  "1.0.0",
		Inputs:   &root,
		Commands: []cli.Command{
			{Name: "add", Summary: "add a task", Operands: "TITLE", Inputs: &add, Run: runAdd},
			{Name: "list", Summary: "list tasks", Run: runList},
			{Name: "remote", Summary: "manage remotes", Commands: []cli.Command{
				{Name: "add", Summary: "add a remote", Operands: "URL", Run: runRemoteAdd},
			}},
		},
	}))
}
```

- The first positional token at a node with children selects a child by exact name; every token after it belongs to the child. At a branch node `--` ends that node's flag parsing, the next token still selects the child, and `--` is not passed on. A lone `-` at a branch is an unknown command.
- Flags are scoped to the node that declares them. A parent flag is accepted only before the child's name; a child flag is never accepted before the child's name and a parent flag never after it. There are no persistent or inherited flags: declare a shared flag on each node that needs it.
- Each visited node finishes its own parsing, required-flag checks, validation, inputs binding, and `Validate()` before its child is parsed, so a parent error surfaces first and a child error prints the child's synopsis.
- A handler receives only its own node's `Args`: its flags, provided set, `Set()`, and operands. Read parent values from the parent `Inputs` struct, which is bound when the parent node is parsed. `a.CommandPath()` returns the path (`["task", "add"]`) so the [`cfg`](../cfg/README.md) brick can scope `Set()` with `cfg.Scope`.
- A leaf node requires `Run`. A node with children may leave `Run` nil: a bare invocation is `error: missing command` (exit 2, that node's synopsis). With `Run` set, a bare invocation runs it with no operands. A node with children cannot declare `Operands`.
- An unmatched command name at a branch is `error: unknown command "<name>"` (exit 2, that node's synopsis). There is no prefix matching, no aliasing, and no typo suggestion.
- The whole tree is validated before parsing: duplicate sibling names, empty or invalid names, the reserved name `help` at every level, a leaf without `Run`, a branch with `Operands`, `Inputs` together with `Flags`, and the usual flag rules per node. Wiring errors name the command path: `error: invalid app: task remote add: ...`.
- Help at a node (`-h`, `--help`) prints that node's help: full-path synopsis (`usage: task remote add [--] URL`), a `commands:` section for branch nodes listing non-hidden children in definition order, then `flags:`. Hidden commands run but never appear in the listing.
- `--version` belongs to the root before any command name; after a command name it is an ordinary flag name, so a child may define its own `version` flag.
- Exit codes are resolved once from the app and apply to every node. A `Usagef` error from a child handler prints the child's synopsis.
- An app with no `Commands` behaves exactly as before, including synopsis and help bytes.

### Help and version

- `-h` and `--help` print help for the node being parsed to stdout and exit successfully. Help short-circuits arguments that follow it.
- `--version` prints `<name> <version>` when `App.Version` is set, at the root before any command name.
- Flag output follows definition order. Hidden flags parse normally but are omitted from usage and help. Defaults are shown for non-zero, non-secret values. Hidden commands are omitted from a branch's `commands:` list but still parse.
- Flag names must start with a letter and contain letters, digits, and hyphens. Short aliases are one letter or digit. `help` and `-h` are reserved on every node; `version` is reserved on the root when `App.Version` is set.

### Exit codes and errors

| Outcome | Standard code | Output |
| --- | --- | --- |
| Success, help, or version | 0 | help/version on stdout |
| Runtime error from `Run` | 1 | `error: <message>` on stderr |
| Invalid app wiring | 1 | `error: invalid app: <message>` on stderr |
| Usage error | 2 | `error: <message>` and the usage synopsis on stderr |

Usage errors include unknown flags, missing or invalid flag values, missing required flags, and unknown or missing command names. `Run` can return a usage error with `cli.Usagef(...)`; it gets exit code 2 and the synopsis of the command that returned it, even though parsing succeeded.

`App.ExitCodes` overrides the codes. Any zero field falls back to the standard value, so `cli.ExitCodes{Usage: 3}` keeps 0 for success and 1 for runtime errors.

### Lifecycle and concurrency

- `cli.Main(app)` installs a context cancelled on `SIGINT` and `SIGTERM` and returns the process exit code.
- `app.Execute(ctx, argv)` is the testable form: it takes arguments without the program name, uses the caller's context, writes to `App.Stdout` and `App.Stderr` (defaulting to the process streams), and returns the exit code.
- The brick is `safe`: parsing allocates per-invocation state, builds the command tree from the configured `App` for each call, and never mutates the `App`. Per-invocation output writers and `Inputs` structs should not be shared across concurrent `Execute` calls.

### Shell completion

Completion is optional. Set `App.Completion` to enable the built-in hidden `__complete` command, then generate a script for the user's shell:

```go
app := cli.App{
	Name:       "task",
	Version:    "1.0.0",
	Completion: true,
	Commands:   commands,
}

script, err := app.CompletionScript(cli.ShellBash) // or cli.ShellZsh, cli.ShellFish
```

- `app.CompletionScript(shell)` returns a Bash, Zsh, or Fish script that calls `<app> __complete` and falls back to file completion when no candidates are returned. It returns an error for an unknown shell or when `App.Completion` is false.
- `app.Complete(words)` is the pure resolver behind the script: `words` are the arguments after the program name up to the cursor, with the last word treated as the partial token. It returns `[]cli.Candidate` values with optional descriptions, or a wiring error for an invalid app tree.
- Command names come from the visible children of the current node, in definition order; hidden commands are never offered. Flag forms come from visible declared flags on the current node plus `--help` on every node and root `--version` when set; hidden flags are omitted, and a non-list flag already present is not offered again.
- Resolution follows the same rules as `Execute`: exact command names, flag arity, short clusters, inline `=`, and `--`. A flag value or leaf operand position returns no candidates, letting the shell complete files.
- When `App.Completion` is false, `Execute` is unchanged and `__complete` remains an unknown command. Wiring errors are still reported as `error: invalid app: ...` with the error exit code before any candidates are produced.
- `__complete` writes one candidate per line on stdout as `value` or `value<TAB>description`, with tabs and newlines inside values or descriptions replaced by spaces.

## Layout

This brick lives in `pkg/cli` of `github.com/brickbay/bricks-go`, so the import is `github.com/brickbay/bricks-go/pkg/cli` and the package name is `cli`. The behavior contracts are `ascii/cli/subcommands.ascii` and `ascii/cli/completion.ascii`. The smoke-test binaries are `examples/hello` and `examples/subcommands` in the repo root. Repo-wide commands live in the root `Makefile` (`make build`, `make test`, `make vet`, `make fmt`, `make check`).

## Comparison with other Go CLI libraries

Versions inspected from the Go module proxy in December 2026: Cobra `v1.10.2` with pflag `v1.1.0`, urfave/cli `v3.17.1`, Kong `v1.17.0`, go-flags `v1.6.1`, ff `v4.0.0-beta.1`, go-arg `v1.6.1`, plus the standard library `flag` package.

### Why this brick

No other Go CLI library ships this combination in one small, dependency-free package:

1. **CLI-only set/unset tracking.** `Provided` and `Set()` report exactly what the user typed; explicit empty values stay visible and defaults never appear. `pkg/cfg` can then layer flags > env > file > defaults without guessing. Cobra exposes `Changed` per flag, urfave/cli's `IsSet` folds in env and file sources, and Kong, ff, and go-arg resolve env and defaults into final values with no CLI-only view.
2. **Typed, built-in validation.** `Validate(func(string) error)` and chainable `Rules(*cli.StringRules)` methods on field types are checked when the app is wired, so a mismatch is an app error, not a runtime surprise. Built-in validated types cover common inputs (`Name`, `Timeout`, `Port`, `Host`, `Slug`, `Identifier`, and more), and plain `validate` tags remain available. Cobra, ff, and stdlib need custom `flag.Value` plumbing or post-parse checks; urfave/cli, Kong, and go-flags each cover only part of the surface.
3. **Standard exit codes, built in.** 0 ok, 1 runtime or wiring error, 2 usage with the synopsis, overridable per app. Usage errors are a distinct error type that works from `Run` too, so domain checks get the same treatment as parse errors. Only go-arg comes close (0 and 2, but no usage/runtime split).
4. **Testable end to end.** `Execute(ctx, argv)` returns the exit code with injectable stdout and stderr; the library never calls `os.Exit`.
5. **Zero dependencies.** Only the standard library.
6. **Subcommands in the same brick.** `App.Commands` nests to any depth with per-command flags, inputs structs, help, validation, and exit-code scoping, so `Execute(ctx, argv)` stays the single testable entry point and no separate dispatch layer has to re-derive flag arity.

Shell completion is opt-in in this brick: set `App.Completion` and generate a script with `CompletionScript`, so a single-command tool never carries completion scripts it does not use.

### Feature matrix

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in · `✗*` not built in by design (separate brick)

| Capability | cli | stdlib flag | Cobra + pflag | urfave/cli v3 | Kong | go-flags | ff v4 | go-arg |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Typed flags (durations, lists, paths) | ✓ | ◐ basic | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Short flag clusters | ✓ | ✗ | ✓ | ◐ opt-in | ✓ | ✓ | ✓ | ✗ |
| CLI-only set/unset tracking | ✓ | ◐ `Visit` | ✓ `Changed` | ◐ env/file included | ✗ | ◐ `IsSet` + `IsSetDefault` | ◐ source-agnostic | ✗ |
| Built-in per-flag validation | ✓ `Validate` / `Rules` | ✗ | ✗ | ✓ | ✓ | ◐ choices, required | ✗ | ◐ required |
| Standard exit codes built in | ✓ 0/1/2 | ✗ | ✗ | ◐ `ExitCoder` | ◐ `FatalIfErrorf` | ✗ | ✗ | ◐ 0/2 |
| Usage errors print the synopsis | ✓ | ✗ | ✗ | ✗ | ◐ configurable | ✗ | ✗ | ✓ |
| Testable without `os.Exit` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ◐ injectable |
| Subcommands | ✓ | ✗ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Shell completion | ◐ opt-in | ✗ | ✓ | ✓ | ✗ | ◐ protocol | ✗ | ✗ |
| Env / config layering | ✗* cfg brick | ✗ | ◐ Viper | ◐ env only | ✓ env + config | ◐ env + INI | ✓ built in | ◐ env only |
| Zero runtime dependencies | ✓ | ✓ | ✗ pflag, mousetrap | ✓ Go 1.26 | ✓ | ✗ x/sys | ◐ core only | ✗ go-scalar |

Notes on the qualifiers:

- **cli:** `✓` means built in with no extra plumbing; `◐` means opt-in; `✗*` marks deliberate non-goals that live in separate bricks. `Rules` is the chainable builder API on named field types.
- **stdlib `flag`:** `◐` for flags means basic types only; set tracking needs `Visit` bookkeeping.
- **Cobra + pflag:** env/config needs Viper; per-flag validation needs a custom `pflag.Value` or `PreRunE`.
- **urfave/cli v3:** `IsSet` also fires for env and file sources; short clusters need `UseShortOptionHandling`; exit codes go through `ExitCoder`.
- **Kong:** `FatalIfErrorf` prints usage on error when configured; no built-in completion in the core package.
- **go-flags:** validation stops at `Choices` and `required` plus custom `UnmarshalFlag`; CLI-only detection is `IsSet() && !IsSetDefault()`; completion uses the `GO_FLAGS_COMPLETION` protocol.
- **ff v4:** `Flag.IsSet()` is source-agnostic; validation relies on `flag.Value` and `ffval`; the core is stdlib-only, TOML/YAML parsers add dependencies.
- **go-arg:** exit 0/2 comes from `MustParse` and `Fail`; validation is required tags, custom scalar types, and post-parse `p.Fail`; `Config.Exit` can replace `os.Exit`.

### When to reach for the others

- **Cobra, urfave/cli, Kong:** you want shell completion bundled by default or a wider flag ecosystem (Cobra, urfave/cli); nested subcommands and opt-in completion are built into this brick.
- **ff:** flags > env > config precedence is the central problem of the app.
- **go-flags, go-arg:** you prefer defining options with struct tags on one struct.
- **stdlib `flag`:** minimal scripts where defaults and a simple error mode suffice.

Also considered: `alecthomas/kingpin` (predecessor to Kong), `mitchellh/cli` (subcommand framework over stdlib flag, heavier dependencies), and `docopt-go` (usage-string driven, unmaintained).

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `cli`
- **Manifest:** `pkg/cli/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/cli`
- **Dependencies:** none
