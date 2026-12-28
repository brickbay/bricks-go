package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Args holds the parsed flags and positional operands passed to a handler for
// one command node. Accessors are typed: using an accessor for the wrong flag
// kind or an unknown flag panics, because that is a wiring bug in the app
// rather than user input.
type Args struct {
	defs       map[string]Flag
	values     map[string]any
	provided   map[string]bool
	positional []string
	path       []string
}

func (a Args) flag(name string) (Flag, any) {
	f, ok := a.defs[name]
	if !ok {
		panic(fmt.Sprintf("cli: unknown flag %q", name))
	}
	v, ok := a.values[name]
	if !ok {
		panic(fmt.Sprintf("cli: flag %q has no value", name))
	}
	return f, v
}

// String returns the value of a string, path, or secret flag.
func (a Args) String(name string) string {
	f, v := a.flag(name)
	switch f.kind {
	case kindString, kindPath, kindSecret:
		return v.(string)
	default:
		panic(fmt.Sprintf("cli: flag %q is not a string flag", name))
	}
}

// Secret returns the value of a secret flag.
func (a Args) Secret(name string) string {
	f, v := a.flag(name)
	if f.kind != kindSecret {
		panic(fmt.Sprintf("cli: flag %q is not a secret flag", name))
	}
	return v.(string)
}

// Bool returns the value of a boolean flag.
func (a Args) Bool(name string) bool {
	f, v := a.flag(name)
	if f.kind != kindBool {
		panic(fmt.Sprintf("cli: flag %q is not a boolean flag", name))
	}
	return v.(bool)
}

// Int returns the value of an integer flag.
func (a Args) Int(name string) int {
	f, v := a.flag(name)
	if f.kind != kindInt {
		panic(fmt.Sprintf("cli: flag %q is not an integer flag", name))
	}
	return v.(int)
}

// Duration returns the value of a duration flag.
func (a Args) Duration(name string) time.Duration {
	f, v := a.flag(name)
	if f.kind != kindDuration {
		panic(fmt.Sprintf("cli: flag %q is not a duration flag", name))
	}
	return v.(time.Duration)
}

// List returns a copy of the values of a string-list flag.
func (a Args) List(name string) []string {
	f, v := a.flag(name)
	if f.kind != kindStringList {
		panic(fmt.Sprintf("cli: flag %q is not a string-list flag", name))
	}
	values := v.([]string)
	out := make([]string, len(values))
	copy(out, values)
	return out
}

// Provided reports whether the flag appeared on the command line. It is false
// for flags that received a default value, and true for flags passed with an
// explicit empty value such as --name "".
func (a Args) Provided(name string) bool {
	if _, ok := a.defs[name]; !ok {
		panic(fmt.Sprintf("cli: unknown flag %q", name))
	}
	return a.provided[name]
}

// Set returns a map containing only the flags explicitly passed on the command
// line, with their effective values formatted as strings. This is the input
// shape a config merge layer expects, so explicit empty values stay visible
// and unset flags are absent. String-list values are joined with commas.
func (a Args) Set() map[string]string {
	out := make(map[string]string, len(a.provided))
	for name, ok := range a.provided {
		if !ok {
			continue
		}
		f := a.defs[name]
		out[name] = formatFlagValue(f, a.values[name])
	}
	return out
}

func formatFlagValue(f Flag, v any) string {
	switch f.kind {
	case kindBool:
		return strconv.FormatBool(v.(bool))
	case kindInt:
		return strconv.Itoa(v.(int))
	case kindDuration:
		return v.(time.Duration).String()
	case kindStringList:
		return strings.Join(v.([]string), ",")
	default:
		return v.(string)
	}
}

// Positional returns a copy of the positional operands, in the order they were
// given. Everything after -- is positional, and "-" is positional.
func (a Args) Positional() []string {
	out := make([]string, len(a.positional))
	copy(out, a.positional)
	return out
}

// CommandPath returns a copy of the command path of the command these args
// belong to, starting with the app name. For an app with no subcommands it is
// the app name alone, so `task add` reports ["task", "add"]. Use it to scope a
// Set result when merging flags with other configuration sources.
func (a Args) CommandPath() []string {
	out := make([]string, len(a.path))
	copy(out, a.path)
	return out
}
