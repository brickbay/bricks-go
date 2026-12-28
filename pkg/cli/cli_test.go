package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
)

func parseApp(captured *cli.Args) cli.App {
	return cli.App{
		Name: "tool",
		Flags: cli.Flags{
			cli.String("name", "name", cli.Default("world"), cli.Short("n")),
			cli.String("config", "config", cli.Placeholder("FILE")),
			cli.Bool("verbose", "verbose", cli.Short("v")),
			cli.Bool("quiet", "quiet", cli.Short("q")),
			cli.Int("count", "count", cli.Default("1"), cli.Short("c")),
			cli.Duration("timeout", "timeout", cli.Short("t")),
			cli.StringList("tag", "tag", cli.Default("base,common")),
			cli.Path("output", "output"),
			cli.Secret("token", "token"),
			cli.String("hidden", "hidden", cli.Hidden()),
		},
		Run: func(ctx context.Context, a cli.Args) error {
			if captured != nil {
				*captured = a
			}
			return nil
		},
	}
}

func execute(t *testing.T, app cli.App, argv ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app.Stdout = &stdout
	app.Stderr = &stderr
	code := app.Execute(context.Background(), argv)
	return code, stdout.String(), stderr.String()
}

func captureArgs(t *testing.T, app cli.App, argv ...string) cli.Args {
	t.Helper()
	var args cli.Args
	app.Run = func(ctx context.Context, a cli.Args) error {
		args = a
		return nil
	}
	code, stdout, stderr := execute(t, app, argv...)
	if code != 0 {
		t.Fatalf("Execute(%q) = %d, stdout=%q stderr=%q", argv, code, stdout, stderr)
	}
	return args
}

func TestParseValues(t *testing.T) {
	app := parseApp(nil)
	args := captureArgs(t, app,
		"--name", "Ada",
		"-c", "3",
		"-t", "1500ms",
		"--tag", "x",
		"--tag=y",
		"--output", "out.txt",
		"--token", "s3cret",
		"-q",
		"pos1",
		"--", "--flag", "pos2",
	)

	if got := args.String("name"); got != "Ada" {
		t.Errorf("String(name) = %q, want Ada", got)
	}
	if got := args.Int("count"); got != 3 {
		t.Errorf("Int(count) = %d, want 3", got)
	}
	if got := args.Duration("timeout"); got != 1500*time.Millisecond {
		t.Errorf("Duration(timeout) = %v, want 1.5s", got)
	}
	if got := args.List("tag"); fmt.Sprint(got) != "[x y]" {
		t.Errorf("List(tag) = %v, want [x y]", got)
	}
	if got := args.String("output"); got != "out.txt" {
		t.Errorf("String(output) = %q, want out.txt", got)
	}
	if got := args.Secret("token"); got != "s3cret" {
		t.Errorf("Secret(token) = %q, want s3cret", got)
	}
	if !args.Bool("quiet") {
		t.Error("Bool(quiet) = false, want true")
	}
	if args.Bool("verbose") {
		t.Error("Bool(verbose) = true, want false")
	}
	if got := args.Positional(); fmt.Sprint(got) != "[pos1 --flag pos2]" {
		t.Errorf("Positional() = %v, want [pos1 --flag pos2]", got)
	}
	if !args.Provided("name") || !args.Provided("quiet") {
		t.Error("Provided() = false for flags passed on the command line")
	}
	if args.Provided("verbose") {
		t.Error("Provided(verbose) = true for an unset flag")
	}

	wantSet := map[string]string{
		"name":    "Ada",
		"count":   "3",
		"timeout": "1.5s",
		"tag":     "x,y",
		"output":  "out.txt",
		"token":   "s3cret",
		"quiet":   "true",
	}
	gotSet := args.Set()
	if len(gotSet) != len(wantSet) {
		t.Fatalf("Set() = %v, want %v", gotSet, wantSet)
	}
	for k, want := range wantSet {
		if gotSet[k] != want {
			t.Errorf("Set()[%q] = %q, want %q", k, gotSet[k], want)
		}
	}
}

