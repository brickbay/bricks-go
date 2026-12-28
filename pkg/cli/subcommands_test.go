package cli_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type subCall struct {
	path       []string
	positional []string
	set        map[string]string
	args       cli.Args
}

type taskState struct {
	calls []subCall
	err   error
}

func (st *taskState) run(ctx context.Context, a cli.Args) error {
	st.calls = append(st.calls, subCall{
		path:       a.CommandPath(),
		positional: a.Positional(),
		set:        a.Set(),
		args:       a,
	})
	return st.err
}

// newTask builds the reference tree:
//
//	task [--verbose] [--tag TAG] COMMAND
//	  add      [--tag TAG] [--due DUE] [--force] [--] TITLE
//	  list     [--limit LIMIT] [--all]
//	  internal                        (hidden)
//	  remote   COMMAND
//	    add     [--] URL
//	    remove  [--] NAME
//	    sync                          (hidden)
//
// remote has no handler, so a bare "task remote" is a usage error.
func newTask() (cli.App, *taskState) {
	st := &taskState{}
	app := cli.App{
		Name:    "task",
		Summary: "track tasks",
		Version: "1.0.0",
		Flags: cli.Flags{
			cli.Bool("verbose", "verbose", cli.Short("v")),
			cli.StringList("tag", "tag to apply"),
		},
		Run: st.run,
		Commands: []cli.Command{
			{
				Name:     "add",
				Summary:  "add a task",
				Operands: "TITLE",
				Flags: cli.Flags{
					cli.StringList("tag", "tag to apply"),
					cli.Duration("due", "time until due"),
					cli.Bool("force", "force"),
				},
				Run: st.run,
			},
			{
				Name:    "list",
				Summary: "list tasks",
				Flags: cli.Flags{
					cli.Int("limit", "max rows", cli.Default("20")),
					cli.Bool("all", "include done"),
				},
				Run: st.run,
			},
			{
				Name:    "internal",
				Summary: "internal only",
				Hidden:  true,
				Run:     st.run,
			},
			{
				Name:    "remote",
				Summary: "manage remotes",
				Commands: []cli.Command{
					{Name: "add", Summary: "add a remote", Operands: "URL", Run: st.run},
					{Name: "remove", Summary: "remove a remote", Operands: "NAME", Run: st.run},
					{Name: "sync", Summary: "resync remotes", Hidden: true, Run: st.run},
				},
			},
		},
	}
	return app, st
}

func wantCalls(t *testing.T, st *taskState, want ...string) {
	t.Helper()
	got := make([]string, 0, len(st.calls))
	for _, c := range st.calls {
		got = append(got, strings.Join(c.path, " "))
	}
	if len(got) != len(want) {
		t.Fatalf("handler calls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("handler calls = %v, want %v", got, want)
		}
	}
}

