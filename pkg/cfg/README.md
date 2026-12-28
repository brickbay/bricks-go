# cfg

A config merge brick for Go apps: layered flat string configuration with deterministic precedence, per-key source tracking, typed accessors with explicit errors, and dependency-free parsers for JSON and dotenv-style files.

It has no dependencies beyond the standard library; YAML parsing uses a small subset parser in `internal/yaml`, shared inside the module and not importable by consumers. It does not import the `cli` brick and never reads the process environment on its own: pass `os.Environ()`, parsed files, and `cli.Args.Set()` in as layers so the app decides precedence.

## Install

```text
go get github.com/brickbay/bricks-go/pkg/cfg
```

## Quick start

Model the configuration as a struct with defaults and a `Validate` method, then bind it in one call; flags are the highest layer:

```go
type Config struct {
	Host  string `cfg:"host" default:"localhost"`
	Port  int    `cfg:"port" default:"8080"`
	Debug bool   `cfg:"debug" default:"false"`
}

func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port %d is outside 1..65535", c.Port)
	}
	return nil
}

func main() {
	var in struct {
		Config string `cli:"config" kind:"path" usage:"config file"`
		Port   string `cli:"port" usage:"listen port"`
	}
	os.Exit(cli.Main(cli.App{
		Name:   "server",
		Inputs: &in,
		Run: func(ctx context.Context, a cli.Args) error {
			file := map[string]string{}
			if in.Config != "" {
				var err error
				file, err = cfg.LoadJSONFile(in.Config)
				if err != nil {
					return err
				}
			}
			conf := cfg.New(
				cfg.File(file),
				cfg.Env(os.Environ(), cfg.EnvPrefix("APP_")),
				cfg.Flags(a.Set()),
			)
			var c Config
			if err := conf.Bind(&c); err != nil {
				return cli.Usagef("%v", err)
			}
			fmt.Println("listening on", c.Host, c.Port)
			return nil
		},
	}))
}
```

`Bind` parses the typed fields, applies the `default` tags, and runs `Validate`, so missing keys, invalid values, and range checks all surface as one error that `cli.Usagef` turns into exit code 2 with the synopsis. Use `LoadYAMLFile` instead of `LoadJSONFile` to read YAML. Runnable copy: [`examples/cfg`](../../examples/cfg/main.go) shows JSON and YAML dispatch with a nested `server` struct.

The typed accessors (`Int`, `String`, ...) below are the low-level API under `Bind`; reach for them when a one-off value is needed without a struct.

Run it with any combination of layers:

```text
$ server                      # defaults                     -> 8080
APP_PORT=9000 server          # env beats defaults           -> 9000
$ server --port 7000          # flags beat env and file      -> 7000
$ APP_PORT=99999 server       # Validate fails               -> error: port 99999 is outside 1..65535 (exit 2)
```

## Layers and precedence

`cfg.New(layers...)` applies layers in order from lowest to highest precedence. A key present in a higher layer wins even when its value is the empty string, so an explicit `--name ""` is never mistaken for "unset".

| Constructor | Layer name | Purpose |
| --- | --- | --- |
| `Defaults(map[string]string)` | `defaults` | Built-in defaults |
| `File(map[string]string)` | `file` | Values parsed from a file |
| `Env(environ, opts...)` | `env` | `KEY=VALUE` entries such as `os.Environ()` |
| `Flags(map[string]string)` | `flags` | Explicitly set flags, typically `cli.Args.Set()` |
| `Named(name, values)` | `name` | Any other source |

`cfg.Merge(maps...)` is the plain-map form when provenance is not needed. It also returns a fresh map where later maps win.

`cfg.Key(path, name)` joins a command path and a key name with single dots, and `cfg.Scope(path, values)` prefixes every key of a map the same way, so a subcommand can scope keys as `task.add.port` without importing `cli`:

```go
type addConfig struct {
	Port int `cfg:"task.add.port" default:"8080"`
}

conf := cfg.New(
	cfg.File(file),          // may contain task.add.port
	cfg.Env(os.Environ()),   // TASK_ADD_PORT -> task.add.port
	cfg.Named("flags", cfg.Scope(a.CommandPath(), a.Set())),
)
var c addConfig
if err := conf.Bind(&c); err != nil {
	return cli.Usagef("%v", err)
}
```

## Low-level accessors

`cfg.Config.Bind` is the recommended entry point; use these accessors directly when a one-off value is needed without a struct.

