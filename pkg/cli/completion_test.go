package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func completionApp() App {
	return App{
		Name:       "task",
		Summary:    "track tasks",
		Version:    "1.0.0",
		Completion: true,
		Flags: Flags{
			String("store", "task store", Short("s"), Default("tasks.json")),
			StringList("tag", "tag to apply"),
		},
		Commands: []Command{
			{Name: "add", Summary: "add a task", Operands: "TITLE", Flags: Flags{
				String("due", "due date"),
			}, Run: func(context.Context, Args) error { return nil }},
			{Name: "list", Summary: "list tasks", Flags: Flags{
				Int("limit", "max rows"),
			}, Run: func(context.Context, Args) error { return nil }},
			{Name: "debug", Summary: "debug tasks", Hidden: true, Run: func(context.Context, Args) error { return nil }},
			{Name: "remote", Summary: "manage remotes", Commands: []Command{
				{Name: "add", Summary: "add a remote", Operands: "URL", Run: func(context.Context, Args) error { return nil }},
			}},
		},
	}
}

func TestCompleteSubcommands(t *testing.T) {
	app := completionApp()
	tests := []struct {
		name  string
		words []string
		want  []string
	}{
		{name: "empty words completes root", words: nil, want: []string{"add", "list", "remote"}},
		{name: "prefix matches child", words: []string{"li"}, want: []string{"list"}},
		{name: "partial matches many", words: []string{"a"}, want: []string{"add"}},
		{name: "no hidden children", words: []string{"de"}, want: nil},
		{name: "no approximate matches", words: []string{"bogus"}, want: nil},
		{name: "committed child completes its own", words: []string{"remote", "a"}, want: []string{"add"}},
		{name: "unknown committed command", words: []string{"bogus", "a"}, want: nil},
		{name: "double dash at branch completes children", words: []string{"--", ""}, want: []string{"add", "list", "remote"}},
		{name: "double dash then committed child", words: []string{"--", "remote", "a"}, want: []string{"add"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := app.Complete(tt.words)
			if err != nil {
				t.Fatalf("Complete(%q): %v", tt.words, err)
			}
			values := make([]string, len(got))
			for i, c := range got {
				values[i] = c.Value
			}
			if strings.Join(values, " ") != strings.Join(tt.want, " ") {
				t.Errorf("Complete(%q) = %v, want %v", tt.words, values, tt.want)
			}
		})
	}
}

func TestCompleteFlagValueResetsSeenFlags(t *testing.T) {
	app := completionApp()
	got, err := app.Complete([]string{"add", "-"})
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, c := range got {
		values = append(values, c.Value)
	}
	want := []string{"--due", "--help"}
	if strings.Join(values, " ") != strings.Join(want, " ") {
		t.Errorf("got %v, want %v", values, want)
	}
}

func TestCompleteFlags(t *testing.T) {
	app := completionApp()
	tests := []struct {
		name  string
		words []string
		want  []string
	}{
		{name: "long prefix", words: []string{"--st"}, want: []string{"--store"}},
		{name: "dash offers long and short", words: []string{"-"}, want: []string{"--store", "-s", "--tag", "--help", "--version"}},
		{name: "double dash offers only long", words: []string{"--"}, want: []string{"--store", "--tag", "--help", "--version"}},
		{name: "short prefix", words: []string{"-s"}, want: []string{"-s"}},
		{name: "unknown flag prefix", words: []string{"--li"}, want: nil},
		{name: "unknown prefix", words: []string{"--bogus"}, want: nil},
		{name: "present non-list flag excluded", words: []string{"--store", "x", "-"}, want: []string{"--tag", "--help", "--version"}},
		{name: "list flag offered again", words: []string{"--tag", "x", "-"}, want: []string{"--store", "-s", "--tag", "--help", "--version"}},
		{name: "flag value expected", words: []string{"--store", ""}, want: nil},
		{name: "inline value does not consume next", words: []string{"--store=tasks", "-"}, want: []string{"--tag", "--help", "--version"}},
		{name: "value token consumed as value", words: []string{"--store", "tasks.json", "-"}, want: []string{"--tag", "--help", "--version"}},
		{name: "flag after child not offered", words: []string{"add", "--st"}, want: nil},
		{name: "help flag already present", words: []string{"--help", "-"}, want: []string{"--store", "-s", "--tag", "--version"}},
		{name: "version only at root", words: []string{"add", "--v"}, want: nil},
		{name: "version at root", words: []string{"--v"}, want: []string{"--version"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := app.Complete(tt.words)
			if err != nil {
				t.Fatalf("Complete(%q): %v", tt.words, err)
			}
			values := make([]string, len(got))
			for i, c := range got {
				values[i] = c.Value
			}
			if strings.Join(values, " ") != strings.Join(tt.want, " ") {
				t.Errorf("Complete(%q) = %v, want %v", tt.words, values, tt.want)
			}
		})
	}
}

func TestCompleteShortCluster(t *testing.T) {
	app := App{
		Name:       "app",
		Completion: true,
		Flags: Flags{
			Bool("verbose", "verbose output", Short("v")),
			String("count", "count", Short("c")),
		},
		Run: func(context.Context, Args) error { return nil },
	}
	tests := []struct {
		name  string
		words []string
		want  []string
	}{
		{name: "bool cluster keeps counting", words: []string{"-vv", "-"}, want: []string{"--count", "-c", "--help"}},
		{name: "value short consumes next token", words: []string{"-c", "5", "-"}, want: []string{"--verbose", "-v", "--help"}},
		{name: "inline short value", words: []string{"-c=5", "-"}, want: []string{"--verbose", "-v", "--help"}},
		{name: "value short awaits value", words: []string{"-c", ""}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := app.Complete(tt.words)
			if err != nil {
				t.Fatal(err)
			}
			var values []string
			for _, c := range got {
				values = append(values, c.Value)
			}
			if strings.Join(values, " ") != strings.Join(tt.want, " ") {
				t.Errorf("Complete(%q) = %v, want %v", tt.words, values, tt.want)
			}
		})
	}
}