func TestDefaultsAndExplicitEmpty(t *testing.T) {
	app := parseApp(nil)
	args := captureArgs(t, app)

	if got := args.String("name"); got != "world" {
		t.Errorf("String(name) = %q, want world", got)
	}
	if got := args.Int("count"); got != 1 {
		t.Errorf("Int(count) = %d, want 1", got)
	}
	if got := args.Duration("timeout"); got != 0 {
		t.Errorf("Duration(timeout) = %v, want 0", got)
	}
	if got := args.List("tag"); fmt.Sprint(got) != "[base common]" {
		t.Errorf("List(tag) = %v, want [base common]", got)
	}
	if len(args.Set()) != 0 {
		t.Errorf("Set() = %v, want empty", args.Set())
	}
	if args.Provided("name") {
		t.Error("Provided(name) = true for a defaulted flag")
	}

	args = captureArgs(t, app, "--name", "", "--tag", "only")
	if got := args.String("name"); got != "" {
		t.Errorf("String(name) = %q, want explicit empty", got)
	}
	if !args.Provided("name") {
		t.Error("Provided(name) = false for an explicit empty value")
	}
	if got := args.Set()["name"]; got != "" {
		t.Errorf("Set()[name] = %q, want explicit empty", got)
	}
	if got := args.List("tag"); fmt.Sprint(got) != "[only]" {
		t.Errorf("List(tag) = %v, want [only]", got)
	}
}

func TestShortForms(t *testing.T) {
	tests := []struct {
		name  string
		argv  []string
		check func(*testing.T, cli.Args)
	}{
		{
			name: "attached value",
			argv: []string{"-nAda"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "Ada" {
					t.Errorf("name = %q, want Ada", got)
				}
			},
		},
		{
			name: "equals value",
			argv: []string{"-n=Bob"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "Bob" {
					t.Errorf("name = %q, want Bob", got)
				}
			},
		},
		{
			name: "explicit empty equals",
			argv: []string{"-n="},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "" || !a.Provided("name") {
					t.Errorf("name = %q provided=%v, want empty and provided", got, a.Provided("name"))
				}
			},
		},
		{
			name: "separate empty",
			argv: []string{"-n", ""},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "" || !a.Provided("name") {
					t.Errorf("name = %q provided=%v, want empty and provided", got, a.Provided("name"))
				}
			},
		},
		{
			name: "attached int",
			argv: []string{"-c5"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.Int("count"); got != 5 {
					t.Errorf("count = %d, want 5", got)
				}
			},
		},
		{
			name: "bool cluster with trailing value",
			argv: []string{"-qvc2"},
			check: func(t *testing.T, a cli.Args) {
				if !a.Bool("quiet") || !a.Bool("verbose") || a.Int("count") != 2 {
					t.Errorf("quiet=%v verbose=%v count=%d", a.Bool("quiet"), a.Bool("verbose"), a.Int("count"))
				}
			},
		},
		{
			name: "short bool explicit false",
			argv: []string{"-q=false"},
			check: func(t *testing.T, a cli.Args) {
				if a.Bool("quiet") || !a.Provided("quiet") {
					t.Errorf("quiet=%v provided=%v, want false and provided", a.Bool("quiet"), a.Provided("quiet"))
				}
			},
		},
		{
			name: "long bool explicit false",
			argv: []string{"--verbose=false"},
			check: func(t *testing.T, a cli.Args) {
				if a.Bool("verbose") || !a.Provided("verbose") {
					t.Errorf("verbose=%v provided=%v, want false and provided", a.Bool("verbose"), a.Provided("verbose"))
				}
			},
		},
		{
			name: "bool does not consume next token",
			argv: []string{"--verbose", "false"},
			check: func(t *testing.T, a cli.Args) {
				if !a.Bool("verbose") {
					t.Error("verbose = false, want true")
				}
				if got := a.Positional(); fmt.Sprint(got) != "[false]" {
					t.Errorf("Positional() = %v, want [false]", got)
				}
			},
		},
		{
			name: "short duration equals",
			argv: []string{"-t=1m"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.Duration("timeout"); got != time.Minute {
					t.Errorf("timeout = %v, want 1m", got)
				}
			},
		},
		{
			name: "long value starting with dash",
			argv: []string{"--name=--weird"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "--weird" {
					t.Errorf("name = %q, want --weird", got)
				}
			},
		},
		{
			name: "short value starting with dash",
			argv: []string{"-n", "--weird"},
			check: func(t *testing.T, a cli.Args) {
				if got := a.String("name"); got != "--weird" {
					t.Errorf("name = %q, want --weird", got)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := parseApp(nil)
			args := captureArgs(t, app, tc.argv...)
			tc.check(t, args)
		})
	}
}

