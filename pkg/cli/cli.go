// Package cli provides a small, explicit command-line library for Go apps.
//
// It parses typed flags with set/unset tracking, renders deterministic usage
// and help text, applies standard exit codes, and separates usage errors from
// runtime errors. It deliberately does not handle environment variables,
// config files, or precedence rules; pass Args.Set to a config merge brick so
// flag precedence stays in one place.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	// ExitCodes overrides the standard exit codes when set.
	ExitCodes ExitCodes
	// Stdout and Stderr default to os.Stdout and os.Stderr.
	Stdout io.Writer
	Stderr io.Writer
	// Run handles one invocation. Return nil on success, a Usagef error to
	// report a usage error, or any other error to report a runtime error.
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

func (app *App) validate() error {
	if app.Name == "" {
		return errors.New("name is required")
	}
	if app.Run == nil {
		return errors.New("run handler is required")
	}
	builtins := map[string]bool{"help": true}
	if app.Version != "" {
		builtins["version"] = true
	}
	names := map[string]bool{}
	shorts := map[string]bool{"h": true}
	for _, f := range app.Flags {
		if err := f.validate(); err != nil {
			return fmt.Errorf("flag %q: %w", f.name, err)
		}
		if builtins[f.name] {
			return fmt.Errorf("flag %q conflicts with a built-in flag", f.name)
		}
		if names[f.name] {
			return fmt.Errorf("flag %q is defined more than once", f.name)
		}
		names[f.name] = true
		if f.short != "" {
			if shorts[f.short] {
				return fmt.Errorf("short alias -%s is used more than once", f.short)
			}
			shorts[f.short] = true
		}
		if f.required && f.hasDefault {
			return fmt.Errorf("flag %q: required flags cannot have a default", f.name)
		}
		value, err := f.parseDefault()
		if err != nil {
			return fmt.Errorf("flag %q: invalid default %q: %v", f.name, f.def, err)
		}
		if f.hasDefault {
			if err := f.runValidators(value); err != nil {
				if f.kind == kindSecret {
					return fmt.Errorf("flag %q: invalid default: %v", f.name, err)
				}
				return fmt.Errorf("flag %q: invalid default %q: %v", f.name, f.def, err)
			}
		}
	}
	return nil
}

// Execute parses argv (without the program name), runs the app, and returns
// the exit code. Output goes to app.Stdout and app.Stderr.
func (app App) Execute(ctx context.Context, argv []string) int {
	stdout, stderr := app.Stdout, app.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	codes := app.ExitCodes.resolve()

	var binding *structBinding
	if app.Inputs != nil {
		if len(app.Flags) > 0 {
			fmt.Fprintln(stderr, "error: invalid app: set either Inputs or Flags, not both")
			return codes.Error
		}
		flags, b, err := buildInputFlags(app.Inputs)
		if err != nil {
			fmt.Fprintf(stderr, "error: invalid app: %v\n", err)
			return codes.Error
		}
		app.Flags = flags
		binding = b
	}

	if err := app.validate(); err != nil {
		fmt.Fprintf(stderr, "error: invalid app: %v\n", err)
		return codes.Error
	}

	args, action, err := parse(&app, argv)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		fmt.Fprintf(stderr, "%s\n", app.synopsis())
		return codes.Usage
	}

	switch action {
	case actionHelp:
		_, _ = io.WriteString(stdout, app.helpText())
		return codes.OK
	case actionVersion:
		fmt.Fprintf(stdout, "%s %s\n", app.Name, app.Version)
		return codes.OK
	}

	for _, f := range app.Flags {
		if f.required && !args.provided[f.name] {
			fmt.Fprintf(stderr, "error: missing required flag --%s\n", f.name)
			fmt.Fprintf(stderr, "%s\n", app.synopsis())
			return codes.Usage
		}
	}

	for _, f := range app.Flags {
		if !args.provided[f.name] {
			continue
		}
		if err := f.runValidators(args.values[f.name]); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", invalidFlagValueError(f, args.values[f.name], err))
			fmt.Fprintf(stderr, "%s\n", app.synopsis())
			return codes.Usage
		}
	}

	if binding != nil {
		if err := binding.bind(args); err != nil {
			fmt.Fprintf(stderr, "error: invalid app: %v\n", err)
			return codes.Error
		}
		if validator, ok := app.Inputs.(interface{ Validate() error }); ok {
			if err := validator.Validate(); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				fmt.Fprintf(stderr, "%s\n", app.synopsis())
				return codes.Usage
			}
		}
	}

	if err := app.Run(ctx, *args); err != nil {
		var usageErr *UsageError
		if errors.As(err, &usageErr) {
			fmt.Fprintf(stderr, "error: %v\n", usageErr)
			fmt.Fprintf(stderr, "%s\n", app.synopsis())
			return codes.Usage
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return codes.Error
	}
	return codes.OK
}
