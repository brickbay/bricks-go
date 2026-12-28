// Package cli provides a small, explicit command-line library for Go apps.
//
// It parses typed flags with set/unset tracking, supports subcommands as a
// command tree, renders deterministic usage and help text, applies standard
// exit codes, offers opt-in shell completion, and separates usage errors from
// runtime errors. It deliberately
// does not handle environment variables, config files, or precedence rules;
// pass Args.Set to a config merge brick so flag precedence stays in one place.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// ExitCodes maps outcomes to process exit codes. A zero field is replaced by
// the standard value, so ExitCodes{Usage: 3} keeps 0 for OK and 1 for runtime
// errors.
type ExitCodes struct {
	OK    int
	Error int
	Usage int
}

// ExitStandard is 0 for success, 1 for runtime errors, and 2 for usage errors.
var ExitStandard = ExitCodes{OK: 0, Error: 1, Usage: 2}

func (c ExitCodes) resolve() ExitCodes {
	if c.OK == 0 && c.Error == 0 && c.Usage == 0 {
		return ExitStandard
	}
	if c.Error == 0 {
		c.Error = 1
	}
	if c.Usage == 0 {
		c.Usage = 2
	}
	return c
}

// App describes a command-line application.
type App struct {
	// Name is the program name shown in usage text. Required.
	Name string
	// Summary is a one-line description shown at the top of help.
	Summary string
	// Version enables --version when non-empty.
	Version string
	// Operands is the placeholder shown for positional arguments in the
	// synopsis, such as "FILE..." or "COMMAND". Leave empty if the app takes
	// no operands.
	Operands string
	// Flags are the accepted flags in help order.
	Flags Flags
	// Inputs, when non-nil, must be a pointer to a struct whose exported
	// fields define flags through `cli`, `default`, `usage`, `help`, and
	// `validate` tags. It replaces Flags; the struct is populated before Run.
	// If the struct has a Validate() error method, it runs after binding and
	// its error is reported as a usage error.
	Inputs any
	// Commands are the app's subcommands. When set, the app is a branch node:
	// the first positional token selects a command and the tokens after it
	// belong to that command, Run becomes optional, and Operands must be empty.
	Commands []Command
	// Completion enables the built-in hidden "__complete" command used by
	// generated completion scripts. It is opt-in and leaves Execute unchanged
	// when false.
	Completion bool
	// ExitCodes overrides the standard exit codes when set.
	ExitCodes ExitCodes
	// Stdout and Stderr default to os.Stdout and os.Stderr.
	Stdout io.Writer
	Stderr io.Writer
	// Run handles one invocation. Return nil on success, a Usagef error to
	// report a usage error, or any other error to report a runtime error.
	// Optional when Commands is non-empty: a bare invocation then reports a
	// missing command unless Run is set.
	Run func(ctx context.Context, a Args) error
}

// UsageError marks an error as a usage error. It is reported with the synopsis
// and the usage exit code, even when returned from App.Run.
type UsageError struct {
	Err error
}

func (e *UsageError) Error() string {
	if e.Err == nil {
		return "usage error"
	}
	return e.Err.Error()
}

func (e *UsageError) Unwrap() error { return e.Err }

// Usagef creates a UsageError.
func Usagef(format string, args ...any) error {
	return &UsageError{Err: fmt.Errorf(format, args...)}
}

func invalidFlagValueError(f Flag, value any, err error) error {
	if f.kind == kindSecret {
		return fmt.Errorf("invalid value for --%s: %v", f.name, err)
	}
	return fmt.Errorf("invalid value %q for --%s: %v", formatFlagValue(f, value), f.name, err)
}

// Main runs app with the process arguments, cancels the context on SIGINT or
// SIGTERM, and returns the process exit code.
func Main(app App) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Execute(ctx, os.Args[1:])
}

// Execute parses argv (without the program name), runs the app, and returns
// the exit code. Output goes to app.Stdout and app.Stderr. For an app with
// Commands, argv is walked node by node: each node parses only its own flags,
// validates them, and then hands the remaining tokens to the selected command.
func (app App) Execute(ctx context.Context, argv []string) int {
	stdout, stderr := app.Stdout, app.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	codes := app.ExitCodes.resolve()

	root, err := app.buildTree()
	if err != nil {
		fmt.Fprintf(stderr, "error: invalid app: %v\n", err)
		return codes.Error
	}

	if app.Completion && len(argv) > 0 && argv[0] == "__complete" {
		writeCandidates(stdout, completeTree(root, argv[1:]))
		return codes.OK
	}

	node := root
	remaining := argv
	for {
		parsed, err := parseNode(node, remaining)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			fmt.Fprintf(stderr, "%s\n", node.synopsis())
			return codes.Usage
		}

		switch parsed.action {
		case actionHelp:
			_, _ = io.WriteString(stdout, node.helpText())
			return codes.OK
		case actionVersion:
			fmt.Fprintf(stdout, "%s %s\n", root.name, root.version)
			return codes.OK
		}

		if usage, err := checkNode(node, parsed.args); err != nil {
			if usage {
				fmt.Fprintf(stderr, "error: %v\n", err)
				fmt.Fprintf(stderr, "%s\n", node.synopsis())
				return codes.Usage
			}
			fmt.Fprintf(stderr, "error: invalid app: %v\n", err)
			return codes.Error
		}

		if node.isBranch() {
			if !parsed.hasChild {
				if node.run == nil {
					fmt.Fprintf(stderr, "error: missing command\n")
					fmt.Fprintf(stderr, "%s\n", node.synopsis())
					return codes.Usage
				}
				remaining = parsed.rest
			} else {
				child := node.lookup(parsed.childName)
				if child == nil {
					fmt.Fprintf(stderr, "error: unknown command %q\n", parsed.childName)
					fmt.Fprintf(stderr, "%s\n", node.synopsis())
					return codes.Usage
				}
				node = child
				remaining = parsed.rest
				continue
			}
		}

		if node.run == nil {
			// A leaf handler is required by tree validation, so this only
			// covers a branch handler invocation reaching the leaf step.
			fmt.Fprintf(stderr, "error: invalid app: %s: a leaf command requires a handler\n", strings.Join(node.path, " "))
			return codes.Error
		}

		if err := node.run(ctx, *parsed.args); err != nil {
			var usageErr *UsageError
			if errors.As(err, &usageErr) {
				fmt.Fprintf(stderr, "error: %v\n", usageErr)
				fmt.Fprintf(stderr, "%s\n", node.synopsis())
				return codes.Usage
			}
			fmt.Fprintf(stderr, "error: %v\n", err)
			return codes.Error
		}
		return codes.OK
	}
}