func TestPositionalAndInterspersed(t *testing.T) {
	app := parseApp(nil)
	args := captureArgs(t, app,
		"file1", "--name", "Ada", "file2", "--", "--name", "x", "-v",
	)
	if got := args.String("name"); got != "Ada" {
		t.Errorf("name = %q, want Ada", got)
	}
	if args.Bool("verbose") {
		t.Error("verbose = true for a flag after --")
	}
	if got := args.Positional(); fmt.Sprint(got) != "[file1 file2 --name x -v]" {
		t.Errorf("Positional() = %v", got)
	}

	args = captureArgs(t, app, "-", "--name", "B")
	if got := args.Positional(); fmt.Sprint(got) != "[-]" {
		t.Errorf("Positional() = %v, want [-]", got)
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{name: "unknown long", argv: []string{"--bogus"}, want: "unknown flag --bogus"},
		{name: "unknown short", argv: []string{"-z"}, want: "unknown flag -z"},
		{name: "missing long value", argv: []string{"--name"}, want: "flag needs an argument: --name"},
		{name: "missing short value", argv: []string{"-n"}, want: "flag needs an argument: -n"},
		{name: "invalid int", argv: []string{"--count", "nope"}, want: `invalid value "nope" for --count: expected an integer`},
		{name: "invalid short int", argv: []string{"-c", "1.5"}, want: `invalid value "1.5" for --count: expected an integer`},
		{name: "invalid bool", argv: []string{"--quiet=maybe"}, want: `invalid value "maybe" for --quiet: expected true or false`},
		{name: "invalid duration", argv: []string{"--timeout", "soon"}, want: `invalid value "soon" for --timeout: expected a duration such as 1s or 500ms`},
		{name: "help with value", argv: []string{"--help=yes"}, want: "flag --help does not take a value"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := parseApp(nil)
			code, stdout, stderr := execute(t, app, tc.argv...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			wantPrefix := "error: " + tc.want + "\nusage: tool [--name NAME]"
			if !strings.HasPrefix(stderr, wantPrefix) {
				t.Errorf("stderr = %q, want prefix %q", stderr, wantPrefix)
			}
			if strings.Contains(stderr, "s3cret") {
				t.Error("stderr leaked a secret")
			}
		})
	}
}

func TestRequiredFlag(t *testing.T) {
	app := cli.App{
		Name: "req",
		Flags: cli.Flags{
			cli.String("config", "config file", cli.Required(), cli.Placeholder("FILE")),
		},
		Run: func(ctx context.Context, a cli.Args) error { return nil },
	}

	code, stdout, stderr := execute(t, app)
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	want := "error: missing required flag --config\nusage: req [--config FILE]\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}

	code, _, stderr = execute(t, app, "--config", "")
	if code != 0 || stderr != "" {
		t.Errorf("explicit empty required flag: code=%d stderr=%q, want 0 and empty", code, stderr)
	}
}

func TestHelp(t *testing.T) {
	app := cli.App{
		Name:     "hello",
		Summary:  "greet someone",
		Version:  "1.0.0",
		Operands: "NAME",
		Flags: cli.Flags{
			cli.String("name", "name to greet", cli.Short("n"), cli.Default("world")),
			cli.Bool("verbose", "verbose output"),
			cli.Path("config", "config file"),
			cli.String("secretish", "hidden", cli.Hidden()),
			cli.String("forced", "forced", cli.Required()),
		},
		Run: func(ctx context.Context, a cli.Args) error { return nil },
	}

	want := "" +
		"hello - greet someone\n" +
		"\n" +
		"usage: hello [--name NAME] [--verbose] [--config FILE] [--forced FORCED] [--] NAME\n" +
		"\n" +
		"flags:\n" +
		"  -n, --name NAME      name to greet (default \"world\")\n" +
		"      --verbose        verbose output\n" +
		"      --config FILE    config file\n" +
		"      --forced FORCED  forced (required)\n" +
		"  -h, --help           show this help\n" +
		"      --version        print version\n"

	for _, flag := range []string{"--help", "-h"} {
		code, stdout, stderr := execute(t, app, flag)
		if code != 0 {
			t.Errorf("%s exit code = %d, want 0", flag, code)
		}
		if stderr != "" {
			t.Errorf("%s stderr = %q, want empty", flag, stderr)
		}
		if stdout != want {
			t.Errorf("%s stdout:\n%s\nwant:\n%s", flag, stdout, want)
		}
		if strings.Contains(stdout, "secretish") {
			t.Errorf("%s output includes a hidden flag", flag)
		}
	}

	code, stdout, _ := execute(t, app, "--help", "--bogus")
	if code != 0 || !strings.HasPrefix(stdout, "hello - greet someone") {
		t.Errorf("help should win over later arguments: code=%d stdout=%q", code, stdout)
	}
}