func TestSubcommandDispatch(t *testing.T) {
	tests := []struct {
		name           string
		argv           []string
		wantCode       int
		wantCalls      []string
		wantPositional []string
		wantSet        map[string]string
	}{
		{
			name:           "child flags and operands",
			argv:           []string{"add", "buy milk", "--tag", "home"},
			wantCode:       0,
			wantCalls:      []string{"task add"},
			wantPositional: []string{"buy milk"},
			wantSet:        map[string]string{"tag": "home"},
		},
		{
			name:      "root flag before command name",
			argv:      []string{"-v", "list", "--all"},
			wantCode:  0,
			wantCalls: []string{"task list"},
			wantSet:   map[string]string{"all": "true"},
		},
		{
			name:           "nested command",
			argv:           []string{"remote", "add", "git@host:org/repo.git"},
			wantCode:       0,
			wantCalls:      []string{"task remote add"},
			wantPositional: []string{"git@host:org/repo.git"},
		},
		{
			name:      "hidden command runs",
			argv:      []string{"internal"},
			wantCode:  0,
			wantCalls: []string{"task internal"},
		},
		{
			name:      "hidden nested command runs",
			argv:      []string{"remote", "sync"},
			wantCode:  0,
			wantCalls: []string{"task remote sync"},
		},
		{
			name:      "branch handler runs when no command name",
			argv:      []string{"--verbose"},
			wantCode:  0,
			wantCalls: []string{"task"},
		},
		{
			name:           "double dash selects command and is not passed on",
			argv:           []string{"--", "add", "buy", "--tag", "home"},
			wantCode:       0,
			wantCalls:      []string{"task add"},
			wantPositional: []string{"buy"},
			wantSet:        map[string]string{"tag": "home"},
		},
		{
			name:           "leaf double dash keeps operands positional",
			argv:           []string{"add", "--", "--tag"},
			wantCode:       0,
			wantCalls:      []string{"task add"},
			wantPositional: []string{"--tag"},
		},
		{
			name:      "parent defaults are not in child set",
			argv:      []string{"list", "--limit", "5"},
			wantCode:  0,
			wantCalls: []string{"task list"},
			wantSet:   map[string]string{"limit": "5"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, st := newTask()
			code, stdout, stderr := execute(t, app, tc.argv...)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", code, tc.wantCode, stdout, stderr)
			}
			wantCalls(t, st, tc.wantCalls...)
			last := st.calls[len(st.calls)-1]
			if tc.wantPositional != nil && !reflect.DeepEqual(last.positional, tc.wantPositional) {
				t.Errorf("positional = %v, want %v", last.positional, tc.wantPositional)
			}
			if tc.wantSet != nil && !reflect.DeepEqual(last.set, tc.wantSet) {
				t.Errorf("Set() = %v, want %v", last.set, tc.wantSet)
			}
		})
	}
}

func TestSubcommandUsageErrors(t *testing.T) {
	tests := []struct {
		name       string
		argv       []string
		wantStderr string
		wantError  string
	}{
		{
			name:       "unknown command",
			argv:       []string{"bogus"},
			wantStderr: "error: unknown command \"bogus\"\nusage: task [--verbose] [--tag TAG] COMMAND\n",
		},
		{
			name:       "unknown nested command",
			argv:       []string{"remote", "fetch"},
			wantStderr: "error: unknown command \"fetch\"\nusage: task remote COMMAND\n",
		},
		{
			name:       "lone dash is an unknown command",
			argv:       []string{"-"},
			wantStderr: "error: unknown command \"-\"\nusage: task [--verbose] [--tag TAG] COMMAND\n",
		},
		{
			name:       "missing command on handlerless branch",
			argv:       []string{"remote"},
			wantStderr: "error: missing command\nusage: task remote COMMAND\n",
		},
		{
			name:      "prefix does not match a command",
			argv:      []string{"remote", "ad"},
			wantError: "error: unknown command \"ad\"",
		},
		{
			name:       "ancestor flag rejected after command name",
			argv:       []string{"add", "--verbose"},
			wantStderr: "error: unknown flag --verbose\nusage: task add [--tag TAG] [--due DUE] [--force] [--] TITLE\n",
		},
		{
			name:       "child flag rejected before command name",
			argv:       []string{"--limit", "5", "list"},
			wantStderr: "error: unknown flag --limit\nusage: task [--verbose] [--tag TAG] COMMAND\n",
		},
		{
			name:       "child value error uses child synopsis",
			argv:       []string{"list", "--limit", "many"},
			wantStderr: "error: invalid value \"many\" for --limit: expected an integer\nusage: task list [--limit LIMIT] [--all]\n",
		},
		{
			name:       "child missing value uses child synopsis",
			argv:       []string{"add", "--due"},
			wantStderr: "error: flag needs an argument: --due\nusage: task add [--tag TAG] [--due DUE] [--force] [--] TITLE\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newTask()
			code, stdout, stderr := execute(t, app, tc.argv...)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if tc.wantError != "" {
				if !strings.HasPrefix(stderr, tc.wantError+"\n") {
					t.Errorf("stderr = %q, want it to start with %q", stderr, tc.wantError)
				}
				return
			}
			if stderr != tc.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, tc.wantStderr)
			}
		})
	}
}

