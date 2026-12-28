package cli_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type Name string

func (Name) Default() string { return "world" }
func (Name) Rules(r *cli.StringRules) {
	r.Alphanumeric().MaxLen(10)
}

type Count int

func (Count) Default() string { return "1" }
func (Count) Rules(r *cli.IntRules) {
	r.Range(1, 10)
}

type Timeout time.Duration

func (Timeout) Rules(r *cli.DurationRules) {
	r.Min(time.Second)
}

type Tags []string

func (Tags) Rules(r *cli.StringListRules) {
	r.MinItems(1).Each(cli.Alphanumeric()).Unique()
}

type Token string

func (Token) Rules(r *cli.StringRules) {
	r.Prefix("tok_")
}

type structInputs struct {
	Name       Name    `cli:"name" short:"n" usage:"name to greet"`
	Count      Count   `cli:"count" short:"c" usage:"repeat count"`
	Timeout    Timeout `cli:"timeout" short:"t" usage:"timeout"`
	Tags       Tags    `cli:"tag" usage:"tag to apply"`
	Config     string  `cli:"config" kind:"path" usage:"config file"`
	Token      Token   `cli:"token" kind:"secret" usage:"api token"`
	Quiet      bool    `cli:"quiet" short:"q" usage:"quiet output"`
	Hidden     string  `cli:"hidden" hidden:"true" usage:"hidden flag"`
	Skipped    string  `cli:"-"`
	unexported string
}

func newStructApp(in *structInputs) cli.App {
	return cli.App{
		Name:     "tool",
		Summary:  "struct inputs",
		Version:  "1.0.0",
		Operands: "NAME",
		Inputs:   in,
		Run:      func(ctx context.Context, a cli.Args) error { return nil },
	}
}

func TestStructDefaultsAndBinding(t *testing.T) {
	in := &structInputs{}
	code, stdout, stderr := execute(t, newStructApp(in))
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("defaults: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if in.Name != "world" {
		t.Errorf("Name = %q, want world", in.Name)
	}
	if in.Count != 1 {
		t.Errorf("Count = %d, want 1", in.Count)
	}
	if in.Timeout != 0 {
		t.Errorf("Timeout = %v, want 0", in.Timeout)
	}
	if len(in.Tags) != 0 {
		t.Errorf("Tags = %v, want empty", in.Tags)
	}
	if in.Config != "" || in.Token != "" || in.Quiet || in.Hidden != "" {
		t.Errorf("unexpected non-zero defaults: %+v", *in)
	}
	if in.Skipped != "" || in.unexported != "" {
		t.Errorf("skipped fields changed: %+v", *in)
	}

	in = &structInputs{}
	code, _, stderr = execute(t, newStructApp(in),
		"--name", "Ada",
		"-c", "3",
		"--timeout", "1500ms",
		"--tag", "x",
		"--tag", "y",
		"--config", "./c.toml",
		"--token", "tok_123",
		"-q",
		"--hidden", "secret",
		"operand",
	)
	if code != 0 || stderr != "" {
		t.Fatalf("parse: code=%d stderr=%q", code, stderr)
	}
	if in.Name != "Ada" || in.Count != 3 || in.Timeout != Timeout(1500*time.Millisecond) {
		t.Errorf("values: %+v", *in)
	}
	if len(in.Tags) != 2 || in.Tags[0] != "x" || in.Tags[1] != "y" {
		t.Errorf("Tags = %v, want [x y]", in.Tags)
	}
	if in.Config != "./c.toml" || in.Token != "tok_123" || !in.Quiet || in.Hidden != "secret" {
		t.Errorf("values: %+v", *in)
	}
	if in.Skipped != "" || in.unexported != "" {
		t.Errorf("skipped fields changed: %+v", *in)
	}
}

func TestStructHelp(t *testing.T) {
	in := &structInputs{}
	code, stdout, stderr := execute(t, newStructApp(in), "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("help: code=%d stderr=%q", code, stderr)
	}
	wantSynopsis := "usage: tool [--name NAME] [--count COUNT] [--timeout TIMEOUT] [--tag TAG] [--config FILE] [--token TOKEN] [--quiet] [--] NAME"
	if !strings.Contains(stdout, wantSynopsis) {
		t.Errorf("help missing synopsis:\n%s", stdout)
	}
	for _, want := range []string{
		"-n, --name NAME",
		"name to greet (default \"world\")",
		"-c, --count COUNT",
		"(default 1)",
		"-t, --timeout TIMEOUT",
		"--tag TAG",
		"--config FILE",
		"--token TOKEN",
		"-q, --quiet",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "hidden") {
		t.Errorf("help includes hidden flag:\n%s", stdout)
	}
}

func TestStructValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{
			name: "name",
			argv: []string{"--name", "Ada!"},
			want: "error: invalid value \"Ada!\" for --name: must be alphanumeric\nusage: tool [--name NAME]",
		},
		{
			name: "count",
			argv: []string{"--count", "11"},
			want: "error: invalid value \"11\" for --count: must be between 1 and 10\nusage: tool [--name NAME]",
		},
		{
			name: "timeout",
			argv: []string{"--timeout", "500ms"},
			want: "error: invalid value \"500ms\" for --timeout: must be at least 1s\nusage: tool [--name NAME]",
		},
		{
			name: "tag item",
			argv: []string{"--tag", "ok", "--tag", "bad!"},
			want: "error: invalid value \"ok,bad!\" for --tag: item 2 (\"bad!\"): must be alphanumeric\nusage: tool [--name NAME]",
		},
		{
			name: "tag duplicate",
			argv: []string{"--tag", "a", "--tag", "a"},
			want: "error: invalid value \"a,a\" for --tag: must not contain duplicate \"a\"\nusage: tool [--name NAME]",
		},
		{
			name: "secret",
			argv: []string{"--token", "nope"},
			want: "error: invalid value for --token: must start with \"tok_\"\nusage: tool [--name NAME]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := &structInputs{}
			code, stdout, stderr := execute(t, newStructApp(in), tc.argv...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, tc.want) {
				t.Errorf("stderr = %q, want prefix %q", stderr, tc.want)
			}
			if tc.name == "secret" && strings.Contains(stderr, "nope") {
				t.Errorf("stderr leaked secret: %q", stderr)
			}
		})
	}
}