| Method | Behavior |
| --- | --- |
| `Lookup(key) (Value, bool)` | Winning value and source layer; `false` when absent |
| `String(key) (string, error)` | Raw value |
| `Int(key) (int, error)` | Base-10 signed integer that fits an `int` |
| `Bool(key) (bool, error)` | Value accepted by `strconv.ParseBool` |
| `Duration(key) (time.Duration, error)` | Value accepted by `time.ParseDuration` |
| `List(key) ([]string, error)` | Split on commas without trimming; empty value yields `[]` |
| `Keys() []string` | Every key in any layer, sorted in ascending UTF-8 byte order |
| `Map() map[string]string` | Fresh copy of the merged values |

A key absent from every layer returns `cfg: missing key "<key>"`, which matches `errors.Is(err, cfg.ErrMissing)`. Invalid typed values return errors such as `cfg: key "port": invalid int "abc"`. Missing keys and invalid values are user configuration, so accessors never panic.

A `cfg.Config` is immutable after `New` and safe for concurrent reads. Mutating an input map or the map returned by `Map()` does not change the config.

## Bind into a struct

Model a config as a struct and bind it in one call. Exported fields read the key named by their `cfg` tag, or the lowercased field name when the tag is omitted (`cfg:"-"` skips a field). Supported kinds are `string`, `bool`, `int`, `time.Duration`, and `[]string`, including named types with those underlying kinds:

```go
type Config struct {
	Host    string        `cfg:"host" default:"localhost"`
	Port    int           `cfg:"port" default:"8080"`
	Limit   int           `cfg:"limit" default:"10"`
	Tags    []string      `cfg:"tags" default:"base,common"`
	Debug   bool          `cfg:"debug" default:"false"`
	Timeout time.Duration `cfg:"timeout" default:"30s"`
}

func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port %d is outside 1..65535", c.Port)
	}
	return nil
}

var c Config
if err := conf.Bind(&c); err != nil {
	return cli.Usagef("%v", err) // missing key, invalid value, or Validate failure
}
```

- A field with no value in any layer falls back to its `default` tag; with neither, `Bind` fails with `cfg: missing key "<key>"`.
- Struct and pointer-to-struct fields bind recursively and use their name as a dotted key prefix (`cfg:"server"` reads `server.host`), matching nested YAML/JSON trees. Pointer fields are allocated when nil, and `Validate()` runs on nested structs first, then on the target.
- Invalid values reuse the accessor messages, such as `cfg: key "port": invalid int "abc"`.
- A `Validate() error` method runs after binding and its error is returned unchanged; use it for cross-field checks.
- Unsupported field kinds panic before any value is read: field kinds are app wiring, like an empty layer name.

## Nested config

Nested YAML or JSON documents flatten to dotted keys, and `Bind` mirrors that shape with nested structs. A `cfg:"server"` field prefixes every key inside it, and `Validate()` runs innermost first:

```yaml
# app.yaml
server:
  host: 0.0.0.0
  port: 9000
  tls:
    enabled: true
```

```go
type Config struct {
	Server struct {
		Host string `cfg:"host" default:"localhost"`
		Port int    `cfg:"port" default:"8080"`
		TLS  struct {
			Enabled bool `cfg:"enabled" default:"false"`
		} `cfg:"tls"`
	} `cfg:"server"`
}

func (c Config) Validate() error {
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port %d is outside 1..65535", c.Server.Port)
	}
	return nil
}

file, err := cfg.LoadYAMLFile("app.yaml") // flatten: server.host, server.port, server.tls.enabled
if err != nil {
	return err
}
flags := a.Set()
delete(flags, "config") // app wiring flag, not config data
conf := cfg.New(
	cfg.File(file),
	cfg.Env(os.Environ(), cfg.EnvPrefix("APP_")),             // APP_SERVER_PORT -> server.port
	cfg.Named("flags", cfg.Scope([]string{"server"}, flags)), // --port -> server.port
)
var c Config
if err := conf.Bind(&c); err != nil {
	return cli.Usagef("%v", err)
}
```

App-level flags from `cli` are unqualified (`--port`), so scope them with `cfg.Scope` to match the nested prefix. Pointer-to-struct fields work the same way and are allocated when nil. A runnable version lives in [`examples/cfg`](../../examples/cfg/main.go).

## Sources

### Env