func TestSubcommandValidationOrder(t *testing.T) {
	t.Run("parent required flag stops dispatch before child parse", func(t *testing.T) {
		app, st := newTask()
		app.Flags = append(cli.Flags{cli.String("store", "store", cli.Required())}, app.Flags...)
		code, _, stderr := execute(t, app, "add", "--nope")
		if code != 2 {
			t.Errorf("exit code = %d, want 2", code)
		}
		want := "error: missing required flag --store\nusage: task [--store STORE] [--verbose] [--tag TAG] COMMAND\n"
		if stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
		wantCalls(t, st)
	})

	t.Run("child error after a clean parent parse uses the child synopsis", func(t *testing.T) {
		app, st := newTask()
		code, _, stderr := execute(t, app, "--tag", "a", "list", "--limit", "many")
		if code != 2 {
			t.Errorf("exit code = %d, want 2", code)
		}
		wantCalls(t, st)
		want := "error: invalid value \"many\" for --limit: expected an integer\nusage: task list [--limit LIMIT] [--all]\n"
		if stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("handler usage error uses its own synopsis", func(t *testing.T) {
		app, st := newTask()
		st.err = cli.Usagef("TITLE is required")
		code, _, stderr := execute(t, app, "add")
		if code != 2 {
			t.Errorf("exit code = %d, want 2", code)
		}
		want := "error: TITLE is required\nusage: task add [--tag TAG] [--due DUE] [--force] [--] TITLE\n"
		if stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("handler runtime error prints no synopsis", func(t *testing.T) {
		app, st := newTask()
		st.err = errors.New("disk full")
		code, stdout, stderr := execute(t, app, "add", "milk")
		if code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		if stderr != "error: disk full\n" {
			t.Errorf("stderr = %q, want %q", stderr, "error: disk full\n")
		}
	})
}

func TestSubcommandHelp(t *testing.T) {
	const rootHelp = `task - track tasks

usage: task [--verbose] [--tag TAG] COMMAND

commands:
  add     add a task
  list    list tasks
  remote  manage remotes

flags:
  -v, --verbose  verbose
      --tag TAG  tag to apply
  -h, --help     show this help
      --version  print version
`

	const addHelp = `task add - add a task

usage: task add [--tag TAG] [--due DUE] [--force] [--] TITLE

flags:
      --tag TAG  tag to apply
      --due DUE  time until due
      --force    force
  -h, --help     show this help
`

	const remoteHelp = `task remote - manage remotes

usage: task remote COMMAND

commands:
  add     add a remote
  remove  remove a remote

flags:
  -h, --help  show this help
`

	tests := []struct {
		name       string
		argv       []string
		wantStdout string
	}{
		{name: "root help lists commands", argv: []string{"--help"}, wantStdout: rootHelp},
		{name: "bare -h", argv: []string{"-h"}, wantStdout: rootHelp},
		{name: "help short-circuits later tokens", argv: []string{"--help", "bogus"}, wantStdout: rootHelp},
		{name: "help inside short cluster", argv: []string{"-vh"}, wantStdout: rootHelp},
		{name: "leaf help omits commands", argv: []string{"add", "--help"}, wantStdout: addHelp},
		{name: "branch help lists its children", argv: []string{"remote", "--help"}, wantStdout: remoteHelp},
		{name: "nested leaf help uses full path", argv: []string{"remote", "add", "-h"}, wantStdout: "task remote add - add a remote\n\nusage: task remote add [--] URL\n\nflags:\n  -h, --help  show this help\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, st := newTask()
			code, stdout, stderr := execute(t, app, tc.argv...)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			if stdout != tc.wantStdout {
				t.Errorf("stdout =\n%q\nwant\n%q", stdout, tc.wantStdout)
			}
			wantCalls(t, st)
		})
	}

	t.Run("hidden commands are not listed", func(t *testing.T) {
		app, _ := newTask()
		code, stdout, _ := execute(t, app, "--help")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if strings.Contains(stdout, "internal") {
			t.Errorf("root help lists a hidden command:\n%s", stdout)
		}
		code, stdout, _ = execute(t, app, "remote", "--help")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if strings.Contains(stdout, "sync") {
			t.Errorf("remote help lists a hidden command:\n%s", stdout)
		}
	})
}

func TestSubcommandVersion(t *testing.T) {
	t.Run("version prints root name", func(t *testing.T) {
		app, st := newTask()
		code, stdout, stderr := execute(t, app, "--version")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
		}
		if stdout != "task 1.0.0\n" {
			t.Errorf("stdout = %q, want %q", stdout, "task 1.0.0\n")
		}
		wantCalls(t, st)
	})

	t.Run("version after command name is an ordinary flag", func(t *testing.T) {
		app, _ := newTask()
		code, _, stderr := execute(t, app, "add", "--version")
		if code != 2 {
			t.Errorf("exit code = %d, want 2", code)
		}
		want := "error: unknown flag --version\nusage: task add [--tag TAG] [--due DUE] [--force] [--] TITLE\n"
		if stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("child may define its own version flag", func(t *testing.T) {
		app, st := newTask()
		for i := range app.Commands {
			if app.Commands[i].Name == "list" {
				app.Commands[i].Flags = append(app.Commands[i].Flags, cli.Bool("version", "print list version"))
			}
		}
		code, stdout, stderr := execute(t, app, "list", "--version")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q stdout=%q)", code, stdout, stderr)
		}
		wantCalls(t, st, "task list")
		if !st.calls[0].args.Bool("version") {
			t.Error("list --version did not set the child's own version flag")
		}
	})
}

func TestSubcommandWiringErrors(t *testing.T) {
	leaf := func(name string) cli.Command {
		return cli.Command{Name: name, Summary: "leaf", Run: func(ctx context.Context, a cli.Args) error { return nil }}
	}
	okRun := func(ctx context.Context, a cli.Args) error { return nil }

	tests := []struct {
		name string
		app  cli.App
		want string
	}{
		{
			name: "duplicate command name",
			app: cli.App{Name: "task", Run: okRun, Commands: []cli.Command{
				leaf("add"), leaf("add"),
			}},
			want: `invalid app: task add: command name "add" is defined more than once`,
		},
		{
			name: "reserved help name",
			app: cli.App{Name: "task", Run: okRun, Commands: []cli.Command{
				leaf("help"),
			}},
			want: `invalid app: task help: command name "help" is reserved`,
		},
		{
			name: "empty command name",
			app: cli.App{Name: "task", Run: okRun, Commands: []cli.Command{
				leaf(""),
			}},
			want: "invalid app: task: a command name is required",
		},
		{
			name: "invalid command name",
			app: cli.App{Name: "task", Run: okRun, Commands: []cli.Command{
				leaf("Add Task"),
			}},
			want: `invalid app: task Add Task: command name "Add Task" must start with a letter`,
		},
		{
			name: "branch declares operands",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "remote", Operands: "NAME", Commands: []cli.Command{leaf("add")}},
			}},
			want: "invalid app: task remote: a branch command cannot declare operands",
		},
		{
			name: "leaf without handler",
			app: cli.App{Name: "task", Run: okRun, Commands: []cli.Command{
				{Name: "add", Summary: "add"},
			}},
			want: "invalid app: task add: a leaf command requires a handler",
		},
		{
			name: "deep leaf without handler",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "remote", Commands: []cli.Command{{Name: "add"}}},
			}},
			want: "invalid app: task remote add: a leaf command requires a handler",
		},
		{
			name: "single command app keeps its message",
			app:  cli.App{Name: "task"},
			want: "invalid app: task: run handler is required",
		},
		{
			name: "child sets both inputs and flags",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Inputs: &struct{ A string }{}, Flags: cli.Flags{cli.String("b", "b")}, Run: okRun},
			}},
			want: "invalid app: task add: set either Inputs or Flags, not both",
		},
		{
			name: "child flag error is caught before parsing",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Flags: cli.Flags{cli.String("x", "one"), cli.String("x", "two")}, Run: okRun},
			}},
			want: `invalid app: task add: flag "x" is defined more than once`,
		},
		{
			name: "child reserves -h",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Flags: cli.Flags{cli.String("host", "host", cli.Short("h"))}, Run: okRun},
			}},
			want: "invalid app: task add: flag \"host\": short alias -h is reserved for help",
		},
		{
			name: "child reserves the help flag",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Flags: cli.Flags{cli.Bool("help", "help")}, Run: okRun},
			}},
			want: `invalid app: task add: flag "help" conflicts with a built-in flag`,
		},
		{
			name: "child may define version when only root has it",
			app: cli.App{Name: "task", Version: "1.0.0", Commands: []cli.Command{
				{Name: "add", Flags: cli.Flags{cli.Bool("version", "print version")}, Run: okRun},
			}},
			want: "",
		},
		{
			name: "child bad default",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Flags: cli.Flags{cli.Int("n", "n", cli.Default("many"))}, Run: okRun},
			}},
			want: `invalid app: task add: flag "n": invalid default "many"`,
		},
		{
			name: "child inputs type error",
			app: cli.App{Name: "task", Commands: []cli.Command{
				{Name: "add", Inputs: struct{ A string }{}, Run: okRun},
			}},
			want: "invalid app: task add: Inputs must be",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := execute(t, tc.app, "bogus")
			if tc.want == "" {
				if code != 2 || !strings.HasPrefix(stderr, "error: unknown command \"bogus\"") {
					t.Fatalf("exit code = %d, stderr = %q, want the wiring to be valid", code, stderr)
				}
				return
			}
			if code != 1 {
				t.Errorf("exit code = %d, want 1 (stderr=%q)", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.HasPrefix(stderr, "error: ") || !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.want)
			}
		})
	}
}