func TestSecretNeverPrintedInHelp(t *testing.T) {
	app := cli.App{
		Name: "secretapp",
		Flags: cli.Flags{
			cli.Secret("token", "api token", cli.Default("s3cr3t-default")),
		},
		Run: func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, stdout, stderr := execute(t, app, "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("help failed: code=%d stderr=%q", code, stderr)
	}
	if strings.Contains(stdout, "s3cr3t-default") {
		t.Errorf("help output leaked the default secret:\n%s", stdout)
	}
	if !strings.Contains(stdout, "    --token TOKEN  api token\n") {
		t.Errorf("help output missing token flag:\n%s", stdout)
	}
}

func TestVersion(t *testing.T) {
	app := cli.App{
		Name:    "hello",
		Version: "1.0.0",
		Run:     func(ctx context.Context, a cli.Args) error { return nil },
	}
	code, stdout, stderr := execute(t, app, "--version")
	if code != 0 || stdout != "hello 1.0.0\n" || stderr != "" {
		t.Errorf("--version: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	app.Version = ""
	code, _, stderr = execute(t, app, "--version")
	if code != 2 || !strings.HasPrefix(stderr, "error: unknown flag --version\n") {
		t.Errorf("--version without version: code=%d stderr=%q", code, stderr)
	}

	app.Flags = cli.Flags{cli.String("version", "custom version flag")}
	var got string
	app.Run = func(ctx context.Context, a cli.Args) error {
		got = a.String("version")
		return nil
	}
	code, _, stderr = execute(t, app, "--version", "custom")
	if code != 0 || got != "custom" || stderr != "" {
		t.Errorf("user version flag: code=%d got=%q stderr=%q", code, got, stderr)
	}
}

func TestRunErrors(t *testing.T) {
	app := func(err error) cli.App {
		return cli.App{
			Name: "tool",
			Flags: cli.Flags{
				cli.String("name", "name"),
			},
			Run: func(ctx context.Context, a cli.Args) error { return err },
		}
	}

	code, stdout, stderr := execute(t, app(errors.New("boom")))
	if code != 1 || stdout != "" || stderr != "error: boom\n" {
		t.Errorf("runtime error: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = execute(t, app(cli.Usagef("bad operand")))
	if code != 2 || stdout != "" {
		t.Errorf("usage error: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	want := "error: bad operand\nusage: tool [--name NAME]\n"
	if stderr != want {
		t.Errorf("usage error stderr = %q, want %q", stderr, want)
	}
}

func TestCustomExitCodes(t *testing.T) {
	newApp := func(codes cli.ExitCodes, runErr error) cli.App {
		return cli.App{
			Name:      "tool",
			ExitCodes: codes,
			Flags:     cli.Flags{cli.String("name", "name")},
			Run:       func(ctx context.Context, a cli.Args) error { return runErr },
		}
	}

	code, _, _ := execute(t, newApp(cli.ExitCodes{Error: 4, Usage: 5}, errors.New("boom")))
	if code != 4 {
		t.Errorf("runtime exit code = %d, want 4", code)
	}
	code, _, _ = execute(t, newApp(cli.ExitCodes{Error: 4, Usage: 5}, cli.Usagef("bad")))
	if code != 5 {
		t.Errorf("usage exit code = %d, want 5", code)
	}
	code, _, _ = execute(t, newApp(cli.ExitCodes{Error: 4, Usage: 5}, nil))
	if code != 0 {
		t.Errorf("ok exit code = %d, want 0", code)
	}
	code, _, _ = execute(t, newApp(cli.ExitCodes{Usage: 7}, errors.New("boom")))
	if code != 1 {
		t.Errorf("defaulted runtime exit code = %d, want 1", code)
	}
}

func TestContextIsPassed(t *testing.T) {
	type key struct{}
	var got any
	app := cli.App{
		Name: "tool",
		Run: func(ctx context.Context, a cli.Args) error {
			got = ctx.Value(key{})
			return nil
		},
	}
	var stdout, stderr bytes.Buffer
	app.Stdout = &stdout
	app.Stderr = &stderr
	ctx := context.WithValue(context.Background(), key{}, "marker")
	if code := app.Execute(ctx, nil); code != 0 {
		t.Fatalf("Execute() = %d", code)
	}
	if got != "marker" {
		t.Errorf("context value = %v, want marker", got)
	}
}

func TestInvalidApps(t *testing.T) {
	okRun := func(ctx context.Context, a cli.Args) error { return nil }
	tests := []struct {
		name string
		app  cli.App
		want string
	}{
		{
			name: "missing name",
			app:  cli.App{Run: okRun},
			want: "name is required",
		},
		{
			name: "missing run",
			app:  cli.App{Name: "tool"},
			want: "run handler is required",
		},
		{
			name: "duplicate flag name",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "one"), cli.String("name", "two"),
			}},
			want: `flag "name" is defined more than once`,
		},
		{
			name: "duplicate short",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "one", cli.Short("n")), cli.String("number", "two", cli.Short("n")),
			}},
			want: "short alias -n is used more than once",
		},
		{
			name: "reserved help flag",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.Bool("help", "help"),
			}},
			want: `flag "help" conflicts with a built-in flag`,
		},
		{
			name: "reserved version flag",
			app: cli.App{Name: "tool", Version: "1.0.0", Run: okRun, Flags: cli.Flags{
				cli.Bool("version", "version"),
			}},
			want: `flag "version" conflicts with a built-in flag`,
		},
		{
			name: "reserved h short",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.Bool("host", "host", cli.Short("h")),
			}},
			want: "short alias -h is reserved for help",
		},
		{
			name: "required with default",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "name", cli.Required(), cli.Default("world")),
			}},
			want: "required flags cannot have a default",
		},
		{
			name: "bad default",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.Int("count", "count", cli.Default("many")),
			}},
			want: `invalid default "many"`,
		},
		{
			name: "bad short",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "name", cli.Short("nn")),
			}},
			want: `short alias "nn" must be a single letter or digit`,
		},
		{
			name: "validator type mismatch",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "name", cli.Validate(func(n int) error { return nil })),
			}},
			want: "validator type does not match flag type",
		},
		{
			name: "unsupported validator type",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "name", cli.Validate(func(v float64) error { return nil })),
			}},
			want: "validator type float64 is not supported",
		},
		{
			name: "nil validator",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("name", "name", cli.Validate((func(string) error)(nil))),
			}},
			want: "validator function cannot be nil",
		},
		{
			name: "validator rejects default",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.Int("count", "count", cli.Default("0"), cli.Validate(func(n int) error {
					if n < 1 {
						return errors.New("must be at least 1")
					}
					return nil
				})),
			}},
			want: `invalid default "0": must be at least 1`,
		},
		{
			name: "bad name",
			app: cli.App{Name: "tool", Run: okRun, Flags: cli.Flags{
				cli.String("bad name", "name"),
			}},
			want: "name must start with a letter",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := execute(t, tc.app)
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

func TestAccessorPanicsAndCopies(t *testing.T) {
	app := parseApp(nil)
	args := captureArgs(t, app, "--name", "Ada", "--tag", "a", "operand")

	panics := []struct {
		name string
		fn   func()
	}{
		{name: "wrong kind", fn: func() { _ = args.Int("name") }},
		{name: "unknown flag", fn: func() { _ = args.String("missing") }},
		{name: "secret on string", fn: func() { _ = args.Secret("name") }},
		{name: "string on secret", fn: func() { _ = args.Bool("token") }},
		{name: "provided unknown", fn: func() { _ = args.Provided("missing") }},
	}
	for _, tc := range panics {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("expected panic")
				}
			}()
			tc.fn()
		})
	}

	tags := args.List("tag")
	tags[0] = "mutated"
	if got := args.List("tag"); got[0] != "a" {
		t.Errorf("List returned an aliased slice: got %v", got)
	}
	pos := args.Positional()
	pos[0] = "mutated"
	if got := args.Positional(); got[0] != "operand" {
		t.Errorf("Positional returned an aliased slice: got %v", got)
	}
}