func TestCompleteStructInputs(t *testing.T) {
	var in struct {
		Name  string `cli:"name" short:"n" usage:"name to greet"`
		Store string `cli:"store" kind:"path" usage:"task store"`
	}
	app := App{
		Name:       "hello",
		Completion: true,
		Inputs:     &in,
		Run:        func(context.Context, Args) error { return nil },
	}
	got, err := app.Complete([]string{"-n"})
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, c := range got {
		values = append(values, c.Value)
	}
	if strings.Join(values, " ") != "-n" {
		t.Errorf("got %v, want [-n]", values)
	}
	got, err = app.Complete([]string{"--"})
	if err != nil {
		t.Fatal(err)
	}
	values = nil
	for _, c := range got {
		values = append(values, c.Value)
	}
	if strings.Join(values, " ") != "--name --store --help" {
		t.Errorf("got %v, want [--name --store --help]", values)
	}
}

func TestCompleteInvalidApp(t *testing.T) {
	app := App{Name: ""}
	if _, err := app.Complete(nil); err == nil {
		t.Fatal("expected error for invalid app")
	}
}

func TestExecuteCompletion(t *testing.T) {
	tests := []struct {
		name       string
		completion bool
		argv       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "enabled returns candidates",
			completion: true,
			argv:       []string{"__complete", "--st"},
			wantCode:   0,
			wantStdout: "--store\ttask store\n",
		},
		{
			name:       "enabled flag value returns nothing",
			completion: true,
			argv:       []string{"__complete", "--store", ""},
			wantCode:   0,
		},
		{
			name:       "enabled description sanitization",
			completion: true,
			argv:       []string{"__complete", "li"},
			wantCode:   0,
			wantStdout: "list\tlist tasks\n",
		},
		{
			name:       "disabled reports unknown command",
			completion: false,
			argv:       []string{"__complete", "li"},
			wantCode:   2,
			wantStderr: "error: unknown command \"__complete\"\nusage: task [--store STORE] [--tag TAG] COMMAND\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionApp()
			a.Completion = tt.completion
			var stdout, stderr bytes.Buffer
			a.Stdout, a.Stderr = &stdout, &stderr
			code := a.Execute(context.Background(), tt.argv)
			if code != tt.wantCode {
				t.Errorf("code = %d, want %d", code, tt.wantCode)
			}
			if stdout.String() != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestCompletionScript(t *testing.T) {
	app := App{
		Name:       "my-app",
		Completion: true,
		Flags:      Flags{String("store", "task store")},
	}
	t.Run("hidden flag excluded", func(t *testing.T) {
		hiddenApp := App{
			Name:       "tool",
			Completion: true,
			Flags: Flags{
				Int("limit", "max rows", Hidden()),
			},
			Run: func(context.Context, Args) error { return nil },
		}
		got, err := hiddenApp.Complete([]string{"--li"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("got %v, want none", got)
		}
	})
	t.Run("disabled app", func(t *testing.T) {
		disabled := app
		disabled.Completion = false
		if _, err := disabled.CompletionScript(ShellBash); err == nil {
			t.Fatal("expected error when completion is not enabled")
		}
	})
	t.Run("unknown shell", func(t *testing.T) {
		if _, err := app.CompletionScript("powershell"); err == nil || !strings.Contains(err.Error(), "powershell") {
			t.Fatalf("err = %v, want unsupported shell powershell", err)
		}
	})
	t.Run("bash", func(t *testing.T) {
		script, err := app.CompletionScript(ShellBash)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`_my_app_completions() {`,
			`complete -o default -F _my_app_completions 'my-app'`,
			`'my-app' __complete`,
		} {
			if !strings.Contains(script, want) {
				t.Errorf("bash script missing %q:\n%s", want, script)
			}
		}
		if strings.Contains(script, "--store") {
			t.Error("bash script must not embed flag names")
		}
	})
	t.Run("zsh", func(t *testing.T) {
		script, err := app.CompletionScript(ShellZsh)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"#compdef my-app", "_files", "_describe", `_my_app_completions`} {
			if !strings.Contains(script, want) {
				t.Errorf("zsh script missing %q:\n%s", want, script)
			}
		}
	})
	t.Run("fish", func(t *testing.T) {
		script, err := app.CompletionScript(ShellFish)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"commandline -opc", "commandline -ct", `complete -c 'my-app' -a '(__my_app_completions)'`} {
			if !strings.Contains(script, want) {
				t.Errorf("fish script missing %q:\n%s", want, script)
			}
		}
	})
}

func TestExecuteCompletionSanitizesDescriptions(t *testing.T) {
	app := App{
		Name:       "tool",
		Completion: true,
		Flags:      Flags{String("x", "tab\there\nnext")},
		Run:        func(context.Context, Args) error { return nil },
	}
	var stdout, stderr bytes.Buffer
	app.Stdout, app.Stderr = &stdout, &stderr
	if code := app.Execute(context.Background(), []string{"__complete", "-"}); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	want := "--x\ttab here next\n--help\tshow this help\n"
	if stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestExecuteCompletionInvalidApp(t *testing.T) {
	app := App{
		Name:       "task",
		Completion: true,
		Commands:   []Command{{Name: "leaf"}},
	}
	var stdout, stderr bytes.Buffer
	app.Stdout, app.Stderr = &stdout, &stderr
	code := app.Execute(context.Background(), []string{"__complete", "leaf"})
	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	want := "error: invalid app: task leaf: a leaf command requires a handler\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}