func TestSubcommandArgsIsolation(t *testing.T) {
	app, st := newTask()
	code, _, stderr := execute(t, app, "-v", "--tag", "root", "add", "milk", "--tag", "child")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
	}
	wantCalls(t, st, "task add")
	args := st.calls[0].args

	if got := args.Set(); !reflect.DeepEqual(got, map[string]string{"tag": "child"}) {
		t.Errorf("Set() = %v, want only the child's flags", got)
	}
	if !args.Provided("tag") {
		t.Error("Provided(tag) = false, want true")
	}
	if got := args.CommandPath(); !reflect.DeepEqual(got, []string{"task", "add"}) {
		t.Errorf("CommandPath() = %v, want [task add]", got)
	}

	if !strings.HasSuffix(fmt.Sprint(panics(func() { _ = args.Bool("verbose") })), "unknown flag \"verbose\"") {
		t.Error("reading a parent flag from child Args did not panic")
	}

	path := args.CommandPath()
	path[0] = "mutated"
	if got := args.CommandPath(); got[0] != "task" {
		t.Errorf("CommandPath() = %v, want a copy", got)
	}
}

func panics(fn func()) (recovered any) {
	defer func() { recovered = recover() }()
	fn()
	return nil
}

type addInputs struct {
	Tags cli.UniqueStrings `cli:"tag" usage:"tag to apply"`
	Due  cli.PositiveInt   `cli:"due" usage:"due in days"`
}

