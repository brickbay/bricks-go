package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type flagKind int

const (
	kindBool flagKind = iota
	kindString
	kindInt
	kindDuration
	kindStringList
	kindPath
	kindSecret
)

// Flag describes one command-line flag. Build flags with the constructor
// functions (Bool, String, Int, Duration, StringList, Path, Secret) and
// configure them with options.
type Flag struct {
	name        string
	short       string
	usage       string
	placeholder string
	kind        flagKind
	def         string
	hasDefault  bool
	required    bool
	hidden      bool
	validators  []flagValidator
	configErr   error
}

type flagValidator struct {
	kinds []flagKind
	fn    func(any) error
}

func (v flagValidator) accepts(kind flagKind) bool {
	for _, k := range v.kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Flags is an ordered list of flag definitions. Order controls the order in
// which flags appear in usage and help output.
type Flags []Flag

// Option configures a Flag.
type Option func(*Flag)

// Short adds a one-character alias, usable as -x.
func Short(alias string) Option {
	return func(f *Flag) { f.short = alias }
}

// Default sets the value used when the flag is not passed on the command line.
// For StringList flags the default is a comma-separated list.
func Default(value string) Option {
	return func(f *Flag) {
		f.def = value
		f.hasDefault = true
	}
}

// Placeholder overrides the value name shown in usage and help output.
func Placeholder(text string) Option {
	return func(f *Flag) { f.placeholder = text }
}

// Required marks the flag as mandatory. Required flags cannot have a default.
func Required() Option {
	return func(f *Flag) { f.required = true }
}

// Hidden omits the flag from usage and help output. The flag still parses.
func Hidden() Option {
	return func(f *Flag) { f.hidden = true }
}

// Validate attaches a check to a flag. The function's parameter must match the
// flag type: string for String, Path, and Secret; bool for Bool; int for Int;
// time.Duration for Duration; and []string for StringList. Multiple validators
// run in the order they were added.
//
// Defaults are checked when the app is validated, so a bad default is an app
// wiring error. Values passed on the command line are checked after parsing and
// fail as usage errors. Generic rule sets can be passed in as ordinary
// functions, for example Validate(func(s string) error { return rules.Alphanumeric(s) }).
func Validate[T any](fn func(T) error) Option {
	return func(f *Flag) {
		if fn == nil {
			f.configErr = errors.New("validator function cannot be nil")
			return
		}
		var zero T
		var kinds []flagKind
		switch any(zero).(type) {
		case string:
			kinds = []flagKind{kindString, kindPath, kindSecret}
		case bool:
			kinds = []flagKind{kindBool}
		case int:
			kinds = []flagKind{kindInt}
		case time.Duration:
			kinds = []flagKind{kindDuration}
		case []string:
			kinds = []flagKind{kindStringList}
		default:
			f.configErr = fmt.Errorf("validator type %T is not supported", zero)
			return
		}
		f.validators = append(f.validators, flagValidator{
			kinds: kinds,
			fn:    func(v any) error { return fn(v.(T)) },
		})
	}
}

// Bool defines a boolean flag. Passing the flag sets it to true; an explicit
// value requires the --flag=true or --flag=false form.
func Bool(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindBool, opts...)
}

// String defines a string flag.
func String(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindString, opts...)
}

// Path defines a string flag that names a filesystem path. It is a string flag
// with a FILE placeholder.
func Path(name, usage string, opts ...Option) Flag {
	f := newFlag(name, usage, kindPath, opts...)
	if f.placeholder == "" {
		f.placeholder = "FILE"
	}
	return f
}

// Secret defines a string flag marked as sensitive. The value is never printed
// by this package's error, usage, or help output. Callers should keep secrets
// out of argv where possible and prefer environment or config layers.
func Secret(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindSecret, opts...)
}

// Int defines an integer flag.
func Int(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindInt, opts...)
}

// Duration defines a time.Duration flag using Go duration syntax such as 1s or
// 500ms.
func Duration(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindDuration, opts...)
}

// StringList defines a repeatable string flag. Each occurrence appends one
// value.
func StringList(name, usage string, opts ...Option) Flag {
	return newFlag(name, usage, kindStringList, opts...)
}

func newFlag(name, usage string, kind flagKind, opts ...Option) Flag {
	f := Flag{name: name, usage: usage, kind: kind}
	for _, opt := range opts {
		if opt != nil {
			opt(&f)
		}
	}
	return f
}

func (f Flag) takesValue() bool {
	return f.kind != kindBool
}

func (f Flag) placeholderText() string {
	if !f.takesValue() {
		return ""
	}
	if f.placeholder != "" {
		return f.placeholder
	}
	return strings.ToUpper(strings.ReplaceAll(f.name, "-", "_"))
}

func (f Flag) parseArg(raw string) (any, error) {
	switch f.kind {
	case kindBool:
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, errors.New("expected true or false")
		}
		return v, nil
	case kindInt:
		v, err := strconv.Atoi(raw)
		if err != nil {
			return nil, errors.New("expected an integer")
		}
		return v, nil
	case kindDuration:
		v, err := time.ParseDuration(raw)
		if err != nil {
			return nil, errors.New("expected a duration such as 1s or 500ms")
		}
		return v, nil
	case kindStringList:
		return raw, nil
	default:
		return raw, nil
	}
}

func (f Flag) parseDefault() (any, error) {
	if !f.hasDefault {
		switch f.kind {
		case kindBool:
			return false, nil
		case kindInt:
			return 0, nil
		case kindDuration:
			return time.Duration(0), nil
		case kindStringList:
			return []string{}, nil
		default:
			return "", nil
		}
	}
	if f.kind == kindStringList {
		if f.def == "" {
			return []string{}, nil
		}
		return strings.Split(f.def, ","), nil
	}
	return f.parseArg(f.def)
}

func (f Flag) defaultDisplay() string {
	if !f.hasDefault || f.kind == kindSecret {
		return ""
	}
	switch f.kind {
	case kindBool:
		v, err := strconv.ParseBool(f.def)
		if err != nil || !v {
			return ""
		}
		return "true"
	case kindInt:
		if f.def == "0" {
			return ""
		}
		return f.def
	case kindDuration:
		if f.def == "0" || f.def == "0s" {
			return ""
		}
		return f.def
	case kindStringList:
		if f.def == "" {
			return ""
		}
		return strconv.Quote(f.def)
	default:
		if f.def == "" {
			return ""
		}
		return strconv.Quote(f.def)
	}
}

var flagNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]*$`)

func (f Flag) validate() error {
	if f.configErr != nil {
		return f.configErr
	}
	if !flagNamePattern.MatchString(f.name) {
		return errors.New("name must start with a letter and contain only letters, digits, and hyphens")
	}
	if f.short != "" && (len(f.short) != 1 || !isASCIIAlnum(f.short[0])) {
		return fmt.Errorf("short alias %q must be a single letter or digit", f.short)
	}
	if f.short == "h" {
		return errors.New("short alias -h is reserved for help")
	}
	for _, validator := range f.validators {
		if !validator.accepts(f.kind) {
			return errors.New("validator type does not match flag type")
		}
	}
	return nil
}

func (f Flag) runValidators(value any) error {
	for _, validator := range f.validators {
		if err := validator.fn(value); err != nil {
			return err
		}
	}
	return nil
}

func isASCIIAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