func TestStructDefaultValidator(t *testing.T) {
	type badDefault struct {
		Count int `cli:"count" default:"0" usage:"count" validate:"min=1"`
	}
	in := &badDefault{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr := execute(t, app)
	if code != 1 || !strings.Contains(stderr, `invalid default "0": must be at least 1`) {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestStructRequired(t *testing.T) {
	type reqInputs struct {
		Config string `cli:"config" required:"true" usage:"config"`
		Name   string `cli:"name" usage:"name" validate:"required"`
	}
	newApp := func(in *reqInputs) cli.App {
		return cli.App{
			Name:   "req",
			Inputs: in,
			Run:    func(ctx context.Context, a cli.Args) error { return nil },
		}
	}

	in := &reqInputs{}
	code, _, stderr := execute(t, newApp(in))
	if code != 2 || !strings.HasPrefix(stderr, "error: missing required flag --config\nusage: req [--config CONFIG] [--name NAME]") {
		t.Errorf("missing config: code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = execute(t, newApp(in), "--config", "c.toml")
	if code != 2 || !strings.HasPrefix(stderr, "error: missing required flag --name\n") {
		t.Errorf("missing name: code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = execute(t, newApp(in), "--config", "c.toml", "--name", "Ada")
	if code != 0 || stderr != "" {
		t.Errorf("required satisfied: code=%d stderr=%q", code, stderr)
	}
}

type crossInputs struct {
	A string `cli:"a" usage:"a"`
	B string `cli:"b" usage:"b"`
}

func (c *crossInputs) Validate() error {
	if c.A == "" && c.B == "" {
		return errors.New("provide --a or --b")
	}
	return nil
}

func TestStructValidateMethod(t *testing.T) {
	in := &crossInputs{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}

	code, _, stderr := execute(t, app)
	if code != 2 || stderr != "error: provide --a or --b\nusage: tool [--a A] [--b B]\n" {
		t.Errorf("validate method: code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = execute(t, app, "--b", "x")
	if code != 0 || stderr != "" || in.B != "x" {
		t.Errorf("validate method satisfied: code=%d stderr=%q B=%q", code, stderr, in.B)
	}
}

func TestStructDefaultNames(t *testing.T) {
	type kebabInputs struct {
		MaxRetries int
		HTTPProxy  string
		UserID     string
	}
	in := &kebabInputs{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, stdout, stderr := execute(t, app, "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("help: code=%d stderr=%q", code, stderr)
	}
	want := "usage: tool [--max-retries MAX_RETRIES] [--http-proxy HTTP_PROXY] [--user-id USER_ID]"
	if !strings.Contains(stdout, want) {
		t.Errorf("help missing %q:\n%s", want, stdout)
	}

	code, _, stderr = execute(t, app, "--max-retries", "2", "--http-proxy", "p", "--user-id", "u")
	if code != 0 || stderr != "" {
		t.Fatalf("parse: code=%d stderr=%q", code, stderr)
	}
	if in.MaxRetries != 2 || in.HTTPProxy != "p" || in.UserID != "u" {
		t.Errorf("values: %+v", *in)
	}
}

func TestStructListDefault(t *testing.T) {
	type listInputs struct {
		Tags []string `cli:"tag" default:"a,b"`
	}
	in := &listInputs{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr := execute(t, app)
	if code != 0 || stderr != "" {
		t.Fatalf("defaults: code=%d stderr=%q", code, stderr)
	}
	if len(in.Tags) != 2 || in.Tags[0] != "a" || in.Tags[1] != "b" {
		t.Errorf("Tags = %v, want [a b]", in.Tags)
	}

	code, _, stderr = execute(t, app, "--tag", "x")
	if code != 0 || stderr != "" {
		t.Fatalf("parse: code=%d stderr=%q", code, stderr)
	}
	if len(in.Tags) != 1 || in.Tags[0] != "x" {
		t.Errorf("Tags = %v, want [x]", in.Tags)
	}
}

type EvenInt int

func (EvenInt) Rules(r *cli.IntRules) {
	r.Custom(func(n int) error {
		if n%2 != 0 {
			return errors.New("must be even")
		}
		return nil
	})
}

type mixedName string

func (mixedName) Rules(r *cli.StringRules) {
	r.MinLen(2)
}

type mismatchType string

func (mismatchType) Rules(r *cli.IntRules) { r.Min(1) }

type badPatternType string

func (badPatternType) Rules(r *cli.StringRules) { r.Pattern("(") }

type nilCustomType string

func (nilCustomType) Rules(r *cli.StringRules) { r.Custom(nil) }

type badRangeType int

func (badRangeType) Rules(r *cli.IntRules) { r.Range(10, 1) }

type negativeLenType string

func (negativeLenType) Rules(r *cli.StringRules) { r.MinLen(-1) }

func TestStructCustomRulesAndTagRules(t *testing.T) {
	type evenInput struct {
		Value EvenInt `cli:"value" usage:"even value"`
	}
	in := &evenInput{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	if code, _, stderr := execute(t, app, "--value", "4"); code != 0 || stderr != "" {
		t.Fatalf("even valid: code=%d stderr=%q", code, stderr)
	}
	code, _, stderr := execute(t, app, "--value", "3")
	if code != 2 || !strings.HasPrefix(stderr, "error: invalid value \"3\" for --value: must be even\n") {
		t.Errorf("even invalid: code=%d stderr=%q", code, stderr)
	}

	type mixedInput struct {
		Name mixedName `cli:"name" validate:"maxlen=4"`
	}
	mixed := &mixedInput{}
	app = cli.App{
		Name:   "tool",
		Inputs: mixed,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr = execute(t, app, "--name", "a")
	if code != 2 || !strings.Contains(stderr, "must be at least 2 characters") {
		t.Errorf("mixed minlen: code=%d stderr=%q", code, stderr)
	}
	code, _, stderr = execute(t, app, "--name", "abcde")
	if code != 2 || !strings.Contains(stderr, "must be at most 4 characters") {
		t.Errorf("mixed maxlen: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := execute(t, app, "--name", "abc"); code != 0 || stderr != "" {
		t.Errorf("mixed valid: code=%d stderr=%q", code, stderr)
	}
}

type EmbeddedInputs struct {
	X string
}

func TestStructTagErrors(t *testing.T) {
	var nilInputs *structInputs
	zero := 0
	tests := []struct {
		name   string
		inputs any
		flags  cli.Flags
		want   string
	}{
		{
			name:   "nil input",
			inputs: nilInputs,
			want:   "Inputs must be a non-nil pointer to a struct",
		},
		{
			name:   "not pointer",
			inputs: structInputs{},
			want:   "Inputs must be a non-nil pointer to a struct",
		},
		{
			name:   "pointer to int",
			inputs: &zero,
			want:   "Inputs must be a pointer to a struct",
		},
		{
			name:   "inputs and flags",
			inputs: &structInputs{},
			flags:  cli.Flags{cli.String("extra", "extra")},
			want:   "set either Inputs or Flags, not both",
		},
		{
			name:   "unsupported type",
			inputs: &struct{ F float64 }{},
			want:   "unsupported type float64",
		},
		{
			name:   "embedded field",
			inputs: &struct{ EmbeddedInputs }{},
			want:   "embedded fields are not supported",
		},
		{
			name: "old combined cli tag",
			inputs: &struct {
				F string `cli:"f,short=n"`
			}{},
			want: "cli tag takes only a flag name",
		},
		{
			name: "unknown kind",
			inputs: &struct {
				F string `cli:"f" kind:"bogus"`
			}{},
			want: `unknown kind "bogus"`,
		},
		{
			name: "short too long",
			inputs: &struct {
				F string `cli:"f" short:"ab"`
			}{},
			want: `short alias "ab" must be a single letter or digit`,
		},
		{
			name: "kind path on int",
			inputs: &struct {
				N int `cli:"n" kind:"path"`
			}{},
			want: `kind "path" only applies to string fields`,
		},
		{
			name: "hidden bad bool",
			inputs: &struct {
				F string `cli:"f" hidden:"maybe"`
			}{},
			want: `hidden: "maybe" must be true or false`,
		},
		{
			name: "required bad bool",
			inputs: &struct {
				F string `cli:"f" required:"maybe"`
			}{},
			want: `required: "maybe" must be true or false`,
		},
		{
			name: "placeholder empty",
			inputs: &struct {
				F string `cli:"f" placeholder:""`
			}{},
			want: "placeholder tag must not be empty",
		},
		{
			name: "unknown validate rule",
			inputs: &struct {
				N int `cli:"n" validate:"alphanumeric"`
			}{},
			want: `unknown int validator "alphanumeric"`,
		},
		{
			name: "bad regex",
			inputs: &struct {
				F string `cli:"f" validate:"match=("`
			}{},
			want: `match="("`,
		},
		{
			name: "bad range",
			inputs: &struct {
				N int `cli:"n" validate:"range=10..1"`
			}{},
			want: "min greater than max",
		},
		{
			name: "bool validate",
			inputs: &struct {
				B bool `cli:"b" validate:"min=1"`
			}{},
			want: "does not apply to bool fields",
		},
		{
			name: "bad duration",
			inputs: &struct {
				D time.Duration `cli:"d" validate:"min=soon"`
			}{},
			want: `min="soon" is not a duration`,
		},
		{
			name: "required with default",
			inputs: &struct {
				F string `cli:"f" required:"true" default:"x"`
			}{},
			want: "required flags cannot have a default",
		},
		{
			name: "rules mismatch",
			inputs: &struct {
				F mismatchType `cli:"f"`
			}{},
			want: "Rules method does not match flag type",
		},
		{
			name: "bad pattern",
			inputs: &struct {
				F badPatternType `cli:"f"`
			}{},
			want: `pattern "(`,
		},
		{
			name: "nil custom",
			inputs: &struct {
				F nilCustomType `cli:"f"`
			}{},
			want: "validator cannot be nil",
		},
		{
			name: "bad range builder",
			inputs: &struct {
				N badRangeType `cli:"n"`
			}{},
			want: "range min must not be greater than max",
		},
		{
			name: "negative minlen builder",
			inputs: &struct {
				F negativeLenType `cli:"f"`
			}{},
			want: "minlen must be non-negative",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := cli.App{
				Name:   "tool",
				Inputs: tc.inputs,
				Flags:  tc.flags,
				Run:    func(ctx context.Context, a cli.Args) error { return nil },
			}
			code, stdout, stderr := execute(t, app)
			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, "error: invalid app: ") || !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want invalid app containing %q", stderr, tc.want)
			}
		})
	}
}

func TestStructSkippedUnsupportedField(t *testing.T) {
	type skipped struct {
		Ignored float64 `cli:"-"`
		Name    string  `cli:"name"`
	}
	in := &skipped{}
	app := cli.App{
		Name:   "tool",
		Inputs: in,
		Run:    func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, _, stderr := execute(t, app, "--name", "Ada")
	if code != 0 || stderr != "" || in.Name != "Ada" {
		t.Errorf("code=%d stderr=%q name=%q", code, stderr, in.Name)
	}
}