func (a *addInputs) Validate() error {
	if a.Due > 0 && len(a.Tags) == 0 {
		return errors.New("--due needs --tag")
	}
	return nil
}

type rootInputs struct {
	Store string `cli:"store" kind:"path" default:"tasks.json" usage:"task store"`
}

type remoteAddInputs struct {
	URL string `cli:"url"`
}

func TestSubcommandStructInputs(t *testing.T) {
	t.Run("each node binds its own struct", func(t *testing.T) {
		var root rootInputs
		var add addInputs
		var remote remoteAddInputs
		var seenRoot string
		app := cli.App{
			Name:   "task",
			Inputs: &root,
			Commands: []cli.Command{
				{Name: "add", Inputs: &add, Run: func(ctx context.Context, a cli.Args) error {
					seenRoot = root.Store
					return nil
				}},
				{Name: "remote", Inputs: &remote, Commands: []cli.Command{
					{Name: "add", Run: func(ctx context.Context, a cli.Args) error { return nil }},
				}},
			},
		}
		code, _, stderr := execute(t, app, "--store", "/tmp/t.json", "add", "--tag", "a", "--due", "3")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
		}
		if len(add.Tags) != 1 || add.Tags[0] != "a" {
			t.Errorf("add.Tags = %v, want [a]", add.Tags)
		}
		if add.Due != 3 {
			t.Errorf("add.Due = %d, want 3", add.Due)
		}
		if seenRoot != "/tmp/t.json" {
			t.Errorf("root.Store seen by child = %q, want /tmp/t.json", seenRoot)
		}
		if remote.URL != "" {
			t.Errorf("unreached node's inputs were mutated: %q", remote.URL)
		}
	})

	t.Run("child cross-field validation is a usage error with child synopsis", func(t *testing.T) {
		var add addInputs
		app := cli.App{
			Name: "task",
			Commands: []cli.Command{
				{Name: "add", Inputs: &add, Operands: "TITLE", Run: func(ctx context.Context, a cli.Args) error { return nil }},
			},
		}
		code, _, stderr := execute(t, app, "add", "--due", "3", "milk")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2 (stderr=%q)", code, stderr)
		}
		want := "error: --due needs --tag\nusage: task add [--tag TAG] [--due DUE] [--] TITLE\n"
		if stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("parent cross-field validation stops dispatch", func(t *testing.T) {
		var add addInputs
		app := cli.App{
			Name: "task",
			Commands: []cli.Command{
				{Name: "add", Inputs: &add, Run: func(ctx context.Context, a cli.Args) error {
					t.Error("child ran after the parent failed validation")
					return nil
				}},
			},
		}
		code, _, stderr := execute(t, app, "add", "--due", "3")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2 (stderr=%q)", code, stderr)
		}
		if !strings.HasPrefix(stderr, "error: --due needs --tag\nusage: task add") {
			t.Errorf("stderr = %q, want the child's own validation error", stderr)
		}
	})
}