func TestHiddenFlagStillParses(t *testing.T) {
	app := parseApp(nil)
	var args cli.Args
	app.Run = func(ctx context.Context, a cli.Args) error {
		args = a
		return nil
	}
	code, _, stderr := execute(t, app, "--hidden", "value")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if got := args.String("hidden"); got != "value" {
		t.Errorf("hidden = %q, want value", got)
	}
	code, stdout, _ := execute(t, app, "--help")
	if code != 0 || strings.Contains(stdout, "hidden") {
		t.Errorf("help exposed hidden flag: code=%d stdout=%q", code, stdout)
	}
}

func TestValidation(t *testing.T) {
	alphanumeric := func(s string) error {
		if s == "" {
			return errors.New("must not be empty")
		}
		for _, r := range s {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return errors.New("must be alphanumeric")
			}
		}
		return nil
	}
	newApp := func() cli.App {
		return cli.App{
			Name: "tool",
			Flags: cli.Flags{
				cli.String("name", "name", cli.Short("n"), cli.Default("world"), cli.Validate(alphanumeric)),
				cli.Int("count", "count", cli.Default("1"),
					cli.Validate(func(n int) error {
						if n < 1 {
							return errors.New("must be at least 1")
						}
						return nil
					}),
					cli.Validate(func(n int) error {
						if n > 10 {
							return errors.New("must be at most 10")
						}
						return nil
					}),
				),
				cli.Duration("timeout", "timeout", cli.Validate(func(d time.Duration) error {
					if d <= 0 {
						return errors.New("must be positive")
					}
					return nil
				})),
				cli.StringList("tag", "tag", cli.Validate(func(tags []string) error {
					if len(tags) > 2 {
						return errors.New("at most two tags")
					}
					return nil
				})),
				cli.Bool("force", "force", cli.Validate(func(b bool) error {
					if b {
						return errors.New("force is disabled")
					}
					return nil
				})),
				cli.Secret("token", "token", cli.Validate(func(s string) error {
					if !strings.HasPrefix(s, "tok_") {
						return errors.New("must start with tok_")
					}
					return nil
				})),
			},
			Run: func(ctx context.Context, a cli.Args) error { return nil },
		}
	}

	code, stdout, stderr := execute(t, newApp(),
		"--name", "Ada", "--count", "2", "--timeout", "1s",
		"--tag", "a", "--tag", "b", "--token", "tok_1234",
	)
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("valid invocation: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	tests := []struct {
		name string
		argv []string
		want string
	}{
		{
			name: "string rule",
			argv: []string{"--name", "Ada!"},
			want: "error: invalid value \"Ada!\" for --name: must be alphanumeric\nusage: tool [--name NAME]",
		},
		{
			name: "first int rule",
			argv: []string{"--count", "0"},
			want: "error: invalid value \"0\" for --count: must be at least 1\nusage: tool [--name NAME]",
		},
		{
			name: "second int rule",
			argv: []string{"--count", "11"},
			want: "error: invalid value \"11\" for --count: must be at most 10\nusage: tool [--name NAME]",
		},
		{
			name: "duration rule",
			argv: []string{"--timeout", "-1s"},
			want: "error: invalid value \"-1s\" for --timeout: must be positive\nusage: tool [--name NAME]",
		},
		{
			name: "list rule",
			argv: []string{"--tag", "a", "--tag", "b", "--tag", "c"},
			want: "error: invalid value \"a,b,c\" for --tag: at most two tags\nusage: tool [--name NAME]",
		},
		{
			name: "bool rule",
			argv: []string{"--force"},
			want: "error: invalid value \"true\" for --force: force is disabled\nusage: tool [--name NAME]",
		},
		{
			name: "secret rule",
			argv: []string{"--token", "s3cr3t"},
			want: "error: invalid value for --token: must start with tok_\nusage: tool [--name NAME]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := execute(t, newApp(), tc.argv...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, tc.want) {
				t.Errorf("stderr = %q, want prefix %q", stderr, tc.want)
			}
			if tc.name == "secret rule" && strings.Contains(stderr, "s3cr3t") {
				t.Errorf("stderr leaked secret value: %q", stderr)
			}
		})
	}
}

func TestConcurrentExecute(t *testing.T) {
	app := cli.App{
		Name: "tool",
		Flags: cli.Flags{
			cli.String("name", "name", cli.Default("world")),
			cli.Int("count", "count", cli.Default("1")),
			cli.StringList("tag", "tag"),
		},
		Run: func(ctx context.Context, a cli.Args) error {
			if a.String("name") == "" {
				return errors.New("empty name")
			}
			_ = a.Int("count")
			_ = a.List("tag")
			_ = a.Set()
			return nil
		},
	}

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			local := app
			var stdout, stderr bytes.Buffer
			local.Stdout = &stdout
			local.Stderr = &stderr
			argv := []string{"--name", fmt.Sprintf("n%d", i), "--tag", "a", "--tag", "b"}
			if code := local.Execute(context.Background(), argv); code != 0 {
				t.Errorf("goroutine %d: exit code = %d, stderr=%q", i, code, stderr.String())
			}
		}(i)
	}
	wg.Wait()
}