`cfg.Env(os.Environ(), cfg.EnvPrefix("APP_"))` parses `KEY=VALUE` entries, ignores entries outside the exact prefix, strips the prefix, lowercases the key, and replaces every `_` with `.`. `APP_SERVER_PORT=8080` becomes `server.port`. Entries without `=`, entries whose mapped key is empty, and duplicate earlier entries are handled deterministically: the later duplicate wins, and values are kept verbatim including empty values.

### JSON

`cfg.LoadJSONFile(path)` and `cfg.ParseJSON(data)` parse a JSON object into flat string values:

- Nested objects flatten with dots: `{"server":{"port":8080}}` becomes `server.port` = `8080`.
- Numbers keep their literal text (`1.50` stays `1.50`).
- Booleans become `"true"` or `"false"`; strings are verbatim.
- Arrays of scalars are comma-joined, matching how `cli` formats string lists; an empty array becomes `""`.
- `null` values are omitted.
- Colliding flattened keys, arrays containing objects or nested arrays, a non-object root, and trailing content are errors.

### YAML

`cfg.LoadYAMLFile(path)` and `cfg.ParseYAML(data)` parse a documented YAML subset with the module-private `internal/yaml` parser and no dependencies. The subset covers block mappings and sequences, single-line flow mappings and sequences, plain scalars, single- and double-quoted scalars, comments, anchors and aliases, and `---`/`...` document markers. Nested mappings flatten with dots, plain scalar text is kept as written, sequences of scalars are comma-joined, empty sequences become `""`, and null values are omitted. An empty or comment-only document yields an empty map. Multiple documents, merge keys (`<<`), complex mapping keys, tabs in indentation, block scalars (`|`, `>`), tags (`!`), multi-line flow collections, colliding flattened keys, and sequences containing mappings or nested sequences are errors.

### Nested trees

`cfg.Tree(name, values)` builds a Layer from a nested Go tree (`map[string]any`) with the same flattening rules: maps become dotted keys walked in sorted order, scalars become strings (`time.Time` as RFC3339, `time.Duration` as its duration text, ints, uints, floats, bools, strings), arrays of scalars are comma-joined, and nil values are omitted. Unsupported value types and colliding keys are errors.

```go
file, err := cfg.Tree("file", map[string]any{
	"server": map[string]any{"port": 8080, "tags": []any{"a", "b"}},
})
conf := cfg.New(cfg.Defaults(defaults), file, cfg.Flags(a.Set()))
```

`Bind` mirrors the tree shape: a struct or pointer-to-struct field becomes a dotted key prefix, so nested YAML/JSON documents bind into nested structs with `Validate()` run at each level (innermost first).

### Dotenv-style env files

`cfg.ParseEnvFile(data)` parses `KEY=VALUE` lines:

- Blank lines and lines whose first non-space character is `#` are skipped.
- An optional leading `export ` is allowed.
- Single-quoted values are literal; double-quoted values decode newline, tab, quote, and backslash escapes.
- Unquoted values trim surrounding spaces and drop a trailing comment that starts with whitespace followed by `#`.
- Later duplicate keys win.
- Missing `=`, an empty key, an unterminated quote, or text after a closing quote reports the line number.

## Behavior contract

`ascii/cfg/layers.ascii` is the accepted behavior contract for this brick. `pkg/cfg` is implemented to it and tests map to its requirements.

## When to use it

Use `cfg` when an app needs flags, environment, and file settings to merge in one place without pulling in a framework. It owns precedence, provenance, typed parsing, and source parsing only; it does not discover files, watch for changes, interpolate values, or layer defaults on its own.

## How it compares

`cfg` is deliberately narrow: explicit caller-ordered layers of flat string values, per-key provenance, one struct bind with defaults and validation, and stdlib-only JSON and dotenv parsing. The libraries below are solid and far broader; the matrix shows where the seams differ.

### Feature matrix

Legend: `✓` supported or built in · `◐` partial, opt-in, or needs a qualifier · `✗` not built in · `✗*` not built in by design (separate concern)