func TestSubcommandExitCodesOverride(t *testing.T) {
	app, st := newTask()
	app.ExitCodes = cli.ExitCodes{Usage: 3}
	code, _, _ := execute(t, app, "bogus")
	if code != 3 {
		t.Errorf("unknown command exit code = %d, want 3", code)
	}
	st.err = errors.New("boom")
	code, _, _ = execute(t, app, "list")
	if code != 1 {
		t.Errorf("runtime error exit code = %d, want the standard 1", code)
	}
	code, _, _ = execute(t, app, "--help")
	if code != 0 {
		t.Errorf("help exit code = %d, want 0", code)
	}
}

func TestSubcommandConcurrentExecute(t *testing.T) {
	noop := func(ctx context.Context, a cli.Args) error {
		_ = a.Positional()
		return nil
	}
	app := cli.App{
		Name:  "task",
		Flags: cli.Flags{cli.Bool("verbose", "verbose", cli.Short("v"))},
		Commands: []cli.Command{
			{Name: "add", Summary: "add a task", Operands: "TITLE", Run: noop},
			{Name: "remote", Summary: "manage remotes", Commands: []cli.Command{
				{Name: "add", Summary: "add a remote", Operands: "URL", Run: noop},
			}},
		},
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			local := app
			var out, errOut strings.Builder
			local.Stdout = &out
			local.Stderr = &errOut
			argv := []string{"add", fmt.Sprint("task-", i)}
			if i%2 == 0 {
				argv = []string{"-v", "remote", "add", fmt.Sprint("remote-", i)}
			}
			if code := local.Execute(context.Background(), argv); code != 0 {
				t.Errorf("concurrent Execute(%v) = %d, want 0 (stderr=%q)", argv, code, errOut.String())
			}
		}(i)
	}
	wg.Wait()
}

func TestSubcommandSingleCommandUnchanged(t *testing.T) {
	app, st := newTask()
	app.Commands = nil
	app.Operands = "NAME"
	code, stdout, stderr := execute(t, app, "--help")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
	}
	want := `task - track tasks

usage: task [--verbose] [--tag TAG] [--] NAME

flags:
  -v, --verbose  verbose
      --tag TAG  tag to apply
  -h, --help     show this help
      --version  print version
`
	if stdout != want {
		t.Errorf("stdout =\n%q\nwant\n%q", stdout, want)
	}
	wantCalls(t, st)

	code, _, stderr = execute(t, app, "bogus")
	if code != 0 {
		t.Errorf("exit code = %d, want 0 for an app with no commands (stderr=%q)", code, stderr)
	}
	wantCalls(t, st, "task")
}