| Capability | cfg | Viper | koanf | envconfig | caarlos0/env | cleanenv | godotenv | gookit/config |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Caller-ordered layers, later wins | ✓ | ◐ fixed order | ✓ | ✗ | ✗ | ◐ env over file | ✗ | ✓ weighted |
| Per-key source provenance | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| Typed struct binding | ✓ `Bind` | ✓ `Unmarshal` | ✓ `Unmarshal` | ✓ `Process` | ✓ `Parse` | ✓ `ReadEnv` | ✗ map only | ✓ |
| Defaults via struct tags | ✓ `default` | ◐ `SetDefault` | ✗ provider maps | ✓ `default` | ✓ `envDefault` | ✓ `env-default` | ✗ | ◐ `Set` |
| Validation in the bind call | ✓ `Validate()` | ✗ | ✗ | ◐ `required` | ◐ `envRequired` | ◐ `env-required` | ✗ | ✗ |
| Env parsing with prefix and key transform | ✓ `EnvPrefix` | ✓ | ✓ | ✓ | ✓ | ✓ | ◐ loads env vars | ✓ |
| JSON and dotenv parsing, stdlib only | ✓ both | ◐ JSON only | ◐ modules | ✗ | ✗ | ✗ dotenv | ◐ dotenv only | ◐ modules |
| YAML and TOML | ◐ YAML subset, stdlib only | ✓ | ✓ modules | ✗ | ✗ | ✓ | ✗ | ✓ |
| Nested key trees | ✓ flattened, nested `Bind` | ✓ | ✓ | ✗ | ✗ | ✗ | ✗ | ✓ |
| CLI-only flag layer (set flags only) | ✓* via `cli.Args.Set()` | ◐ pflag bind | ◐ flag providers | ✗ | ✗ | ✗ | ✗ | ✗ |
| Explicit errors, no silent coercion | ✓ | ◐ getters coerce | ◐ getters coerce | ✓ | ✓ | ✓ | ◐ parse errors | ◐ |
| File watching and hot reload | ✗* | ✓ | ◐ provider watch | ✗ | ✗ | ✗ | ✗ | ✓ |
| Zero runtime dependencies | ✓ | ✗ | ◐ core only | ✓ | ✓ | ✗ | ✓ | ✗ |

Notes on the qualifiers:

- **cfg:** flat layers and provenance are the seam. JSON, dotenv, the YAML subset parser, and the tree flattener all use only the standard library. Nested documents flatten to dotted keys and bind into nested structs. TOML, watching, interpolation, and file discovery stay deliberate non-goals at the app or in another brick. The CLI-only layer is fed by the app: pass `cli.Args.Set()` (scoped with `cfg.Scope` for subcommands) as the highest layer, so `cfg` never imports `cli`.
- **Viper:** implicit precedence (set > flag > env > config > key/value store > default) and lowercased keys; `Unmarshal` and `SetDefault` cover binding and defaults, but there is no per-key source and no `Validate()` hook; getters coerce silently.
- **koanf:** explicit loader order with modular providers and parsers; the core has no external dependencies, but each provider and parser is a separate module; no provenance and no validation hook; getters coerce silently.
- **envconfig:** environment variables only; `Process(prefix)` with `default`, `required`, and custom `Decoder` tags; no files, layers, or provenance.
- **caarlos0/env:** environment variables only; `envDefault`, `envRequired`, `envExpand`, and key-replacer options; no files, layers, or provenance.
- **cleanenv:** env vars plus YAML/TOML/JSON files in one library, driven by `env-default` and `env-required` tags; the format parsers add dependencies, and precedence is env over file.
- **godotenv:** parses `.env` into a map or the process environment; no layering, typed binding, defaults, or validation.
- **gookit/config:** multi-format config with weighted loads, env override, struct binding, and watching; the format parsers add dependencies, and there is no provenance or `Validate()` hook.

### When to reach for the others

- **Viper:** you need YAML/TOML or remote config formats, automatic env and flag binding with its precedence conventions, or file watching.
- **koanf:** you want modular providers and parsers and nested key trees while staying lighter than Viper.
- **envconfig, caarlos0/env:** the only source is environment variables and struct tags are enough.
- **cleanenv:** struct-tag driven env and config-file reading in one dependency-tolerant library.
- **godotenv:** you only need a `.env` file loaded into the environment.
- **gookit/config:** you want many formats, watching, and struct binding built in and can carry the dependencies.

Also considered: `heetch/confita` (provider chain over backends), `sethvargo/go-envconfig` (env-only, context-based), and `subosito/gotenv` (dotenv parser).

## Verification

```text
make check    # gofmt check, go vet, go test -race
make test
```

## Brick metadata

- **Name:** `cfg`
- **Manifest:** `pkg/cfg/brick.json`
- **Type:** brick (utility, no port)
- **Kind:** linked
- **Concurrency:** safe
- **Capabilities:** offline, no network, no persistence, no admin
- **Module:** `github.com/brickbay/bricks-go`
- **Import:** `github.com/brickbay/bricks-go/pkg/cfg`
- **Dependencies:** none
